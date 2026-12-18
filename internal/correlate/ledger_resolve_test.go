package correlate

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"go.uber.org/mock/gomock"

	"github.com/thetonymaster/mentat/internal/core"
	"github.com/thetonymaster/mentat/internal/trace"
)

// openFlow is a published, routed message whose consumer has received it but not
// yet processed it; closedFlow is the same run after processing finished.
func openFlow() *trace.Trace {
	return forest(pub("p1", "", "m1"), route("r1", "p1", "m1", "shipping"), recv("c1", "p1", "m1", "shipping"))
}

func closedFlow() *trace.Trace {
	return forest(pub("p1", "", "m1"), route("r1", "p1", "m1", "shipping"), recv("c1", "p1", "m1", "shipping"), proc("x1", "c1", "m1", "shipping"))
}

// switchingStore serves `before` until closeAt has elapsed since its first Search or
// Fetch call, then `after` (nil after = keep serving before). The clock starts on
// first use, not at construction, so it never runs ahead of a clock the test starts
// before calling Resolve: a min-wait assertion cannot fail on a scheduler pause.
// Payload is the canonical serialization, so the stability gate sees a byte change
// at the switch.
func switchingStore(t *testing.T, before, after *trace.Trace, closeAt time.Duration) core.TraceStore {
	t.Helper()
	ctrl := gomock.NewController(t)
	var (
		once sync.Once
		born time.Time
	)
	start := func() { once.Do(func() { born = time.Now() }) }
	current := func() *trace.Trace {
		start()
		if after != nil && time.Since(born) >= closeAt {
			return after
		}
		return before
	}
	st, _ := newCountingStoreFuncs(ctrl,
		func(context.Context, core.TraceQuery) ([]core.TraceRef, error) {
			start()
			return []core.TraceRef{{TraceID: "t1"}}, nil
		},
		func(context.Context, string) ([]byte, error) { return canonicalPayload(current()), nil },
		func(_ string, payload []byte) (*trace.Trace, error) {
			for _, tr := range []*trace.Trace{before, after} {
				if tr != nil && string(canonicalPayload(tr)) == string(payload) {
					return tr, nil
				}
			}
			return nil, fmt.Errorf("switchingStore: unknown payload %q", payload)
		})
	return st
}

// uninstrumented is a run whose producer emits no ledger data (no message id): in
// ledger mode it breaks the span contract; in settle/strict modes it is ordinary.
// The single span declares itself as the whole forest for strict mode.
func uninstrumented() *trace.Trace {
	return forest(&trace.Span{ID: "h1", Name: "publish order.created", Kind: trace.KindProducer,
		Attrs: map[string]string{completenessSentinelKey: "1"}})
}

