# kafkaecho

## Overview

An example Mentat extension in its own Go module. It implements a custom driver and
trace store using only the public `github.com/thetonymaster/mentat` package, which
shows that the public API is enough to build an adapter. No Kafka is involved: the
driver echoes its input, and an in-memory bus stands in for the trace backend. The
[README](./README.md) has the full walkthrough.

## Interface

- `Adapter`, `StoreName`: registration names, both `"kafkaecho"`.
- `New() (mentat.DriverFactory, mentat.StoreFactory)`: factories sharing a new `Bus`.
- `Bus`, `NewBus()`: in-memory traces keyed by run id, with `Publish` and `Lookup`.
  A mutex guards it, because the correlator fetches concurrently.
- `Driver`, `NewDriver(bus)`: a `mentat.Driver`. `Run` answers `"pong: <payload>"`,
  taking the payload from `Input`, then the `--scenario` value, then the whole command,
  and publishes a one-span trace.
- `Store`, `NewStore(bus)`: a `mentat.TraceStore` with `FetchPayload`, `DecodePayload`,
  `Query` and `Caps`.

## Invariants

- No Go file under `examples/` may contain `mentat/internal`; `make example` fails if
  one does.
- The driver and store must share one `Bus`, or the store never finds the trace.
- `Driver.Run` returns an error if `RunSpec.RunID` is empty, and publishes the trace
  under exactly that id.
- For a missing run, `Store.FetchPayload` returns an error but `Store.Query` returns an
  empty result with no error, so the correlator can keep polling.
- `FetchPayload` must return identical bytes for an unchanged trace, because the
  correlator polls until the payload is stable.

## Side Effects

- `Driver.Run` adds a trace to the in-memory `Bus`. Entries are never removed.
- No network or disk access.

## Verification

- From the repository root: `make example`. It checks formatting, vets, builds, tests
  and checks imports. It also runs `golangci-lint` if the module has a `.golangci.yml`;
  it has none.
- Tests only: `cd examples/kafkaecho && go test ./...`
- The root `go test ./...` does not reach this module. Its `go.mod` replaces
  `github.com/thetonymaster/mentat` with `../../`, so it always builds against the
  local checkout.
