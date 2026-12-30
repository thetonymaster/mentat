# tracelab

## Overview
Lab systems-under-test that emit OpenTelemetry traces for Mentat to check. One imitates an AI agent, one is a real LLM agent, one a set of HTTP microservices, and one an event-driven system. `researchbot` and `orderflow` supply the committed fixtures in `testdata/traces/`. There is no Go source directly in this directory.

## Subdirectories & Boundaries
- eventflow: [eventflow/EGM.md](./eventflow/EGM.md) - Order system on RabbitMQ behind a REST API, in its own Go module with its own Compose stack. `test.run.id` arrives as W3C baggage and travels in message headers.
- orderflow: [orderflow/EGM.md](./orderflow/EGM.md) - HTTP microservices behind a gateway. `test.run.id` arrives as W3C baggage and is copied onto each span.
- researchbot: [researchbot/EGM.md](./researchbot/EGM.md) - Scripted agent run as a command. `test.run.id` arrives through `OTEL_RESOURCE_ATTRIBUTES`.
- triagebot: [triagebot/EGM.md](./triagebot/EGM.md) - LLM agent built with Normandy (Elixir), in its own Mix project. Calls Claude, or a scripted model. `test.run.id` arrives through `OTEL_RESOURCE_ATTRIBUTES`.
- triagebot-langchain: [triagebot-langchain/EGM.md](./triagebot-langchain/EGM.md) - the same agent built with LangChain (Python), to compare frameworks. Tested by triagebot's scenarios.

The packages do not import each other or any other Mentat package. Other code uses them through their binaries and fixtures.

## Verification
- Run: `go test ./tracelab/...`. It does not reach `eventflow` (run `go test ./...` in that directory), `triagebot` (run `mix test` there) or `triagebot-langchain` (run `TRIAGE_AGENT=langchain ./verify.sh` in `triagebot`).
- `task captures` is not a check: it rewrites the committed fixtures. `task labs` and `task harness-up` run it too.
