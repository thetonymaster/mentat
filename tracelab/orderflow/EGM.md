# orderflow

## Overview
A microservices system-under-test for Mentat: a gateway that calls auth, inventory, payment, notify and legacy-pricing in a scenario-dependent order. It runs either in one process (`StartInProcess`, used for captures and tests) or as one service per process (`RunService`, used in containers). Each request picks its scenario with the `X-Scenario` header.

## Interface
Running the system:
- `StartInProcess(ctx, exp) (*System, Topology, error)`: starts all six services.
- `System.Drive(ctx, topo, runID, scenario) (int, []byte, error)`: POSTs to the gateway and returns its status and body.
- `System.Shutdown(ctx) error`: stops servers, then tracer providers; returns the first error but still attempts the rest.
- `RunService(ctx, name, addr, topo, exp) error`: serves one service, blocking until `ctx` is cancelled or serving fails.
- `Topology` (service name to base URL), `Service` (`Name`, `TP`, `Handler`), `System`.

Scenarios and fixtures:
- `Scenarios()`: `happy`, `payment_decline`, `inventory_out`, `slow`, `legacy_path`, `reorder`.
- `ExpectedResult(scenario) (int, []byte)`: the gateway's planned status and JSON body.
- `Capture(ctx, scenario) ([]byte, error)`: runs one scenario in process and returns normalized fixture JSON.
- `WriteFixtures(dir) error`: writes `<scenario>.json` for every name in `Scenarios()`.

Telemetry:
- `NewTracerProvider(ctx, service, exp)`, `NewBaggageSpanProcessor(keys...)`, `Propagator()`.

Constants:
- `ServiceGateway`, `ServiceAuth`, `ServiceInventory`, `ServicePayment`, `ServiceNotify`, `ServiceLegacy` (value `legacy-pricing`).
- `HeaderScenario` (`X-Scenario`), `BaggageRunID` (`test.run.id`), `BaggageScenario` (`test.scenario`).

Subdirectories:
- [cmd](./cmd/EGM.md): the service binary and the fixture capture command.

## Invariants
- Correlation uses W3C baggage. The tracer provider copies `test.run.id` and `test.scenario` from baggage onto each span when it starts; a request without that baggage produces spans without those attributes.
- `Drive` sends baggage but no `traceparent`, so the gateway's server span is the root of the trace.
- The gateway does not create client spans. Adding them would mark 4xx leaf responses as errors and change error-span counts.
- The service name passed to `NewTracerProvider` takes precedence over `OTEL_RESOURCE_ATTRIBUTES` and `OTEL_SERVICE_NAME`.
- The gateway stops calling services after the first response of 400 or above, but always replies with the scenario's planned status and body. Only a failed call (for example, a connection error) changes the reply, to 502. An unknown scenario returns 400 and calls nothing.
- After `ctx` is cancelled, `RunService` returns without waiting for in-flight requests to finish, so their spans can be lost. `System.Shutdown` does wait.
- `error` is a fault-injection scenario accepted in the header but absent from `Scenarios()`, so it has no fixture. It behaves like `happy` (201) plus one errored `notify.error` span.
- Fixture spans are ordered by start time, which encodes service-call order. Ties are broken by service name, span name and status, never by span ID. Span IDs, span kind, timestamps, and peer/port/client address attributes are left out.
- The fixture JSON shape must stay loadable by `internal/store/filestore.go`; `parentIndex` is -1 for a root.

## Side Effects
- `StartInProcess` and `RunService` replace the process-wide OpenTelemetry propagator.
- `StartInProcess` binds six ephemeral ports on `127.0.0.1`; `RunService` listens on `addr`.
- Outbound HTTP calls between services, each with a 5 second timeout.
- `NewTracerProvider` reads `OTEL_RESOURCE_ATTRIBUTES` and `OTEL_SERVICE_NAME`. Spans are sent synchronously to the exporter the caller supplies.
- The `slow` scenario sleeps 900 ms in the gateway.
- `WriteFixtures` creates `dir` and overwrites files in it.

## Verification
- Run: `go test ./tracelab/orderflow/...`
