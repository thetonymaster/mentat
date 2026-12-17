# orderflow command

## Overview
Runs one orderflow service per process, exporting spans over OTLP/HTTP. `make bin/orderflow` builds it, and `deploy/docker-compose.yml` runs six containers from it, one per service. Behaviour lives in the [orderflow package](../../EGM.md).

## Interface
- `-service <name>`: required. Intended to be one of the package's `Service*` names.
- `-addr <address>`: listen address, default `:8080`.
- `ORDERFLOW_TOPOLOGY`: required for every service, as comma-separated `name=url` pairs.
- Exit codes: 2 for a missing `-service` or an invalid topology; 1 if the exporter cannot be created or the service fails.

## Invariants
- `parseTopology` rejects entries without `=`, empty names or URLs, duplicate names, and an empty topology.
- Service names are not checked. An unknown `-service` runs as a generic leaf service, and a service missing from the topology only fails when the gateway calls it (502).
- `main` passes a context that is never cancelled and installs no signal handler, so the shutdown path in `RunService` is not reached from this binary.

## Side Effects
- Listens on `-addr` and, as the gateway, calls the other services over HTTP.
- Exports spans with `otlptracehttp`, which honors `OTEL_EXPORTER_OTLP_ENDPOINT`. An unreachable collector does not stop the service; failed exports are only logged.
- `RunService` reads `OTEL_RESOURCE_ATTRIBUTES` and sets the global OpenTelemetry propagator.

## Verification
- Run: `go test ./tracelab/orderflow/cmd/orderflow/...` (covers `parseTopology` only)
