package correlate

import (
	"slices"
	"testing"

	"github.com/thetonymaster/mentat/internal/trace"
)

// Hand-built ledger spans, following the obligation-ledger span contract.

func pub(id, parent, msg string) *trace.Span {
	return &trace.Span{ID: id, ParentID: parent, Name: "publish order.created", Kind: trace.KindProducer,
		Attrs: map[string]string{ledgerMessageIDKey: msg}}
}

func route(id, parent, msg, queues string) *trace.Span {
	return &trace.Span{ID: id, ParentID: parent, Name: "route order.created", Kind: trace.KindInternal,
		Attrs: map[string]string{ledgerMessageIDKey: msg, ledgerConsumersKey: queues, "service.name": "broker-witness"}}
}

func recv(id, parent, msg, queue string) *trace.Span {
	return &trace.Span{ID: id, ParentID: parent, Name: "receive order.created", Kind: trace.KindConsumer,
		Attrs: map[string]string{ledgerOpTypeKey: "receive", ledgerMessageIDKey: msg, ledgerDestinationKey: queue}}
}

// proc is a PROCESS span whose delivery left the queue (outcome "done").
func proc(id, parent, msg, queue string) *trace.Span {
	return procOutcome(id, parent, msg, queue, "done")
}

// procOutcome is a PROCESS span with an explicit test.ledger.outcome; "" omits the key.
func procOutcome(id, parent, msg, queue, outcome string) *trace.Span {
	attrs := map[string]string{ledgerOpTypeKey: "process", ledgerMessageIDKey: msg, ledgerDestinationKey: queue}
	if outcome != "" {
		attrs[ledgerOutcomeKey] = outcome
	}
	return &trace.Span{ID: id, ParentID: parent, Name: "process order.created", Kind: trace.KindConsumer, Attrs: attrs}
}

func forest(spans ...*trace.Span) *trace.Trace {
	return &trace.Trace{Spans: spans}
}

