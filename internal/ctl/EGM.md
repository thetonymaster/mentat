# ctl

## Overview

The logic behind the `mentatctl` command: run a target interactively, show or compare saved runs, replay a feature against a stored run, and save a trace as a fixture. Argument parsing lives in `cmd/mentatctl`. Replay uses the step grammar from [steps](../steps/EGM.md).

## Interface

- `Run(ctx, eng, opts RunOpts, w) (core.Evidence, error)` drives a target and prints a summary, JSON, or only the answer.
- `RunOpts`: `Target`, `Scenario`, `Prompt`, `JSON`, `Quiet`, `Save`, `Output`. `Run` ignores `Save`; the command calls `WriteFixture` itself.
- `RenderSummary(ev, pricing) (string, error)` renders the human summary.
- `ReplayFeature(ctx, eng, runID, featurePath, tagExpr, w) error` checks a feature against a stored run.
- `Resolve(ctx, cor, st, runID) (*trace.Trace, error)` loads a saved run.
- `Diff(ctx, cor, st, idA, idB, w) error` compares tool sequences; `DiffServices` takes the same arguments and compares service sequences.
- `FormatForest(tr, w)`, `FormatTools(tr, w)`, `FormatServices(tr, w)` print a trace.
- `WriteFixture(tr, path) error` saves a trace in the JSON format `store.LoadFixture` reads.
- `LastPath() string`, `SaveLast(runID) error`, `ReadLast() (string, error)` manage the most recent run id.

## Invariants

- Saved runs resolve through `Correlator.ResolveComplete`, never the live `Resolve`, so there is no wait for trace ingestion.
- `ReplayFeature` never runs the system under test. It pins the engine to the run id, so do not reuse that engine for live runs, or pin it while runs are in flight.
- A replayed run has a trace but no driver output: answer, body and status are empty.
- Replay keeps godog's `Strict` on. It judges success by the suite status, which without `Strict` is 0 even when a step is undefined.
- `Scenario` wins over `Prompt` when both are set, and `Quiet` wins over `JSON`.
- The first four summary lines (run, tools, spans, answer) are a stable format.
- A difference between two runs is printed, not returned as an error. If both runs fail to resolve, both errors are returned.
- `Diff`, `FormatTools` and the summary print an empty name for a tool span with no tool name. The service variants return an error for a missing service name.
- `RenderSummary` needs a non-nil `ev.Trace`. The `Format*` functions print `(no trace)` for a nil trace.
- `FormatForest` returns an error, before writing anything, when a span is its own ancestor.
- `WriteFixture` puts roots first and stores parents by index. It drops span kind, ids and timestamps. A non-root span whose parent is missing is an error.

## Side Effects

- `Run` drives the target through the engine, writes the run id to `$HOME/.mentat/last`, and writes the answer to `Output` when set.
- `SaveLast` and `WriteFixture` create parent directories and overwrite their file.
- `Resolve` and the diff functions read from the trace store; a diff reads both runs concurrently.
- `ReplayFeature` changes the engine through `PinRun` and reads the feature file.

## Verification

- Run: `go test ./internal/ctl/...`
