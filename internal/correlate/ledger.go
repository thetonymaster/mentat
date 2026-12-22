package correlate

import (
	"fmt"
	"slices"
	"strings"

	"github.com/thetonymaster/mentat/internal/trace"
)

// Span attribute keys read by completeness mode "ledger" (obligation-ledger span
// contract). The correlator reads span attributes only — it has no broker dependency.
// ledgerConsumersKey is broker-neutral and lives in Mentat's test.* namespace beside
// test.run.id and test.span.count: a comma-separated list of the consumer
// destinations a message was routed to, each matched against a PROCESS span's
// messaging.destination.name. ledgerOutcomeKey, in the same namespace, says whether a
// PROCESS span's delivery left the queue ("done") or went back on it ("requeued").
const (
	ledgerMessageIDKey   = "messaging.message.id"
	ledgerDestinationKey = "messaging.destination.name"
	ledgerOpTypeKey      = "messaging.operation.type"
	ledgerConsumersKey   = "test.ledger.consumers"
	ledgerOutcomeKey     = "test.ledger.outcome"
)

// ledgerOpenItemCap bounds how many open items a deadline error lists; the error
// always names the total count.
const ledgerOpenItemCap = 10

// ledgerOpen returns one description per open obligation in the merged forest of a
// run, in forest order; an empty result means the ledger is closed. The ledger is
// closed when:
//
//	a. every PUBLISH (PRODUCER span with messaging.message.id) has a ROUTE span with
//	   the same message id;
//	b. for every ROUTE span and every consumer destination q in its
//	   test.ledger.consumers list, some PROCESS span carries the same message id,
//	   messaging.destination.name = q and test.ledger.outcome "done" (redelivery may
//	   produce several; that is fine). A "requeued" PROCESS put the message back on
//	   the queue (e.g. Nack with requeue) and discharges nothing;
//	c. every RECEIVE span has a PROCESS child carrying the same message id and
//	   messaging.destination.name, whatever its outcome;
//	d. every RECEIVE and PROCESS span's (message id, messaging.destination.name) is
//	   listed by a ROUTE span with that message id. The witness and the publisher
//	   export independently, so the consumer side can arrive first; without (d) a
//	   forest holding only a receive and its "requeued" process would close while the
//	   message is still queued. One open item per (message id, destination);
//	e. every PROCESS span has a RECEIVE parent carrying the same message id and
//	   messaging.destination.name. Without (e) a route plus a lone "done" process
//	   closes with no delivery witnessed. A receive exported in a later round closes it.
//
// A ROUTE span is any span carrying the test.ledger.consumers key (only the broker
// witness emits it). A ROUTE whose PUBLISH is absent from this run is
// still checked by (b) and needs no PUBLISH. ledgerOpen assumes the forest passed
// ledgerContractViolations; spans lacking the contract's attributes are not
// obligations here (Resolve has already refused them).
func ledgerOpen(m *trace.Trace) []string {
	routed := map[string]bool{}       // message ids with a ROUTE span
	routedTo := map[[2]string]bool{}  // (message id, queue) listed by some ROUTE span
	processed := map[[2]string]bool{} // (message id, queue) with a "done" PROCESS span
	requeued := map[[2]string]bool{}  // (message id, queue) with a "requeued" PROCESS span
	// (parent span id, message id, queue) of every PROCESS span: rule (c) needs a
	// child carrying its receive's message id and destination, not any child.
	processChild := map[[3]string]bool{}
	// (span id, message id, queue) of every RECEIVE span: rule (e) needs a parent
	// carrying its process's message id and destination, not any parent.
	receiveParent := map[[3]string]bool{}
	for _, s := range m.Spans {
		if s.Attrs[ledgerOpTypeKey] == "receive" {
			receiveParent[[3]string{s.ID, s.Attrs[ledgerMessageIDKey], s.Attrs[ledgerDestinationKey]}] = true
		}
		if _, ok := s.Attrs[ledgerConsumersKey]; ok && s.Attrs[ledgerMessageIDKey] != "" {
			routed[s.Attrs[ledgerMessageIDKey]] = true
			for _, q := range routedQueues(s) {
				routedTo[[2]string{s.Attrs[ledgerMessageIDKey], q}] = true
			}
		}
		if s.Attrs[ledgerOpTypeKey] == "process" {
			msg, q := s.Attrs[ledgerMessageIDKey], s.Attrs[ledgerDestinationKey]
			if s.Attrs[ledgerOutcomeKey] == "done" {
				processed[[2]string{msg, q}] = true
			} else {
				requeued[[2]string{msg, q}] = true
			}
			processChild[[3]string{s.ParentID, msg, q}] = true
		}
	}

	var open []string
	unrouted := map[[2]string]bool{} // (message id, queue) already reported by rule (d)
	for _, s := range m.Spans {
		// ledgerContractViolations has refused any span holding more than one role.
		msg := s.Attrs[ledgerMessageIDKey]
		if op := s.Attrs[ledgerOpTypeKey]; op == "receive" || op == "process" {
			if key := [2]string{msg, s.Attrs[ledgerDestinationKey]}; !routedTo[key] && !unrouted[key] {
				unrouted[key] = true
				open = append(open, fmt.Sprintf("message %s consumed from %q has no route listing that destination", msg, key[1]))
			}
		}
		if s.Kind == trace.KindProducer && msg != "" && !routed[msg] {
			open = append(open, fmt.Sprintf("message %s (publish span %s %q) has no route span", msg, s.ID, s.Name))
		}
		if isRoute(s) && msg != "" {
			for _, q := range routedQueues(s) {
				switch key := [2]string{msg, q}; {
				case processed[key]:
				case requeued[key]:
					open = append(open, fmt.Sprintf("message %s routed to %q was requeued and not yet processed", msg, q))
				default:
					open = append(open, fmt.Sprintf("message %s routed to %q has no process span", msg, q))
				}
			}
		}
		if s.Attrs[ledgerOpTypeKey] == "receive" && !processChild[[3]string{s.ID, msg, s.Attrs[ledgerDestinationKey]}] {
			open = append(open, fmt.Sprintf("receive span %s %q (message %s, queue %q) has no process child", s.ID, s.Name, msg, s.Attrs[ledgerDestinationKey]))
		}
		if dest := s.Attrs[ledgerDestinationKey]; s.Attrs[ledgerOpTypeKey] == "process" && !receiveParent[[3]string{s.ParentID, msg, dest}] {
			open = append(open, fmt.Sprintf("process span %s %q (message %s, queue %q) has no receive parent", s.ID, s.Name, msg, dest))
		}
	}
	return open
}

