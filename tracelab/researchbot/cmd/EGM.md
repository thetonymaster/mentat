# researchbot commands

## Overview
Entry points for the [researchbot package](../EGM.md). There is no Go source directly in this directory.

## Subdirectories & Boundaries
- capture: [capture/EGM.md](./capture/EGM.md) - Rewrites the committed fixtures in `testdata/traces/researchbot`.
- researchbot: [researchbot/EGM.md](./researchbot/EGM.md) - Replays one scenario with OTLP export and prints the answer.

## Verification
- Run: `go test ./tracelab/researchbot/cmd/...` (no test files; compiles both commands)