func TestResolveLedgerMode(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		before      *trace.Trace
		after       *trace.Trace
		closeAt     time.Duration
		contract    core.CompletenessContract
		timeout     time.Duration
		wantSpans   int
		wantMinWait time.Duration
		wantMaxWait time.Duration // 0 = unchecked
		wantErr     []string
	}{
		{
			name:     "already closed concludes on stability alone",
			before:   closedFlow(),
			contract: core.CompletenessContract{Kind: "request", Mode: "ledger"},
			timeout:  2 * time.Second, wantSpans: 4,
		},
		{
			name:   "waits while open and concludes when the forest closes",
			before: openFlow(), after: closedFlow(), closeAt: 120 * time.Millisecond,
			contract: core.CompletenessContract{Kind: "request", Mode: "ledger"},
			timeout:  3 * time.Second, wantSpans: 4, wantMinWait: 120 * time.Millisecond,
		},
		{
			// The witness and publisher export independently: the consumer side
			// (receive + done process) is stable before its publish and route arrive.
			name:   "consumer side first waits for the route and concludes after it arrives",
			before: forest(recv("c1", "p1", "m1", "shipping"), proc("x1", "c1", "m1", "shipping")), after: closedFlow(),
			closeAt:  120 * time.Millisecond,
			contract: core.CompletenessContract{Kind: "request", Mode: "ledger"},
			timeout:  3 * time.Second, wantSpans: 4, wantMinWait: 120 * time.Millisecond,
		},
		{
			// Rule (e) is an open item, not a contract violation: a process exported
			// before its receive waits for the receive and closes once it arrives.
			name:   "process before its receive parent waits and concludes after the receive arrives",
			before: forest(pub("p1", "", "m1"), route("r1", "p1", "m1", "shipping"), proc("x1", "c1", "m1", "shipping")),
			after:  closedFlow(), closeAt: 120 * time.Millisecond,
			contract: core.CompletenessContract{Kind: "request", Mode: "ledger"},
			timeout:  3 * time.Second, wantSpans: 4, wantMinWait: 120 * time.Millisecond,
		},
		{
			name:     "process without a receive parent at the deadline is a hard error naming it",
			before:   forest(pub("p1", "", "m1"), route("r1", "p1", "m1", "shipping"), proc("x1", "c1", "m1", "shipping")),
			contract: core.CompletenessContract{Kind: "request", Mode: "ledger"},
			timeout:  80 * time.Millisecond,
			wantErr: []string{
				`correlate: run "run-l": ledger open within 80ms: 1 open item(s): `,
				`process span x1 "process order.created" (message m1, queue "shipping") has no receive parent`,
			},
		},
		{
			name:     "open at deadline is a hard error listing the open items",
			before:   openFlow(),
			contract: core.CompletenessContract{Kind: "request", Mode: "ledger"},
			timeout:  80 * time.Millisecond,
			wantErr: []string{
				`correlate: run "run-l": ledger open within 80ms: 2 open item(s): `,
				`message m1 routed to "shipping" has no process span; `,
				`receive span c1 "receive order.created" (message m1, queue "shipping") has no process child`,
				`(spans seen: 3)`,
			},
		},
		{
			name:     "ledger contract carrying a settle window is refused",
			before:   closedFlow(),
			contract: core.CompletenessContract{Kind: "request", Mode: "ledger", Settle: time.Second},
			timeout:  time.Second,
			wantErr:  []string{`correlate: run "run-l": ledger mode has no settle window, got settle 1s`},
		},
		{
			name:     "ledger mode: un-instrumented producer is an immediate hard error, not a wait",
			before:   uninstrumented(),
			contract: core.CompletenessContract{Kind: "request", Mode: "ledger"},
			timeout:  5 * time.Second, wantMaxWait: time.Second,
			wantErr: []string{
				`correlate: run "run-l": ledger mode: 1 span(s) break the ledger span contract: `,
				`producer span h1 "publish order.created" has no messaging.message.id`,
			},
		},
		{
			name: "ledger mode: process span without a destination is an immediate hard error",
			before: forest(pub("p1", "", "m1"), route("r1", "p1", "m1", "shipping"),
				recv("c1", "p1", "m1", "shipping"), proc("x1", "c1", "m1", "")),
			contract: core.CompletenessContract{Kind: "request", Mode: "ledger"},
			timeout:  5 * time.Second, wantMaxWait: time.Second,
			wantErr: []string{`process span x1 "process order.created" has no messaging.destination.name`},
		},
		{
			// Gate-review reproducer: a PRODUCER-kind span that carries its own consumers
			// list must not close the ledger although shipping processed nothing.
			name: "ledger mode: a publish span that routes itself is an immediate hard error, not a close",
			before: forest(&trace.Span{ID: "p1", Name: "publish order.created", Kind: trace.KindProducer,
				Attrs: map[string]string{ledgerMessageIDKey: "m1", ledgerConsumersKey: "shipping"}}),
			contract: core.CompletenessContract{Kind: "request", Mode: "ledger"},
			timeout:  5 * time.Second, wantMaxWait: time.Second,
			wantErr: []string{`publish span p1 "publish order.created" holds several ledger roles (publish, route)`},
		},
		{
			// Gate-review reproducer: a PROCESS span that carries its own consumers list
			// would route and witness m2 itself, closing the ledger with no broker witness.
			name: "ledger mode: a process span that routes itself is an immediate hard error, not a close",
			before: forest(pub("p2", "", "m2"), &trace.Span{ID: "x2", Name: "process order.created", Kind: trace.KindConsumer,
				Attrs: map[string]string{ledgerOpTypeKey: "process", ledgerMessageIDKey: "m2", ledgerDestinationKey: "orders", ledgerConsumersKey: "orders", ledgerOutcomeKey: "done"}}),
			contract: core.CompletenessContract{Kind: "request", Mode: "ledger"},
			timeout:  5 * time.Second, wantMaxWait: time.Second,
			wantErr: []string{
				`correlate: run "run-l": ledger mode: 1 span(s) break the ledger span contract: `,
				`route span x2 "process order.created" holds several ledger roles (route, process); each of publish, route, receive and process must be its own span`,
			},
		},
		{
			// Gate-review reproducer: a PRODUCER-kind process span plus a route listing
			// its destination would close the ledger with nothing consumed.
			name: "ledger mode: a publish span that processes itself is an immediate hard error, not a close",
			before: forest(&trace.Span{ID: "p1", Name: "publish order.created", Kind: trace.KindProducer,
				Attrs: map[string]string{ledgerOpTypeKey: "process", ledgerMessageIDKey: "m1", ledgerDestinationKey: "a", ledgerOutcomeKey: "done"}},
				route("r1", "p1", "m1", "a")),
			contract: core.CompletenessContract{Kind: "request", Mode: "ledger"},
			timeout:  5 * time.Second, wantMaxWait: time.Second,
			wantErr: []string{
				`correlate: run "run-l": ledger mode: 1 span(s) break the ledger span contract: `,
				`publish span p1 "publish order.created" holds several ledger roles (publish, process); each of publish, route, receive and process must be its own span`,
			},
		},
		{
			name: "ledger mode: process span without an outcome is an immediate hard error",
			before: forest(pub("p1", "", "m1"), route("r1", "p1", "m1", "shipping"),
				recv("c1", "p1", "m1", "shipping"), procOutcome("x1", "c1", "m1", "shipping", "")),
			contract: core.CompletenessContract{Kind: "request", Mode: "ledger"},
			timeout:  5 * time.Second, wantMaxWait: time.Second,
			wantErr: []string{
				`correlate: run "run-l": ledger mode: 1 span(s) break the ledger span contract: `,
				`process span x1 "process order.created" has no test.ledger.outcome`,
			},
		},
		{
			name: "ledger mode: requeued-only process is open at the deadline",
			before: forest(pub("p1", "", "m1"), route("r1", "p1", "m1", "shipping"),
				recv("c1", "p1", "m1", "shipping"), procOutcome("x1", "c1", "m1", "shipping", "requeued")),
			contract: core.CompletenessContract{Kind: "request", Mode: "ledger"},
			timeout:  80 * time.Millisecond,
			wantErr: []string{
				`correlate: run "run-l": ledger open within 80ms: 1 open item(s): `,
				`message m1 routed to "shipping" was requeued and not yet processed`,
			},
		},
		{
			name:     "ledger mode: two publishes sharing a message id is an immediate hard error",
			before:   forest(pub("p1", "", "m1"), pub("p2", "", "m1"), route("r1", "p1", "m1", "")),
			contract: core.CompletenessContract{Kind: "request", Mode: "ledger"},
			timeout:  5 * time.Second, wantMaxWait: time.Second,
			wantErr: []string{`producer span p2 "publish order.created" repeats messaging.message.id m1 of producer span p1`},
		},
		{
			name:     "settle mode ignores an un-instrumented producer (unchanged behaviour)",
			before:   uninstrumented(),
			contract: core.CompletenessContract{Kind: "request", Mode: "settle"},
			timeout:  2 * time.Second, wantSpans: 1,
		},
		{
			name:     "strict mode ignores an un-instrumented producer (unchanged behaviour)",
			before:   uninstrumented(),
			contract: core.CompletenessContract{Kind: "request", Mode: "strict"},
			timeout:  2 * time.Second, wantSpans: 1,
		},
		{
			name:     "settle mode ignores an open ledger (unchanged behaviour)",
			before:   openFlow(),
			contract: core.CompletenessContract{Kind: "request", Mode: "settle"},
			timeout:  2 * time.Second, wantSpans: 3,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			st := switchingStore(t, tt.before, tt.after, tt.closeAt)
			c := New(func() string { return "run-l" }, PollConfig{Interval: 5 * time.Millisecond, StableFor: 2, Timeout: tt.timeout})
			start := time.Now()
			got, err := c.Resolve(context.Background(), st, core.ResolveRequest{RunID: "run-l", Contract: tt.contract})
			if tt.wantErr != nil {
				if err == nil {
					t.Fatalf("want error, got trace with %d spans", len(got.Spans))
				}
				for _, sub := range tt.wantErr {
					if !strings.Contains(err.Error(), sub) {
						t.Fatalf("error missing %q:\n%v", sub, err)
					}
				}
				if el := time.Since(start); tt.wantMaxWait > 0 && el > tt.wantMaxWait {
					t.Fatalf("errored after %v, want an immediate error (≤ %v)", el, tt.wantMaxWait)
				}
				return
			}
			if err != nil {
				t.Fatalf("resolve: %v", err)
			}
			if len(got.Spans) != tt.wantSpans {
				t.Fatalf("want %d spans, got %d", tt.wantSpans, len(got.Spans))
			}
			if el := time.Since(start); el < tt.wantMinWait {
				t.Fatalf("concluded after %v, before the ledger closed at %v", el, tt.wantMinWait)
			}
		})
	}
}

