package steps

import (
	"context"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/cucumber/godog"
	"go.uber.org/mock/gomock"

	"github.com/thetonymaster/mentat/internal/config"
	"github.com/thetonymaster/mentat/internal/core"
	"github.com/thetonymaster/mentat/internal/core/mocks"
	"github.com/thetonymaster/mentat/internal/engine"
	"github.com/thetonymaster/mentat/internal/trace"
)

// runUnchecked runs a scenario without the checks made before its first step, which
// normally stop it, and returns the failure. It is how the refusals of the steps
// themselves are reached.
func runUnchecked(t *testing.T, eng *engine.Engine, feature string) string {
	t.Helper()
	reason := ""
	suite := godog.TestSuite{
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			w := &world{eng: eng}
			registerSteps(sc, w, nil)
			sc.Before(func(ctx context.Context, s *godog.Scenario) (context.Context, error) {
				w.ctx = ctx
				var err error
				w.n, w.parallel, err = parseRunsTag(s.Tags)
				return ctx, err
			})
			sc.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
				if err != nil {
					reason = err.Error()
				}
				return ctx, nil
			})
		},
		Options: &godog.Options{
			Format: "pretty", Output: io.Discard, Strict: true,
			FeatureContents: []godog.Feature{{Name: "unchecked", Contents: []byte(feature)}},
		},
	}
	if status := suite.Run(); (status == 0) != (reason == "") {
		t.Fatalf("suite status %d disagrees with the failure %q", status, reason)
	}
	return reason
}

// TestChainIsRefusedAtRunTime covers scenarios that cannot be one HTTP chain, when the
// pre-check did not stop them. Each must fail for its own reason, and never by sending a
// request that the scenario did not mean.
func TestChainIsRefusedAtRunTime(t *testing.T) {
	t.Parallel()
	const (
		given = "Given the service target \"api\"\n"
		post  = "When I send POST \"/things\"\n"
		poll  = "When I poll GET \"/things/7\" every 100ms within 1s until status == 200\n"
		run   = "When I run scenario \"x\"\n"
		save  = "And I save \"id\" from body.id\n"
		body  = "When I send the request with body:\n\"\"\"\n{}\n\"\"\"\n"
	)
	chain := func(edit func(*config.Target)) func(*config.Config) {
		return func(c *config.Config) {
			tg := c.Targets["api"]
			edit(&tg)
			c.Targets["api"] = tg
		}
	}
	single := func(c *config.Config) {
		c.Targets["web"] = config.Target{
			Adapter: "http", HTTP: config.HTTP{URL: c.Targets["api"].HTTP.BaseURL + "/things", Method: "POST"},
			MaxConcurrency: 1, Completeness: noSettle,
		}
	}
	tests := []struct {
		name         string
		edit         func(*config.Config)
		pin          bool
		tag          string
		steps        string
		wantReason   string // "URL" stands for the address of the system under test
		wantRequests int64
	}{
		{
			name: "no target", steps: post,
			wantReason: `call #1: POST /things: no target set; use a Given ... target step first`,
		},
		{
			name: "unknown target", steps: "Given the service target \"nope\"\n" + post,
			wantReason: `call #1: POST /things: engine: unknown target "nope"`,
		},
		{
			name:       "adapter is not http",
			edit:       chain(func(tg *config.Target) { *tg = config.Target{Adapter: "shell", Command: []string{"true"}} }),
			steps:      given + post,
			wantReason: `call #1: POST /things: engine: target "api": chain steps need adapter http, got "shell"`,
		},
		{
			name: "target without base_url", edit: single, steps: "Given the service target \"web\"\n" + post,
			wantReason: `call #1: POST /things: engine: target "web": chain steps need http.base_url`,
		},
		{
			name:       "strict target",
			edit:       chain(func(tg *config.Target) { tg.Completeness = config.Completeness{Mode: "strict"} }),
			steps:      given + post,
			wantReason: `call #1: POST /things: engine: target "api": chains cannot run in strict completeness mode`,
		},
		{
			name: "pinned run", pin: true, steps: given + post,
			wantReason: `call #1: POST /things: engine: chains cannot be replayed without recorded outputs`,
		},
		{
			name: "several runs", tag: "@runs(3)", steps: given + post,
			wantReason: `call #1: POST /things: @runs(3): chain scenarios run once; remove the tag or set @runs(1)`,
		},
		{
			name: "send after an existing drive step", edit: single, steps: "Given the service target \"web\"\n" + run + given + post,
			wantReason:   `call #1: POST /things: an existing drive step cannot share a scenario with chain steps`,
			wantRequests: 1,
		},
		{
			name: "existing drive step after a send", edit: single, steps: given + post + run,
			wantReason:   `an existing drive step cannot share a scenario with chain steps`,
			wantRequests: 1,
		},
		{
			name: "existing body step after a send", edit: single, steps: given + post + body,
			wantReason:   `an existing drive step cannot share a scenario with chain steps`,
			wantRequests: 1,
		},
		{
			name: "target step after a send", edit: single, steps: given + post + "Given the service target \"web\"\n" + post,
			wantReason:   `target "web": this scenario already sends its requests to "api"; use one target step, before the first request`,
			wantRequests: 1,
		},
		{
			name: "send after the trace was fetched", steps: given + post + "Then no span has status \"ERROR\"\n" + post,
			wantReason:   `call #2: POST URL/things: engine: session already resolved`,
			wantRequests: 1,
		},
		{
			name: "poll after the trace was fetched", steps: given + post + "Then no span has status \"ERROR\"\n" + poll,
			wantReason:   `call #2: GET URL/things/7: engine: session already resolved`,
			wantRequests: 1,
		},
		{
			name: "poll with a declared status", steps: given + "Given the next response has status 200\n" + poll,
			wantReason: `call #1: poll GET /things/7: a poll does not take a declared status; put the expected status in its condition`,
		},
		{
			name: "poll after an existing drive step", edit: single, steps: "Given the service target \"web\"\n" + run + given + poll,
			wantReason:   `call #1: GET /things/7: an existing drive step cannot share a scenario with chain steps`,
			wantRequests: 1,
		},
		{
			name: "undefined name in a poll path", steps: given + "When I poll GET \"/things/{{id}}\" every 100ms within 1s until status == 200\n",
			wantReason: `call #1: path part: {{id}} is not defined`,
		},
		{
			name: "existing drive step on a base_url target", steps: given + run,
			wantReason: `engine: target "api" uses http.base_url; use "I send METHOD \"/path\"" instead`,
		},
		{
			name: "existing body step on a base_url target", steps: given + body,
			wantReason: `engine: target "api" uses http.base_url; use "I send METHOD \"/path\"" instead`,
		},
		{
			name: "invalid path", steps: given + "When I send GET \"things\"\n",
			wantReason: `call #1: GET things: engine: path "things" must start with "/"`,
		},
		{
			name: "undefined name in a path", steps: given + "When I send GET \"/things/{{id}}?a=1\"\n",
			wantReason: `call #1: path part: {{id}} is not defined`,
		},
		{
			name:       "undefined name in a body",
			steps:      given + "When I send POST \"/things\" with body:\n\"\"\"\n{\"id\": \"{{id}}\"}\n\"\"\"\n",
			wantReason: `call #1: body part: {{id}} is not defined`,
		},
		{
			name: "undefined name in a header", steps: given + "Given the next request has header \"X-Key\" set to \"{{id}}\"\n" + post,
			wantReason: `call #1: header part: {{id}} is not defined`,
		},
		{
			name: "malformed placeholder", steps: given + "When I send GET \"/things/{{id\"\n",
			wantReason: `call #1: path part: "{{id" does not start a {{name}} placeholder`,
		},
		{
			name: "save before any request", steps: given + save + post,
			wantReason: `save "id" from body.id: no response yet; use an "I send" or "I poll" step first`,
		},
		{
			name: "save from an existing drive step", edit: single, steps: "Given the service target \"web\"\n" + run + save,
			wantReason:   `save "id" from body.id: an existing drive step cannot share a scenario with chain steps`,
			wantRequests: 1,
		},
		{
			name: "save a computed value", steps: given + post + "And I save \"id\" from status + 1\n" + post,
			wantReason:   `call #1: save "id" from status + 1: capture must be a selection such as body.items[0].id`,
			wantRequests: 1,
		},
		{
			name: "save a trace variable", steps: given + post + "And I save \"id\" from tokens\n" + post,
			wantReason:   `call #1: save "id" from tokens: references trace variable "tokens"`,
			wantRequests: 1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newChainHarness(t, tt.edit)
			if tt.pin {
				h.eng.PinRun("saved")
			}
			got := runUnchecked(t, h.eng, "Feature: chain\n"+tt.tag+"\nScenario: refused\n"+tt.steps)
			if want := strings.ReplaceAll(tt.wantReason, "URL", h.url); got != want {
				t.Errorf("failure = %q, want %q", got, want)
			}
			if got := h.requests.Load(); got != tt.wantRequests {
				t.Errorf("the system under test received %d requests, want %d", got, tt.wantRequests)
			}
		})
	}
}

