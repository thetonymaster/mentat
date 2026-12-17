# judge

## Overview

Holds the backends behind the `core.Judge` seam, which decides whether a candidate answer means an expected meaning. The only backend is Claude. This is the only package that imports the Anthropic SDK, which keeps the comparator layer free of transport code.

## Interface

- `NewClaude(cfg config.Config) (core.Judge, error)` builds the backend from `cfg.Judge.Model` and `cfg.Judge.Temperature`.
- `RegisterBuiltins(reg *registry.Registry)` registers `NewClaude` under the name `"claude"`.

The returned judge's `Judge(ctx, core.JudgeRequest) (core.JudgeVerdict, error)` makes one request and returns the match, the reason and the token usage.

## Invariants

- Construction never checks for an API key, because the engine builds the judge even when no semantic step runs. `ANTHROPIC_API_KEY` is checked on each `Judge` call, before any request.
- A failure never becomes a verdict. A missing key, API error, refusal, unparseable response or response with no text block returns an error.
- Missing fields in the response JSON are not detected. `{}` is read as `match: false` with an empty reason.
- A temperature above zero on a model not listed as accepting it is an error before the request. Accepting models are matched by the substrings `sonnet` and `haiku`.
- An explicit disabled-thinking parameter is sent only to models matching `opus`, `sonnet` or `haiku`. An unrecognised model omits both parameters.
- `Usage.Model` is the configured model, not the one echoed in the response, because the cost ledger prices by configured name. `Usage.CostUsd` is left unset here.

## Side Effects

- Sends a network request to the Anthropic API for each `Judge` call, which costs money. The SDK may retry.
- `NewClaude` builds the SDK client, which reads its credentials and settings from the environment at that point: `ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN`, `ANTHROPIC_PROFILE`, `ANTHROPIC_BASE_URL` and others. A key changed later is not used.
- Each `Judge` call reads `ANTHROPIC_API_KEY` again, only to check that it is set.

## Verification

- Run: `go test ./internal/judge/...`
- `claude_e2e_test.go` has the `e2e` build tag and is not part of that run.
