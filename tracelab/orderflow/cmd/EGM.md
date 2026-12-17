# orderflow commands

## Overview
Entry points for the [orderflow package](../EGM.md). There is no Go source directly in this directory.

## Subdirectories & Boundaries
- capture: [capture/EGM.md](./capture/EGM.md) - Rewrites the committed fixtures in `testdata/traces/orderflow`.
- orderflow: [orderflow/EGM.md](./orderflow/EGM.md) - Runs one service over HTTP with OTLP export, for container use.

## Verification
- Run: `go test ./tracelab/orderflow/cmd/...`
