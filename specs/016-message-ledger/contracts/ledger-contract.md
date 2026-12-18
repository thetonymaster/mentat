# Ledger contract (feature 016)

Normative source for completeness mode `ledger`. A run in this mode is judged only
when its **message ledger is closed** and the feature-002 stability gate holds. No
time window decides a pass; the poll timeout only turns an open ledger into an error.

## Spans the system under test emits

Every span carries `test.run.id` (and `test.scenario`) from baggage, as in any mode.

| Role | Recognised by | Required attributes |
| --- | --- | --- |
| PUBLISH | span kind PRODUCER | `messaging.message.id`, unique per publish (a retry is a new publish with a new id) |
| RECEIVE | `messaging.operation.type=receive` | `messaging.message.id`, `messaging.destination.name` (the queue or destination it was taken from); ends at once |
| PROCESS | `messaging.operation.type=process` | the same two, plus `test.ledger.outcome`: `done` when the delivery left the destination (acknowledged, dead-lettered, or forwarded as a new publish), `requeued` when it will be delivered again (returned to the queue, or a settle that failed); a child of its RECEIVE; ends only after the handler ran, the delivery was settled and every publish it made was confirmed |
| ROUTE | carries `test.ledger.consumers` | `messaging.message.id` of the PUBLISH it witnesses; `test.ledger.consumers` = comma-separated destinations that owe work for it (empty when none) |

ROUTE spans come from a **broker witness**, not from the application: something that
knows where the broker actually delivered the message. For RabbitMQ the reference
witness is `tracelab/eventflow` (`-service=witness`), which reads the firehose tracer.
A witness must not drop a destination because no consumer is attached at the moment;
only destinations explicitly declared as sinks may be omitted.

## The ledger rule

Over the merged forest of one run, the ledger is **closed** when:

1. every PUBLISH has a ROUTE with the same `messaging.message.id`;
2. for every ROUTE and every destination `d` in `test.ledger.consumers`, at least one
   PROCESS has the same `messaging.message.id`, `messaging.destination.name = d` and
   `test.ledger.outcome = done` (a `requeued` PROCESS does not settle it: the message
   is still owed; redelivery may add more PROCESS spans, which is fine);
3. every RECEIVE has a PROCESS child with the same `messaging.message.id` and
   `messaging.destination.name`;
4. every RECEIVE and PROCESS is covered by a ROUTE with the same
   `messaging.message.id` whose `test.ledger.consumers` lists its destination. The
   witness and the consumer export independently, so consumer spans can arrive
   first; without this rule a requeued delivery seen before its route would close
   the ledger with nothing owed;
5. every PROCESS has a RECEIVE parent with the same `messaging.message.id` and
   `messaging.destination.name`. Without this rule a ROUTE and a lone `done` PROCESS
   close the ledger with no delivery witnessed. A missing parent is an open item, not
   a malformed span: a RECEIVE exported in a later poll round closes it.

A run with no messaging spans has an empty, closed ledger: it concludes on the
stability gate alone.

## Errors

- **Malformed messaging span** (a PUBLISH, ROUTE, RECEIVE or PROCESS missing a required
  attribute): an immediate resolution error naming the run, the span and the missing
  attribute. Treating it as "no obligation" would make ledger mode weaker than settle
  mode without a word.
  Further malformed shapes:
  - **One ledger role per span.** A span is a PUBLISH, a ROUTE, a RECEIVE or a
    PROCESS, never two. Any pairing lets one span settle its own obligation (a
    publish-route witnesses its own routing; a publish-process or a process-route
    consumes what it claims was routed) with no broker or consumer involved. Error:
    `<first role> span <id> "<name>" holds several ledger roles (<roles>); each of
    publish, route, receive and process must be its own span`.
  - **Non-canonical operation type.** `messaging.operation.type` must be exactly
    `receive` or `process`; a different spelling of either (`"Receive"`,
    `" process "`) would silently drop the span from the ledger and is refused. Other
    operation types (`send`, `settle`, ...) are not ledger roles and are ignored.
  - **Blank consumer entry.** Only the empty string means "no destinations". A
    non-empty `test.ledger.consumers` with a blank entry (`" , ,"`, `"a,,b"`, `"a,"`)
    is malformed; whitespace around a named entry is trimmed (`"a, b"` is legal).
    Error: `route span <id> "<name>" has a blank entry in test.ledger.consumers
    "<raw>"; list destinations separated by commas, or use "" for none`.
  - **Two PRODUCER spans sharing one `messaging.message.id`**: they would share one
    route and one process, so the second copy could still be queued when the ledger
    closes. Redelivery repeats an id on RECEIVE and PROCESS spans only, which is legal.

  Rule 3 is keyed on the PROCESS child's message id and destination: a child
  carrying another id or destination leaves the RECEIVE open. Rule 5 is
  keyed the same way on the RECEIVE parent: a parent carrying another id or
  destination leaves the PROCESS open.
- **Ledger open at the poll timeout**: an error listing the open items (first 10, then
  the count of the rest). A PROCESS without a matching RECEIVE parent (rule 5) is
  listed as `process span <id> "<name>" (message <id>, queue "<destination>") has no
  receive parent`.
- **Ledger closed but the trace still changing at the timeout**: an error saying when
  the ledger closed and the stability progress.
- **No spans at all**: the same not-found error as every other mode.

## Configuration

```yaml
targets:
  eventflow:
    adapter: http
    completeness: { mode: ledger }   # a settle value alongside it is a load error
```

Completeness-sensitive verdicts of a live (unpinned) ledger-mode run carry this
qualifier in every report format, on any adapter:

```text
trace-completeness: message ledger closed (every routed message processed); spans outside the ledger are bounded by the stability gate only
```

## What the ledger does not cover

- Work the system schedules for itself before publishing anything (timers, outbox
  pollers): no PUBLISH exists yet, so no obligation does.
- Spans outside the messaging flow (an HTTP call a consumer makes after acking):
  only the stability gate bounds them.
- Brokers without a witness. The rule is broker-neutral, but each broker needs its own
  witness; see `spec.md` for the per-broker notes.