// TestSavedValuesEndWithTheirScenario runs two scenarios without the static check, which
// would stop the second one first.
func TestSavedValuesEndWithTheirScenario(t *testing.T) {
	t.Parallel()
	h := newChainHarness(t, nil)
	const (
		given = "Given the service target \"api\"\n"
		use   = "When I send GET \"/things/7?s={{s}}\"\n"
	)
	got := runUnchecked(t, h.eng, "Feature: chain\nScenario: saves\n"+given+
		"When I send GET \"/things/7\"\nAnd I save \"s\" from body.status\n"+use+
		"Scenario: does not\n"+given+use)
	if want := `call #1: path part: {{s}} is not defined`; got != want {
		t.Errorf("failure = %q, want %q", got, want)
	}
	if got := h.requests.Load(); got != 2 {
		t.Errorf("the system under test received %d requests, want 2", got)
	}
}

// TestCaptureKeepsTheLatestValue covers what a capture leaves behind: the value of its last
// use, and nothing when it fails.
func TestCaptureKeepsTheLatestValue(t *testing.T) {
	t.Parallel()
	w, _ := chainWorld(t, 0, nil, nil)
	send := func(path string) {
		t.Helper()
		if err := w.sendRequest("GET", path); err != nil {
			t.Fatalf("send: %v", err)
		}
	}
	want := func(vars map[string]string) {
		t.Helper()
		if !maps.Equal(w.vars, vars) {
			t.Errorf("saved values = %q, want %q", w.vars, vars)
		}
	}
	send("/a")
	if err := errors.Join(w.capture("p", "body.path"), w.capture("s", "status")); err != nil {
		t.Fatalf("capture: %v", err)
	}
	want(map[string]string{"p": "/a", "s": "200"})
	send("/b")
	if err := w.capture("p", "body.path"); err != nil {
		t.Fatalf("capture: %v", err)
	}
	want(map[string]string{"p": "/b", "s": "200"})
	const wantErr = `call #2: save "p" from body.nope: cel: evaluating "body.nope": no such key: nope`
	if err := w.capture("p", "body.nope"); err == nil || err.Error() != wantErr {
		t.Errorf("error = %v, want %q", err, wantErr)
	}
	want(map[string]string{"p": "/b", "s": "200"})
	if w.ev.Failed || w.calls != 2 {
		t.Errorf("a failed capture changed the run: Failed = %v, calls = %d", w.ev.Failed, w.calls)
	}
}

