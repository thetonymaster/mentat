# correlate

## Overview
Implements `core.Correlator`: assigns each run a `test.run.id`, then finds, fetches and merges that run's traces into one forest. Live resolution polls until the trace is stable, reaches its declared span count, or closes its message ledger; saved runs are read in a single pass. The logic is in [`correlate.go`](correlate.go), the ledger rule in [`ledger.go`](ledger.go) and the options in [`options.go`](options.go).

## Interface
- `New(idFn func() string, poll PollConfig, opts ...Option) core.Correlator`
  - `Inject`: sets `RunSpec.RunID` and `Tags["test.run.id"]`, and returns the id
  - `Resolve`: live resolution under a `core.CompletenessContract`
  - `ResolveComplete`: one query and one fetch pass for a saved run
- `PollConfig`: `Interval`, `StableFor`, `Timeout`
- `Option`, `WithLogger`, `WithEndpoint`

`New` applies no poll defaults; `engine.BuildCorrelator` supplies them.

## Invariants
- **Correlation is by tag.** Every query uses `test.run.id`. Drivers are responsible for carrying the tag to the system under test.
- **Run ids must match `[A-Za-z0-9._:-]+`.** `Inject` panics on an invalid id or a nil spec. `ResolveComplete` does not validate the id it is given.
- **Stability means unchanged bytes.** A round is stable when the set of trace ids and every payload's length and FNV-1a hash match the previous round, and at least one span exists. Any change resets the streak.
- **Settle mode (any mode other than `strict` or `ledger`)** concludes only after `StableFor` stable rounds and after the settle window has elapsed since `Resolve` began.
- **Strict mode** ignores both of those conditions. Exactly one span must carry an integer `test.span.count`, and resolution concludes when the merged span count equals it. More spans than declared, several sentinels or a non-integer value fail immediately.
- **Ledger mode** concludes only after `StableFor` stable rounds and when the run's message ledger is closed (`ledger.go`, contract in `specs/016-message-ledger/contracts/ledger-contract.md`). It has no settle window: a ledger contract with a non-zero `Settle` is an error. A messaging span that breaks the span contract (a missing attribute, a span holding more than one ledger role, a repeated publish id, a blank consumer entry, a non-canonical operation type, a process span without a `test.ledger.outcome` of `done` or `requeued`) fails immediately. A process span with no receive parent carrying its message id and destination (rule (e)) is an open item, not a contract violation, so a receive arriving later closes it. An open ledger at the timeout is an error listing the open items, and a closed ledger on a trace still changing at the timeout is an error saying when it closed. The rule reads span attributes only; the package has no broker dependency.
- **Only strict and ledger modes check completeness.** Settle mode and `ResolveComplete` cannot detect spans that reach the store later, so their result can be partial. Ledger mode covers routed messages only: spans outside the messaging flow are bounded by the stability gate.
- **Reaching the timeout without a complete result is an error** that states what was missing. `Timeout` is checked at the end of each round, after the completion conditions, and does not interrupt a store call. `Resolve` can therefore run longer, and a late round still succeeds if it meets the conditions.
- **Store errors are not retried.** Any query, fetch or decode failure ends resolution, even while polling.
- **Merging is deterministic.** Traces are merged in trace-id order whatever order the store returns.
- **Decoded bytes are the hashed bytes.** A payload is decoded only when it changes, from the same fetch that was hashed.

## Side Effects
- Calls the supplied `TraceStore`. Payloads are fetched concurrently, one goroutine per trace, with no limit within a round.
- `Inject` mutates the `RunSpec` it is given.
- `Resolve` blocks between rounds for `PollConfig.Interval` and stops on context cancellation.
- Logs through the injected logger; silent by default.

## Verification
- Run: `go test ./internal/correlate/...`
