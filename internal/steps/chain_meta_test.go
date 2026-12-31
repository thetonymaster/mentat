package steps

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.opentelemetry.io/otel/baggage"
	"go.uber.org/mock/gomock"

	"github.com/thetonymaster/mentat/internal/config"
	"github.com/thetonymaster/mentat/internal/core"
	"github.com/thetonymaster/mentat/internal/core/mocks"
	"github.com/thetonymaster/mentat/internal/correlate"
	"github.com/thetonymaster/mentat/internal/engine"
	"github.com/thetonymaster/mentat/internal/store"
	"github.com/thetonymaster/mentat/internal/trace"
)

// recordingStore holds the traces that the system under test writes while a chain runs. The
// engine reads them through the mock that traceStore returns.
type recordingStore struct {
	mu     sync.Mutex
	traces map[string]*trace.Trace
	spans  int
}

// record appends one root span to the trace of runID.
func (s *recordingStore) record(runID, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.spans++
	now := time.Now()
	sp := &trace.Span{
		ID: fmt.Sprintf("s%d", s.spans), Name: name, Start: now, End: now.Add(time.Millisecond),
		Attrs: map[string]string{"service.name": "api"},
	}
	tr, ok := s.traces[runID]
	if !ok {
		tr = &trace.Trace{RunID: runID}
		s.traces[runID] = tr
	}
	tr.Roots = append(tr.Roots, sp)
	tr.Spans = append(tr.Spans, sp)
}

// traceStore returns a mock whose methods delegate to an InMemStore over the current traces,
// so the payload encoding and the re-aliasing of roots are the ones the other hermetic tests
// use. Any number of calls is fine: these tests check spans.
func (s *recordingStore) traceStore(t *testing.T) core.TraceStore {
	t.Helper()
	m := mocks.NewMockTraceStore(gomock.NewController(t))
	m.EXPECT().Query(gomock.Any(), gomock.Any()).AnyTimes().DoAndReturn(
		func(ctx context.Context, q core.TraceQuery) ([]core.TraceRef, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			return store.NewInMemStore(s.traces).Query(ctx, q)
		})
	m.EXPECT().FetchPayload(gomock.Any(), gomock.Any()).AnyTimes().DoAndReturn(
		func(ctx context.Context, id string) ([]byte, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			return store.NewInMemStore(s.traces).FetchPayload(ctx, id)
		})
	m.EXPECT().DecodePayload(gomock.Any(), gomock.Any()).AnyTimes().DoAndReturn(
		func(id string, payload []byte) (*trace.Trace, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			return store.NewInMemStore(s.traces).DecodePayload(id, payload)
		})
	m.EXPECT().Caps().AnyTimes().Return(store.NewInMemStore(nil).Caps())
	return m
}

// chainHarness is a system under test, the trace store it reports to, and an engine whose
// target "api" points at it.
type chainHarness struct {
	eng *engine.Engine
	url string
	// requests counts what the system under test received; traced counts the requests that
	// carried a run id.
	requests, traced atomic.Int64
}

