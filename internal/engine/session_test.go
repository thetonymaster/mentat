package engine

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"go.uber.org/mock/gomock"

	"github.com/thetonymaster/mentat/internal/config"
	"github.com/thetonymaster/mentat/internal/core"
	"github.com/thetonymaster/mentat/internal/core/mocks"
	"github.com/thetonymaster/mentat/internal/trace"
)

// sentRequest is what the system under test received.
type sentRequest struct {
	method string
	url    string // path and query as sent
	header http.Header
	body   string
}

// sut is an HTTP system under test that records every request.
type sut struct {
	*httptest.Server
	mu   sync.Mutex
	reqs []sentRequest
}

// newSUT starts a system under test. A nil handler answers 200 with an empty JSON object.
func newSUT(t *testing.T, handler http.HandlerFunc) *sut {
	t.Helper()
	s := &sut{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request body: %v", err)
		}
		s.mu.Lock()
		s.reqs = append(s.reqs, sentRequest{method: r.Method, url: r.RequestURI, header: r.Header.Clone(), body: string(body)})
		s.mu.Unlock()
		if handler != nil {
			handler(w, r)
			return
		}
		_, _ = io.WriteString(w, "{}")
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *sut) sent() []sentRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]sentRequest(nil), s.reqs...)
}

// chainTarget is a target chains accept, pointed at baseURL.
func chainTarget(baseURL string) config.Target {
	return config.Target{Adapter: "http", HTTP: config.HTTP{BaseURL: baseURL}, MaxConcurrency: 1, Completeness: noSettle}
}

// sessionEngine builds an engine whose only target is "api".
func sessionEngine(t *testing.T, target config.Target, cor core.Correlator, opts ...Option) *Engine {
	t.Helper()
	eng, err := Build(mustResolve(t, config.Config{Targets: map[string]config.Target{"api": target}}),
		mocks.NewMockTraceStore(gomock.NewController(t)), cor, opts...)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	return eng
}

// injectOnce returns a correlator that tags one run "run-1" the way the real Inject does,
// and fails the test on a second Inject.
func injectOnce(t *testing.T) *mocks.MockCorrelator {
	t.Helper()
	cor := mocks.NewMockCorrelator(gomock.NewController(t))
	cor.EXPECT().Inject(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, spec *core.RunSpec) string {
		spec.RunID = "run-1"
		spec.Tags = map[string]string{"test.run.id": "run-1"}
		return "run-1"
	})
	return cor
}

func beginSession(t *testing.T, eng *Engine) *Session {
	t.Helper()
	sess, err := eng.BeginSession(context.Background(), "api")
	if err != nil {
		t.Fatalf("BeginSession: %v", err)
	}
	return sess
}

func TestTargetModes(t *testing.T) {
	t.Parallel()
	cfg := config.Config{Targets: map[string]config.Target{
		"cli":    {Adapter: "shell", Command: []string{"true"}},
		"single": {Adapter: "http", HTTP: config.HTTP{URL: "http://h/a", Method: "GET"}},
		"chain":  chainTarget("http://h"),
		"strict": {Adapter: "http", HTTP: config.HTTP{BaseURL: "http://h"}, Completeness: config.Completeness{Mode: "strict"}},
	}}
	ctrl := gomock.NewController(t)
	eng, err := Build(mustResolve(t, cfg), mocks.NewMockTraceStore(ctrl), mocks.NewMockCorrelator(ctrl))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	want := map[string]TargetMode{
		"cli":    {Adapter: "shell"},
		"single": {Adapter: "http"},
		"chain":  {Adapter: "http", HasBaseURL: true},
		"strict": {Adapter: "http", HasBaseURL: true, Strict: true},
	}
	if got := TargetModes(cfg); !reflect.DeepEqual(got, want) {
		t.Errorf("TargetModes(cfg) = %+v, want %+v", got, want)
	}
	if got := eng.TargetModes(); !reflect.DeepEqual(got, want) {
		t.Errorf("eng.TargetModes() = %+v, want %+v", got, want)
	}
}

