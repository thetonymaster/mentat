package steps

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/cucumber/godog"
	messages "github.com/cucumber/messages/go/v21"

	"github.com/thetonymaster/mentat/internal/core"
	"github.com/thetonymaster/mentat/internal/engine"
)

// errMixedDrive refuses a scenario that uses both kinds of drive step: they would be
// separate runs, and only the latest one would be judged.
var errMixedDrive = errors.New("an existing drive step cannot share a scenario with chain steps")

// reHeaderValue matches a header setup step up to its value. It does not need a well-formed
// value, so it also covers a step that failed to bind because of one.
var reHeaderValue = regexp.MustCompile(`(?s)^(the next request has header "[^"]+" set to ").*$`)

// reWord matches one word of a step.
var reWord = regexp.MustCompile(`\pL+`)

// mentionsWord reports whether a word of text contains want, or is a misspelling of it: up to two
// letters added, left out or replaced, which covers two swapped letters.
func mentionsWord(text, want string) bool {
	return slices.ContainsFunc(reWord.FindAllString(strings.ToLower(text), -1), func(word string) bool {
		return strings.Contains(word, want) || editDistance(word, want) <= 2
	})
}

// editDistance returns how many letters must be added, left out or replaced to turn a into b.
func editDistance(a, b string) int {
	to := []rune(b)
	row := make([]int, len(to)+1) // the distances from the letters of a read so far
	for j := range row {
		row[j] = j
	}
	for _, letter := range a {
		diagonal := row[0]
		row[0]++
		for j := range to {
			replaced := diagonal
			if letter != to[j] {
				replaced++
			}
			diagonal = row[j+1]
			row[j+1] = min(replaced, row[j]+1, row[j+1]+1)
		}
	}
	return row[len(to)]
}

// redactHeaderValue returns a step's text for use in a message. A header value may be a
// secret, and messages end up in reports. A step that mentions both a request and a header
// may be a mistyped header step, which can have the value anywhere, so none of its text is
// kept. That also hides some steps that hold no secret, which is the
// safe mistake.
func redactHeaderValue(text string) string {
	if reHeaderValue.MatchString(text) {
		return reHeaderValue.ReplaceAllString(text, `$1<redacted>"`)
	}
	if mentionsWord(text, "request") && mentionsWord(text, "header") {
		return "<redacted: a step about a request header>"
	}
	return text
}

// redactHeaderValues does the same for an error of the step runner, which contains the text
// of a step that it cannot bind, as written. The longest texts go first: one step's text can
// be the start of another's, and replacing it would leave the rest of the other.
func redactHeaderValues(msg string, steps []*messages.PickleStep) string {
	byLength := slices.SortedFunc(slices.Values(steps), func(a, b *messages.PickleStep) int {
		return len(b.Text) - len(a.Text)
	})
	var pairs []string
	for _, st := range byLength {
		if safe := redactHeaderValue(st.Text); safe != st.Text {
			pairs = append(pairs, st.Text, safe)
		}
	}
	return strings.NewReplacer(pairs...).Replace(msg)
}

func (w *world) sendRequest(method, path string) error { return w.send(method, path, "") }

func (w *world) sendRequestDoc(method, path string, doc *godog.DocString) error {
	if doc == nil {
		return errors.New("send step: expected a docstring body, got none")
	}
	return w.send(method, path, doc.Content)
}

// queueHeader sets a header of the next request. It keeps the canonical name, so a second
// step for the same header replaces the first, whatever the letter case. The value is
// checked when it is sent; no error may contain it.
func (w *world) queueHeader(name, value string) error {
	if w.pendingHeaders == nil {
		w.pendingHeaders = map[string]string{}
	}
	w.pendingHeaders[http.CanonicalHeaderKey(name)] = value
	return nil
}

// queueStatus declares the status the next response must have.
func (w *world) queueStatus(code int) error {
	// The pattern accepts three digits of any value, and 000 would read as no declaration.
	if code < 100 {
		return fmt.Errorf("the next response has status %03d: expected a status from 100 to 999", code)
	}
	w.pendingStatus = code
	return nil
}

// send makes one call of the scenario's chain and makes its response the latest evidence.
func (w *world) send(method, path, body string) error {
	w.calls++
	out, err := w.call(method, path, body)
	return w.finishCall(out, err)
}

// call sends one request on the scenario's session, beginning it on first use, and applies
// the status rule. A response that breaks the rule is returned along with the error. It
// uses up what the setup steps queued, even when it fails.
func (w *world) call(method, path, body string) (core.Output, error) {
	headers, declared := w.pendingHeaders, w.pendingStatus
	w.pendingHeaders, w.pendingStatus = nil, 0
	req, url, err := w.prepare(method, path, body, headers)
	if err != nil {
		return core.Output{}, err
	}
	out, err := w.sess.Call(w.ctx, req)
	if err != nil {
		return core.Output{}, fmt.Errorf("%s %s: %w", method, url, err)
	}
	switch {
	case declared != 0 && out.Status != declared:
		return out, fmt.Errorf("%s %s returned %d, expected %d", method, url, out.Status, declared)
	case declared == 0 && !is2xx(out.Status):
		return out, fmt.Errorf(`%s %s returned %d, expected 2xx; declare it with "the next response has status %d"`,
			method, url, out.Status, out.Status)
	}
	return out, nil
}

