# orderflow capture

## Overview
Small command that regenerates the committed orderflow trace fixtures. It only calls `WriteFixtures` from the [orderflow package](../../EGM.md). `make captures` runs it.

## Interface
- `main`: takes no flags or arguments. On failure it prints `capture: <error>` to stderr and exits 1.

## Invariants
- The output directory is the relative path `testdata/traces/orderflow`, so the command must run from the repository root. Run elsewhere, it creates that directory under the current one.

## Side Effects
- Creates `testdata/traces/orderflow` if needed and overwrites one `<scenario>.json` there for each name in `Scenarios()`. These files are committed fixtures.
- Binds temporary servers on `127.0.0.1` during each capture. Spans go to memory; nothing is exported over the network.

## Verification
- Run: `go test ./tracelab/orderflow/cmd/capture/...` (no test files here, so this only compiles the command; the parent package tests `WriteFixtures`)