func TestLedgerOpen(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		tr   *trace.Trace
		want []string
	}{
		{
			name: "closed healthy flow fanned out to two queues",
			tr: forest(
				pub("p1", "", "m1"),
				route("r1", "p1", "m1", "shipping,billing"),
				recv("c1", "p1", "m1", "shipping"), proc("x1", "c1", "m1", "shipping"),
				recv("c2", "p1", "m1", "billing"), proc("x2", "c2", "m1", "billing"),
			),
		},
		{
			name: "publish without route",
			tr:   forest(pub("p1", "", "m1")),
			want: []string{`message m1 (publish span p1 "publish order.created") has no route span`},
		},
		{
			name: "route lists a queue with no process span",
			tr: forest(
				pub("p1", "", "m1"),
				route("r1", "p1", "m1", "shipping,billing"),
				recv("c1", "p1", "m1", "billing"), proc("x1", "c1", "m1", "billing"),
			),
			want: []string{`message m1 routed to "shipping" has no process span`},
		},
		{
			name: "redelivery: two process spans for one routed queue is closed",
			tr: forest(
				pub("p1", "", "m1"),
				route("r1", "p1", "m1", "shipping"),
				recv("c1", "p1", "m1", "shipping"), proc("x1", "c1", "m1", "shipping"),
				recv("c2", "p1", "m1", "shipping"), proc("x2", "c2", "m1", "shipping"),
			),
		},
		{
			// Gate-review reproducer: Nack(requeue=true) ends the PROCESS span, but the
			// message is back on the queue; the obligation must stay open.
			name: "requeued-only process leaves the routed queue open",
			tr: forest(
				pub("p1", "", "m1"),
				route("r1", "p1", "m1", "shipping"),
				recv("c1", "p1", "m1", "shipping"), procOutcome("x1", "c1", "m1", "shipping", "requeued"),
			),
			want: []string{`message m1 routed to "shipping" was requeued and not yet processed`},
		},
		{
			name: "requeued twice, never done, stays open once per queue",
			tr: forest(
				pub("p1", "", "m1"),
				route("r1", "p1", "m1", "shipping,billing"),
				recv("c1", "p1", "m1", "shipping"), procOutcome("x1", "c1", "m1", "shipping", "requeued"),
				recv("c2", "p1", "m1", "shipping"), procOutcome("x2", "c2", "m1", "shipping", "requeued"),
				recv("c3", "p1", "m1", "billing"), proc("x3", "c3", "m1", "billing"),
			),
			want: []string{`message m1 routed to "shipping" was requeued and not yet processed`},
		},
		{
			name: "requeued then done is closed",
			tr: forest(
				pub("p1", "", "m1"),
				route("r1", "p1", "m1", "shipping"),
				recv("c1", "p1", "m1", "shipping"), procOutcome("x1", "c1", "m1", "shipping", "requeued"),
				recv("c2", "p1", "m1", "shipping"), proc("x2", "c2", "m1", "shipping"),
			),
		},
		{
			name: "requeued on another queue does not discharge this queue",
			tr: forest(
				pub("p1", "", "m1"),
				route("r1", "p1", "m1", "shipping,billing"),
				recv("c1", "p1", "m1", "shipping"), proc("x1", "c1", "m1", "shipping"),
				recv("c2", "p1", "m1", "billing"), procOutcome("x2", "c2", "m1", "billing", "requeued"),
			),
			want: []string{`message m1 routed to "billing" was requeued and not yet processed`},
		},
		{
			name: "receive without process child",
			tr: forest(
				pub("p1", "", "m1"),
				route("r1", "p1", "m1", "shipping"),
				recv("c1", "p1", "m1", "shipping"), proc("x1", "c1", "m1", "shipping"),
				recv("c2", "p1", "m1", "shipping"),
			),
			want: []string{`receive span c2 "receive order.created" (message m1, queue "shipping") has no process child`},
		},
		{
			name: "process for the queue but not a child of this receive leaves the receive open",
			tr: forest(
				pub("p1", "", "m1"),
				route("r1", "p1", "m1", "shipping"),
				recv("c1", "p1", "m1", "shipping"),
				proc("x1", "elsewhere", "m1", "shipping"),
			),
			want: []string{
				`receive span c1 "receive order.created" (message m1, queue "shipping") has no process child`,
				`process span x1 "process order.created" (message m1, queue "shipping") has no receive parent`,
			},
		},
		{
			// Gate-review reproducer: rule (c) needs a PROCESS child carrying the same
			// message id and destination as its receive, not just any PROCESS child.
			// Routes cover every consumed pair so rule (d) stays silent; the (m6, a)
			// route obligation is genuinely open too (rule b).
			name: "process child for another message and queue leaves the receive open",
			tr: forest(route("r6", "", "m6", "a"), route("rO", "", "OTHER", "b"),
				recv("c6", "", "m6", "a"), proc("x6", "c6", "OTHER", "b")),
			want: []string{
				`message m6 routed to "a" has no process span`,
				`receive span c6 "receive order.created" (message m6, queue "a") has no process child`,
				`process span x6 "process order.created" (message OTHER, queue "b") has no receive parent`,
			},
		},
		{
			name: "process child for the same message on another queue leaves the receive open",
			tr:   forest(route("r6", "", "m6", "a,b"), recv("c6", "", "m6", "a"), proc("x6", "c6", "m6", "b")),
			want: []string{
				`message m6 routed to "a" has no process span`,
				`receive span c6 "receive order.created" (message m6, queue "a") has no process child`,
				`process span x6 "process order.created" (message m6, queue "b") has no receive parent`,
			},
		},
		{
			name: "process child for another message on the same queue leaves the receive open",
			tr: forest(route("r6", "", "m6", "a"), route("rO", "", "OTHER", "a"),
				recv("c6", "", "m6", "a"), proc("x6", "c6", "OTHER", "a")),
			want: []string{
				`message m6 routed to "a" has no process span`,
				`receive span c6 "receive order.created" (message m6, queue "a") has no process child`,
				`process span x6 "process order.created" (message OTHER, queue "a") has no receive parent`,
			},
		},
		{
			// Rule (e): a PROCESS span needs a RECEIVE parent carrying its message id and
			// destination; otherwise a route plus a lone "done" process closes green.
			name: "process with no parent has no receive parent",
			tr:   forest(pub("p1", "", "m1"), route("r1", "p1", "m1", "shipping"), proc("x1", "", "m1", "shipping")),
			want: []string{`process span x1 "process order.created" (message m1, queue "shipping") has no receive parent`},
		},
		{
			name: "process whose parent is not a receive span has no receive parent",
			tr:   forest(pub("p1", "", "m1"), route("r1", "p1", "m1", "shipping"), proc("x1", "p1", "m1", "shipping")),
			want: []string{`process span x1 "process order.created" (message m1, queue "shipping") has no receive parent`},
		},
		{
			name: "receive parent for another message does not count",
			tr: forest(route("r1", "", "m1", "shipping"), route("rO", "", "OTHER", "shipping"),
				recv("c1", "", "OTHER", "shipping"), proc("x1", "c1", "m1", "shipping")),
			want: []string{
				`message OTHER routed to "shipping" has no process span`,
				`receive span c1 "receive order.created" (message OTHER, queue "shipping") has no process child`,
				`process span x1 "process order.created" (message m1, queue "shipping") has no receive parent`,
			},
		},
		{
			name: "receive parent on another queue does not count",
			tr: forest(route("r1", "", "m1", "shipping,billing"),
				recv("c1", "", "m1", "billing"), proc("x1", "c1", "m1", "shipping")),
			want: []string{
				`message m1 routed to "billing" has no process span`,
				`receive span c1 "receive order.created" (message m1, queue "billing") has no process child`,
				`process span x1 "process order.created" (message m1, queue "shipping") has no receive parent`,
			},
		},
		{
			name: "empty routed list is closed",
			tr:   forest(pub("p1", "", "m1"), route("r1", "p1", "m1", "")),
		},
		{
			// Blank entries are a contract violation (TestLedgerContractViolations);
			// whitespace around a named entry is trimmed.
			name: "whitespace around routed entries is trimmed",
			tr: forest(pub("p1", "", "m1"), route("r1", "p1", "m1", " shipping, billing "),
				recv("c1", "p1", "m1", "shipping"), proc("x1", "c1", "m1", "shipping"),
				recv("c2", "p1", "m1", "billing"), proc("x2", "c2", "m1", "billing")),
		},
		{
			name: "route whose publish is in another run (absent) is fine once processed",
			tr: forest(
				route("r1", "absent", "m9", "shipping"),
				recv("c1", "absent", "m9", "shipping"), proc("x1", "c1", "m9", "shipping"),
			),
		},
		{
			name: "route is recognised by the broker-neutral test.ledger.consumers key",
			tr: forest(pub("p1", "", "m1"),
				&trace.Span{ID: "r1", ParentID: "p1", Name: "route order.created", Kind: trace.KindInternal,
					Attrs: map[string]string{"messaging.message.id": "m1", "test.ledger.consumers": "shipping"}}),
			want: []string{`message m1 routed to "shipping" has no process span`},
		},
		{
			// A span is checked for every role it holds: a PRODUCER-kind span that also
			// carries test.ledger.consumers is a PUBLISH and a ROUTE, and its ROUTE
			// obligation (rule b) still stands.
			name: "producer-kind span carrying consumers does not close its own route obligation",
			tr: forest(&trace.Span{ID: "p1", Name: "publish order.created", Kind: trace.KindProducer,
				Attrs: map[string]string{ledgerMessageIDKey: "m1", ledgerConsumersKey: "shipping"}}),
			want: []string{`message m1 routed to "shipping" has no process span`},
		},
		{
			name: "producer-kind receive span without a process child is open",
			tr: forest(&trace.Span{ID: "c1", Name: "receive order.created", Kind: trace.KindProducer,
				Attrs: map[string]string{ledgerOpTypeKey: "receive", ledgerMessageIDKey: "m1", ledgerDestinationKey: "shipping"}},
				route("r1", "c1", "m1", "shipping")),
			want: []string{
				`receive span c1 "receive order.created" (message m1, queue "shipping") has no process child`,
				`message m1 routed to "shipping" has no process span`,
			},
		},
		{
			// Review reproducer: the witness and the publisher export independently, so
			// the consumer side can arrive before the PUBLISH and ROUTE. With no route
			// yet, nothing else is open, and the ledger must not close.
			name: "receive and requeued process with no route yet is open",
			tr: forest(recv("c1", "", "m1", "shipping"), procOutcome("x1", "c1", "m1", "shipping", "requeued"),
				recv("c2", "", "m1", "shipping")),
			want: []string{
				`message m1 consumed from "shipping" has no route listing that destination`,
				`receive span c2 "receive order.created" (message m1, queue "shipping") has no process child`,
			},
		},
		{
			name: "receive and done process with no route yet is open",
			tr:   forest(recv("c1", "", "m1", "shipping"), proc("x1", "c1", "m1", "shipping")),
			want: []string{`message m1 consumed from "shipping" has no route listing that destination`},
		},
		{
			name: "receive and done process close once the route listing the queue arrives",
			tr:   forest(recv("c1", "", "m1", "shipping"), proc("x1", "c1", "m1", "shipping"), route("r1", "", "m1", "shipping")),
		},
		{
			name: "route not listing the consumed queue leaves it open",
			tr: forest(recv("c1", "", "m1", "shipping"), proc("x1", "c1", "m1", "shipping"),
				route("r1", "", "m1", "billing"), recv("c2", "", "m1", "billing"), proc("x2", "c2", "m1", "billing")),
			want: []string{`message m1 consumed from "shipping" has no route listing that destination`},
		},
		{
			name: "process span alone with no route is open",
			tr:   forest(proc("x1", "elsewhere", "m1", "shipping")),
			want: []string{
				`message m1 consumed from "shipping" has no route listing that destination`,
				`process span x1 "process order.created" (message m1, queue "shipping") has no receive parent`,
			},
		},
		{
			name: "no messaging spans at all is closed",
			tr:   forest(&trace.Span{ID: "a", Name: "POST /orders", Kind: trace.KindServer, Attrs: map[string]string{}}),
		},
		{
			name: "several open items keep forest order",
			tr: forest(
				pub("p1", "", "m1"),
				pub("p2", "", "m2"),
				route("r2", "p2", "m2", "shipping"),
				recv("c2", "p2", "m2", "shipping"),
			),
			want: []string{
				`message m1 (publish span p1 "publish order.created") has no route span`,
				`message m2 routed to "shipping" has no process span`,
				`receive span c2 "receive order.created" (message m2, queue "shipping") has no process child`,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := ledgerOpen(tt.tr)
			if !slices.Equal(got, tt.want) {
				t.Fatalf("ledgerOpen:\n got  %q\n want %q", got, tt.want)
			}
		})
	}
}