// chainWorld returns a world on target "api", whose system under test answers "/missing"
// with 404, "/headers" with the headers it got, "/things/7" with an id and anything else with its own
// path, and a correlator that must be asked for exactly resolves traces. The target sends the header "X-A: target".
func chainWorld(t *testing.T, resolves int, tr *trace.Trace, resolveErr error) (*world, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/missing":
			w.WriteHeader(http.StatusNotFound)
		case "/headers":
			_ = r.Header.Write(w)
			return
		case "/things/7": // what the example of the capture row reads
			_, _ = io.WriteString(w, `{"id":7}`)
			return
		}
		_, _ = io.WriteString(w, `{"path":"`+r.URL.Path+`"}`)
	}))
	t.Cleanup(srv.Close)
	return worldOn(t, srv.URL, nil, resolves, tr, resolveErr), srv
}

// worldOn is chainWorld for a system under test at baseURL. edit, when not nil, changes the
// target.
func worldOn(t *testing.T, baseURL string, edit func(*config.Target), resolves int, tr *trace.Trace, resolveErr error) *world {
	t.Helper()
	target := config.Target{
		Adapter: "http", HTTP: config.HTTP{BaseURL: baseURL, Headers: map[string]string{"X-A": "target"}}, MaxConcurrency: 1,
	}
	if edit != nil {
		edit(&target)
	}
	ctrl := gomock.NewController(t)
	cor := mocks.NewMockCorrelator(ctrl)
	cor.EXPECT().Inject(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, spec *core.RunSpec) string {
		spec.RunID, spec.Tags = "r", map[string]string{"test.run.id": "r"}
		return "r"
	}).MaxTimes(1)
	cor.EXPECT().Resolve(gomock.Any(), gomock.Any(), gomock.Any()).Return(tr, resolveErr).Times(resolves)
	eng, err := engine.Build(mustResolve(t, config.Config{
		OTLPEndpoint: "x",
		Expectations: writeExpectation(t, "name: research-flow\nclauses:\n  - exists: \"gen_ai.operation.name=invoke_agent\"\n"),
		Judge:        config.JudgeConfig{Backend: "fake-match"},
		Targets:      map[string]config.Target{"api": target},
	}), mocks.NewMockTraceStore(ctrl), cor, append(fakeJudgeOpts(), withComparator("revenue-shape", &revenueShape{}))...)
	if err != nil {
		t.Fatalf("engine.Build: %v", err)
	}
	return &world{eng: eng, ctx: context.Background(), target: "api"}
}

// TestEveryAssertionInAChainFetchesTheTraceIffDeclared runs each assertion row twice after
// a send. Whatever its verdict, the trace is fetched once, or never when the row is
// declared outputOnly. The `the run satisfies` rows run once per kind of expression.
func TestEveryAssertionInAChainFetchesTheTraceIffDeclared(t *testing.T) {
	t.Parallel()
	satisfies := func(sd stepDef, expr string) func(*testing.T, *world) {
		return func(t *testing.T, w *world) {
			switch h := sd.handler(w).(type) {
			case func(string) error:
				_ = h(expr)
			case func(*godog.DocString) error:
				_ = h(&godog.DocString{Content: expr})
			default:
				t.Fatalf("cannot give an expression to a %T", h)
			}
		}
	}
	type row struct {
		name     string
		run      func(*testing.T, *world)
		resolves int
	}
	var rows []row
	perExpression := 0
	for _, sd := range stepDefs {
		switch {
		case sd.effect != effectAssert:
			if sd.outputOnly {
				t.Errorf("%s: outputOnly is for assertions", sd.pattern)
			}
		case strings.HasPrefix(sd.pattern, "^the run satisfies"):
			perExpression++
			if sd.outputOnly {
				t.Errorf("%s: outputOnly must stay false, since the expression decides", sd.pattern)
			}
			rows = append(rows,
				row{name: sd.pattern + " status == 200", run: satisfies(sd, "status == 200")},
				row{name: sd.pattern + " tokens < 10", run: satisfies(sd, "tokens < 10"), resolves: 1})
		default:
			r := row{name: sd.pattern, run: func(t *testing.T, w *world) { _ = runExample(t, sd, w) }, resolves: 1}
			if sd.outputOnly {
				r.resolves = 0
			}
			rows = append(rows, r)
		}
	}
	if perExpression != 2 {
		t.Errorf("found %d `the run satisfies` rows, want 2", perExpression)
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			t.Parallel()
			w, _ := chainWorld(t, r.resolves, happyTrace(), nil)
			if err := w.sendRequest("GET", "/things/7"); err != nil {
				t.Fatalf("send: %v", err)
			}
			for range 2 {
				r.run(t, w)
			}
			if got := w.ev.Trace != nil; got != (r.resolves == 1) || w.evs[0].Trace != w.ev.Trace {
				t.Errorf("trace on ev = %p and on evs = %p, want the same one on both, present = %v", w.ev.Trace, w.evs[0].Trace, r.resolves == 1)
			}
		})
	}
}

