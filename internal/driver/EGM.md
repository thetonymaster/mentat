# driver

## Overview

Adapters that execute the system under test behind the `core.Driver` seam. `shell` spawns a process and `http` sends a request. Both inject the `test.run.id` tag that later lets the run's trace be found, and return what the system produced as `core.Output`.

## Interface

- `NewShell(opts ...Option) core.Driver`
- `NewHTTP(opts ...Option) core.Driver`
- `Option`, `WithLogger(l *slog.Logger) Option`; a nil logger keeps the silent default.

Both drivers implement `Run(ctx, core.RunSpec) (core.RunResult, error)`.

| | shell | http |
| --- | --- | --- |
| Input used | `Command`, `Env`, `Tags`, `Extract`, `KillGrace` | `HTTP`, `Input` (request body), `Tags["test.run.id"]` (other tags are ignored), and `--scenario` from `Command` |
| Correlation | `OTEL_RESOURCE_ATTRIBUTES` | `baggage` header, plus `X-Scenario` when a scenario is set |
| Output set | `Stdout`, `Stderr`, `ExitCode`, `Answer` | `Status`, `Body`, `Answer` (the body) |

## Invariants

- A non-zero exit code or a non-2xx status is data for comparators, not a driver error. Failing to start, cancellation and transport failures are errors.
- `shell` keeps the caller's ambient `OTEL_RESOURCE_ATTRIBUTES` and overlays Mentat's tags, which win on collision. A malformed ambient value is an error. The merged value replaces an `OTEL_RESOURCE_ATTRIBUTES` set in `RunSpec.Env`; that one is kept only when there are no tags and no ambient value.
- `otelDecode` must decode `%25` last, because `otelEncode` encodes `%` first. Changing the order breaks round-tripping.
- `shell` runs the process in its own process group. Cancellation sends SIGTERM to the group, and the group gets SIGKILL after every run, so descendants that stay in the group do not outlive it.
- `KillGrace` bounds the wait only when it is above zero.
- `shell` ignores `RunSpec.Input`; a failed answer extraction is an error, not an empty answer.
- `http` adds no `traceparent`, so the system's first server span is the trace root. A `traceparent` in the configured headers is sent. Requests time out after 30 seconds, separately from the context deadline.

## Side Effects

- `shell` starts and signals OS processes, and passes them the full inherited environment.
- `http` makes network requests.
- `shell` logs at debug level through the injected logger: the values in `RunSpec.Env` and the merged resource attributes, but no other inherited variable. `http` currently logs nothing.

## Verification

- Run: `go test ./internal/driver/...`