func TestLedgerContractViolations(t *testing.T) {
	t.Parallel()
	bare := func(id, name string, kind string, attrs map[string]string) *trace.Span {
		return &trace.Span{ID: id, Name: name, Kind: kind, Attrs: attrs}
	}
	tests := []struct {
		name string
		tr   *trace.Trace
		want []string
	}{
		{
			name: "fully instrumented flow has no violations",
			tr:   closedFlowForest(),
		},
		{
			name: "non-messaging spans are not ledger spans",
			tr:   forest(bare("a", "POST /orders", trace.KindServer, map[string]string{})),
		},
		{
			name: "producer without a message id",
			tr:   forest(bare("h1", "publish order.created", trace.KindProducer, map[string]string{})),
			want: []string{`producer span h1 "publish order.created" has no messaging.message.id`},
		},
		{
			name: "route without a message id",
			tr:   forest(route("r1", "p1", "", "shipping")),
			want: []string{`route span r1 "route order.created" has no messaging.message.id`},
		},
		{
			name: "receive without a message id",
			tr:   forest(recv("c1", "p1", "", "shipping")),
			want: []string{`receive span c1 "receive order.created" has no messaging.message.id`},
		},
		{
			name: "process without a destination",
			tr:   forest(proc("x1", "c1", "m1", "")),
			want: []string{`process span x1 "process order.created" has no messaging.destination.name`},
		},
		{
			name: "one span holding both publish and route roles is a violation",
			tr: forest(bare("p1", "publish order.created", trace.KindProducer,
				map[string]string{ledgerMessageIDKey: "m1", ledgerConsumersKey: "shipping"})),
			want: []string{`publish span p1 "publish order.created" holds several ledger roles (publish, route); each of publish, route, receive and process must be its own span`},
		},
		{
			// Gate-review reproducer: a PROCESS span that also carries consumers would
			// route m2 and witness its own processing, with no broker witness involved.
			name: "one span holding both process and route roles is a violation",
			tr: forest(pub("p2", "", "m2"), bare("x2", "process order.created", trace.KindConsumer,
				map[string]string{ledgerOpTypeKey: "process", ledgerMessageIDKey: "m2", ledgerDestinationKey: "orders", ledgerConsumersKey: "orders", ledgerOutcomeKey: "done"})),
			want: []string{`route span x2 "process order.created" holds several ledger roles (route, process); each of publish, route, receive and process must be its own span`},
		},
		{
			name: "one span holding both receive and route roles is a violation",
			tr: forest(bare("c2", "receive order.created", trace.KindConsumer,
				map[string]string{ledgerOpTypeKey: "receive", ledgerMessageIDKey: "m2", ledgerDestinationKey: "orders", ledgerConsumersKey: ""})),
			want: []string{`route span c2 "receive order.created" holds several ledger roles (route, receive); each of publish, route, receive and process must be its own span`},
		},
		{
			// Gate-review reproducer: a PRODUCER-kind process span beside a route listing
			// its destination would publish m1 and witness its own processing.
			name: "one span holding both publish and process roles is a violation",
			tr: forest(bare("p1", "publish order.created", trace.KindProducer,
				map[string]string{ledgerOpTypeKey: "process", ledgerMessageIDKey: "m1", ledgerDestinationKey: "a", ledgerOutcomeKey: "done"}),
				route("r1", "p1", "m1", "a")),
			want: []string{`publish span p1 "publish order.created" holds several ledger roles (publish, process); each of publish, route, receive and process must be its own span`},
		},
		{
			// A case-sensitive compare would make "Receive" neither obligation nor
			// violation: the span would silently drop out of the ledger.
			name: "operation type differing from receive only in case is a violation",
			tr: forest(bare("c1", "receive order.created", trace.KindConsumer,
				map[string]string{ledgerOpTypeKey: "Receive", ledgerMessageIDKey: "m1", ledgerDestinationKey: "a"})),
			want: []string{`receive span c1 "receive order.created" has messaging.operation.type "Receive"; ledger mode needs exactly "receive" or "process"`},
		},
		{
			name: "operation type process with surrounding space is a violation",
			tr: forest(bare("x1", "process order.created", trace.KindConsumer,
				map[string]string{ledgerOpTypeKey: " process ", ledgerMessageIDKey: "m1", ledgerDestinationKey: "a"})),
			want: []string{`process span x1 "process order.created" has messaging.operation.type " process "; ledger mode needs exactly "receive" or "process"`},
		},
		{
			name: "other operation types are not ledger roles",
			tr:   forest(bare("s1", "send order.created", trace.KindInternal, map[string]string{ledgerOpTypeKey: "send"})),
		},
		{
			// Gate-review reproducer: only the empty string means "no destinations".
			name: "consumers list of only blanks is a violation, not an empty list",
			tr:   forest(pub("p1", "", "m1"), route("r1", "p1", "m1", " , ,")),
			want: []string{`route span r1 "route order.created" has a blank entry in test.ledger.consumers " , ,"; list destinations separated by commas, or use "" for none`},
		},
		{
			name: "consumers list with an empty middle entry is a violation",
			tr:   forest(pub("p1", "", "m1"), route("r1", "p1", "m1", "a,,b")),
			want: []string{`route span r1 "route order.created" has a blank entry in test.ledger.consumers "a,,b"; list destinations separated by commas, or use "" for none`},
		},
		{
			name: "consumers list with a trailing comma is a violation",
			tr:   forest(pub("p1", "", "m1"), route("r1", "p1", "m1", "a,")),
			want: []string{`route span r1 "route order.created" has a blank entry in test.ledger.consumers "a,"; list destinations separated by commas, or use "" for none`},
		},
		{
			name: "empty consumers list is legal",
			tr:   forest(pub("p1", "", "m1"), route("r1", "p1", "m1", "")),
		},
		{
			name: "whitespace after a comma in the consumers list is legal",
			tr:   forest(pub("p1", "", "m1"), route("r1", "p1", "m1", "a, b")),
		},
		{
			name: "producer-kind receive span without a destination is checked as a receive",
			tr: forest(bare("c1", "receive order.created", trace.KindProducer,
				map[string]string{ledgerOpTypeKey: "receive", ledgerMessageIDKey: "m1"})),
			want: []string{
				`receive span c1 "receive order.created" has no messaging.destination.name`,
				`publish span c1 "receive order.created" holds several ledger roles (publish, receive); each of publish, route, receive and process must be its own span`,
			},
		},
		{
			name: "one span holding both publish and receive roles is a violation",
			tr: forest(bare("c1", "receive order.created", trace.KindProducer,
				map[string]string{ledgerOpTypeKey: "receive", ledgerMessageIDKey: "m1", ledgerDestinationKey: "a"})),
			want: []string{`publish span c1 "receive order.created" holds several ledger roles (publish, receive); each of publish, route, receive and process must be its own span`},
		},
		{
			name: "two publishes with one message id is a violation naming both spans",
			tr: forest(pub("p1", "", "m1"), pub("p2", "", "m1"), route("r1", "p1", "m1", ""),
				pub("p3", "", "m1")),
			want: []string{
				`producer span p2 "publish order.created" repeats messaging.message.id m1 of producer span p1; each publish needs its own id`,
				`producer span p3 "publish order.created" repeats messaging.message.id m1 of producer span p1; each publish needs its own id`,
			},
		},
		{
			name: "redelivery: several receive/process spans sharing one message id is legal",
			tr: forest(pub("p1", "", "m1"), route("r1", "p1", "m1", "shipping"),
				recv("c1", "p1", "m1", "shipping"), proc("x1", "c1", "m1", "shipping"),
				recv("c2", "p1", "m1", "shipping"), proc("x2", "c2", "m1", "shipping")),
		},
		{
			name: "multi-root forest: publishes in two traces with distinct ids is legal",
			tr: &trace.Trace{
				Roots: []*trace.Span{{ID: "p1"}, {ID: "p2"}},
				Spans: []*trace.Span{pub("p1", "", "m1"), route("r1", "p1", "m1", ""), pub("p2", "", "m2"), route("r2", "p2", "m2", "")},
			},
		},
		{
			name: "process with outcome requeued is legal",
			tr:   forest(procOutcome("x1", "c1", "m1", "shipping", "requeued")),
		},
		{
			name: "process without an outcome",
			tr:   forest(procOutcome("x1", "c1", "m1", "shipping", "")),
			want: []string{`process span x1 "process order.created" has no test.ledger.outcome`},
		},
		{
			name: "process with outcome in the wrong case",
			tr:   forest(procOutcome("x1", "c1", "m1", "shipping", "Done")),
			want: []string{`process span x1 "process order.created" has test.ledger.outcome "Done"; ledger mode needs "done" or "requeued"`},
		},
		{
			name: "process with an unknown outcome",
			tr:   forest(procOutcome("x1", "c1", "m1", "shipping", "ack")),
			want: []string{`process span x1 "process order.created" has test.ledger.outcome "ack"; ledger mode needs "done" or "requeued"`},
		},
		{
			name: "outcome on a receive span is not checked",
			tr: forest(&trace.Span{ID: "c1", Name: "receive order.created", Kind: trace.KindConsumer,
				Attrs: map[string]string{ledgerOpTypeKey: "receive", ledgerMessageIDKey: "m1", ledgerDestinationKey: "a", ledgerOutcomeKey: "ack"}}),
		},
		{
			name: "receive missing both attributes names each, in forest order",
			tr: forest(
				bare("c1", "receive order.created", trace.KindConsumer, map[string]string{ledgerOpTypeKey: "receive"}),
				bare("h1", "publish order.created", trace.KindProducer, map[string]string{}),
			),
			want: []string{
				`receive span c1 "receive order.created" has no messaging.message.id`,
				`receive span c1 "receive order.created" has no messaging.destination.name`,
				`producer span h1 "publish order.created" has no messaging.message.id`,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := ledgerContractViolations(tt.tr)
			if !slices.Equal(got, tt.want) {
				t.Fatalf("ledgerContractViolations:\n got  %q\n want %q", got, tt.want)
			}
		})
	}
}

func closedFlowForest() *trace.Trace {
	return forest(pub("p1", "", "m1"), route("r1", "p1", "m1", "shipping"),
		recv("c1", "p1", "m1", "shipping"), proc("x1", "c1", "m1", "shipping"))
}