// TestRunSatisfiesErrors pins the errors of `the run satisfies`. The ones outside a chain
// predate chains, and the lookup of what an expression reads must not change them.
func TestRunSatisfiesErrors(t *testing.T) {
	t.Parallel()
	const (
		bad     = "status =="
		badText = "cel: cel: compiling \"status ==\": ERROR: <input>:1:10: Syntax error: "
	)
	driven := func(w *world) error {
		w.setEvidence(core.Evidence{RunID: "r", Trace: happyTrace(), Output: core.Output{Status: 200}})
		return nil
	}
	tests := []struct {
		name  string
		setup func(w *world) error
		expr  string
		want  string // prefix
	}{
		{name: "no run", expr: bad, want: "cel: no run driven; use a When ... step first"},
		{
			name: "several runs", expr: bad,
			setup: func(w *world) error { w.n = 2; return driven(w) },
			want:  "single-run step in a @runs(2) scenario evaluates only the first run; ",
		},
		{name: "bad expression", expr: bad, setup: driven, want: badText},
		{name: "bad expression in a chain", expr: bad, setup: func(w *world) error { return w.sendRequest("GET", "/a") }, want: badText},
		{name: "false", expr: "status == 201", setup: driven, want: `cel failed: cel false: "status == 201"  [status=200]`},
		{
			name: "false in a chain", expr: "status == 201",
			setup: func(w *world) error { return w.sendRequest("GET", "/a") },
			want:  `cel failed: cel false: "status == 201"  [status=200]`,
		},
	}
	for _, tt := range tests {
		for form, act := range map[string]func(w *world) error{
			"inline":    func(w *world) error { return w.runSatisfies(tt.expr) },
			"docstring": func(w *world) error { return w.runSatisfiesDoc(&godog.DocString{Content: tt.expr}) },
		} {
			t.Run(tt.name+"/"+form, func(t *testing.T) {
				t.Parallel()
				w, _ := chainWorld(t, 0, nil, nil)
				if tt.setup != nil {
					if err := tt.setup(w); err != nil {
						t.Fatalf("setup: %v", err)
					}
				}
				if err := act(w); err == nil || !strings.HasPrefix(err.Error(), tt.want) {
					t.Errorf("error = %v, want prefix %q", err, tt.want)
				}
			})
		}
	}
}

// TestChainFetchesTheTraceOnFirstNeed runs whole chains on a target whose trace is judged
// after a settle window. Only a check that reads the trace fetches it and may carry the
// window's caveat.
func TestChainFetchesTheTraceOnFirstNeed(t *testing.T) {
	t.Parallel()
	send := func(w *world) error { return w.sendRequest("GET", "/a") }
	status := func(w *world) error { return w.responseStatus(200) }
	body := func(w *world) error { return w.resultMatchesRegex(`path`) }
	noTraceCEL := func(w *world) error { return w.runSatisfies("status == 200") }
	traceCEL := func(w *world) error { return w.runSatisfies("errors == 0") }
	noErrors := func(w *world) error { return w.noErrorSpans() }
	runs := func(w *world) error { return w.runsSatisfies("runs.all(r, !r.failed)") }
	tests := []struct {
		name           string
		steps          []func(*world) error
		resolves       int
		wantQualifiers int
	}{
		{name: "no checks", steps: []func(*world) error{send}},
		{name: "response checks", steps: []func(*world) error{send, status, body, noTraceCEL}},
		{name: "response checks between sends", steps: []func(*world) error{send, status, noTraceCEL, send, body, send}},
		{name: "a trace check that is not sensitive", steps: []func(*world) error{send, traceCEL}, resolves: 1},
		{name: "several trace checks", steps: []func(*world) error{send, noErrors, traceCEL, runs, noErrors}, resolves: 1, wantQualifiers: 1},
		{name: "response checks around a trace check", steps: []func(*world) error{send, status, send, noErrors, status, noTraceCEL}, resolves: 1, wantQualifiers: 1},
		{name: "the runs satisfy", steps: []func(*world) error{send, runs}, resolves: 1, wantQualifiers: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w, _ := chainWorld(t, tt.resolves, happyTrace(), nil)
			for i, step := range tt.steps {
				if err := step(w); err != nil {
					t.Fatalf("step %d: %v", i+1, err)
				}
			}
			if got := w.ev.Trace != nil; got != (tt.resolves == 1) {
				t.Errorf("the evidence has a trace = %v, want %v", got, tt.resolves == 1)
			}
			if len(w.lastQualifiers) != tt.wantQualifiers {
				t.Errorf("qualifiers = %q, want %d", w.lastQualifiers, tt.wantQualifiers)
			}
		})
	}
}

