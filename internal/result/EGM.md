# result

## Overview
The types a completed run produces and the `Reporter` interface that renders them. It imports only [`internal/core`](../core/EGM.md) from this module. It sits below the report, engine and registry packages so that the root `mentat` facade can alias these types without an import cycle. All declarations are in [`result.go`](result.go).

## Interface
- `Results`: totals, cost, timing, `Interrupted`, `JudgeTotal` and `Scenarios`
  - `ExitCode()`: process exit code for the run
- `ScenarioResult`: one scenario's name, feature file, tags, outcome, reasons, qualifiers, cost, sequence, runs and judge usage, plus `Aggregate`, the structured detail of an aggregate (`the runs satisfy`) assertion
- `RunRecord`: one run within a scenario
- `Reporter`: `Report(res Results, w io.Writer) error`

## Invariants
- **Exit codes are a stable contract.** `ExitCode` returns 130 if `Interrupted`, otherwise 1 if `Failed > 0`, otherwise 0. Interruption wins over failures.
- **Types consumed by `report`, `engine` or `registry` must stay here or lower.** Declaring them in the root package would create an import cycle.
- **JSON shape is user-visible.** Fields without a tag serialize under their Go name. `ScenarioResult.RunIDs` is excluded (`json:"-"`) and must stay so, because it would add a key to existing reports.
- `RunIDs` is positionally aligned with `Runs`.
- `JudgeTotal` and `ScenarioResult.Judge` are nil when no judge call was made, never zero-valued.
- `DerivationNote` records a reporting problem only; it never changes `Pass`.

## Side Effects
None.

## Verification
- Run: `go test ./internal/result/...`
