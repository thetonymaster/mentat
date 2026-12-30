package steps

import (
	"errors"
	"fmt"
	"regexp"

	"github.com/cucumber/godog"

	"github.com/thetonymaster/mentat/internal/core"
	"github.com/thetonymaster/mentat/internal/engine"
)

// errMixedDrive refuses a scenario that uses both kinds of drive step: they would be
// separate runs, and only the latest one would be judged.
var errMixedDrive = errors.New("an existing drive step cannot share a scenario with chain steps")

// rePlaceholder matches a {{name}} placeholder, or whatever follows an unclosed "{{".
var rePlaceholder = regexp.MustCompile(`\{\{[^{}]*(?:\}\})?`)

func (w *world) sendRequest(method, path string) error { return w.send(method, path, "") }

func (w *world) sendRequestDoc(method, path string, doc *godog.DocString) error {
	if doc == nil {
		return errors.New("send step: expected a docstring body, got none")
	}
	return w.send(method, path, doc.Content)
}

// send makes one call of the scenario's chain and makes its response the latest evidence.
func (w *world) send(method, path, body string) error {
	w.calls++
	out, err := w.call(method, path, body)
	return w.finishCall(out, err)
}

// call sends one request on the scenario's session, beginning it on first use, and applies
// the status rule. A response that breaks the rule is returned along with the error.
func (w *world) call(method, path, body string) (core.Output, error) {
	if err := w.beginChain(); err != nil {
		return core.Output{}, fmt.Errorf("%s %s: %w", method, path, err)
	}
	if err := errors.Join(rejectPlaceholder("path", path), rejectPlaceholder("body", body)); err != nil {
		return core.Output{}, err
	}
	url, err := w.sess.URL(path)
	if err != nil {
		return core.Output{}, fmt.Errorf("%s %s: %w", method, path, err)
	}
	out, err := w.sess.Call(w.ctx, engine.Request{Method: method, Path: path, Body: body})
	if err != nil {
		return core.Output{}, fmt.Errorf("%s %s: %w", method, url, err)
	}
	if out.Status < 200 || out.Status > 299 {
		return out, fmt.Errorf("%s %s returned %d, expected 2xx", method, url, out.Status)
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
