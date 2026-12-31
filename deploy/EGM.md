# deploy

## Overview

The local Docker Compose harness: Tempo, an OpenTelemetry Collector and the six
`orderflow` lab services. The live `e2e` tests and the smoke scripts run against it.
Traces go from the system under test to the Collector, then to Tempo, which Mentat
queries.

## Interface

`docker-compose.yml` services:

| Service | Image | Host ports |
| --- | --- | --- |
| `tempo` | `grafana/tempo:2.5.0` | 3200 (query API), 4317 (OTLP gRPC) |
| `collector` | `otel/opentelemetry-collector:0.105.0` | 4318 (OTLP HTTP) |
| `orderflow-gateway` | built from `orderflow.Dockerfile` | 8080 |
| `orderflow-auth`, `orderflow-inventory`, `orderflow-payment`, `orderflow-notify`, `orderflow-legacy` | built from `orderflow.Dockerfile` | none; 8081 to 8085 inside the network, in that order |

- `otel-collector.yaml`: receives traces over OTLP HTTP only and forwards them to
  `tempo:4317`. There are no metrics or logs pipelines.
- `tempo.yaml`: serves the query API on 3200 and stores traces on local disk under
  `/var/tempo`. Its own OTLP HTTP receiver on 4318 is not published to the host.
- `orderflow.Dockerfile`: builds `tracelab/orderflow/cmd/orderflow` into a nonroot
  distroless image. The build context is the repository root.

Make targets, run from the repository root:

| Target | Action |
| --- | --- |
| `task harness-up` | runs `task labs`, then `docker compose up -d --no-recreate`: joins a running stack |
| `task harness-down` | asks for confirmation, then runs `docker compose down -v` |
| `task smoke` | runs `smoke.sh` |

Scripts:

- `smoke.sh`: runs the `researchbot` `happy` scenario on the host, then searches
  Tempo for its `test.run.id`, up to 20 times at one-second intervals. Run it from the
  repository root. **It does not detect a missing trace:** when the search finds
  nothing, the count becomes two lines of `0`, which is not equal to `"0"`, so the
  script prints `OK` and exits 0 on the first attempt.
- `orderflow-smoke.sh`: posts the `happy` scenario to the gateway with `test.run.id`
  in the baggage header, then searches Tempo up to 30 times. Exits 1 if the run id
  never appears in the response. If the POST fails, it exits with `curl`'s exit code.
  No Make target runs it.

## Invariants

- The ports must match `mentat.yaml`, which uses 3200 for Tempo, 4318 for OTLP and
  8080 for the `checkout` target.
- Service names and ports in `ORDERFLOW_TOPOLOGY` must match the Compose service names
  and their `-addr` flags.
- `up -d` does not wait for Tempo to be ready; `depends_on` only orders container
  start. CI polls `http://localhost:3200/ready` before testing.
- `harness-up` does not pass `--build`, so existing `orderflow` images are reused
  after source changes. Rebuild them explicitly.

## Side Effects

- `harness-up` builds the lab binaries into `bin/`, regenerates the trace fixtures,
  builds or pulls images, and occupies host ports 3200, 4317, 4318 and 8080.
- `harness-down` removes the containers and their volumes; stored traces are lost.
- Both smoke scripts send a trace to the running harness.

## Verification

- With the harness running: `bash deploy/orderflow-smoke.sh`
- `task smoke` also runs, but a pass does not show that a trace was stored.
