# 016 — message ledger completeness

**Status:** implemented on branch `016-message-ledger`, 2026-12-17. The normative
contract is [`contracts/ledger-contract.md`](contracts/ledger-contract.md).

## Problem

Request-scoped targets resolve in settle mode: Mentat judges the trace a fixed window
after the HTTP response. For an event-driven system the response (202) means nothing
has happened yet, and any work that finishes after the window is invisible. An
absence assertion then passes over a partial trace.

Measured on `tracelab/eventflow` (RabbitMQ) with the defect `late_ship_unpaid`
(shipping reacts to the reservation instead of the payment and ships 12s later):

| Setup | `@declined` ("shipping is never called") |
| --- | --- |
| settle 5s | passed: false green |
| settle 15s, shipping idle | failed: correct |
| settle 5s + a `receive` span at message pickup, shipping idle | failed: correct |
| settle 5s + `receive` span, full suite at concurrency 8 | passed in 3 of 4 runs: the message waited in shipping's queue and had no span yet |

Nothing emitted by the application can describe a message still waiting in a queue,
and a time window only moves the blind spot. Suites also run in parallel, so a
broker-wide "queues are empty" check does not work: other runs keep it busy, and it
cannot tell whose message is pending.

## Decision

Make the broker report what is owed, per message, into the run's own trace, and judge
the run only when every obligation is settled. Each run is closed independently by
its `test.run.id`, so parallel runs do not interact.

- **D1. The rule reads spans only.** The correlator gains no broker dependency;
  invariant 1 (comparators consume Evidence) and the seam layout are unchanged.
- **D2. A witness, not the application, declares the obligations.** An application
  that misroutes a message would also misreport it; the defect class this feature
  targets is exactly such a misrouting.
- **D3. The witness never drops a destination for having no consumer.** An earlier
  prototype did; a consumer restarting at the wrong moment would then have its work
  removed from the ledger, which is a false green. Only declared sinks are omitted.
- **D4. Malformed messaging spans are an immediate error.** Ignoring them would let an
  uninstrumented system pass on the stability gate alone.
- **D5. The route attribute is `test.ledger.consumers`**, in Mentat's `test.`
  namespace next to `test.run.id` and `test.span.count`, not a RabbitMQ name: it is a
  contract application authors code against.
- **D6. A settle value with mode `ledger` is a load error**, not ignored.
- **D7. Numbered 016**, leaving 015 to CLI UX rather than renumbering the roadmap again.
- **D8. A PROCESS span says how the delivery ended** (`test.ledger.outcome`: `done`
  or `requeued`), and only `done` settles an item. Found in the fourth gate review: a
  consumer that requeues a message (or fails to settle it) still ends its PROCESS
  span, and nothing new is published, so the ledger closed while the message was
  back on the queue. Q chose a required attribute over documenting the gap. The
  same case exists on other brokers (an SQS visibility-timeout redelivery, an
  abandoned Service Bus message).
- **D9. A span holds one ledger role.** Three gate reviews in a row found a span
  holding two roles and settling its own obligation (publish+route,
  process+route, publish+process). Patching pairs left the next pairing open; the
  general rule closes all of them.

## Alternatives rejected (with evidence)

| Alternative | Why not |
| --- | --- |
| Longer settle window | Still bounded; every scenario pays it |
| Settle measured from the last span change | The flow goes quiet at ~1s; still misses a 12s shipment |
| Scenario-declared completion ("wait until span X") | Ends the wait sooner, weakening absence checks |
| `receive` span plus a pending-work gate | Measured: misses messages still queued (false green under load) |
| Broker queue-depth check | Broker-wide: does not work in parallel, cannot attribute a message to a run |
| Re-check after a horizon | Time decides the verdict; the horizon must outlast any backlog |

## Results (eventflow, live)

| Run | Result | Time |
| --- | --- | --- |
| Healthy suite, ledger mode, ×3 | 8/8 | 10–11s (settle 5s: 15s) |
| `late_ship_unpaid`, full suite at concurrency 8, ×3 | `@declined` failed every time | 85–120s |
| The 8 other injected defects | each caught for the same reason as in settle mode | 5–8s |

Behind a backlog the failure is either the real assertion (once shipping catches up)
or an error naming the open item (if the timeout comes first). Either way, no pass.

## Other brokers

The rule is broker-neutral; each broker needs a witness that emits ROUTE spans.

| Broker | Source of "who owes work" |
| --- | --- |
| RabbitMQ | firehose tracer, per message (reference witness) |
| Kafka | consumer groups subscribed to the topic (admin API), per record |
| Azure Event Hubs | consumer groups of the hub, plus declared active readers |
| Azure Service Bus | topic subscriptions and their filter rules |
| SQS | the destination queue itself; SNS: subscriptions and filter policies |

Batch consumers need span links so one PROCESS span can settle several messages; the
trace model has no links today (`internal/trace/trace.go`).
