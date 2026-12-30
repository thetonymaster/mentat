package steps

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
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

// TestChainIsRefusedAtRunTime covers scenarios that cannot be one HTTP chain. Each must
// fail for its own reason, and never by sending a request that the scenario did not mean.
func TestChainIsRefusedAtRunTime(t *testing.T) {
	t.Parallel()
	const (
		given = "Given the service target \"api\"\n"
		post  = "When I send POST \"/things\"\n"
		run   = "When I run scenario \"x\"\n"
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
		wantReason   string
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
			wantReason:   `target "web": this scenario already sends its requests to "api"; use one target step, before the first "I send" step`,
			wantRequests: 1,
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
			name: "placeholder in a path", steps: given + "When I send GET \"/things/{{id}}?a=1\"\n",
			wantReason: `call #1: path part: "{{id}}": {{name}} placeholders are not supported yet`,
		},
		{
			name:       "placeholder in a body",
			steps:      given + "When I send POST \"/things\" with body:\n\"\"\"\n{\"id\": \"{{id}}\"}\n\"\"\"\n",
			wantReason: `call #1: body part: "{{id}}": {{name}} placeholders are not supported yet`,
		},
		{
			name: "unclosed placeholder", steps: given + "When I send GET \"/things/{{id\"\n",
			wantReason: `call #1: path part: "{{id": {{name}} placeholders are not supported yet`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newChainHarness(t, tt.edit)
			if tt.pin {
				h.eng.PinRun("saved")
			}
			sr := runOneScenario(t, h.eng, "Feature: chain\n"+tt.tag+"\nScenario: refused\n"+tt.steps)
			if got := strings.Join(sr.Reasons, "; "); sr.Pass || got != tt.wantReason {
				t.Errorf("Pass = %v, reasons = %q; want a failure with %q", sr.Pass, got, tt.wantReason)
			}
			if got := h.requests.Load(); got != tt.wantRequests {
				t.Errorf("the system under test received %d requests, want %d", got, tt.wantRequests)
			}
		})
	}
}

// chainWorld returns a world on target "api", whose system under test answers "/missing"
// with 404 and anything else with 200, and a correlator that must be asked for exactly
// resolves traces.
func chainWorld(t *testing.T, resolves int, tr *trace.Trace, resolveErr error) (*world, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			w.WriteHeader(http.StatusNotFound)
		}
		_, _ = io.WriteString(w, `{"path":"`+r.URL.Path+`"}`)
	}))
	t.Cleanup(srv.Close)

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
		Targets:      map[string]config.Target{"api": {Adapter: "http", HTTP: config.HTTP{BaseURL: srv.URL}, MaxConcurrency: 1}},
	}), mocks.NewMockTraceStore(ctrl), cor, append(fakeJudgeOpts(), withComparator("revenue-shape", &revenueShape{}))...)
	if err != nil {
		t.Fatalf("engine.Build: %v", err)
	}
	return &world{eng: eng, ctx: context.Background(), target: "api"}, srv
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
			wantErr:   "call #2: GET URL/missing returned 404, expected 2xx",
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