// prepare begins the session on first use, and returns the request to send and its address.
func (w *world) prepare(method, path, body string, headers map[string]string) (engine.Request, string, error) {
	if err := w.beginChain(); err != nil {
		return engine.Request{}, "", fmt.Errorf("%s %s: %w", method, path, err)
	}
	req, err := w.request(method, path, body, headers)
	if err != nil {
		return engine.Request{}, "", err
	}
	url, err := w.sess.URL(req.Path)
	if err != nil {
		return engine.Request{}, "", fmt.Errorf("%s %s: %w", method, req.Path, err)
	}
	return req, url, nil
}

// request fills the saved values into a request.
func (w *world) request(method, path, body string, headers map[string]string) (engine.Request, error) {
	path, err := substitute(partPath, path, w.vars)
	if err != nil {
		return engine.Request{}, err
	}
	body, err = substitute(partBody, body, w.vars)
	if err != nil {
		return engine.Request{}, err
	}
	filled := make(map[string]string, len(headers))
	for _, name := range slices.Sorted(maps.Keys(headers)) { // sorted, to always report the same one
		value, err := substitute(partHeader, headers[name], w.vars)
		if err != nil {
			return engine.Request{}, err
		}
		if strings.ContainsAny(value, "\r\n") { // checked here, because a saved value can bring one
			return engine.Request{}, fmt.Errorf("header %q: value contains a line break", name)
		}
		filled[name] = value
	}
	return engine.Request{Method: method, Path: path, Headers: filled, Body: body}, nil
}

// capture saves a value of the latest response under name, for later requests.
func (w *world) capture(name, expr string) error {
	switch {
	case len(w.evs) == 0:
		return fmt.Errorf(`save %q from %s: no response yet; use an "I send" or "I poll" step first`, name, expr)
	case w.sess == nil: // the response came from an existing drive step
		return fmt.Errorf("save %q from %s: %w", name, expr, errMixedDrive)
	}
	cel, err := chainCEL(w.eng)
	if err != nil {
		return err
	}
	value, err := cel.Capture(expr, w.ev.Output)
	if err != nil {
		return fmt.Errorf("call #%d: save %q from %s: %w", w.calls, name, expr, err)
	}
	if w.vars == nil {
		w.vars = map[string]string{}
	}
	w.vars[name] = value
	return nil
}

// beginChain starts the scenario's session unless an earlier call did. It refuses a
// scenario that cannot be one run on one target.
func (w *world) beginChain() error {
	switch {
	case w.sess != nil:
		return nil
	case w.target == "":
		return errNoTarget
	case w.n > 1:
		return fmt.Errorf("@runs(%d): chain scenarios run once; remove the tag or set @runs(1)", w.n)
	case len(w.evs) > 0: // evidence without a session came from an existing drive step
		return errMixedDrive
	}
	sess, err := w.eng.BeginSession(w.ctx, w.target)
	if err != nil {
		return err
	}
	w.sess = sess
	return nil
}

// finishCall records a call's outcome as the scenario's evidence and returns its error,
// numbered. The trace is left out until an assertion asks for it (ensureTrace).
func (w *world) finishCall(out core.Output, err error) error {
	ev := core.Evidence{Output: out}
	if w.sess != nil {
		ev.RunID = w.sess.RunID()
	}
	if err != nil {
		err = fmt.Errorf("call #%d: %w", w.calls, err)
		ev.Failed, ev.FailureKind, ev.FailureMsg = true, core.FailureKindDriver, err.Error()
	}
	w.setEvidence(ev)
	return err
}

// ensureTrace adds the chain's trace to the evidence. The session fetches it once, however
// many assertions ask. Outside a chain the drive step has already fetched it.
func (w *world) ensureTrace() error {
	if w.sess == nil {
		return nil
	}
	ev := w.ev
	tr, err := w.sess.Resolve(w.ctx)
	if err != nil {
		err = fmt.Errorf("trace for run %q: %w", w.sess.RunID(), err)
		ev.Failed, ev.FailureKind, ev.FailureMsg = true, core.FailureKindResolve, err.Error()
	}
	ev.Trace = tr
	w.setEvidence(ev)
	return err
}

// setEvidence keeps the two views of a single run in step: single-run comparators read ev,
// while the aggregate comparator and the report read evs.
func (w *world) setEvidence(ev core.Evidence) {
	w.ev, w.evs = ev, []core.Evidence{ev}
}