// TestChainEvidence covers what each outcome of a call leaves for the assertions and the
// report. Every row makes one successful call first, so a failing call is number 2.
func TestChainEvidence(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		act        func(w *world, srv *httptest.Server) error
		resolves   int
		wantErr    string // prefix; "URL" stands for the server's address
		wantCalls  int
		wantStatus int
		wantBody   string
		wantKind   string
	}{
		{
			name:      "success",
			act:       func(w *world, _ *httptest.Server) error { return w.sendRequest("GET", "/b") },
			wantCalls: 2, wantStatus: 200, wantBody: `{"path":"/b"}`,
		},
		{
			name:      "status rule",
			act:       func(w *world, _ *httptest.Server) error { return w.sendRequest("GET", "/missing") },
			wantErr:   `call #2: GET URL/missing returned 404, expected 2xx; declare it with "the next response has status 404"`,
			wantCalls: 2, wantStatus: 404, wantBody: `{"path":"/missing"}`, wantKind: core.FailureKindDriver,
		},
		{
			name: "transport error",
			act: func(w *world, srv *httptest.Server) error {
				srv.Close()
				return w.sendRequest("GET", "/b")
			},
			wantErr:   "call #2: GET URL/b: engine: call GET URL/b: http: ",
			wantCalls: 2, wantKind: core.FailureKindDriver,
		},
		{
			name:      "invalid path",
			act:       func(w *world, _ *httptest.Server) error { return w.sendRequest("GET", "b") },
			wantErr:   `call #2: GET b: engine: path "b" must start with "/"`,
			wantCalls: 2, wantKind: core.FailureKindDriver,
		},
		{
			name:      "resolve error",
			act:       func(w *world, _ *httptest.Server) error { return w.noErrorSpans() },
			resolves:  1,
			wantErr:   `trace for run "r": store down`,
			wantCalls: 1, wantStatus: 200, wantBody: `{"path":"/a"}`, wantKind: core.FailureKindResolve,
		},
		{
			name:      "resolve error through the runs satisfy",
			act:       func(w *world, _ *httptest.Server) error { return w.runsSatisfies("true") },
			resolves:  1,
			wantErr:   `trace for run "r": store down`,
			wantCalls: 1, wantStatus: 200, wantBody: `{"path":"/a"}`, wantKind: core.FailureKindResolve,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w, srv := chainWorld(t, tt.resolves, nil, errors.New("store down"))
			if err := w.sendRequest("GET", "/a"); err != nil {
				t.Fatalf("first send: %v", err)
			}
			err := tt.act(w, srv)
			msg := ""
			if err != nil {
				msg = err.Error()
			}
			if want := strings.ReplaceAll(tt.wantErr, "URL", srv.URL); !strings.HasPrefix(msg, want) || (msg == "") != (want == "") {
				t.Errorf("error = %q, want prefix %q", msg, want)
			}
			if w.calls != tt.wantCalls {
				t.Errorf("calls = %d, want %d", w.calls, tt.wantCalls)
			}
			if len(w.evs) != 1 {
				t.Fatalf("%d samples, want 1", len(w.evs))
			}
			for name, ev := range map[string]core.Evidence{"ev": w.ev, "evs[0]": w.evs[0]} {
				if ev.RunID != "r" || ev.Output.Status != tt.wantStatus || string(ev.Output.Body) != tt.wantBody {
					t.Errorf("%s = run %q, %d %q; want run r, %d %q", name, ev.RunID, ev.Output.Status, ev.Output.Body, tt.wantStatus, tt.wantBody)
				}
				if ev.Failed != (tt.wantKind != "") || ev.FailureKind != tt.wantKind || ev.FailureMsg != msg {
					t.Errorf("%s failure = %v %q %q, want kind %q and message %q", name, ev.Failed, ev.FailureKind, ev.FailureMsg, tt.wantKind, msg)
				}
			}
		})
	}
}

// TestChainEvidenceWhenTheSessionCannotBegin: the failed run has no id to report.
func TestChainEvidenceWhenTheSessionCannotBegin(t *testing.T) {
	t.Parallel()
	w, _ := chainWorld(t, 0, nil, nil)
	w.target = "nope"
	const want = `call #1: GET /a: engine: unknown target "nope"`
	if err := w.sendRequest("GET", "/a"); err == nil || err.Error() != want {
		t.Errorf("error = %v, want %q", err, want)
	}
	if len(w.evs) != 1 || !w.ev.Failed || w.ev.FailureKind != core.FailureKindDriver || w.ev.FailureMsg != want || w.ev.RunID != "" {
		t.Errorf("evidence = %+v, want one failed driver sample without a run id", w.evs)
	}
}

func TestSendRequestDocNeedsADocstring(t *testing.T) {
	t.Parallel()
	w, _ := chainWorld(t, 0, nil, nil)
	if err := w.sendRequestDoc("POST", "/a", nil); err == nil || w.calls != 0 {
		t.Errorf("error = %v after %d calls, want an error and no call", err, w.calls)
	}
}

