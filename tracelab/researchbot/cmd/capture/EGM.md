# researchbot capture

## Overview
Small command that regenerates the committed researchbot trace fixtures. It only calls `WriteFixtures` from the [researchbot package](../../EGM.md). `make captures` runs it.

## Interface
- `main`: takes no flags or arguments. On failure it prints `capture: <error>` to stderr and exits 1.

## Invariants
- The output directory is the relative path `testdata/traces/researchbot`, so the command must run from the repository root. Run elsewhere, it creates that directory under the current one.

## Side Effects
- Creates `testdata/traces/researchbot` if needed and overwrites one `<scenario>.json` there for each name in `ScenarioNames()`. These files are committed fixtures.
- Input scenarios are embedded in the binary. Spans go to memory; no ports are opened and nothing is exported.

## Verification
- Run: `go test ./tracelab/researchbot/cmd/capture/...` (no test files here, so this only compiles the command; the parent package tests `WriteFixtures`)
