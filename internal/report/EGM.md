# report

## Overview

Collects per-scenario outcomes, turns Evidence into report data, prices judge usage, enforces the judge spending limit, and writes JSON, HTML and JUnit files. The result types themselves live in `internal/result`.

## Interface

- `Derive(name, featureFile, tags, v, evs, pricing) result.ScenarioResult` projects a verdict and its runs into one entry. Pass `evs` in run order.
- `NewCollector() *Collector`, `(*Collector).Append(sr)`, `(*Collector).Report(started, dur, interrupted) result.Results`
- `JudgeCost(u, pricing) (float64, error)` prices one usage row.
- `Price(rep *result.Results, pricing) error` fills judge costs across a report.
- `NewBudget(maxUSD, pricing) *Budget`, with methods `Add(sr) error`, `Err() error` and `Spent() float64`.
- `EmitReports(rep, targets map[string]string, resolve ReporterResolver) error` writes each requested format; `targets` maps reporter name to path.
- `ReporterResolver`: the two registry methods `EmitReports` needs, `Reporter(name)` and `Reporters()`.
- `RegisterBuiltins(reg)` registers `json`, `html` and `junit`.

## Invariants

- `Derive` only observes and never changes a verdict. If cost or sequence cannot be derived it keeps cost 0 or an empty sequence and records a `DerivationNote`. JUnit output leaves out derivation notes and all costs.
- The reported sequence comes from the first run only. It is the tool sequence, or the service sequence when there are no tool calls.
- `RunIDs` is filled in the same loop as `Runs`, so the two always line up.
- `TotalCost` sums the cost of the system under test. Judge cost is separate, in `JudgeTotal`, which stays nil when no judge usage was recorded.
- With a pricing table, judge calls with an empty or unknown model are an error, not $0. With no pricing table the cost is 0.
- Call `Price` before `EmitReports`, or judge costs in the files are unset.
- A `Budget` with a limit of 0 or less is off. It trips when spend exceeds the limit or when judge usage cannot be priced, and it keeps the first error. With no pricing table every cost is 0, so it never trips. It does not stop anything itself; the caller must cancel the run.
- Qualifiers appear in every format for passing and failing scenarios.
- Each report is written to a temporary file in the target directory and renamed into place. One failing target does not stop the others; their errors are joined.
- `Collector` and `Budget` are safe for concurrent use.

## Side Effects

- `EmitReports` creates and replaces files. They get mode 0600, even when they replace a file with wider permissions. It does not create missing directories.
- `Price` mutates the report, including the judge ledgers its scenarios point to.
- `RegisterBuiltins` writes to the supplied registry.

## Verification

- Run: `go test ./internal/report/...`
- Golden files are in `testdata/`. After an intended format change, regenerate them with `MENTAT_UPDATE_GOLDEN=1 go test ./internal/report/ -run TestReportFormatGolden`.
