# engine

## Overview
The composition root and run lifecycle. It wires the built-in and custom seams together, drives the system under test, resolves its trace into `core.Evidence`, and invokes comparators. Wiring is in [`build.go`](build.go), [`store.go`](store.go) and [`correlator.go`](correlator.go); [`check.go`](check.go) holds the checks for callers that build no engine; the lifecycle is in [`engine.go`](engine.go), and runs made of several HTTP requests are in [`session.go`](session.go).

## Interface

**Composition**
- `Build(resolved, st, cor, opts...) (*Engine, error)`
- `BuildStore(resolved, opts...) (core.TraceStore, error)`
- `BuildCorrelator(resolved, logger) (core.Correlator, error)`; poll defaults are a 200ms interval, a 30s timeout and 3 stable rounds
- `CheckConfig(resolved) []ConfigDefect`: every reason the three functions above would refuse the config, judged against built-in seams only
- `NewLogger(w, verbose, debug) *slog.Logger`
- `Option`: `WithLogger`, `WithExtraDriver`, `WithExtraComparator`, `WithExtraReporter`, `WithExtraJudge`, `WithExtraStore`, `WithExtraMatcher`

**`Engine` methods**
- Running: `Drive`, `DriveN`, `DriveNInput`, `PinRun`
- Judging: `Compare`, `Aggregate`
- Lookups: `Comparator`, `Comparators`, `AggregateComparator`, `Reporter`, `Reporters`, `Adapter`, `ShapePattern`, `Pricing`
- `ContributedPhrases() []PhraseBinding`: each comparator-contributed Gherkin phrase with its comparator's name
- `BeginSession(ctx, target) (*Session, error)`, `TargetModes()`

**Sessions** (HTTP chains: several requests, one run)
- `Session`: `RunID`, `URL(path)`, `Deadline`, `Call(ctx, Request) (core.Output, error)`, `Resolve(ctx) (*trace.Trace, error)`
- `Request`: `Method`, `Path`, `Headers`, `Body`, `Untraced`
- `TargetModes(cfg) map[string]TargetMode`: per target, its adapter, whether it has `http.base_url` and whether it is `strict`
- `ErrSessionResolved`

**Built-ins registered**
- Drivers: `shell`, `http`. Stores: `tempo`, `file`. Judge: `claude`. Reporters: `json`, `html`, `junit`.
- Comparators: `sequence`, `budgets`, `result`, `cel`, `shape`, `retries`. Aggregate comparator: `aggregate-cel`.
- Result matchers: `exact`, `contains`, `regex`, `json-subset`, `status`, `schema`, `semantic`.

## Invariants
- **Construct engines only through `Build`.** A struct literal skips the registry, the concurrency limits and the phrase snapshot.
- **Composition takes only a `config.Resolved`** and neither defaults nor re-checks what `config.Resolve` guarantees. A zero `config.Resolved` is an error. Poll settings are the exception: `BuildCorrelator` defaults and parses them.
- **Each factory gets its own copy of the config.** Pass it `config.Clone(cfg)`, so that changing it affects neither the engine nor another factory.
- **Nil seams are errors.** `Build` and `BuildStore` fail on a nil custom factory, and on a factory they run that returns nil without an error.
- **Each engine owns its own sealed [registry](../registry/EGM.md).** Registrations never cross engines.
- **Custom names must be unique.** A custom driver, comparator, reporter, judge or store that reuses a name is an error, reported before its factory runs. `WithExtraMatcher` is the exception: it is an internal hook that overwrites.
- **Options go to the right function.** `BuildStore` uses only `WithExtraStore`; `Build` uses all the others. Passing one to the wrong function is silently ignored.
- **Every target's adapter must have a registered driver**, or `Build` fails. The judge factory also runs in every `Build`, even if no scenario uses it.
- **`CheckConfig` and composition share their registrations and checks.** Add a built-in driver or store only in `registerBuiltinDrivers` or `registerBuiltinStores`. A new reason for `Build`, `BuildStore` or `BuildCorrelator` to refuse a config must be added to `CheckConfig` too. It does not cover expectation files, or the directory of a `file` store.
- **Contributed phrases are captured once, during `Build`**, ordered by comparator name. `ContributedPhrases` returns a copy. `PhraseBinding` must hold only value types for that copy to be complete.
- **The per-target slot covers the driver call only.** It is released before trace resolution, which has its own limit of 8 per engine.
- **The run budget covers waiting for a slot, driving and resolving together.**
- **`Drive` and `DriveN` report failures differently.** `Drive` returns an error. `DriveN` and `DriveNInput` record a driver or resolve failure as `Evidence` with `Failed` set and continue, so check each `Evidence`. They return an error for `n < 1`, for an unknown target, for a resolve failure on a pinned engine, or when the context is found cancelled before a run starts or after a parallel batch.
- **A `Session` has one run id and one trace fetch.** `BeginSession` issues the id; `Resolve` caches its trace or error, and `Call` fails with `ErrSessionResolved` afterwards. The run budget counts from `BeginSession` and covers every call and the fetch; the slot is held only during each call.
- **`BeginSession` refuses** a target that is unknown, is not `http`, has no `http.base_url`, is `strict`, or sets a `baggage` header, and refuses any chain on a pinned engine. The single-drive methods refuse a `base_url` target.
- **`Call` returns a non-2xx response as an output, not an error.** It refuses the request headers that carry correlation (`Baggage`, `Traceparent`, `Tracestate`, `X-Scenario`) and those that the HTTP client manages (`Host`, `Content-Length`, `Transfer-Encoding`, `Trailer`, `Connection`, `Upgrade`), in any letter case. An `Untraced` call carries no run id.
- **`PinRun` must be called before any concurrent use.** A pinned engine never runs the target, returns evidence without driver `Output`, and rejects `n > 1`.
- **The engine, not the comparator, adds completeness qualifiers.** `Compare` and `Aggregate` add one when the assertion is marked sensitive and the engine is not pinned, and either the target uses `ledger` mode (the ledger qualifier, on any adapter, and only when no sample of an aggregate failed to resolve) or it uses `http` in `settle` mode (the ingestion-window qualifier).
- **`OTEL_EXPORTER_OTLP_ENDPOINT` is passed to the target only when configured**, so an empty setting does not override the ambient value.

## Side Effects
- Runs the target through its driver (a process for `shell`, a request for `http`) and reads traces through the store.
- `Build` reads sidecar expectation files from the `cfg.Expectations` path. A blank or missing directory is not an error, so a mistyped path passes `Build`. `BuildStore` reads the fixture directory when the store is `file`.
- `CheckConfig` performs no I/O and calls no store or judge factory.
- `DriveNInput` starts one goroutine per run when `parallel` is true and waits for all of them.
- Logs through the injected logger; silent by default. Each session call logs `chain.call`, never with header values.

## Verification
- Run: `go test ./internal/engine/...`
