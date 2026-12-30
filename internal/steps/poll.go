package steps

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/thetonymaster/mentat/internal/comparator"
	"github.com/thetonymaster/mentat/internal/core"
	"github.com/thetonymaster/mentat/internal/engine"
)

const (
	// minPollInterval keeps a poll at 10 requests per second or fewer.
	minPollInterval = 100 * time.Millisecond
	// pollBodyShown is how many bytes of the last body a timeout shows.
	pollBodyShown = 512
)

// errStatusOnPoll refuses a declared status, which a poll would otherwise ignore.
var errStatusOnPoll = errors.New("a poll does not take a declared status; put the expected status in its condition")

// poll repeats a request until its response meets cond, and makes that response the latest
// evidence. It is one call of the chain, however many attempts it takes.
func (w *world) poll(method, path, every, within, cond string) error {
	w.calls++
	out, err := w.pollCall(method, path, every, within, cond)
	return w.finishCall(out, err)
}

// pollCall checks the step and then runs the attempts. Like a send, it uses up what the
// setup steps queued, even when it fails.
func (w *world) pollCall(method, path, every, within, cond string) (core.Output, error) {
	headers, declared := w.pendingHeaders, w.pendingStatus
	w.pendingHeaders, w.pendingStatus = nil, 0
	refuse := func(err error) (core.Output, error) {
		return core.Output{}, fmt.Errorf("poll %s %s: %w", method, path, err)
	}
	if declared != 0 {
		return refuse(errStatusOnPoll)
	}
	interval, limit, err := pollTimes(every, within)
	if err != nil {
		return refuse(err)
	}
	cel, err := chainCEL(w.eng)
	if err != nil {
		return refuse(err)
	}
	// An attempt cannot tell a condition that is always wrong from a response that does not
	// fit it yet.
	if err := cel.CompilePoll(cond); err != nil {
		return refuse(fmt.Errorf("until %s: %w", cond, err))
	}
	req, url, err := w.prepare(method, path, "", headers)
	if err != nil {
		return core.Output{}, err
	}
	req.Untraced = true // the number of attempts depends on timing, and must not reach the trace
	return w.pollUntil(req, url, cond, interval, limit)
}

// pollTimes parses the durations of a poll and checks their range.
func pollTimes(every, within string) (interval, limit time.Duration, err error) {
	if interval, err = time.ParseDuration(every); err != nil {
		return 0, 0, fmt.Errorf("every %q: %w", every, err)
	}
	if limit, err = time.ParseDuration(within); err != nil {
		return 0, 0, fmt.Errorf("within %q: %w", within, err)
	}
	if interval < minPollInterval || interval >= limit {
		return 0, 0, fmt.Errorf("every %s must be at least %s and less than within %s", every, minPollInterval, within)
	}
	return interval, limit, nil
}

// pollUntil sends req every interval until a response meets cond. It returns the last
// response, also with an error. It gives up after limit, or earlier when the run budget of
// the session is spent.
func (w *world) pollUntil(req engine.Request, url, cond string, interval, limit time.Duration) (core.Output, error) {
	now, sleep := w.now, w.sleep
	if now == nil {
		now = time.Now
	}
	if sleep == nil {
		sleep = sleepContext
	}
	start := now()
	// The session's deadline is a real time and now may not be, so only durations are
	// carried from one to the other.
	if end, ok := w.sess.Deadline(); ok {
		limit = min(limit, time.Until(end))
	}
	deadline := start.Add(limit)

	var last core.Output
	attempts, statuses := 0, map[int]int{}
	for {
		sent := now()
		left := deadline.Sub(sent)
		if left <= 0 {
			return last, pollTimeout(req.Method, url, sent.Sub(start), attempts, statuses, last)
		}
		attempts++
		out, ranOut, err := w.attempt(req, left)
		if ranOut {
			return last, pollTimeout(req.Method, url, now().Sub(start), attempts, statuses, last)
		}
		if err != nil {
			return last, fmt.Errorf("%s %s: %w", req.Method, url, err)
		}
		last = out
		statuses[out.Status]++
		met, err := w.meets(cond, out)
		if err != nil {
			return last, fmt.Errorf("%s %s: %w", req.Method, url, err)
		}
		if met {
			return last, nil
		}
		answered := now()
		if err := sleep(w.ctx, min(sent.Add(interval).Sub(answered), deadline.Sub(answered))); err != nil {
			return last, fmt.Errorf("%s %s: waiting for the next attempt: %w", req.Method, url, err)
		}
	}
}

// attempt sends req once, and stops waiting for the response after left. ranOut reports
// that the poll's time ended it. A scenario that was cancelled, and a request that failed
// for its own reason, only give an error.
func (w *world) attempt(req engine.Request, left time.Duration) (out core.Output, ranOut bool, err error) {
	ctx, cancel := context.WithTimeout(w.ctx, left)
	defer cancel()
	out, err = w.sess.Call(ctx, req)
	return out, w.ranOut(w.ctx, ctx, err), err
}

func (w *world) ranOut(scenario, attempt context.Context, err error) bool {
	// The HTTP client has a time limit of its own, whose error is a DeadlineExceeded too.
	if !errors.Is(err, context.DeadlineExceeded) || ended(scenario) {
		return false
	}
	budget, ok := w.sess.Deadline()
	return ended(attempt) || ok && !time.Now().Before(budget)
}

// ended reports whether ctx is over. It also looks at the time, because a connection can
// reach the deadline of its context a moment before the context itself does.
func ended(ctx context.Context) bool {
	at, ok := ctx.Deadline()
	return ctx.Err() != nil || ok && !time.Now().Before(at)
}

// meets evaluates cond over a response. A response that cond cannot be evaluated on does
// not meet it, unless it is a 2xx: that one is of the expected kind, so cond is wrong.
func (w *world) meets(cond string, out core.Output) (bool, error) {
	v, err := w.eng.Compare(w.ctx, w.target, "cel", core.Evidence{Output: out}, comparator.CELExpectation{Expr: cond}, false)
	if err != nil && !is2xx(out.Status) {
		return false, nil
	}
	return v.Pass, err
}

func is2xx(status int) bool { return status >= 200 && status <= 299 }

// pollTimeout says what a poll saw before its time ran out. Scripts match this format.
func pollTimeout(method, url string, elapsed time.Duration, attempts int, statuses map[int]int, last core.Output) error {
	seen, response := "none", "none"
	if len(statuses) > 0 {
		counts := make([]string, 0, len(statuses))
		for _, status := range slices.Sorted(maps.Keys(statuses)) {
			counts = append(counts, fmt.Sprintf("%d ×%d", status, statuses[status]))
		}
		seen = strings.Join(counts, ", ")
		body := last.Body[:min(len(last.Body), pollBodyShown)]
		response = fmt.Sprintf("%d %s", last.Status, strconv.Quote(string(body)))
	}
	return fmt.Errorf("poll %s %s: timed out after %s (%d attempts); statuses seen: %s; last response: %s",
		method, url, elapsed.Round(time.Millisecond), attempts, seen, response)
}

// sleepContext waits for d. It returns early, with an error, when ctx ends.
func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
	return ctx.Err()
}