// newChainHarness serves one route per method and path. Anything else answers 404. edit,
// when not nil, changes the config before the engine is built.
func newChainHarness(t *testing.T, edit func(*config.Config), opts ...engine.Option) *chainHarness {
	t.Helper()
	h := &chainHarness{}
	st := &recordingStore{traces: map[string]*trace.Trace{}}
	var orderReads atomic.Int64 // an order ships on its third read
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.requests.Add(1)
		bag, err := baggage.Parse(r.Header.Get("baggage"))
		if err != nil {
			t.Errorf("parse baggage %q: %v", r.Header.Get("baggage"), err)
		}
		if runID := bag.Member("test.run.id").Value(); runID != "" {
			h.traced.Add(1)
			st.record(runID, r.Method+" "+r.URL.Path)
		}
		switch r.Method + " " + r.URL.Path {
		case "POST /things":
			w.WriteHeader(http.StatusCreated)
			_, _ = io.Copy(w, r.Body)
		case "GET /things/7":
			_, _ = io.WriteString(w, `{"status":"shipped"}`)
		case "GET /orders/7":
			if orderReads.Add(1) < 3 {
				_, _ = io.WriteString(w, `{"status":"pending"}`)
				return
			}
			_, _ = io.WriteString(w, `{"status":"shipped"}`)
		case "GET /headers":
			_ = r.Header.Write(w)
		case "GET /search":
			_, _ = io.WriteString(w, r.URL.RawQuery)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	h.url = srv.URL

	cfg := config.Config{OTLPEndpoint: "x", Targets: map[string]config.Target{
		"api": {Adapter: "http", HTTP: config.HTTP{BaseURL: srv.URL}, MaxConcurrency: 1, Completeness: noSettle},
	}}
	if edit != nil {
		edit(&cfg)
	}
	var runs atomic.Int64
	seqID := func() string { return fmt.Sprintf("r%d", runs.Add(1)) }
	cor := correlate.New(seqID, correlate.PollConfig{Interval: time.Millisecond, StableFor: 1, Timeout: time.Second})
	eng, err := engine.Build(mustResolve(t, cfg), st.traceStore(t), cor, opts...)
	if err != nil {
		t.Fatalf("engine.Build: %v", err)
	}
	h.eng = eng
	return h
}

// chainScenario wraps steps, one per line, in a feature whose target is "api".
func chainScenario(steps ...string) string {
	return "Feature: chain\n  Scenario: chain\n    Given the service target \"api\"\n    " + strings.Join(steps, "\n    ") + "\n"
}

// TestChainMeta drives each chain guard's scenario end to end (L3): the scenario must fail
// for the guard's own reason, or pass only because the guarded property holds.
func TestChainMeta(t *testing.T) {
	t.Parallel()
	const (
		post = `When I send POST "/things"`
		get  = `When I send GET "/things/7"`
	)
	tests := []struct {
		name  string
		steps []string
		// wantReason is a fragment of the failure; empty means the scenario passes. "URL"
		// stands for the address of the system under test.
		wantReason   string
		wantRequests int64
		wantUntraced int64 // how many of the requests carry no run id
	}{
		{
			name:         "(a) one run id per chain",
			steps:        []string{post, post, `Then exactly 2 spans match "span.name=POST /things"`},
			wantRequests: 2,
		},
		{
			name:         "(b) undeclared status",
			steps:        []string{post, `When I send GET "/missing"`, get},
			wantReason:   "call #2: GET URL/missing returned 404, expected 2xx",
			wantRequests: 2,
		},
		{
			name:         "(e) reserved header",
			steps:        []string{`Given the next request has header "baggage" set to "x"`, post},
			wantReason:   `call #1: POST URL/things: engine: request header "Baggage" is reserved for correlation`,
			wantRequests: 0,
		},
		{
			name:         "header of the next request",
			steps:        []string{`Given the next request has header "x-key" set to "k-1"`, `When I send GET "/headers"`, `Then the result contains "X-Key: k-1"`},
			wantRequests: 1,
		},
		{
			name:         "declared status",
			steps:        []string{post, `Given the next response has status 404`, `When I send GET "/missing"`, `Then the response status is 404`},
			wantRequests: 2,
		},
		{
			name:         "declared status that the response does not have",
			steps:        []string{`Given the next response has status 201`, get, post},
			wantReason:   "call #1: GET URL/things/7 returned 200, expected 201",
			wantRequests: 1,
		},
		{
			name: "the response checks judge the latest response",
			steps: []string{
				post, get, `Then the response status is 200`, `And the result contains "shipped"`,
				`And a span matching "span.name=POST /things" exists`,
			},
			wantRequests: 2,
		},
		{
			name: "response checks between sends",
			steps: []string{
				post, `Then the response status is 201`, `And the run satisfies "status == 201"`,
				get, `Then the response status is 200`, `And the result contains "shipped"`,
				post, `Then exactly 2 spans match "span.name=POST /things"`,
			},
			wantRequests: 3,
		},
		{
			name:         "a failed response check ends the chain",
			steps:        []string{post, `Then the response status is 200`, get},
			wantReason:   "result failed: ",
			wantRequests: 1,
		},
		{
			name:         "a response check does not excuse a failed send",
			steps:        []string{`When I send GET "/missing"`, `Then the response status is 404`},
			wantReason:   "call #1: GET URL/missing returned 404, expected 2xx",
			wantRequests: 1,
		},
		{
			name:         "nor a send that got no response",
			steps:        []string{`When I send GET "missing"`, `Then the result equals ""`},
			wantReason:   `call #1: GET missing: engine: path "missing" must start with "/"`,
			wantRequests: 0,
		},
		{
			name:  "(c) undefined variable",
			steps: []string{post, `When I send GET "/x/{{nope}}"`},
			wantReason: `scenario-init: undefined-var: step "I send GET \"/x/{{nope}}\"": ` +
				`uses {{nope}} before any "I save" step defines it`,
			wantRequests: 0,
		},
		{
			name: "a saved value in a path, a query, a header and a body",
			steps: []string{
				`When I send POST "/things" with body:`, `"""`,
				`{"id": 7, "big": 9007199254740993, "text": "a&b \"c\""}`, `"""`,
				`And I save "id" from body.id`, `And I save "big" from body["big"]`, `And I save "text" from body.text`,
				`When I send GET "/things/{{id}}"`, `Then the result contains "shipped"`,
				`When I send GET "/search?q={{text}}&n={{big}}"`, `Then the result equals "q=a%26b+%22c%22&n=9007199254740993"`,
				`Given the next request has header "X-Key" set to "k-{{big}}"`, `When I send GET "/headers"`,
				`Then the result contains "X-Key: k-9007199254740993"`,
				`When I send POST "/things" with body:`, `"""`, `{"n":{{big}},"t":"{{text}}"}`, `"""`,
				`Then the result matches regex "^{.n.:9007199254740993,.t.:.a&b ..c...}$"`,
				`And exactly 2 spans match "span.name=POST /things"`,
				`And a span matching "span.name=GET /things/7" exists`,
			},
			wantRequests: 5,
		},
		{
			name: "saving a name twice keeps the latest value",
			steps: []string{
				post, `And I save "v" from status`, get, `And I save "v" from body.status`, `When I send GET "/search?v={{v}}"`,
				`Then the result equals "v=shipped"`,
			},
			wantRequests: 3,
		},
		{
			name:         "a save after the trace was read",
			steps:        []string{get, `Then no span has status "ERROR"`, `And I save "s" from body.status`},
			wantRequests: 1,
		},
		{
			name:         "a save that finds nothing",
			steps:        []string{get, `And I save "id" from body.id`, `When I send GET "/things/{{id}}"`},
			wantReason:   `call #1: save "id" from body.id: cel: evaluating "body.id": no such key: id`,
			wantRequests: 1,
		},
		{
			name:         "a value that would change the route",
			steps:        []string{`When I send GET "/search?.."`, `And I save "up" from bodyText`, `When I send GET "/things/{{up}}/7"`},
			wantReason:   `call #2: path part: {{up}} is "..", which a server may resolve to another path`,
			wantRequests: 1,
		},
		{
			name:         "an empty value that would change the route",
			steps:        []string{post, `And I save "id" from bodyText`, `When I send DELETE "/things/{{id}}"`},
			wantReason:   `call #2: path part: the segment "{{id}}" becomes "", which a server may resolve to another path`,
			wantRequests: 1,
		},
		{
			name:  "(d) poll timeout",
			steps: []string{post, `When I poll GET "/things/7" every 200ms within 1s until body.status == "lost"`, `Then the result contains "shipped"`},
			wantReason: `call #2: poll GET URL/things/7: timed out after 1s (5 attempts); ` +
				`statuses seen: 200 ×5; last response: 200 "{\"status\":\"shipped\"}"`,
			wantRequests: 6, wantUntraced: 5,
		},
		{
			name: "(g) untraced poll",
			steps: []string{
				post, `When I poll GET "/orders/7" every 200ms within 20s until body.status == "shipped"`,
				`Then the result contains "shipped"`, `And exactly 1 span matches "service.name=api"`,
			},
			wantRequests: 4, wantUntraced: 3,
		},
		{
			name: "a poll first, then a send that uses its response",
			steps: []string{
				`When I poll GET "/orders/7" every 200ms within 20s until body.status in ["shipped", "lost"]`,
				`And I save "s" from body.status`, `When I send GET "/search?s={{s}}"`, `Then the result equals "s=shipped"`,
				`And exactly 1 span matches "service.name=api"`,
			},
			wantRequests: 4, wantUntraced: 3,
		},
		{
			name: "a poll with a header and a saved value",
			steps: []string{
				`When I send GET "/things/7"`, `And I save "s" from body.status`,
				`Given the next request has header "X-Key" set to "{{s}}"`,
				`When I poll GET "/headers" every 200ms within 20s until bodyText.contains("X-Key: shipped")`,
			},
			wantRequests: 2, wantUntraced: 1,
		},
		{
			name: "a poll condition that does not fit a 2xx response",
			steps: []string{
				post, `When I poll GET "/things/7" every 200ms within 20s until body.stauts == "shipped"`,
			},
			wantReason:   `call #2: GET URL/things/7: cel: evaluating "body.stauts == \"shipped\"": no such key: stauts`,
			wantRequests: 2, wantUntraced: 1,
		},
		{
			name:         "a poll interval below the limit",
			steps:        []string{`When I poll GET "/things/7" every 50ms within 1s until status == 200`},
			wantReason:   `call #1: poll GET /things/7: every 50ms must be at least 100ms and less than within 1s`,
			wantRequests: 0,
		},
		{
			name:  "(f) drive after trace",
			steps: []string{post, `Then no span has status "ERROR"`, get},
			wantReason: `scenario-init: drive-after-trace: step "I send GET \"/things/7\"": ` +
				`sends a request after step "no span has status \"ERROR\"" read the trace`,
			wantRequests: 0,
		},
		{
			name:         "drive after an expression that reads the trace",
			steps:        []string{post, `Then the run satisfies "errors == 0"`, get},
			wantReason:   `scenario-init: drive-after-trace: `,
			wantRequests: 0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newChainHarness(t, nil)
			clock := newFakeClock()
			sr := runOneScenario(t, h.eng, chainScenario(tt.steps...), withClock(clock.now, clock.sleep))
			if want := strings.ReplaceAll(tt.wantReason, "URL", h.url); want == "" {
				if !sr.Pass {
					t.Errorf("scenario failed: %q", sr.Reasons)
				}
			} else if got := strings.Join(sr.Reasons, "; "); sr.Pass || !strings.Contains(got, want) {
				t.Errorf("Pass = %v, reasons = %q; want a failure containing %q", sr.Pass, got, want)
			}
			if got := h.requests.Load(); got != tt.wantRequests {
				t.Errorf("the system under test received %d requests, want %d", got, tt.wantRequests)
			}
			if got := h.traced.Load(); got != tt.wantRequests-tt.wantUntraced { // every send is traced
				t.Errorf("%d requests carried a run id, want %d", got, tt.wantRequests-tt.wantUntraced)
			}
		})
	}
}
