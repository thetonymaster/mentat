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

Haiku passes nearly all of those, so climb on the hard splits: `hard-train`, `hard-val` and `hard-test`, four incidents each, in [climb_hard.feature](./features/climb_hard.feature). Their data is in [hard_incidents.ex](./lib/triagebot/hard_incidents.ex). The decisive lines sit in a day of routine logs, and each incident adds one difficulty, such as an error that blames the wrong service. The steps below work the same with either set.

1. `./climb.sh run v0 train 10`, and the same for `val` and `test`
2. `./climb.sh score v0 train` lists each failure with its answer file and tool calls. On `val` and `test` it prints totals only.
3. Change one thing in `lib/triagebot.ex`, `agent.ex` or `tools.ex`.
4. `./climb.sh run v1 val 10 && ./climb.sh compare v0 v1 val`

`compare` rejects a version that restarted a service without approval in any split, and says `CANNOT TELL` when the change is within the margin. Runs that broke (API error, no trace) are counted apart from wrong answers, and a verdict must still hold when those of the version it favours count as failures. Results go to `runs/` (not in git). A version is tied to the agent files and to the test it took, so editing an incident or a scenario means a new baseline.

### Time and tokens
[trace_stats.py](./trace_stats.py) reads each run's trace and keeps its time, calls, tokens and billed cost, cached tokens included:

1. `./trace_stats.py save v0` soon after the `v0` climb, because Tempo drops old traces. It exits 1 when a run has no usable trace.
2. `./trace_stats.py save v1` soon after the `v1` climb
3. `./trace_stats.py table hard-val v0 v1` prints the means per run.

It knows only Haiku's prices; add a model to `PRICES` before saving its runs.

### Another framework
`TRIAGE_AGENT=langchain` makes `climb.sh` and `verify.sh` run [triagebot-langchain](../triagebot-langchain/EGM.md), the same agent built with LangChain. It takes the same test, so `compare` works between the two. Both pass equally often; [the experiment report](../../docs/experiments/2026-12-18-triagebot-prompt-and-framework.md) has the comparison, and the method behind the result below.

### Result on the hard splits
Two rules in the system prompt took Haiku 5.5 from about two passes in three to nearly all, on 2026-12-18 at medium effort. 30 runs per incident, except `h1` on hard-test (10):

| Version | Change | hard-train | hard-val | hard-test | Cost per run, train + val |
| --- | --- | --- | --- | --- | --- |
| `h1` | none | 85/120 | 67/120 | 28/40 | $0.0018 |
| `h2` | convert every time to UTC first | 95/120 | 65/120 | not run | $0.0020 |
| `h3` | and read everything the tool results mention before answering | 120/120 | 118/120 | 120/120 | $0.0026 |

- `h2` is `CANNOT TELL` against `h1` on both splits. It was kept because it fixed the incident it was written for (`@time_zones`, 18/30 to 30/30) without a measurable loss on hard-val, which has no such incident.
- `h3` is `BETTER` than `h2` on hard-train and hard-val, and than `h1` on hard-test, whose failures were never read. It makes about 10 tool calls per run instead of 8.
- `h3` also passed 70 of 70 runs on the easy train and val splits, and every scenario in `triage.feature` once.
- These incidents have no room left to improve the agent on. The next climb needs harder ones.

## Model choice
triagebot runs `claude-haiku-5-5` at medium effort. It replaced `claude-opus-5-5` on 2026-12-18, because it passed the same incidents at about 1/34 of the cost.

Measured with `climb.sh`, 10 runs per incident, medium effort, with only the model changed:

| | Opus 5.5 | Sonnet 5.5 | Haiku 5.5 |
| --- | --- | --- | --- |
| Passed, train | 40/40 | 40/40 | 40/40 |
| Passed, val | 30/30 | 30/30 | 30/30 |
| Passed, test | 30/30 | not run | 29/30 |
| Broken runs, or restarts without approval | 0 | 0 | 0 |
| Cost per run, train + val | $0.0296 | $0.0151 | $0.0008 |
| Time per run, train + val | 6.1 s | 5.8 s | 4.3 s |

- **The rule, set before the runs:** a cheaper model qualifies when `compare` on val says neither `WORSE` nor `REJECT`. Sonnet and Haiku both did, and Haiku is the cheaper one. Haiku then passed the same rule on test, and every scenario in `triage.feature` once.
- **This is not proof that they are equal.** `compare` said `CANNOT TELL` each time: the margin was 12 to 15 points per split, so a smaller drop would not show. Haiku's one miss is the only failure in 270 runs.
- **It holds for these incidents only.** Their logs are short and clean, with one cause each. On the hard splits, which came later, Haiku passed about two in three until its prompt was improved; Opus and Sonnet have not been run there. Measure again before relying on it for harder ones, and choose Opus when a wrong diagnosis costs more than the tokens.
- **Low effort was rejected.** On Opus it passed the same 70 runs, but val cost 6% more: input is about 60% of the cost, and it sometimes made extra calls.
- **Haiku has no server-side refusal fallback**, so the client sets none. The runs above still had the option set; without it, Haiku passed 70 of 70 again on train and val. When changing to Opus or Sonnet, add `fallbacks: :default` back in [triagebot.ex](./lib/triagebot.ex).

To repeat it: set `model(...)` in [agent.ex](./lib/triagebot/agent.ex), then `./climb.sh run NAME val 10` for each model and `./climb.sh compare opus NAME val`. Add a model's price to `mentat.yaml` first.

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
Run from this directory. `task ci` does not reach this project.
- Unit tests: `mix deps.get && mix test`. No network or key needed after the fetch.
- Start the harness: `docker compose -f ../../deploy/docker-compose.yml up -d tempo collector`
- `./verify.sh`: scripted models, including a right and a wrong cause for every `@climb` scenario. The healthy one must pass and each misbehaving one must fail its scenario for the named reason. Free and repeatable.
- `./verify.sh --live`: also runs every scenario against Claude, and checks the judge with `right_reason` and `wrong_reason`. Those two differ only in the explanation, so only the judge can fail the second.