// TestDeclaredStatus covers the status rule. "last" is the outcome of the last send; every
// earlier send must succeed.
func TestDeclaredStatus(t *testing.T) {
	t.Parallel()
	type send struct {
		declare int // 0 declares nothing
		path    string
	}
	tests := []struct {
		name    string
		sends   []send
		wantErr string // "URL" stands for the server's address
	}{
		{name: "undeclared 200", sends: []send{{0, "/a"}}},
		{
			name: "undeclared 404", sends: []send{{0, "/missing"}},
			wantErr: `call #1: GET URL/missing returned 404, expected 2xx; declare it with "the next response has status 404"`,
		},
		{name: "declared 404", sends: []send{{404, "/missing"}}},
		{name: "declared 200", sends: []send{{200, "/a"}}},
		{name: "declared 201 receives 200", sends: []send{{201, "/a"}}, wantErr: `call #1: GET URL/a returned 200, expected 201`},
		{name: "declared 404 receives 200", sends: []send{{404, "/a"}}, wantErr: `call #1: GET URL/a returned 200, expected 404`},
		{name: "a declaration covers one send", sends: []send{{404, "/missing"}, {0, "/a"}}},
		{
			name: "a send after a declared 404 is undeclared", sends: []send{{404, "/missing"}, {0, "/missing"}},
			wantErr: `call #2: GET URL/missing returned 404, expected 2xx; declare it with "the next response has status 404"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w, srv := chainWorld(t, 0, nil, nil)
			for i, s := range tt.sends {
				if s.declare != 0 {
					if err := w.queueStatus(s.declare); err != nil {
						t.Fatalf("queueStatus(%d): %v", s.declare, err)
					}
				}
				msg := ""
				if err := w.sendRequest("GET", s.path); err != nil {
					msg = err.Error()
				}
				want := ""
				if i == len(tt.sends)-1 {
					want = strings.ReplaceAll(tt.wantErr, "URL", srv.URL)
				}
				if msg != want {
					t.Errorf("send %d error = %q, want %q", i+1, msg, want)
				}
			}
		})
	}
}

// TestDeclaredStatusMustBeAStatus: 000 would otherwise read as "nothing declared".
func TestDeclaredStatusMustBeAStatus(t *testing.T) {
	t.Parallel()
	w := &world{}
	const want = `the next response has status 000: expected a status from 100 to 999`
	if err := w.queueStatus(0); err == nil || err.Error() != want {
		t.Errorf("error = %v, want %q", err, want)
	}
}

// TestQueuedHeadersShapeTheNextSendOnly also covers two header steps for one name, in
// different letter case: the later one wins.
func TestQueuedHeadersShapeTheNextSendOnly(t *testing.T) {
	t.Parallel()
	w, _ := chainWorld(t, 0, nil, nil)
	queue := func(name, value string) {
		t.Helper()
		if err := w.queueHeader(name, value); err != nil {
			t.Fatalf("queueHeader(%q): %v", name, err)
		}
	}
	check := func(want ...string) {
		t.Helper()
		if err := w.sendRequest("GET", "/headers"); err != nil {
			t.Fatalf("send: %v", err)
		}
		var got []string
		for line := range strings.Lines(string(w.ev.Output.Body)) {
			if strings.HasPrefix(line, "X-") {
				got = append(got, strings.TrimSpace(line))
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("custom headers = %q, want %q", got, want)
		}
	}
	queue("X-A", "first")
	queue("x-a", "second")
	queue("X-B", "b")
	check("X-A: second", "X-B: b")
	check("X-A: target")
}

// TestAFailedCallUsesUpItsSetup: a send that never reaches the server still consumes the
// steps before it.
func TestAFailedCallUsesUpItsSetup(t *testing.T) {
	t.Parallel()
	w, _ := chainWorld(t, 0, nil, nil)
	w.target = "nope"
	if err := errors.Join(w.queueStatus(404), w.queueHeader("X-A", "a")); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := w.sendRequest("GET", "/a"); err == nil {
		t.Fatal("send to an unknown target succeeded")
	}
	if w.pendingStatus != 0 || len(w.pendingHeaders) != 0 {
		t.Errorf("still queued: status %d, headers %v", w.pendingStatus, w.pendingHeaders)
	}
}

// TestHeaderValuesNeverAppearInErrors covers each way a queued header makes its send fail,
// and failures that have nothing to do with the header.
func TestHeaderValuesNeverAppearInErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name          string
		header, value string // the value, once substituted, holds "s3cret"
		path          string // empty means "/a"
		want          string // "URL" stands for the server's address
	}{
		{name: "LF", header: "x-key", value: "s3cret\nX-B: b", want: `call #1: header "X-Key": value contains a line break`},
		{name: "CR", header: "X-Key", value: "s3cret\rX-B: b", want: `call #1: header "X-Key": value contains a line break`},
		{name: "undefined name", header: "X-Key", value: "s3cret{{nope}}", want: `call #1: header part: {{nope}} is not defined`},
		{name: "malformed placeholder", header: "X-Key", value: "{{s3cret", want: `call #1: header part: "{{" does not start a {{name}} placeholder`},
		{name: "saved value with a line break", header: "X-Key", value: "Bearer {{lines}}", want: `call #1: header "X-Key": value contains a line break`},
		{
			name: "saved value the transport refuses", header: "X-Key", value: "{{nul}}",
			want: `call #1: GET URL/a: engine: call GET URL/a: http: GET URL/a for run "r": Get "URL/a": net/http: invalid header field value for "X-Key"`,
		},
		{name: "saved value in a reserved header", header: "baggage", value: "{{plain}}", want: `call #1: GET URL/a: engine: request header "Baggage" is reserved for correlation`},
		{
			name: "saved value and the status rule", header: "X-Key", value: "{{plain}}", path: "/missing",
			want: `call #1: GET URL/missing returned 404, expected 2xx; declare it with "the next response has status 404"`,
		},
		{name: "reserved", header: "baggage", value: "s3cret", want: `call #1: GET URL/a: engine: request header "Baggage" is reserved for correlation`},
		{
			name: "managed by the client", header: "host", value: "s3cret",
			want: `call #1: GET URL/a: engine: request header "Host" is managed by the HTTP client and cannot be set`,
		},
		{
			name: "value the transport refuses", header: "X-Key", value: "s3cret\x00",
			want: `call #1: GET URL/a: engine: call GET URL/a: http: GET URL/a for run "r": Get "URL/a": net/http: invalid header field value for "X-Key"`,
		},
		{
			name: "name the transport refuses", header: "X Key", value: "s3cret",
			want: `call #1: GET URL/a: engine: call GET URL/a: http: GET URL/a for run "r": Get "URL/a": net/http: invalid header field name "X Key"`,
		},
		{name: "invalid path", header: "X-Key", value: "s3cret", path: "a", want: `call #1: GET a: engine: path "a" must start with "/"`},
		{
			name: "status rule", header: "X-Key", value: "s3cret", path: "/missing",
			want: `call #1: GET URL/missing returned 404, expected 2xx; declare it with "the next response has status 404"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w, srv := chainWorld(t, 0, nil, nil)
			w.vars = map[string]string{"lines": "s3cret\r\nX-B: b", "nul": "s3cret\x00", "plain": "s3cret"}
			if err := w.queueHeader(tt.header, tt.value); err != nil {
				t.Fatalf("queueHeader: %v", err)
			}
			path := tt.path
			if path == "" {
				path = "/a"
			}
			err := w.sendRequest("GET", path)
			if want := strings.ReplaceAll(tt.want, "URL", srv.URL); err == nil || err.Error() != want {
				t.Errorf("error = %v, want %q", err, want)
			}
			if err != nil && strings.Contains(err.Error(), "s3cret") {
				t.Errorf("error %q contains the header value", err)
			}
		})
	}
}

// TestHeaderValuesNeverAppearInFindings covers the messages that quote a step's text: the
// static findings, and the failure a run reports for the same feature.
func TestHeaderValuesNeverAppearInFindings(t *testing.T) {
	t.Parallel()
	const (
		given = "Given the service target \"api\"\n"
		send  = "When I send GET \"/things/7\"\n"
	)
	const redacted = `the next request has header \"Authorization\" set to \"<redacted>\"`
	tests := []struct{ name, steps, wantClass, want string }{
		{
			name:      "surplus argument",
			steps:     given + "Given the next request has header \"Authorization\" set to \"s3cret\"\n\"\"\"\nx\n\"\"\"\n" + send,
			wantClass: "step-argument", want: `step "` + redacted + `" carries a docstring`,
		},
		{
			name:      "stray quote in the value",
			steps:     given + "Given the next request has header \"Authorization\" set to \"a\"s3cret\"\n" + send,
			wantClass: "unbound-step", want: `no step matches "` + redacted + `"`,
		},
		{
			name:      "contributed phrase for the same sentence",
			steps:     given + "Given the next request has header \"Authorization\" set to \"ambiguous s3cret\"\n" + send,
			wantClass: "ambiguous-step", want: `step "` + redacted + `" matches 2 step definitions`,
		},
		{
			name:      "setup step ahead of the target step",
			steps:     "Given the next request has header \"Authorization\" set to \"s3cret\"\n" + given + send,
			wantClass: "chain-target", want: `chain-target: step "` + redacted + `": no target step before`,
		},
		{
			name:      "setup step without a send",
			steps:     given + send + "Given the next request has header \"Authorization\" set to \"s3cret\"\n",
			wantClass: "unused-request-setup", want: `unused-request-setup: step "` + redacted + `": no "I send"`,
		},
		{
			name:      "undefined name in the value",
			steps:     given + "Given the next request has header \"Authorization\" set to \"s3cret {{nope}}\"\n" + send,
			wantClass: "undefined-var", want: `undefined-var: step "` + redacted + `": uses {{nope}}`,
		},
		{
			name:      "malformed placeholder in the value",
			steps:     given + "Given the next request has header \"Authorization\" set to \"{{s3cret}\"\n" + send,
			wantClass: "bad-placeholder", want: `bad-placeholder: step "` + redacted + `": "{{" does not start`,
		},
		{
			name:      "mistyped step that two contributed phrases match",
			steps:     given + "Given the request header \"X-K\" is \"s3cret\"\n" + send,
			wantClass: "ambiguous-step", want: `step "<redacted: a step about a request header>" matches 2 step definitions`,
		},
		{
			name:      "contributed phrase named by the finding of a later step",
			steps:     given + send + "And the request header \"X-Q\" is \"s3cret\"\n" + send,
			wantClass: "drive-after-trace", want: `drive-after-trace: step "I send GET \"/things/7\"": sends a request after step "<redacted: a step about a request header>" read the trace`,
		},
	}
	for _, mistyped := range []string{
		`the next request has header "X-K" set to: "s3cret"`,
		`the next request has s3cret as header X-K`,
		`the next requset has header "X-K" set to "s3cret"`,
		`the next request has haeder "X-K" set to "s3cret"`,
		`the next request has header "X-K" with value "s3cret"`,
		`the next request has the header "X-K" set to "s3cret"`,
		`the next request has header X-K set to "s3cret"`,
		`the next request has header "" set to "s3cret"`,
		`the next request has header "X-K" set  to "s3cret"`,
		`the next request has header "X-K" is "s3cret" set to "b"`,
		"The  Next\tREQUEST has HEADER \"X-K\" set to \"s3cret\"",
		`the header "X-K" of the next request is "s3cret"`,
		`the next request has "X-K: s3cret" as a header`,
	} {
		tests = append(tests, struct{ name, steps, wantClass, want string }{
			name: mistyped, steps: given + "Given " + mistyped + "\n" + send,
			wantClass: "unbound-step", want: `no step matches "`,
		})
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newChainHarness(t, nil, withComparator("overlap", &validationComparator{
				name: "overlap",
				phrases: []core.ContributedPhrase{
					wellFormed(`^the next request has header "Authorization" set to "ambiguous (.+)"$`),
					wellFormed(`^the request header "X-K" is (.+)$`), wellFormed(`^the request header "([^"]+)" is "([^"]+)"$`),
				},
			}))
			feature := "Feature: f\nScenario: s\n" + tt.steps
			pats, args, _, err := EngineStepChecks(h.eng)
			if err != nil {
				t.Fatalf("EngineStepChecks: %v", err)
			}
			check := SuiteCheck{Engine: h.eng, Patterns: pats, Arguments: args, Targets: map[string]bool{"api": true}, TargetModes: h.eng.TargetModes(), CheckTargets: true}
			findings := check.Feature(writeFeature(t, t.TempDir(), "f.feature", feature))
			if len(findings) != 1 || findings[0].Class != tt.wantClass || !strings.HasPrefix(findings[0].Message, tt.want) ||
				strings.Contains(findings[0].Message, "s3cret") {
				t.Errorf("findings = %+v, want one %s that starts with %q, without the header value", findings, tt.wantClass, tt.want)
			}
			if sr := runOneScenario(t, h.eng, feature); sr.Pass || strings.Contains(strings.Join(sr.Reasons, "; "), "s3cret") {
				t.Errorf("Pass = %v, reasons = %q; want a failure without the header value", sr.Pass, sr.Reasons)
			}
		})
	}
}

// TestRedactHeaderValue fixes how a message shows a step. A header step written as defined
// keeps its name; anything else that looks like one shows no name and no value.
func TestRedactHeaderValue(t *testing.T) {
	t.Parallel()
	const hidden = "<redacted: a step about a request header>"
	tests := []struct{ name, text, want string }{
		{name: "header step", text: `the next request has header "X-K" set to "s3cret"`, want: `the next request has header "X-K" set to "<redacted>"`},
		{name: "value with a quote", text: `the next request has header "X-K" set to "a"s3cret"`, want: `the next request has header "X-K" set to "<redacted>"`},
		{name: "mistyped", text: `the next request has header "X-K" set to: "s3cret"`, want: hidden},
		{name: "any case and spacing", text: "The  NEXT Request has\tHeader X-K = s3cret", want: hidden},
		{name: "plural", text: `the next request has headers "X-K: s3cret"`, want: hidden},
		{name: "the word header in the value", text: `the next request has header "X-K" set: "s3cret header"`, want: hidden},
		{name: "value ahead of the word header", text: `the next request has "s3cret" as header "X-K"`, want: hidden},
		{name: "unquoted value ahead of the word header", text: `the next request has s3cret as header X-K`, want: hidden},
		{name: "misspelled request", text: `the next requset has header "X-K" set to "s3cret"`, want: hidden},
		{name: "misspelled header", text: `the next request has hedaer "X-K" set to "s3cret"`, want: hidden},
		{name: "both misspelled", text: `the next reqest has headr "X-K" set to "s3cret"`, want: hidden},
		{name: "one joined word", text: `the requestHeader X-K is s3cret`, want: hidden},
		{name: "word that is not close to header", text: `the next request has order "7"`, want: `the next request has order "7"`},
		{name: "word that is not close to request", text: `the header of the report is "a"`, want: `the header of the report is "a"`},
		{name: "no request", text: `the result contains "header"`, want: `the result contains "header"`},
		{name: "no header", text: `I send the request with body:`, want: `I send the request with body:`},
		{name: "empty", text: "", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := redactHeaderValue(tt.text); got != tt.want {
				t.Errorf("redactHeaderValue(%q) = %q, want %q", tt.text, got, tt.want)
			}
		})
	}
}

