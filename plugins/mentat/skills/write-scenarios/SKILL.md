---
name: write-scenarios
description: >-
  Write Mentat behaviour scenarios (Gherkin specs judged on an OpenTelemetry trace) for
  an AI agent or microservice. Use when setting Mentat up in a project, or when adding or
  changing a .feature file or mentat.yaml target.
---

# Write Mentat scenarios

Mentat drives a system under test (SUT), fetches the trace of that run from Tempo by its
`test.run.id`, and judges how it behaved and what it produced.

The installed binary is the authority on the language: `mentat steps` prints every step,
the selector grammar and the CEL variables for that version. Read it before writing a
step. If `mentat` is missing, ask to install it:
`go install github.com/thetonymaster/mentat/cmd/{mentat,mentatctl}@latest`. In a Go
project that already requires the module, install that version instead of `latest`.

## 1. Connect the target

Skip to step 2 when `mentat.yaml` already has the target and one of its scenarios passes.

Copy the starter that fits, then replace its names, command, URL and steps:

- a process Mentat spawns, such as an agent CLI: [`assets/agent`](assets/agent)
- a running HTTP service: [`assets/service`](assets/service)

The SUT must meet this contract:

| | Spawned (`shell`) | Already running (`http`) |
| --- | --- | --- |
| Run id | Arrives in `OTEL_RESOURCE_ATTRIBUTES`; the SDK resource must read the environment | Arrives as the W3C baggage member `test.run.id`; a span processor must copy it onto every span, in every service of the flow |
| Export | `otlpEndpoint` in `mentat.yaml` sets `OTEL_EXPORTER_OTLP_ENDPOINT` | The service's own configuration points at the collector |
| Finish | Shut the tracer provider down before exit, or late spans are lost | Set `completeness` if work continues after the response |
| Input | Accepts `--prompt <text>` or `--scenario <name>`, appended to `command` | The request the step describes |

Tool, token and cost steps read OpenTelemetry GenAI attributes: `gen_ai.operation.name`
(`execute_tool` for a tool call), `gen_ai.tool.name`, `gen_ai.usage.input_tokens` and
`gen_ai.usage.output_tokens`.

Done when `mentatctl agent run --target <name> --prompt "<text>"` succeeds and
`mentatctl agent trace --last` prints the spans you expect. For an HTTP target, run the
smallest scenario instead.

## 2. Choose what to assert

Look at a real trace first, and assert names that appear in it. For each behaviour the
user cares about, pick the strictest step that still allows every correct run:

- **Path**: tools or services in order, at most N calls, never called.
- **Budget**: tokens, cost, latency.
- **Outcome**: result, status, JSON body. `the result means` calls an LLM judge: it costs
  money and sends the output to that provider, so ask before adding the first one.
- **Variance**: a non-deterministic agent needs `@runs(N)` with `the runs satisfy`, which
  judges the rate over N runs. One lucky run proves nothing. Start from the second
  scenario in [`assets/agent/features/agent.feature`](assets/agent/features/agent.feature):
  with N above 1, every other assertion step is an error, and HTTP chains refuse it.

An absence (`never called`, `no span matching`) also passes when the span was renamed.
Pair it with a presence check on the same kind of span.

When no step says what you need, try `the run satisfies` (CEL) first, then use the
`mentat:extend` skill.

## 3. Validate

```bash
mentat validate --config mentat.yaml features/
```

This is static: it starts nothing. Done when it prints `no issues found`. In a project
that registers its own comparators, drivers, stores or judges, run that project's test
that calls `mentat.Validate`; the binary reports custom parts as unknown.

## 4. Run it green

```bash
mentat run --config mentat.yaml --tags @my_tag features/
```

Flags go before the paths: `run` treats everything after the first path as another path.
Exit codes: 0 passed, 1 failed, 130 interrupted. For any failure use the
`mentat:maintain` skill.

## 5. Prove it red

A scenario that cannot fail is worse than none. For each new assertion, break the
behaviour in the SUT, or change the expected value if the SUT cannot be changed, and run
again. Done when every new assertion has failed once with a reason that names the thing
you broke, the change is reverted, and the scenario is green again. Report both results.
