# e2e

## Overview

The end-to-end suite. It runs the real `mentat` binary against the scenarios in
`features/` and checks exit codes, output and reports. It proves that good scenarios
pass and, as the L3 meta-tests, that deliberately bad ones fail for the expected
reason.

## Interface

The package exports nothing.

- `l3runs.go` (no build tag): `parseL3Runs` reads the `MENTAT_L3_RUNS` value. Empty
  means 3; a non-integer or a value below 1 is an error.
- `l3runs_test.go` (no build tag): tests that parser. It is the only test here that a
  plain `go test ./...` runs.
- Every other file has `//go:build e2e`.

| Tagged tests | What they check |
| --- | --- |
| `e2e_test.go`, `orderflow_test.go` | good agent and service scenarios exit 0 |
| `meta_test.go`, `orderflow_meta_test.go`, `aggregate_meta_test.go`, `error_status_meta_test.go` | bad scenarios exit non-zero with the expected reason |
| `completeness_meta_test.go` | a late-flushing target never passes, repeated `MENTAT_L3_RUNS` times |
| `completeness_e2e_test.go`, `strict_meta_test.go` | completeness qualifiers and strict span counts |
| `hung_sut_meta_test.go` | a hung target is stopped by its run timeout and leaves no process behind |
| `report_meta_test.go` | reports record failures, and an unwritable report path exits non-zero |
| `golden_test.go` | stdout matches `cmd/mentat/testdata/golden-green.txt`, and `-vv` narrates only on stderr |
| `diagnosis_test.go` | a missing trace produces an error naming the store, query and checklist |

## Invariants

- `TestMain` (in the tagged `main_test.go`) builds `./cmd/mentat` once into a temporary
  directory. Tests run that binary through `mentatBin`, not `go run`.
- Tests run the binary from the repository root, so `mentat.yaml`, `features/` and
  `./bin/researchbot` resolve there. `diagnosis_test.go` generates its own config and
  feature file in a temporary directory instead.
- Flags for `mentat run` go before the feature path, because the CLI stops parsing
  flags at the first path.
- Tagged tests call `t.Parallel()` so their waits for trace ingestion overlap.
- A bad-scenario test must check the failure reason as well as the exit code.
  Otherwise an unrelated failure, such as a stopped harness, would satisfy it.
  `TestL3_ReportReflectsFailure` checks neither; it only requires `Failed > 0` in the
  report.

## Side Effects

- Runs `go build`, starts `mentat` and target processes, and sends traces to the
  harness.
- Writes the binary, reports and generated configs to temporary directories, which are
  removed afterwards.
- `hung_sut_meta_test.go` uses `pgrep` to look for surviving processes.

## Verification

- Without the harness: `go test ./e2e/` (parser test only).
- Full suite, from the repository root: `task harness-up`, wait for
  `http://localhost:3200/ready`, then
  `go test -count=1 -tags e2e ./e2e/ -v -parallel 16`.
  See [deploy](../deploy/EGM.md) for the services.
- Keep `-count=1`. `TestMain` builds the binary in a subprocess, so Go does not see
  changes to Mentat's sources and can return a cached pass.
- `diagnosis_test.go` starts its own fake Tempo and does not need the harness.
- `task ci` does not compile the tagged files. The CI `e2e` job runs them, and the
  nightly job does so with `MENTAT_L3_RUNS=20`.