func TestLedgerOpenSummaryCaps(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		n    int
		want string
	}{
		{name: "under cap lists all", n: 2, want: "i0; i1"},
		{name: "at cap lists all", n: ledgerOpenItemCap, want: "i9"},
		{name: "over cap names the rest", n: ledgerOpenItemCap + 3, want: "i9; (+3 more)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			items := make([]string, tt.n)
			for i := range items {
				items[i] = fmt.Sprintf("i%d", i)
			}
			got := ledgerOpenSummary(items)
			if !strings.HasSuffix(got, tt.want) {
				t.Fatalf("summary %q does not end with %q", got, tt.want)
			}
			if tt.n > ledgerOpenItemCap && strings.Contains(got, fmt.Sprintf("i%d", ledgerOpenItemCap)) {
				t.Fatalf("summary %q lists an item past the cap", got)
			}
		})
	}
}

// churningStore serves `before` until closeAt has elapsed since its first Search or
// Fetch call, then `after`, and appends the fetch
// number to every payload: the bytes change every round at a constant span count,
// so the 002 stability gate never holds.
func churningStore(t *testing.T, before, after *trace.Trace, closeAt time.Duration) core.TraceStore {
	t.Helper()
	ctrl := gomock.NewController(t)
	// The clock starts on first use (see switchingStore), so it never runs ahead of
	// Resolve's own clock and the wantMinClosed lower bound holds.
	var (
		once sync.Once
		born time.Time
	)
	start := func() { once.Do(func() { born = time.Now() }) }
	var mu sync.Mutex
	fetches := 0
	st, _ := newCountingStoreFuncs(ctrl,
		func(context.Context, core.TraceQuery) ([]core.TraceRef, error) {
			start()
			return []core.TraceRef{{TraceID: "t1"}}, nil
		},
		func(context.Context, string) ([]byte, error) {
			start()
			mu.Lock()
			defer mu.Unlock()
			fetches++
			tr, tag := before, "before"
			if time.Since(born) >= closeAt {
				tr, tag = after, "after"
			}
			return fmt.Appendf(nil, "%s#%d#%s", tag, fetches, canonicalPayload(tr)), nil
		},
		func(_ string, payload []byte) (*trace.Trace, error) {
			switch tag, _, _ := strings.Cut(string(payload), "#"); tag {
			case "before":
				return before, nil
			case "after":
				return after, nil
			}
			return nil, fmt.Errorf("churningStore: unknown payload %q", payload)
		})
	return st
}