// TestBeginSessionRefuses covers every target a chain cannot run on. The correlator has no
// expectations, so a refusal after a run id was issued fails too.
func TestBeginSessionRefuses(t *testing.T) {
	t.Parallel()
	with := func(edit func(*config.Target)) config.Target {
		tg := chainTarget("http://h")
		edit(&tg)
		return tg
	}
	tests := []struct {
		name    string
		target  config.Target
		begin   string // empty means "api"
		pin     bool
		wantErr string
	}{
		{name: "unknown target", target: chainTarget("http://h"), begin: "nope", wantErr: `engine: unknown target "nope"`},
		{
			name: "adapter is not http", target: config.Target{Adapter: "shell", Command: []string{"true"}},
			wantErr: `engine: target "api": chain steps need adapter http, got "shell"`,
		},
		{
			name: "no base_url", target: config.Target{Adapter: "http", HTTP: config.HTTP{URL: "http://h/a", Method: "GET"}},
			wantErr: `engine: target "api": chain steps need http.base_url`,
		},
		{
			name:    "strict completeness",
			target:  with(func(tg *config.Target) { tg.Completeness = config.Completeness{Mode: "strict"} }),
			wantErr: `engine: target "api": chains cannot run in strict completeness mode`,
		},
		{name: "pinned run", target: chainTarget("http://h"), pin: true, wantErr: `engine: chains cannot be replayed without recorded outputs`},
		{
			name:    "target sets baggage",
			target:  with(func(tg *config.Target) { tg.HTTP.Headers = map[string]string{"bAgGage": "a=b"} }),
			wantErr: `engine: target "api": header "Baggage" is reserved for correlation in chain scenarios`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			eng := sessionEngine(t, tt.target, mocks.NewMockCorrelator(gomock.NewController(t)))
			if tt.pin {
				eng.PinRun("saved")
			}
			target := "api"
			if tt.begin != "" {
				target = tt.begin
			}
			sess, err := eng.BeginSession(context.Background(), target)
			if err == nil || err.Error() != tt.wantErr {
				t.Errorf("BeginSession error = %v, want %q", err, tt.wantErr)
			}
			if sess != nil {
				t.Errorf("BeginSession returned a session along with its error")
			}
		})
	}
}