// TestShorterStepDoesNotUncoverAHeaderValue runs a scenario in which the text of one step
// is the start of another's. Hiding the shorter one first would leave the rest of the
// longer one, value included, in the report.
func TestShorterStepDoesNotUncoverAHeaderValue(t *testing.T) {
	t.Parallel()
	h := newChainHarness(t, nil)
	sr := runOneScenario(t, h.eng, "Feature: f\nScenario: s\nGiven the service target \"api\"\n"+
		"And the next request has header \"X-K\" set: \"s3cret\"\nAnd the next request has header \"X-K\"\n")
	want := "step is undefined: <redacted: a step about a request header>"
	if got := strings.Join(sr.Reasons, "; "); sr.Pass || !strings.HasSuffix(got, want) || strings.Contains(got, "s3cret") {
		t.Errorf("Pass = %v, reasons = %q; want a failure that ends in %q", sr.Pass, got, want)
	}
}

// TestRedactionKeepsTheOtherSteps: only the header setup step may look like one, or the
// messages about the others would lose their text.
func TestRedactionKeepsTheOtherSteps(t *testing.T) {
	t.Parallel()
	hidden := 0
	for _, sd := range stepDefs {
		_, text, _ := strings.Cut(sd.example, " ") // the example starts with a keyword
		if redactHeaderValue(text) != text {
			hidden++
			if !strings.HasPrefix(text, "the next request has header ") {
				t.Errorf("the example %q is hidden", sd.example)
			}
		}
	}
	if hidden != 1 {
		t.Errorf("%d examples are changed, want only the header step", hidden)
	}
}
