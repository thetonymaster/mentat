# tracelab

## Overview
Lab systems-under-test that emit OpenTelemetry traces for Mentat to check. One imitates an AI agent, one a set of HTTP microservices, and one an event-driven system. `researchbot` and `orderflow` supply the committed fixtures in `testdata/traces/`. There is no Go source directly in this directory.

## Subdirectories & Boundaries
- eventflow: [eventflow/EGM.md](./eventflow/EGM.md) - Order system on RabbitMQ behind a REST API, in its own Go module with its own Compose stack. `test.run.id` arrives as W3C baggage and travels in message headers.
- orderflow: [orderflow/EGM.md](./orderflow/EGM.md) - HTTP microservices behind a gateway. `test.run.id` arrives as W3C baggage and is copied onto each span.
- researchbot: [researchbot/EGM.md](./researchbot/EGM.md) - Scripted agent run as a command. `test.run.id` arrives through `OTEL_RESOURCE_ATTRIBUTES`.

The packages do not import each other or any other Mentat package. Other code uses them through their binaries and fixtures.

## Verification
- Run: `go test ./tracelab/...`. It does not reach `eventflow`; run `go test ./...` in that directory.
- `make captures` is not a check: it rewrites the committed fixtures. `make labs` and `make harness-up` run it too.