// TestSessionURL covers the join and the path rules, and that Call sends exactly the URL
// that URL reports. A row's base is the server's address plus its prefix.
func TestSessionURL(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		prefix  string
		path    string
		want    string // what the server receives
		wantErr string
	}{
		{name: "root base", path: "/a", want: "/a"},
		{name: "query string", path: "/a?x=1", want: "/a?x=1"},
		{name: "base path is kept", prefix: "/api/v2", path: "/a", want: "/api/v2/a"},
		{name: "base path with query string", prefix: "/api/v2", path: "/a?x=1", want: "/api/v2/a?x=1"},
		{name: "relative path", path: "a", wantErr: `engine: path "a" must start with "/"`},
		{name: "relative path under a base path", prefix: "/api/v2", path: "a", wantErr: `engine: path "a" must start with "/"`},
		{name: "other host", path: "//evil.com://x", wantErr: `engine: path "//evil.com://x" must not contain "://"`},
		{name: "bad escape", path: "/a%zz", wantErr: `engine: path "/a%zz": invalid URL escape "%zz"`},
		{name: "fragment", path: "/a#f", wantErr: `engine: path "/a#f" must not contain "#"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			srv := newSUT(t, nil)
			sess := beginSession(t, sessionEngine(t, chainTarget(srv.URL+tt.prefix), injectOnce(t)))
			got, err := sess.URL(tt.path)
			_, callErr := sess.Call(context.Background(), Request{Method: "GET", Path: tt.path})
			if tt.wantErr != "" {
				if err == nil || err.Error() != tt.wantErr {
					t.Errorf("URL error = %v, want %q", err, tt.wantErr)
				}
				if callErr == nil || callErr.Error() != tt.wantErr {
					t.Errorf("Call error = %v, want %q", callErr, tt.wantErr)
				}
				if n := len(srv.sent()); n != 0 {
					t.Errorf("server received %d requests, want 0", n)
				}
				return
			}
			if err != nil || callErr != nil {
				t.Fatalf("URL error = %v, Call error = %v", err, callErr)
			}
			if got != srv.URL+tt.want {
				t.Errorf("URL = %q, want %q", got, srv.URL+tt.want)
			}
			if reqs := srv.sent(); len(reqs) != 1 || reqs[0].url != tt.want {
				t.Errorf("server received %+v, want one request for %q", reqs, tt.want)
			}
		})
	}
}

// TestSessionCallsShareOneRunID: injectOnce fails the test if a second run id is issued.
func TestSessionCallsShareOneRunID(t *testing.T) {
	t.Parallel()
	srv := newSUT(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
		_, _ = io.WriteString(w, r.Method)
	})
	sess := beginSession(t, sessionEngine(t, chainTarget(srv.URL), injectOnce(t)))
	if sess.RunID() != "run-1" {
		t.Errorf("RunID = %q, want run-1", sess.RunID())
	}
	want := []sentRequest{
		{method: "POST", url: "/things", body: `{"a":1}`},
		{method: "GET", url: "/things/7"},
		{method: "DELETE", url: "/things/7"},
	}
	for _, r := range want {
		out, err := sess.Call(context.Background(), Request{Method: r.method, Path: r.url, Body: r.body})
		if err != nil {
			t.Fatalf("%s %s: %v", r.method, r.url, err)
		}
		// A non-2xx answer is an output here; the status rule belongs to the steps.
		if out.Status != http.StatusTeapot || string(out.Body) != r.method {
			t.Errorf("%s output = %d %q, want 418 %q", r.method, out.Status, out.Body, r.method)
		}
	}
	reqs := srv.sent()
	if len(reqs) != len(want) {
		t.Fatalf("server received %d requests, want %d", len(reqs), len(want))
	}
	for i, r := range reqs {
		if r.method != want[i].method || r.url != want[i].url || r.body != want[i].body {
			t.Errorf("request %d = %s %s %q, want %s %s %q", i, r.method, r.url, r.body, want[i].method, want[i].url, want[i].body)
		}
		if got := r.header.Get("baggage"); got != "test.run.id=run-1" {
			t.Errorf("request %d baggage = %q, want test.run.id=run-1", i, got)
		}
		if got, ok := r.header["X-Scenario"]; ok {
			t.Errorf("request %d carries X-Scenario %q", i, got)
		}
	}
}

func TestSessionUntracedCallCarriesNoRunID(t *testing.T) {
	t.Parallel()
	srv := newSUT(t, nil)
	sess := beginSession(t, sessionEngine(t, chainTarget(srv.URL), injectOnce(t)))
	// The traced call after it shows that an untraced one leaves the session unchanged.
	for _, untraced := range []bool{true, false} {
		if _, err := sess.Call(context.Background(), Request{Method: "GET", Path: "/a", Untraced: untraced}); err != nil {
			t.Fatalf("Call: %v", err)
		}
	}
	reqs := srv.sent()
	if got, ok := reqs[0].header["Baggage"]; ok {
		t.Errorf("untraced call carries baggage %q", got)
	}
	if got := reqs[1].header.Get("baggage"); got != "test.run.id=run-1" {
		t.Errorf("traced call baggage = %q, want test.run.id=run-1", got)
	}
}

func TestSessionRequestHeadersOverrideTargetHeaders(t *testing.T) {
	t.Parallel()
	srv := newSUT(t, nil)
	target := chainTarget(srv.URL)
	target.HTTP.Headers = map[string]string{"X-A": "t", "content-type": "text/target", "X-Keep": "t"}
	sess := beginSession(t, sessionEngine(t, target, injectOnce(t)))
	req := Request{Method: "GET", Path: "/a", Headers: map[string]string{"X-A": "r", "Content-Type": "text/request"}}
	// Repeated because map order would otherwise let a missing override pass by chance.
	for range 20 {
		if _, err := sess.Call(context.Background(), req); err != nil {
			t.Fatalf("Call: %v", err)
		}
	}
	// The override belongs to its request only.
	if _, err := sess.Call(context.Background(), Request{Method: "GET", Path: "/a"}); err != nil {
		t.Fatalf("Call: %v", err)
	}
	reqs := srv.sent()
	check := func(r sentRequest, want map[string]string) {
		t.Helper()
		for name, v := range want {
			if got := r.header.Get(name); got != v {
				t.Errorf("header %s = %q, want %q", name, got, v)
			}
		}
	}
	for _, r := range reqs[:20] {
		check(r, map[string]string{"X-A": "r", "Content-Type": "text/request", "X-Keep": "t"})
	}
	check(reqs[20], map[string]string{"X-A": "t", "Content-Type": "text/target", "X-Keep": "t"})
}

func TestSessionRejectsReservedHeaders(t *testing.T) {
	t.Parallel()
	for name, canonical := range map[string]string{
		"baggage": "Baggage", "Traceparent": "Traceparent", "tracestate": "Tracestate", "x-scenario": "X-Scenario",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			srv := newSUT(t, nil)
			sess := beginSession(t, sessionEngine(t, chainTarget(srv.URL), injectOnce(t)))
			_, err := sess.Call(context.Background(), Request{Method: "GET", Path: "/a", Headers: map[string]string{name: "secret"}})
			want := `engine: request header "` + canonical + `" is reserved for correlation`
			if err == nil || err.Error() != want {
				t.Errorf("Call error = %v, want %q", err, want)
			}
			if n := len(srv.sent()); n != 0 {
				t.Errorf("server received %d requests, want 0", n)
			}
		})
	}
}

// TestSessionRejectsClientManagedHeaders: the HTTP client drops these or, over HTTP/2,
// quotes their values in its error.
func TestSessionRejectsClientManagedHeaders(t *testing.T) {
	t.Parallel()
	for name, canonical := range map[string]string{
		"host": "Host", "Content-Length": "Content-Length", "transfer-encoding": "Transfer-Encoding",
		"TRAILER": "Trailer", "connection": "Connection", "Upgrade": "Upgrade",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			srv := newSUT(t, nil)
			sess := beginSession(t, sessionEngine(t, chainTarget(srv.URL), injectOnce(t)))
			_, err := sess.Call(context.Background(), Request{Method: "GET", Path: "/a", Headers: map[string]string{name: "s3cret"}})
			want := `engine: request header "` + canonical + `" is managed by the HTTP client and cannot be set`
			if err == nil || err.Error() != want {
				t.Errorf("Call error = %v, want %q", err, want)
			}
			if n := len(srv.sent()); n != 0 {
				t.Errorf("server received %d requests, want 0", n)
			}
		})
	}
}

func TestSessionCallTransportErrorNamesTheRequest(t *testing.T) {
	t.Parallel()
	srv := newSUT(t, nil)
	sess := beginSession(t, sessionEngine(t, chainTarget(srv.URL), injectOnce(t)))
	srv.Close()
	_, err := sess.Call(context.Background(), Request{Method: "GET", Path: "/a", Headers: map[string]string{"Authorization": "s3cret"}})
	if err == nil {
		t.Fatal("Call to a closed server succeeded")
	}
	if want := "engine: call GET " + srv.URL + "/a: "; !strings.HasPrefix(err.Error(), want) {
		t.Errorf("error = %q, want prefix %q", err, want)
	}
	if strings.Contains(err.Error(), "s3cret") {
		t.Errorf("error %q contains a header value", err)
	}
}

// TestSessionHidesTheURLPassword: base_url may hold a password. The request uses it, and no
// message, log line or displayed address shows it.
func TestSessionHidesTheURLPassword(t *testing.T) {
	t.Parallel()
	srv := newSUT(t, nil)
	withPassword := func(password string) string {
		return strings.Replace(srv.URL, "://", "://u:"+password+"@", 1) + "/a"
	}
	var log bytes.Buffer
	target := chainTarget(strings.TrimSuffix(withPassword("s3cret"), "/a"))
	sess := beginSession(t, sessionEngine(t, target, injectOnce(t), WithLogger(slog.New(slog.NewTextHandler(&log, nil)))))
	if got, err := sess.URL("/a"); err != nil || got != withPassword("xxxxx") {
		t.Errorf("URL = %q, %v; want %q", got, err, withPassword("xxxxx"))
	}
	if _, err := sess.Call(context.Background(), Request{Method: "GET", Path: "/a"}); err != nil {
		t.Fatalf("Call: %v", err)
	}
	reqs := srv.sent()
	if len(reqs) != 1 {
		t.Fatalf("server received %d requests, want 1", len(reqs))
	}
	if _, password, _ := (&http.Request{Header: reqs[0].header}).BasicAuth(); password != "s3cret" {
		t.Errorf("server received password %q, want the configured one", password)
	}
	srv.Close()
	_, err := sess.Call(context.Background(), Request{Method: "GET", Path: "/a"})
	if want := "engine: call GET " + withPassword("xxxxx") + ": "; err == nil || !strings.HasPrefix(err.Error(), want) {
		t.Fatalf("error = %v, want prefix %q", err, want)
	}
	if strings.Contains(err.Error(), "s3cret") || strings.Contains(log.String(), "s3cret") {
		t.Errorf("the password shows in the error or the log:\n%v\n%s", err, log.String())
	}
	if !strings.Contains(log.String(), "url="+withPassword("xxxxx")) {
		t.Errorf("log does not name the address:\n%s", log.String())
	}
}

// TestSessionRunBudgetCoversEveryCall: the budget counts from BeginSession, so it bounds a
// single slow call and also the sum of calls that are each fast enough.
func TestSessionRunBudgetCoversEveryCall(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		sleep time.Duration
		calls int
	}{
		{name: "one slow call", sleep: time.Second, calls: 1},
		{name: "many short calls", sleep: 20 * time.Millisecond, calls: 100},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			srv := newSUT(t, func(_ http.ResponseWriter, r *http.Request) {
				select {
				case <-time.After(tt.sleep):
				case <-r.Context().Done():
				}
			})
			target := chainTarget(srv.URL)
			target.RunTimeout = "50ms"
			eng := sessionEngine(t, target, injectOnce(t))
			sess := beginSession(t, eng)
			var err error
			for i := 0; i < tt.calls && err == nil; i++ {
				_, err = sess.Call(context.Background(), Request{Method: "GET", Path: "/a"})
			}
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("Call error = %v, want one that wraps context.DeadlineExceeded", err)
			}
			if want := `engine: call "api": run timeout after 50ms (phase: call): context deadline exceeded`; err.Error() != want {
				t.Errorf("Call error = %q, want %q", err, want)
			}
			if held := len(eng.sems["api"]); held != 0 {
				t.Errorf("%d slots held after a timed-out call", held)
			}
		})
	}
}

// TestSessionHoldsTheSlotOnlyDuringACall: between calls another scenario can use the
// target, so two sessions on a target of one slot can interleave.
func TestSessionHoldsTheSlotOnlyDuringACall(t *testing.T) {
	t.Parallel()
	var eng *Engine
	srv := newSUT(t, func(http.ResponseWriter, *http.Request) {
		if held := len(eng.sems["api"]); held != 1 {
			t.Errorf("%d slots held during a call, want 1", held)
		}
	})
	eng = sessionEngine(t, chainTarget(srv.URL), injectOnce(t))
	sess := beginSession(t, eng)
	if held := len(eng.sems["api"]); held != 0 {
		t.Errorf("%d slots held before the first call", held)
	}
	if _, err := sess.Call(context.Background(), Request{Method: "GET", Path: "/a"}); err != nil {
		t.Fatalf("Call: %v", err)
	}
	if held := len(eng.sems["api"]); held != 0 {
		t.Errorf("%d slots held after a call", held)
	}
}

func TestSessionLogsEachCallWithoutHeaderValues(t *testing.T) {
	t.Parallel()
	srv := newSUT(t, nil)
	target := chainTarget(srv.URL)
	target.HTTP.Headers = map[string]string{"Authorization": "t4rget"}
	var log bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&log, nil))
	sess := beginSession(t, sessionEngine(t, target, injectOnce(t), WithLogger(logger)))
	for _, untraced := range []bool{false, true} {
		req := Request{Method: "POST", Path: "/a", Headers: map[string]string{"X-Key": "s3cret"}, Untraced: untraced}
		if _, err := sess.Call(context.Background(), req); err != nil {
			t.Fatalf("Call: %v", err)
		}
	}
	lines := strings.Split(strings.TrimSpace(log.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("logged %d lines, want 2:\n%s", len(lines), log.String())
	}
	for i, wants := range [][]string{
		{"level=INFO", "msg=chain.call", "seq=1", "method=POST", "url=" + srv.URL + "/a", "status=200", "duration=", "untraced=false"},
		{"seq=2", "untraced=true"},
	} {
		for _, want := range wants {
			if !strings.Contains(lines[i], want) {
				t.Errorf("log line %q does not contain %q", lines[i], want)
			}
		}
	}
	if strings.Contains(log.String(), "s3cret") || strings.Contains(log.String(), "t4rget") {
		t.Errorf("log contains a header value:\n%s", log.String())
	}
}

// TestSessionResolvesOnce: the trace is fetched once, whatever the outcome, and closes the
// session for further calls.
func TestSessionResolvesOnce(t *testing.T) {
	t.Parallel()
	errStore := errors.New("store down")
	tests := []struct {
		name string
		tr   *trace.Trace
		err  error
	}{
		{name: "trace found", tr: &trace.Trace{}},
		{name: "resolve error", err: errStore},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			srv := newSUT(t, nil)
			cor := injectOnce(t)
			want := core.ResolveRequest{RunID: "run-1", Contract: core.CompletenessContract{Kind: "request", Mode: "settle"}}
			cor.EXPECT().Resolve(gomock.Any(), gomock.Any(), want).Return(tt.tr, tt.err).Times(1)
			sess := beginSession(t, sessionEngine(t, chainTarget(srv.URL), cor))
			for i := range 2 {
				tr, err := sess.Resolve(context.Background())
				if tr != tt.tr || !errors.Is(err, tt.err) {
					t.Errorf("Resolve %d = %p, %v; want %p, %v", i, tr, err, tt.tr, tt.err)
				}
			}
			if _, err := sess.Call(context.Background(), Request{Method: "GET", Path: "/a"}); !errors.Is(err, ErrSessionResolved) {
				t.Errorf("Call after Resolve = %v, want ErrSessionResolved", err)
			}
			if n := len(srv.sent()); n != 0 {
				t.Errorf("server received %d requests after Resolve, want 0", n)
			}
		})
	}
}

// TestSessionBudgetCoversResolve: the trace fetch gets what is left of the run budget, not
// a new one.
func TestSessionBudgetCoversResolve(t *testing.T) {
	t.Parallel()
	cor := injectOnce(t)
	cor.EXPECT().Resolve(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(ctx context.Context, _ core.TraceStore, _ core.ResolveRequest) (*trace.Trace, error) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(5 * time.Second):
				return nil, errors.New("resolve was not bounded by the run budget")
			}
		})
	target := chainTarget("http://h")
	target.RunTimeout = "50ms"
	_, err := beginSession(t, sessionEngine(t, target, cor)).Resolve(context.Background())
	if want := `engine: resolve "api": run timeout after 50ms (phase: resolve): context deadline exceeded`; err == nil || err.Error() != want {
		t.Errorf("Resolve error = %v, want %q", err, want)
	}
}

func TestSessionDeadline(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		timeout string
		want    time.Duration // 0 means no deadline
	}{
		{name: "bounded", timeout: "3m", want: 3 * time.Minute},
		{name: "unbounded", timeout: "unbounded"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			srv := newSUT(t, nil)
			target := chainTarget(srv.URL)
			target.RunTimeout = tt.timeout
			eng := sessionEngine(t, target, injectOnce(t))
			before := time.Now()
			sess := beginSession(t, eng)
			after := time.Now()
			got, ok := sess.Deadline()
			if ok != (tt.want != 0) {
				t.Fatalf("Deadline ok = %v, want %v", ok, tt.want != 0)
			}
			if ok && (got.Before(before.Add(tt.want)) || got.After(after.Add(tt.want))) {
				t.Errorf("Deadline = %v, want %v after the start", got, tt.want)
			}
			if _, err := sess.Call(context.Background(), Request{Method: "GET", Path: "/a"}); err != nil {
				t.Errorf("Call: %v", err)
			}
		})
	}
}
