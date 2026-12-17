# researchbot command

## Overview
Command-line agent that replays one scenario, exports its spans over OTLP/HTTP and prints the final answer. `make bin/researchbot` builds it, and `mentat.yaml` uses the binary as a shell target. Behaviour lives in the [researchbot package](../../EGM.md).

## Interface
- `--scenario <name>`: required. Either an embedded scenario from `ScenarioNames()`, or one of `late-flush`, `sentinel-good`, `sentinel-short`, `sentinel-dup`.
- `--prompt <text>`: optional. Echoed to stderr only; it does not affect the output.
- Exit codes: 2 for a missing or unknown scenario; 1 if the exporter cannot be created or the run fails. A failed span export is only logged, so the command can exit 0 with the answer printed when the collector is unreachable.

## Invariants
- Stdout carries only the final answer. The prompt and errors go to stderr.
- The answer is printed after the tracer provider has shut down, so the export of every sampled span has been attempted before the process exits. Exit code 0 does not prove that they were delivered. The SDK honors `OTEL_TRACES_SAMPLER`; with `always_off`, nothing is exported.
- `late-flush` and the `sentinel-*` scenarios are dispatched by name in `main`, not loaded from YAML. A new scenario of that kind needs its own case there.

## Side Effects
- Exports spans with `otlptracehttp`, which honors `OTEL_EXPORTER_OTLP_ENDPOINT`.
- `OTEL_RESOURCE_ATTRIBUTES` is added to the span resource; this is how `test.run.id` reaches the trace.
- `late-flush` sleeps for `LateFlushDelay` (1.5 s) partway through.

## Verification
- Run: `go test ./tracelab/researchbot/cmd/researchbot/...` (no test files here, so this only compiles the command)
