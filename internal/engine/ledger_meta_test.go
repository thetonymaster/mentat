package engine

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/thetonymaster/mentat/internal/config"
	"github.com/thetonymaster/mentat/internal/correlate"
	"github.com/thetonymaster/mentat/internal/store"
	"github.com/thetonymaster/mentat/internal/trace"
)

// ledgerForest is a run in which one message was published and routed to
// "shipping" and received by the shipping consumer; each entry of outcomes adds one
// PROCESS span with that test.ledger.outcome under the receive. With no outcomes
// the consumer never finished processing (the late-bug case a settle window misses).
func ledgerForest(outcomes ...string) *trace.Trace {
	root := &trace.Span{ID: "p1", Name: "publish order.created", Kind: trace.KindProducer,
		Attrs: map[string]string{"messaging.message.id": "m1"}}
	spans := []*trace.Span{
		root,
		{ID: "r1", ParentID: "p1", Name: "route order.created", Kind: trace.KindInternal,
			Attrs: map[string]string{"messaging.message.id": "m1", "test.ledger.consumers": "shipping"}},
		{ID: "c1", ParentID: "p1", Name: "receive order.created", Kind: trace.KindConsumer,
			Attrs: map[string]string{"messaging.operation.type": "receive", "messaging.message.id": "m1", "messaging.destination.name": "shipping"}},
	}
	for i, outcome := range outcomes {
		spans = append(spans, &trace.Span{ID: fmt.Sprintf("x%d", i+1), ParentID: "c1", Name: "process order.created", Kind: trace.KindConsumer,
			Attrs: map[string]string{"messaging.operation.type": "process", "messaging.message.id": "m1", "messaging.destination.name": "shipping", "test.ledger.outcome": outcome}})
	}
	return &trace.Trace{Roots: []*trace.Span{root}, Spans: spans}
}

// TestLedgerModeFailsAnOpenRun is the L3 proof for completeness mode "ledger": a run
// whose forest has an open obligation fails at resolution (a hard Drive error naming
// the open item) instead of reaching a verdict — while the same forest under settle
// mode resolves green, which is the false green ledger mode exists to close.
// (Single-run Drive returns zero Evidence with the error, so the error is the proof.)
func TestLedgerModeFailsAnOpenRun(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		completeness config.Completeness
		outcomes     []string
		tr           *trace.Trace // overrides ledgerForest(outcomes...) when set
		wantErr      string
	}{
		// The witness and publisher export independently: a forest holding only the
		// consumer side (receive + done process, no publish or route yet) must not close.
		{name: "ledger mode, consumer side before its route: resolution fails", completeness: config.Completeness{Mode: "ledger"},
			tr:      &trace.Trace{Spans: ledgerForest("done").Spans[2:]},
			wantErr: `ledger open within 100ms: 1 open item(s): message m1 consumed from "shipping" has no route listing that destination`},
		// Rule (e): a "done" process with no receive parent must not close the ledger,
		// although route and process alone satisfy rules (a)-(d).
		{name: "ledger mode, process without a receive parent: resolution fails", completeness: config.Completeness{Mode: "ledger"},
			tr: func() *trace.Trace {
				s := ledgerForest("done").Spans
				return &trace.Trace{Roots: []*trace.Span{s[0]}, Spans: []*trace.Span{s[0], s[1], s[3]}}
			}(),
			wantErr: `ledger open within 100ms: 1 open item(s): process span x1 "process order.created" (message m1, queue "shipping") has no receive parent`},
		{name: "ledger mode, open ledger: resolution fails", completeness: config.Completeness{Mode: "ledger"},
			wantErr: `ledger open within 100ms: 2 open item(s): message m1 routed to "shipping" has no process span`},
		{name: "ledger mode, closed ledger: resolves", completeness: config.Completeness{Mode: "ledger"}, outcomes: []string{"done"}},
		// Nack(requeue=true) ends a PROCESS span while the message is back on the
		// queue; counting it as processed would close the ledger early.
		{name: "ledger mode, requeued-only process: resolution fails", completeness: config.Completeness{Mode: "ledger"},
			outcomes: []string{"requeued"},
			wantErr:  `ledger open within 100ms: 1 open item(s): message m1 routed to "shipping" was requeued and not yet processed`},
		{name: "ledger mode, requeued then done: resolves", completeness: config.Completeness{Mode: "ledger"}, outcomes: []string{"requeued", "done"}},
		{name: "settle mode, open ledger: resolves (the false green)", completeness: config.Completeness{Mode: "settle", SettleRaw: "0s"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg := config.Config{
				Poll: config.PollSpec{Interval: "1ms", StableFor: 2, Timeout: "100ms"},
				Targets: map[string]config.Target{
					"sut": {Adapter: "shell", Command: []string{"true"}, MaxConcurrency: 1, Completeness: tt.completeness},
				},
			}
			tr := tt.tr
			if tr == nil {
				tr = ledgerForest(tt.outcomes...)
			}
			st := store.NewInMemStore(map[string]*trace.Trace{"run-L": tr})
			cor := correlate.New(func() string { return "run-L" }, correlate.PollConfig{Interval: time.Millisecond, StableFor: 2, Timeout: 100 * time.Millisecond})
			eng, err := Build(mustResolve(t, cfg), st, cor)
			if err != nil {
				t.Fatalf("Build: %v", err)
			}
			ev, err := eng.Drive(context.Background(), "sut", nil)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("Drive: %v", err)
				}
				if ev.Trace == nil || ev.Failed {
					t.Fatalf("want resolved evidence, got %+v", ev)
				}
				return
			}
			if err == nil {
				t.Fatalf("Drive passed an open ledger: evidence %+v", ev)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Drive error = %q, want substring %q", err, tt.wantErr)
			}
		})
	}
}
