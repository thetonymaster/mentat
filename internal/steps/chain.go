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

// rePlaceholder matches a {{name}} placeholder, or whatever follows an unclosed "{{".
var rePlaceholder = regexp.MustCompile(`\{\{[^{}]*(?:\}\})?`)

// reHeaderValue matches a header setup step up to its value. It does not need a well-formed
// value, so it also covers a step that failed to bind because of one.
var reHeaderValue = regexp.MustCompile(`(?s)^(the next request has header ".+?" set to ).*$`)

// redactHeaderValue returns a step's text for use in a message. A header value may be a
// secret, and messages end up in reports.
func redactHeaderValue(text string) string {
	return reHeaderValue.ReplaceAllString(text, `$1"<redacted>"`)
}

// redactHeaderValues does the same for an error of the step runner, which quotes the text
// of a step that it cannot bind.
func redactHeaderValues(msg string, steps []*messages.PickleStep) string {
	for _, st := range steps {
		msg = strings.ReplaceAll(msg, st.Text, redactHeaderValue(st.Text))
	}
	return msg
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
	if err := w.beginChain(); err != nil {
		return core.Output{}, fmt.Errorf("%s %s: %w", method, path, err)
	}
	if err := errors.Join(rejectPlaceholder("path", path), rejectPlaceholder("body", body), checkHeaders(headers)); err != nil {
		return core.Output{}, err
	}
	url, err := w.sess.URL(path)
	if err != nil {
		return core.Output{}, fmt.Errorf("%s %s: %w", method, path, err)
	}
	out, err := w.sess.Call(w.ctx, engine.Request{Method: method, Path: path, Headers: headers, Body: body})
	if err != nil {
		return core.Output{}, fmt.Errorf("%s %s: %w", method, url, err)
	}
	switch {
	case declared != 0 && out.Status != declared:
		return out, fmt.Errorf("%s %s returned %d, expected %d", method, url, out.Status, declared)
	case declared == 0 && (out.Status < 200 || out.Status > 299):
		return out, fmt.Errorf(`%s %s returned %d, expected 2xx; declare it with "the next response has status %d"`,
			method, url, out.Status, out.Status)
	}
	return out, nil
}

// rejectPlaceholder refuses a {{name}} in a request part. Nothing can define a name yet, and
// sending the braces would make the system under test answer a request nobody meant.
func rejectPlaceholder(part, text string) error {
	if m := rePlaceholder.FindString(text); m != "" {
		return fmt.Errorf("%s part: %q: {{name}} placeholders are not supported yet", part, m)
	}
	return nil
}

// checkHeaders refuses header values that cannot be sent as written. Its errors name the
// header and never its value, not even the placeholder: an unclosed one has no end.
func checkHeaders(headers map[string]string) error {
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(headers)) {
		if strings.Contains(headers[name], "{{") {
			errs = append(errs, fmt.Errorf("header %q: {{name}} placeholders are not supported yet", name))
		}
		if strings.ContainsAny(headers[name], "\r\n") {
			errs = append(errs, fmt.Errorf("header %q: value contains a line break", name))
		}
	}
	return errors.Join(errs...)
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
