# researchbot

## Overview
A deterministic stand-in for an AI agent, used as a system-under-test for Mentat. It calls no model: it replays a scripted plan as a tree of `gen_ai.*` spans and prints a fixed answer. Extra scenarios exercise Mentat's handling of late and incomplete traces.

## Interface
Plans:
- `Plan`, `Tokens`, `Step`, `ChatStep`, `ToolStep`: the YAML scenario model.
- `LoadPlan(data) (*Plan, error)`: parses and validates. `Plan.Validate() error` checks an existing plan.
- `Scenario(name) (*Plan, error)` and `ScenarioNames() []string`: the embedded scenarios `bad_answer`, `extra_tool`, `happy`, `over_budget`, `wrong_order`.

Running:
- `Run(ctx, plan, exp, stdout, stderr) error`: emits a plan, shuts down the provider, prints the answer.
- `RunLateFlush(ctx, exp, delay, stdout, stderr) error`.
- `RunSentinelGood`, `RunSentinelShort`, `RunSentinelDup`: each takes `(ctx, exp, stdout, stderr)` and returns `error`.
- `Emit(ctx, tracer, plan) error`, `EmitLateFlush(ctx, tp, delay) error`, `EmitSentinel(ctx, tp, declared...) error`: span emission only. The caller owns provider shutdown.

Telemetry and fixtures:
- `NewResource(ctx)`, `NewTracerProvider(ctx, exp)`.
- `CaptureFixture(ctx, plan) ([]byte, error)`: returns normalized fixture JSON.
- `WriteFixtures(dir) error`: writes `<scenario>.json` for every name in `ScenarioNames()`.

Constants:
- Span attribute keys: `AttrOp`, `AttrAgentName`, `AttrModel`, `AttrFinish`, `AttrToolName`, `AttrToolArgs`, `AttrToolResult`, `AttrInTokens`, `AttrOutTokens`, `AttrCostUSD`, `AttrSpanCount`.
- Operation names: `OpInvokeAgent`, `OpChat`, `OpExecuteTool`.
- Special scenarios: `LateFlushScenario`, `LateFlushDelay`, `SentinelGoodScenario`, `SentinelShortScenario`, `SentinelDupScenario`.

Subdirectories:
- [cmd](./cmd/EGM.md): the agent binary and the fixture capture command.
- `scenarios/`: YAML scenario data, embedded at build time. Adding a file there adds a scenario. Run `make captures` to create its fixture, and update the scenario count in `scenarios_test.go`.

## Invariants
- A plan needs a scenario name, and each step must have exactly one of `chat` (with a model) or `tool` (with a name).
- Each run has one `invoke_agent researchbot` root span, with chat and tool spans as its direct children in plan order. Token counts and cost are on the root.
- The `Run*` functions own the tracer provider and print the answer only after it has shut down. They print nothing if emission or shutdown returns an error. A failed span export is not such an error: OpenTelemetry only logs it, and the answer is still printed.
- The `service.name` resource attribute is always `researchbot`; it takes precedence over `OTEL_SERVICE_NAME` and `OTEL_RESOURCE_ATTRIBUTES`.
- `late-flush` and the `sentinel-*` scenarios are not in `ScenarioNames()` and have no fixtures.
- `LateFlushDelay` (1.5 s) must exceed the `stableFor` x `interval` window in `mentat.yaml` (currently 600 ms). Otherwise the scenario no longer proves that the settle barrier, not the stability check, catches the late `delete_record` span.
- `AttrSpanCount` (`test.span.count`) must match `completenessSentinelKey` in `internal/correlate`. Its value counts every span in the run, including the one carrying it.
- Sentinel runs always emit 4 spans: `good` declares 4, `short` declares 6, and `dup` declares 4 on two spans.
- Fixtures list the root first, then children in export order, and omit IDs, timestamps, span kind and resource attributes, including `service.name`. `parentIndex` is computed after that reordering and is -1 for the root. The JSON must stay loadable by `internal/store/filestore.go`.

## Side Effects
- `NewResource` reads `OTEL_RESOURCE_ATTRIBUTES` and `OTEL_SERVICE_NAME`. This is how a driver-injected `test.run.id` reaches the spans.
- Spans are sent synchronously to the exporter the caller supplies.
- The `Run*` functions write the answer to `stdout`. They accept `stderr` but write nothing to it.
- `EmitLateFlush` and `RunLateFlush` sleep for `delay`.
- `WriteFixtures` creates `dir` and overwrites files in it.

## Verification
- Run: `go test ./tracelab/researchbot/...`