// TestResolveLedgerClosedButUnstable: in ledger mode a deadline reached with the
// ledger CLOSED but the trace still changing names the ledger state and when it
// closed, instead of the generic 002 wording that hides what the run waited on.
func TestResolveLedgerClosedButUnstable(t *testing.T) {
	t.Parallel()
	closedAfter := regexp.MustCompile(`ledger closed after (\S+); trace still changing at the deadline: `)
	tests := []struct {
		name          string
		before, after *trace.Trace
		closeAt       time.Duration
		wantMinClosed time.Duration
	}{
		{name: "closed from the first round", before: closedFlow(), after: closedFlow()},
		{name: "closes late, then keeps churning", before: openFlow(), after: closedFlow(),
			closeAt: 60 * time.Millisecond, wantMinClosed: 60 * time.Millisecond},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			st := churningStore(t, tt.before, tt.after, tt.closeAt)
			c := New(func() string { return "run-l" }, PollConfig{Interval: 5 * time.Millisecond, StableFor: 2, Timeout: 150 * time.Millisecond})
			start := time.Now()
			_, err := c.Resolve(context.Background(), st, core.ResolveRequest{RunID: "run-l", Contract: core.CompletenessContract{Kind: "request", Mode: "ledger"}})
			// Resolve checks the timeout after each round, so a slow round can carry it
			// past 150ms legitimately; bound by the measured call, rounded as rendered.
			elapsed := time.Since(start).Round(time.Millisecond)
			if err == nil {
				t.Fatal("want an unstable-at-deadline error, got a resolved trace")
			}
			msg := err.Error()
			for _, sub := range []string{
				`correlate: run "run-l": ledger closed after `,
				`; trace still changing at the deadline: 4 spans, 0/2 stable iterations within 150ms`,
				`; payload hash changed `,
				"\n\tquery: ",
			} {
				if !strings.Contains(msg, sub) {
					t.Fatalf("error missing %q:\n%s", sub, msg)
				}
			}
			if strings.Contains(msg, "unstable at deadline") {
				t.Fatalf("ledger mode leaked the generic 002 wording:\n%s", msg)
			}
			mm := closedAfter.FindStringSubmatch(msg)
			if mm == nil {
				t.Fatalf("no closed-after duration in:\n%s", msg)
			}
			d, err := time.ParseDuration(mm[1])
			if err != nil {
				t.Fatalf("closed-after %q is not a duration: %v", mm[1], err)
			}
			if d < tt.wantMinClosed || d > elapsed {
				t.Fatalf("ledger closed after %v, want within [%v, %v (Resolve elapsed)]", d, tt.wantMinClosed, elapsed)
			}
		})
	}
}