func isRoute(s *trace.Span) bool {
	_, ok := s.Attrs[ledgerConsumersKey]
	return ok
}

// routedQueues returns a ROUTE span's consumer destinations; the empty string is an
// empty list. Blank entries in a non-empty list are refused by
// ledgerContractViolations before ledgerOpen runs.
func routedQueues(s *trace.Span) []string {
	raw := s.Attrs[ledgerConsumersKey]
	if raw == "" {
		return nil
	}
	return splitConsumers(raw)
}

// splitConsumers splits a comma-separated test.ledger.consumers value, trimming
// whitespace around each entry ("a, b" is legal); a blank entry stays "".
func splitConsumers(raw string) []string {
	out := strings.Split(raw, ",")
	for i, q := range out {
		out[i] = strings.TrimSpace(q)
	}
	return out
}

// ledgerOpenSummary renders open items for the deadline error: the first
// ledgerOpenItemCap items, then "(+N more)".
func ledgerOpenSummary(open []string) string {
	if len(open) <= ledgerOpenItemCap {
		return strings.Join(open, "; ")
	}
	return fmt.Sprintf("%s; (+%d more)", strings.Join(open[:ledgerOpenItemCap], "; "), len(open)-ledgerOpenItemCap)
}

// ledgerContractViolations returns one description per ledger span that breaks the
// span contract, in forest order; an empty result means every ledger span carries
// the attributes the ledger rule needs. A violation is structural, not a matter of
// time: a span's attributes are fixed when it is exported, so waiting cannot repair
// it, and ignoring it would let an un-instrumented SUT conclude on the stability
// gate alone. The ledger spans are:
//
//   - PRODUCER spans, which must carry messaging.message.id;
//   - ROUTE spans (carrying test.ledger.consumers), which must carry
//     messaging.message.id;
//   - RECEIVE and PROCESS spans (messaging.operation.type receive/process), which
//     must carry messaging.message.id and messaging.destination.name; a PROCESS
//     span must also carry test.ledger.outcome, exactly "done" (the delivery left
//     the queue: acked, dead-lettered, or forwarded by a new publish with its own
//     obligations) or "requeued" (it is back on the queue).
//
// Further rules: each span holds at most one ledger role (publish, route, receive,
// process); no two PRODUCER spans share a message id; and an operation type that is
// "receive" or "process" only up to case or surrounding space is refused.
//
//revive:disable:max-control-nesting baseline 2026-12-21: nesting deeper than 3; flatten, then delete this and the enable below
func ledgerContractViolations(m *trace.Trace) []string {
	var out []string
	missing := func(s *trace.Span, role string, keys ...string) {
		for _, k := range keys {
			if s.Attrs[k] == "" {
				out = append(out, fmt.Sprintf("%s span %s %q has no %s", role, s.ID, s.Name, k))
			}
		}
	}
	// publishedBy maps a message id to the first PUBLISH span carrying it. The
	// contract makes the id unique per publish (a retry is a new publish with a new
	// id); two publishes sharing one would share one ROUTE and PROCESS, so the second
	// could still be queued when the ledger closes. Redelivery repeats an id on
	// RECEIVE/PROCESS spans only, and stays legal.
	publishedBy := map[string]string{}
	for _, s := range m.Spans {
		if s.Kind == trace.KindProducer {
			missing(s, "producer", ledgerMessageIDKey)
			if msg := s.Attrs[ledgerMessageIDKey]; msg != "" {
				if first, dup := publishedBy[msg]; dup {
					out = append(out, fmt.Sprintf("producer span %s %q repeats %s %s of producer span %s; each publish needs its own id", s.ID, s.Name, ledgerMessageIDKey, msg, first))
				} else {
					publishedBy[msg] = s.ID
				}
			}
		}
		if isRoute(s) {
			missing(s, "route", ledgerMessageIDKey)
			// Only the empty string means "no destinations"; a blank entry in a
			// non-empty list is a malformed witness, never silently dropped.
			if raw := s.Attrs[ledgerConsumersKey]; raw != "" && slices.Contains(splitConsumers(raw), "") {
				out = append(out, fmt.Sprintf("route span %s %q has a blank entry in %s %q; list destinations separated by commas, or use \"\" for none", s.ID, s.Name, ledgerConsumersKey, raw))
			}
		}
		if op := s.Attrs[ledgerOpTypeKey]; op == "receive" || op == "process" {
			missing(s, op, ledgerMessageIDKey, ledgerDestinationKey)
			if op == "process" {
				missing(s, op, ledgerOutcomeKey)
				if o := s.Attrs[ledgerOutcomeKey]; o != "" && o != "done" && o != "requeued" {
					out = append(out, fmt.Sprintf("process span %s %q has %s %q; ledger mode needs \"done\" or \"requeued\"", s.ID, s.Name, ledgerOutcomeKey, o))
				}
			}
		} else if norm := strings.ToLower(strings.TrimSpace(op)); norm == "receive" || norm == "process" {
			// A near-miss spelling would otherwise drop the span out of the ledger.
			out = append(out, fmt.Sprintf("%s span %s %q has %s %q; ledger mode needs exactly \"receive\" or \"process\"", norm, s.ID, s.Name, ledgerOpTypeKey, op))
		}
		// One role per span. A span holding two roles witnesses its own obligation
		// (a publish that routes or processes itself, a delivery that routes itself),
		// so no separate party witnessed that step and the ledger could close green
		// with nothing consumed.
		if roles := ledgerRoles(s); len(roles) > 1 {
			out = append(out, fmt.Sprintf("%s span %s %q holds several ledger roles (%s); each of publish, route, receive and process must be its own span", roles[0], s.ID, s.Name, strings.Join(roles, ", ")))
		}
	}
	return out
}

//revive:enable:max-control-nesting

// ledgerRoles lists the ledger roles a span holds, in the fixed order publish,
// route, receive, process.
func ledgerRoles(s *trace.Span) []string {
	var roles []string
	if s.Kind == trace.KindProducer {
		roles = append(roles, "publish")
	}
	if isRoute(s) {
		roles = append(roles, "route")
	}
	if op := s.Attrs[ledgerOpTypeKey]; op == "receive" || op == "process" {
		roles = append(roles, op)
	}
	return roles
}
