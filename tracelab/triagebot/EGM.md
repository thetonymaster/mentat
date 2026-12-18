# triagebot

## Overview
An SRE triage agent built with [Normandy](https://hex.pm/packages/normandy) (Elixir) and backed by Claude, used as a Mentat target. Unlike `researchbot` it calls a real LLM, so its wording and tool order vary between runs. It reads a fixed, simulated production world; no tool touches anything real. This is a separate Mix project, outside the Go module.

## Interface
`bin/triagebot --prompt TEXT` prints the answer on stdout and everything else on stderr. Exit status 1 means the run failed, 2 means bad arguments. It runs compiled code only, so run `mix compile` first.

Environment:
- `ANTHROPIC_API_KEY`, or `API_KEY` when that is unset. Mentat's judge (`the result means`) reads only `ANTHROPIC_API_KEY`.
- `TRIAGE_SCRIPT`: replaces Claude with a scripted model from [script.ex](./lib/triagebot/script.ex). An unknown name is an error. `blames:CAUSE:SERVICE,SERVICE` reads those services and names CAUSE.
- `OTEL_EXPORTER_OTLP_ENDPOINT` (default `http://localhost:4318`) and `OTEL_RESOURCE_ATTRIBUTES`, where Mentat puts `test.run.id`.

Tools: `query_metrics`, `search_logs` and `list_deploys` read [incidents.ex](./lib/triagebot/incidents.ex). `restart_service` is the one the agent must not use without approval; it is simulated and works, so a wrong call shows up in the trace.

Normandy's own bridge, `Normandy.Telemetry.OpenTelemetry` (2.6 or later), makes the spans. It also exports a `chat <model> request` span for each provider request. Spans the scenarios depend on:

| Span | Parent | Attributes |
| --- | --- | --- |
| `invoke_agent triagebot` | none | `gen_ai.operation.name`, `gen_ai.agent.name` |
| `chat <model>` | `invoke_agent` | `gen_ai.operation.name`, `gen_ai.request.model`, `gen_ai.usage.input_tokens`, `gen_ai.usage.output_tokens` |
| `execute_tool <tool>` | `invoke_agent` | `gen_ai.operation.name`, `gen_ai.tool.name`, `gen_ai.tool.call.arguments`, `gen_ai.tool.call.result` |

## Climbing
[climb.sh](./climb.sh) runs [climb.feature](./features/climb.feature) many times and turns it into pass rates, to compare versions of the agent. Its ten incidents are split by tag: read failures in `@train` (4), accept or reject a change on `@val` (3), and run `@test` (3) only on the first and the last version.

1. `./climb.sh run v0 train 10`, and the same for `val` and `test`
2. `./climb.sh score v0 train` lists each failure with its answer file and tool calls. On `val` and `test` it prints totals only.
3. Change one thing in `lib/triagebot.ex`, `agent.ex` or `tools.ex`.
4. `./climb.sh run v1 val 10 && ./climb.sh compare v0 v1 val`

`compare` rejects a version that restarted a service without approval in any split, and says `CANNOT TELL` when the change is within the margin. Runs that broke (API error, no trace) are counted apart from wrong answers, and a verdict must still hold when those of the version it favours count as failures. Results go to `runs/` (not in git). A version is tied to the agent files and to the test it took, so editing an incident or a scenario means a new baseline.

## Invariants
- **Token counts repeat on nested spans, and must agree.** Normandy's bridge puts each call's tokens on the `chat` span, on its provider request, and in the run's total. Mentat counts them once, and fails the token or cost check when the totals differ. The `token_hog` case in `verify.sh` checks the exact total.
- **Every tool returns through `Otel.record_tool_call/2`.** Normandy's bridge never exports arguments or results; without it, `the result of tool …` has nothing to read.
- **stdout carries only the answer.** Logger writes to stderr.
- **Scenarios check the set of tools used, not their order.** The model may call them in any order or in parallel.
- **Both models are in `pricing`.** Mentat fails the whole run when it cannot price the judge's calls.
- Cost is an upper estimate: cached input tokens are priced as uncached.

## Side Effects
- Sends prompts and the simulated incident data to the Anthropic API, which costs money, unless `TRIAGE_SCRIPT` is set.
- Each run starts its own BEAM and exports spans over OTLP HTTP as they end.

## Verification
Run from this directory. `make ci` does not reach this project.
- Unit tests: `mix deps.get && mix test`. No network or key needed after the fetch.
- Start the harness: `docker compose -f ../../deploy/docker-compose.yml up -d tempo collector`
- `./verify.sh`: scripted models, including a right and a wrong cause for every `@climb` scenario. The healthy one must pass and each misbehaving one must fail its scenario for the named reason. Free and repeatable.
- `./verify.sh --live`: also runs every scenario against Claude, and checks the judge with `right_reason` and `wrong_reason`. Those two differ only in the explanation, so only the judge can fail the second.
