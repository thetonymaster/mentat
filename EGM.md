# Mentat Blueprint

## System Overview

Mentat is a trace-based behaviour test framework. A Gherkin spec drives a system under test (an AI agent or a set of microservices), Mentat fetches the OpenTelemetry trace that run produced, and comparators assert how the system behaved and what it returned.

`feature file -> godog -> steps -> engine -> driver -> target -> trace store -> correlator -> Evidence -> comparators -> report`

The root directory is the public Go package `github.com/thetonymaster/mentat`. It is the only supported API for external modules; the implementation is under `internal/`. For a user-facing guide, see [README.md](./README.md).

## Local Interface & Invariants

Entry points, in [run.go](./run.go):

- `LoadConfig(path) (Config, error)`: reads and resolves a `mentat.yaml`.
- `Run(ctx, cfg, opts...) (Results, error)`: runs a suite.
- `Validate(ctx, cfg, opts...) ([]Finding, error)`: checks feature files statically against the engine the same options would build. It ignores `WithTags` and checks every scenario.
- `StepReference(ctx, cfg, opts...) ([]StepDoc, error)`: lists built-in steps plus the phrases contributed by the registered comparators.

Options:

- Suite setup: `WithFeatures`, `WithOutput`, `WithVerbosity`, `WithConcurrency`, `WithTags`, `WithFailFast`, `WithReports`.
- Custom seams: `WithDriver`, `WithStore`, `WithComparator`, `WithJudge`, `WithReporter`. Each takes a name and a factory: `DriverFactory`, `StoreFactory`, `ComparatorFactory`, `JudgeFactory`, `ReporterFactory`.

Type aliases and constants, in [mentat.go](./mentat.go):

- Seams to implement: `Driver`, `TraceStore`, `Comparator`, `Judge`, `Reporter`. Optional comparator seams: `ExpectationParser`, `PhraseContributor`, `CaptureParser`. `Correlator` is exposed as a type but has no registration option.
- The evidence, result, configuration and trace types those seams use, plus the failure, extraction, span status and span kind constants.

Invariants:

- **A failing scenario is not a `Run` error.** It is `Results` with `Failed > 0`. An error means the harness or composition failed, judge calls could not be priced, a requested report could not be written, or the judge budget was exceeded. In the last two cases the completed `Results` are returned with the error. If pricing fails, `Results` is empty and no report is written.
- **Feature paths are required.** `Run` and `Validate` return an error without `WithFeatures`; there is no default directory.
- **The caller's `Config` is not modified.** `config.Resolve` works on a copy, and every custom factory gets its own copy too. Concurrent runs may therefore share a `Config`.
- **`Run`, `Validate` and `StepReference` must build the same engine.** All three compose it through `buildEngine`; do not add a second path. `Validate` and `StepReference` also refuse to start on a cancelled context, while `Run` returns `Results` marked interrupted.
- **Godog runs with `Strict` on.** Without it, a step matching two patterns would silently use the first one.
- **Library mode is silent.** Nothing is narrated or written to files unless an option asks for it.
- **The public surface is pinned by tests.** `surface_test.go` compares it with `specs/007-public-extension-api/contracts/public-surface.golden`.

## Subdirectories & System Boundaries

- cmd: [EGM.md](./cmd/EGM.md) - the `mentat` and `mentatctl` command-line programs.
- internal: [EGM.md](./internal/EGM.md) - all private packages: engine, steps, comparators, adapters and shared vocabulary.
- tracelab: [EGM.md](./tracelab/EGM.md) - lab systems under test, and the source of the fixtures in `testdata/traces/`.
- deploy: [EGM.md](./deploy/EGM.md) - local Docker harness with Tempo, an OpenTelemetry Collector and the orderflow services.
- e2e: [EGM.md](./e2e/EGM.md) - end-to-end suite that runs the real binary against the harness.
- examples: [EGM.md](./examples/EGM.md) - an extension built only on the public package, in its own Go module.

Directories without source code have no contract: `docs/`, `specs/`, `features/`, `expectations/`, `testdata/`, `prompts/` and `investigations/`. `features/meta/` holds scenarios that fail on purpose.

## Global Invariants

- **Comparators consume `Evidence` only**, never a store or a driver.
- **A trace is a forest.** One run can have several roots.
- **Correlation uses the `test.run.id` tag**, carried by `OTEL_RESOURCE_ATTRIBUTES` for spawned targets and by W3C baggage for HTTP targets.
- **Seams are interfaces wired in `internal/engine`**, by `Build`, `BuildStore` and `BuildCorrelator`. `Build` creates a registry owned by the engine, `BuildStore` uses a temporary one, and `BuildCorrelator` uses none. There is no package-level registration.
- **Failures are errors, not guessed results.** Known exceptions are recorded in the contracts of the packages concerned.
- **Ports are shared by convention.** `mentat.yaml` and `deploy/` must agree on 3200 (Tempo), 4318 (OTLP HTTP) and 8080 (orderflow gateway).

## Global Side Effects

- A run starts processes or sends HTTP requests to the configured targets, and queries the configured trace store.
- The semantic matcher sends the run's answer to the configured judge. With the default `claude` backend, that is the Anthropic API.
- Requested reports are written to the given paths. `mentatctl` also writes `$HOME/.mentat/last`.

## System Verification

- Unit tests: `go test ./...`
- Some packages only: `scripts/verify.sh ./internal/cel` runs every gate on the named packages. Safe while other agents edit the same tree.
- The local CI gate: `task ci` (lint, a compile check of the e2e tests, tests with the race detector, coverage, and the `examples/kafkaecho` module). It does not check the generated mocks, but CI does: after changing a `core` interface, run `go generate ./...` and commit the result.
- End to end: `task harness-up`, then `go test -count=1 -tags e2e ./e2e/`. `task ci` compiles these tests but does not run them.
