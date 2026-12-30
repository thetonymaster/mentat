package engine

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/thetonymaster/mentat/internal/config"
	"github.com/thetonymaster/mentat/internal/core"
	"github.com/thetonymaster/mentat/internal/trace"
)

// ErrSessionResolved is returned by Session.Call once the session's trace was fetched: a
// later request would add spans that no assertion ever sees.
var ErrSessionResolved = errors.New("engine: session already resolved")

// headerBaggage is the header the driver carries the run id in, in canonical form.
const headerBaggage = "Baggage"

// TargetMode is what decides whether chain steps can run on a target.
type TargetMode struct {
	Adapter    string
	HasBaseURL bool
	Strict     bool
}

// TargetModes returns the mode of every configured target. It is the only place a mode is
// derived from the config, so the static checks and the run cannot disagree.
func TargetModes(cfg config.Config) map[string]TargetMode {
	out := make(map[string]TargetMode, len(cfg.Targets))
	for name, t := range cfg.Targets {
		out[name] = TargetMode{
			Adapter:    t.Adapter,
			HasBaseURL: t.HTTP.BaseURL != "",
			Strict:     t.Completeness.Mode == "strict",
		}
	}
	return out
}

// TargetModes returns the mode of every target of this engine.
func (e *Engine) TargetModes() map[string]TargetMode { return TargetModes(e.cfg) }

// Request is one HTTP request of a chain. Its strings are sent as they are.
type Request struct {
	Method  string            // GET, POST, PUT, PATCH or DELETE
	Path    string            // starts with "/" and may hold a query string
	Headers map[string]string // override the target's headers of the same name
	Body    string
	// Untraced sends the request without the run id, so its spans never join the run's
	// trace. Poll attempts use it, because their number depends on timing.
	Untraced bool
}

// Session is one run made of several HTTP requests: one run id, and one trace that is
// fetched at most once, after the last request. The target's run budget covers its calls
// and the trace fetch together. It holds nothing that needs closing. It belongs to one
// scenario and is not safe for concurrent use.
type Session struct {
	eng    *Engine
	name   string // target name
	target config.Target
	drv    core.Driver
	// spec is the tagged template every call copies.
	spec     core.RunSpec
	runID    string
	deadline time.Time // zero when the run budget is unbounded
	seq      int       // number of Calls made

	// resolved guards the single trace fetch; trace and resolveErr are its cached result.
	resolved   bool
	trace      *trace.Trace
	resolveErr error
}

// BeginSession starts a chain on the target, or says why the target cannot take one. The
// run id is issued here, once; the run budget starts counting here too.
func (e *Engine) BeginSession(ctx context.Context, target string) (*Session, error) {
	t, ok := e.cfg.Targets[target]
	if !ok {
		return nil, fmt.Errorf("engine: unknown target %q", target)
	}
	if err := e.chainRefusal(target, t); err != nil {
		return nil, err
	}
	drv, ok := e.reg.Driver(t.Adapter)
	if !ok {
		return nil, fmt.Errorf("engine: no driver for adapter %q", t.Adapter)
	}
	s := &Session{eng: e, name: target, target: t, drv: drv, spec: e.runSpec(target, t)}
	s.runID = e.cor.Inject(ctx, &s.spec)
	if !t.Budget.Unbounded {
		s.deadline = time.Now().Add(t.Budget.Timeout)
	}
	return s, nil
}

// chainRefusal returns why chains cannot run on t, or nil.
func (e *Engine) chainRefusal(target string, t config.Target) error {
	mode := e.TargetModes()[target]
	switch {
	case mode.Adapter != "http":
		return fmt.Errorf("engine: target %q: chain steps need adapter http, got %q", target, mode.Adapter)
	case !mode.HasBaseURL:
		return fmt.Errorf("engine: target %q: chain steps need http.base_url", target)
	case mode.Strict:
		// Strict mode expects one span-count sentinel per run, and every call emits one.
		return fmt.Errorf("engine: target %q: chains cannot run in strict completeness mode", target)
	case e.pinned != "":
		return errors.New("engine: chains cannot be replayed without recorded outputs")
	}
	// The driver writes this header only when a call has a run id, so on an untraced call
	// the target's own value would go out unchanged.
	for name := range t.HTTP.Headers {
		if http.CanonicalHeaderKey(name) == headerBaggage {
			return fmt.Errorf("engine: target %q: header %q is reserved for correlation in chain scenarios", target, headerBaggage)
		}
	}
	return nil
}

// RunID returns the run id that every traced call of the session carries.
func (s *Session) RunID() string { return s.runID }

// Deadline returns when the target's run budget is spent, and false when it is unbounded.
func (s *Session) Deadline() (time.Time, bool) { return s.deadline, !s.deadline.IsZero() }

