# triagebot-langchain

## Overview
[triagebot](../triagebot/EGM.md) built with [LangChain](https://docs.langchain.com) (Python), to compare the framework with Normandy on the same task. It takes its prompt, model, tools and incidents from the Normandy agent, and the same Mentat scenarios test it. Not part of the Go module.

## Interface
`bin/triagebot --prompt TEXT` behaves as the Normandy one: answer on stdout, errors on stderr, exit status 1 for a failed run and 2 for bad arguments. It reads the same environment variables. Before the first run:

1. `uv sync --frozen`
2. `./export.sh`, which writes `spec.json` (not in git) from the Normandy agent. It needs Elixir and jq.

`climb.sh` and `verify.sh` in `../triagebot` do both steps themselves when `TRIAGE_AGENT=langchain` is set.

## Result
Haiku 5.5 at medium effort, 2026-12-18. Both frameworks diagnose equally well and take about the same time. LangChain cost 44% more per run, because it does not cache the prompt by default and Normandy does. It has `AnthropicPromptCachingMiddleware`, which has not been measured here. Method, figures and limits: [the experiment report](../../docs/experiments/2026-12-18-triagebot-prompt-and-framework.md).

## Invariants
- **The framework is the only difference.** Change the prompt, tools or incidents in `../triagebot`, then export again. Effort is the exception: it is set in both [agent.py](./agent.py) and Normandy's `agent.ex`, and must match.
- **[tracing.py](./tracing.py) is imported before LangChain**, which reads the tracing settings when it loads.
- **The Anthropic client's own spans stay off.** They go to a separate trace, and Mentat would count every token twice.
- **Nothing is sent to LangSmith.** Spans go only to the OTLP endpoint.
- **A tool error goes back to the model.** By default LangChain ends the run instead.
- [script.py](./script.py) repeats the scripts of `../triagebot/lib/triagebot/script.ex`. A script added there must be added here.

## Side Effects
Sends the prompts and the simulated incidents to the Anthropic API, which costs money, unless `TRIAGE_SCRIPT` is set. Exports spans over OTLP HTTP.

## Verification
With the harness from `../triagebot/EGM.md` running, in `../triagebot`:
- `TRIAGE_AGENT=langchain ./verify.sh`: the scripted checks, free and repeatable
- `TRIAGE_AGENT=langchain ./climb.sh run NAME hard-val 10 && ./climb.sh compare h3 NAME hard-val`: against a Normandy version, with real calls
