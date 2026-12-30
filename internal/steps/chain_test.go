package steps

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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

// TestEveryAssertionInAChainFetchesTheTraceOnce runs each assertion row twice after a send.
// Whatever its verdict, the trace is fetched, once.
func TestEveryAssertionInAChainFetchesTheTraceOnce(t *testing.T) {
	t.Parallel()
	for _, sd := range stepDefs {
		if sd.effect != effectAssert {
			continue
		}
		t.Run(sd.pattern, func(t *testing.T) {
			t.Parallel()
			w, _ := chainWorld(t, 1, happyTrace(), nil)
			if err := w.sendRequest("GET", "/things/7"); err != nil {
				t.Fatalf("send: %v", err)
			}
			for range 2 {
				_ = runExample(t, sd, w)
			}
			if w.ev.Trace == nil || w.evs[0].Trace != w.ev.Trace {
				t.Errorf("trace on ev = %p and on evs = %p, want the fetched one on both", w.ev.Trace, w.evs[0].Trace)
			}
		})
	}
}

func TestAChainWithoutAssertionsFetchesNoTrace(t *testing.T) {
	t.Parallel()
	w, _ := chainWorld(t, 0, nil, nil)
	if err := w.sendRequest("GET", "/a"); err != nil {
		t.Fatalf("send: %v", err)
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