// URL returns the address a request for path goes to, for use in messages: a password in
// http.base_url is hidden.
func (s *Session) URL(path string) (string, error) {
	address, err := s.address(path)
	return core.RedactURL(address), err
}

// address returns http.base_url followed by path. The rules on path keep the request on the
// configured host, and keep all of path in it.
func (s *Session) address(path string) (string, error) {
	switch {
	case !strings.HasPrefix(path, "/"):
		return "", fmt.Errorf("engine: path %q must start with %q", path, "/")
	case strings.Contains(path, "://"):
		return "", fmt.Errorf("engine: path %q must not contain %q", path, "://")
	case strings.Contains(path, "#"):
		return "", fmt.Errorf("engine: path %q must not contain %q", path, "#")
	}
	address := s.target.HTTP.BaseURL + path
	// The config accepted base_url, so path is at fault. Only the inner error is safe to
	// show: the outer one quotes the address, with any password in it.
	var bad *url.Error
	if _, err := url.Parse(address); errors.As(err, &bad) {
		return "", fmt.Errorf("engine: path %q: %w", path, bad.Err)
	}
	return address, nil
}

// Call sends one request and returns the response. A non-2xx status is not an error here.
// It fails with ErrSessionResolved after Resolve.
func (s *Session) Call(ctx context.Context, req Request) (core.Output, error) {
	if s.resolved {
		return core.Output{}, ErrSessionResolved
	}
	s.seq++
	address, err := s.address(req.Path)
	if err != nil {
		return core.Output{}, err
	}
	headers, err := s.headers(req.Headers)
	if err != nil {
		return core.Output{}, err
	}
	spec := s.spec
	spec.Env = maps.Clone(s.spec.Env) // a driver may write to its spec; later calls must not see it
	spec.Tags = maps.Clone(s.spec.Tags)
	spec.HTTP = core.HTTPSpec{URL: address, Method: req.Method, Headers: headers}
	spec.Input = req.Body
	if req.Untraced {
		spec.RunID, spec.Tags = "", nil
	}

	run, cancel := s.withDeadline(ctx)
	defer cancel()
	release, err := s.eng.acquireSlot(ctx, run, s.name, "call", s.target.Budget)
	if err != nil {
		return core.Output{}, err
	}
	start := time.Now()
	res, err := s.drv.Run(run, spec)
	release()
	s.eng.logger.InfoContext(ctx, "chain.call", "seq", s.seq, "method", req.Method, "url", core.RedactURL(address),
		"status", res.Output.Status, "duration", time.Since(start), "untraced", req.Untraced)
	if err == nil {
		return res.Output, nil
	}
	if werr := budgetTimeout(ctx, run, s.name, "call", s.target.Budget); werr != nil {
		return core.Output{}, werr
	}
	return core.Output{}, fmt.Errorf("engine: call %s %s: %w", req.Method, core.RedactURL(address), err)
}

// headers returns the target's headers with the request's own applied over them. Names are
// compared in canonical form, so a request header replaces the target's in any case.
func (s *Session) headers(request map[string]string) (map[string]string, error) {
	out := make(map[string]string, len(s.target.HTTP.Headers)+len(request))
	for name, v := range s.target.HTTP.Headers {
		out[http.CanonicalHeaderKey(name)] = v
	}
	for name, v := range request {
		key := http.CanonicalHeaderKey(name)
		switch key {
		case headerBaggage, "Traceparent", "Tracestate", "X-Scenario":
			return nil, fmt.Errorf("engine: request header %q is reserved for correlation", key)
		// The HTTP client drops the first four when they are set as request headers, without
		// an error. Over HTTP/2 it quotes the value of the other two in its error.
		case "Host", "Content-Length", "Transfer-Encoding", "Trailer", "Connection", "Upgrade":
			return nil, fmt.Errorf("engine: request header %q is managed by the HTTP client and cannot be set", key)
		}
		out[key] = v
	}
	return out, nil
}

// withDeadline bounds ctx by the session's run budget.
func (s *Session) withDeadline(ctx context.Context) (context.Context, context.CancelFunc) {
	if s.deadline.IsZero() {
		return ctx, func() {}
	}
	return context.WithDeadline(ctx, s.deadline)
}

// Resolve fetches the run's merged trace, once: later calls return the same trace or the
// same error. The settle window or ledger wait starts here, after the last request.
func (s *Session) Resolve(ctx context.Context) (*trace.Trace, error) {
	if s.resolved {
		return s.trace, s.resolveErr
	}
	s.resolved = true
	run, cancel := s.withDeadline(ctx)
	defer cancel()
	s.trace, s.resolveErr = s.eng.resolve(run, s.runID, completenessContract(s.target))
	if s.resolveErr != nil {
		if werr := budgetTimeout(ctx, run, s.name, "resolve", s.target.Budget); werr != nil {
			s.resolveErr = werr
		}
	}
	return s.trace, s.resolveErr
}
