# 017: Assertions fail when the instrumentation they read is missing

*   **Author:** Antonio Cabrera
*   **Status:** Draft
*   **Date:** 2026-12-21

--------------------------------------------------------------------------------

## Overview

Some Mentat assertions pass when the trace simply does not contain the data
they read. A test framework that goes green on missing data breaks the repo's
"no silent fallbacks" invariant (CLAUDE.md, invariant 4) in the place where it
matters most: safety assertions such as "the agent never calls `delete_db`".

This change makes three comparators return an error, with a message that names
the missing attribute and how to fix it, when the trace carries none of the
signal they depend on. It adds no configuration key and no new failure kind.
It is the narrow lesson taken from Tracetest's Trace Analyzer, not a copy of
its lint framework.

## The Problem

Two assertion families can pass without checking anything.

| Assertion | What happens on an uninstrumented trace | Code |
|---|---|---|
| `total tokens are under N`, CEL `tokens`, aggregate CEL `tokens` | `tokenSum` skips every span without a token attribute, so the total is 0 and any limit passes | `internal/comparator/budgets.go:88-107` |
| `the tool "x" is never called` | Tools are found only on spans whose `gen_ai.operation.name` is `execute_tool`. With none, the forbidden list matches nothing and the step passes | `internal/comparator/sequence.go:62-71, 94-104` |
| `the tool "x" is called at most N times` | Same scan, so the count is 0 and any ceiling passes | `internal/comparator/retries.go:33-45` |

Three neighbouring cases are already loud, and serve as the model for this
change:

*   Cost: `costSum` tracks whether any span carried cost and errors with "cost
    not available" when none did (`budgets.go:184-193`).
*   A tool span without `gen_ai.tool.name` is a hard error (`sequence.go:96-100`).
*   `the agent calls tools in order:` fails on an empty trace already, because
    each required tool must appear.

**The proposed fix.** `tokenSum` errors when no span carries an input or output
token attribute. The "never called" check and the "at most N" check error when
no span in the trace carries `gen_ai.operation.name`. In both cases the error
fails the step through the existing comparator-error path.

**What this does not fix, stated plainly.** The tools guard detects a trace
with no gen_ai operations at all. It does not detect the more likely drift: an
agent that emits `chat` spans correctly but names its tool spans something
other than `execute_tool`, or leaves one tool uninstrumented. Those traces
still pass `never called`. v1 covers them only by documenting a positive
control (see Goals). Detecting them needs a witness outside the instrumented
library, which is deferred.

## Goals

*   `total tokens are under N`, CEL `tokens` and aggregate CEL `tokens` fail
    with an error when no span in the trace carries
    `gen_ai.usage.input_tokens` or `gen_ai.usage.output_tokens`.
*   `the tool "x" is never called` and `the tool "x" is called at most N times`
    fail with an error when no span in the trace carries
    `gen_ai.operation.name`.
*   Each error names the comparator, the missing attribute keys and a fix hint,
    in the style of `budgets.go:190` ("cost not available: no span carries
    …").
*   Traces that are instrumented today produce byte-identical results. The
    researchbot and orderflow fixtures stay green.
*   An L3 meta-test proves each guard goes red against a SUT with that
    instrumentation removed, and that the healthy SUT stays green.
*   `docs/steps.md` documents the positive-control pattern for tool drift:
    pair `never called "x"` with an assertion that an expected tool *is*
    called, so a renamed tool operation fails the scenario.

## Non-Goals

*   A general OpenTelemetry or semantic-convention lint, or any rule catalogue
    (Tracetest Analyzer's plugin and rule framework).
*   A per-target YAML declaration of expected signals.
*   A new `core.Evidence` failure kind.
*   Partial drift (see The Problem).
*   Raw-selector absence assertions, such as
    `no span matching "gen_ai.tool.name=delete_db" exists`. The selector
    grammar defines a missing attribute as a non-match (`docs/steps.md`,
    Selectors), so these stay vacuous on an uninstrumented trace by design.
    The mitigation is the same positive control.
*   Reading `gen_ai.response.finish_reasons`.
*   Guarding the CEL `tools` variable. `toolSequence` is also called by the
    reporter and by CEL on traces that are not agent traces, so a guard there
    would break microservice targets.
*   Fixing token double-counting when usage appears on both `invoke_agent` and
    `chat` spans (see Open Questions).

## Open Questions

*   **Legitimate zero.** An agent that answers from a cache, with no model call,
    has no token-carrying span. After this change `total tokens are under N`
    fails for that run. The draft assumes this is the intended behaviour (the
    budget cannot be checked, so it must not pass), and that it needs a
    changelog entry. To confirm.
*   **Double-counted tokens.** `tokenSum` adds usage from every span. A SUT that
    reports usage on both `invoke_agent` and its `chat` children is counted
    twice with no error. The question is whether to fix this in 017 or record
    it as a separate bug.
*   **CEL `tools` stays vacuous.** `!("delete_db" in tools)` passes on an
    uninstrumented trace after this change, while the equivalent step fails.
    Is that inconsistency acceptable for v1 if it is documented?

## Critical User Journeys (CUJs)

### CUJ 1: A token budget on an agent that lost its usage attributes

*   **Given**: An agent target whose SDK upgrade stopped emitting
    `gen_ai.usage.*`, and a scenario asserting `total tokens are under 5000`.
*   **When**: The user runs `mentat run`.
*   **Then**: The step fails with an error naming the budgets comparator, the
    two usage keys and a fix hint. Today the same run passes.

### CUJ 2: A safety assertion on an agent with no gen_ai instrumentation

*   **Given**: An agent target that emits only HTTP spans, and a scenario
    asserting `the tool "delete_db" is never called`.
*   **When**: The user runs `mentat run`.
*   **Then**: The step fails with an error saying no span carries
    `gen_ai.operation.name`. Today the same run passes.

### CUJ 3: A healthy agent that called no tools

*   **Given**: The researchbot target, fully instrumented, on a prompt it
    answers without tools.
*   **When**: The scenario asserts `the tool "delete_db" is never called`.
*   **Then**: The step passes. The trace carries `invoke_agent` and `chat`
    operations, so the guard is satisfied, and zero `execute_tool` spans is a
    real zero.

### CUJ 4: A renamed tool operation (known gap)

*   **Given**: An agent whose tool spans use `gen_ai.operation.name=tool_call`,
    and a scenario asserting only `the tool "delete_db" is never called`.
*   **When**: The user runs `mentat run`.
*   **Then**: The step still passes, a known v1 gap. If the scenario also
    asserts `the agent calls tools in order:` with an expected tool, as the
    documented positive control suggests, that step fails and exposes the
    drift.

## Technical Plan (Architecture)

All changes are inside `internal/comparator`. No seam, config type, facade
type or failure kind changes. The guards read only `Evidence.Trace`, so
invariant 1 (comparators consume Evidence only) holds.

### Guard 1: token presence, inside `tokenSum`

`tokenSum` (`budgets.go:88`) gains a "seen" flag, the same pattern `costSum`
already uses. The flag is set when any span carries a non-empty
`gen_ai.usage.input_tokens` or `gen_ai.usage.output_tokens`. If the loop ends
with nothing seen, `tokenSum` returns an error. The existing parse and range
errors keep their order and wording.

The guard lives in `tokenSum` rather than at each call site because all three
token consumers go through it, so they cannot disagree:

| Caller | Assertion it serves | Effect of the guard |
|---|---|---|
| `budgets.go:47` | `total tokens are under N` | step fails with the error |
| `cel.go:133` | CEL `tokens` (bound only when the expression references it) | step fails with "cel: binding tokens: …" |
| `aggregate_cel.go:180` | aggregate CEL `tokens` over `@runs(N)` | the whole aggregate step fails if any non-failed run has no token-carrying span |

`TokensInOut` (`budgets.go:200`), which the reporter and `mentatctl` use for
display, is **not** changed. It stays lenient, like `CostOrZero`, so a report
of an uninstrumented run still renders instead of erroring.

A span with a value of `"0"` counts as seen. "Seen" means "the attribute is
present", not "the total is non-zero", so a real zero-token call passes.

### Guard 2: gen_ai operation presence, in the tool comparators

A new private helper in the comparator package returns an error when no span
in the trace has a non-empty `gen_ai.operation.name`. Two comparators call it
before scanning tools:

*   `sequence`, in tool mode only (`Kind` is `""` or `"tool"`). It applies to
    both `never called` (Forbidden) and `calls tools in order:` (Order).
    Ordered assertions already fail on an empty trace. With the guard they fail
    with an error that names the cause, instead of "tool x was not called".
    Service mode (`Kind: "service"`) is untouched, so microservice targets are
    unaffected.
*   `retries`, which serves `called at most N times`.

The helper is **not** placed in `toolSequence`. `toolSequence` is also called
by `report/derive.go:87` and by the CEL `tools` binding on traces that are not
agent traces, and those must keep returning an empty list.

### Error text

Both errors follow the model of `budgets.go:190`: what is missing, and how to
fix it. The guard text carries no comparator prefix, because the step layer
already prefixes the comparator name (`steps.go:310-311`). `tokenSum` is shared
with CEL, so a hard-coded "budgets:" would also mislabel the CEL failure. As the
user sees it:

```text
budgets: tokens not available: no span carries gen_ai.usage.input_tokens or
gen_ai.usage.output_tokens — the agent's model calls are not instrumented, or
report usage under other keys

sequence: tool calls not observable: none of the 7 spans carries
gen_ai.operation.name — the agent is not instrumented with gen_ai semantic
conventions, so tool assertions cannot be checked
```

The span count is included so an operator can tell "the trace is empty-ish"
from "the trace is large but has no gen_ai spans".

### How a guard failure reaches the user

```text
 Then step ──► comparator.Compare ──► guard error
                                          │
            steps.go:310-311 wraps it with the comparator name
                                          │
                     step fails ──► scenario fails ──► non-zero exit
```

This is the path every comparator error already takes. Reporters (console,
JSON, JUnit, HTML) show it as a failed step with the message. No reporter
changes are needed.

### Behaviour changes for existing users

*   A scenario with a token assertion against a target that emits no usage now
    fails. This is the intended change and goes in the changelog.
*   An aggregate `@runs(N)` expression that reads `tokens` now fails as a whole
    if a single run lacks usage (for example a cache hit). Today that run
    silently contributes 0.
*   `calls tools in order:` on a trace with no gen_ai operations now fails with
    an error instead of a failing verdict. Both fail. Only the message changes.
*   Any fixture in `testdata/` or `internal/*/testdata` that pairs a token or
    tool assertion with a trace lacking those attributes will turn red. The
    implementation must list and fix these. They are either real vacuous passes
    or fixtures that need the attributes added.

## Alternatives Considered

### Alternative A: Wrap Tracetest as a driver adapter

The original Phase 5 plan, a `tracetest` adapter that shells out to
`tracetest run`.

*   **Pros**: Teams with existing Tracetest YAML could run it under Mentat.
*   **Cons**: Upstream is dormant (last release v1.7.1 on 2024-10-10, last
    commit 2025-06-03). Tracetest triggers, fetches and judges on its own, so
    Mentat would have two judges. Whether Tracetest can carry `test.run.id` for
    correlation is unverified.
*   **Reason for Rejection**: No team using Tracetest was identified. The value
    lies in Tracetest's ideas, not its binary.

### Alternative B: Reimplement Tracetest's Trace Analyzer as a lint

A plugin and rule framework that scores instrumentation quality: semantic
conventions, security, common problems.

*   **Pros**: Broad coverage, and useful beyond test assertions.
*   **Cons**: A second product with its own rule catalogue. It would track the
    `gen_ai.*` conventions, which are still changing. A lint finding is not a
    behaviour verdict, so it fits Mentat's run-and-assert model poorly.
*   **Reason for Rejection**: The problem is narrower than the lint: assertions
    that pass on missing data. A lint does not change those assertions'
    results.

### Alternative C: Per-target signal declaration with a new `instrumentation` failure kind

Each target declares in YAML which signals its traces carry. The engine
checks every run against that declaration before verdicts count, and fails
the run with a new failure kind on a breach. This was the hypothesis taken
into the Goldfish review.

*   **Pros**: A distinct failure label in reports. A place to hang a future
    partial-drift witness.
*   **Cons**:
    *   A shape rule ("tool spans look like X") is met by a trace with zero
        tool spans, so it does not close the tools hole.
    *   The first token rule drafted ("chat spans carry tokens") would have
        failed Mentat's own healthy researchbot fixture, which puts usage on
        `invoke_agent`.
    *   A new failure kind breaks the documented rule that a failed run carries
        no trace (`core.go:37-41`).
    *   Aggregate CEL keeps output bindings only for `resolve` failures
        (`aggregate_cel.go:154`).
    *   It overlaps 016's ledger span contract, which already handles the same
        concern under `resolve`.
    *   It adds two public commitments: a YAML key, and a failure-kind value.
    *   It restates per target what `checkSensitive` already knows per step.
    *   Its size is about 1.5k-2.5k lines (reviewer estimate).
*   **Reason for Rejection**: It costs far more than the minimal fix and
    closes no additional confirmed hole. Deferred until a partial-drift
    witness is committed work.

### Alternative D: Put the tools guard inside `toolSequence`

*   **Pros**: One place, covering `sequence`, `retries` and CEL `tools` at
    once.
*   **Cons**: `report/derive.go:87` and the CEL binding call it on non-agent
    traces, where an empty tool list is correct.
*   **Reason for Rejection**: It would break reports and microservice targets.
    The guard goes at the comparators that make "never" or "at most" claims.

### Alternative E: Cross-check `gen_ai.response.finish_reasons`

A `chat` span whose finish reason says the model requested tools implies that
matching `execute_tool` spans must exist.

*   **Pros**: Would catch tool spans emitted under another operation name.
*   **Cons**:
    *   No Mentat code reads the attribute today.
    *   Fixtures store it as a JSON-encoded string.
    *   Its standing in the semantic conventions, and its values ("tool_calls"
        versus "tool_use"), are unverified.
    *   It shares a failure mode with what it checks: the same library emits
        both spans. 016 rejected self-reported obligations for this reason.
    *   On bounded (settle-mode) runs, the tool span can land after the window,
        so the check would be flaky.
*   **Reason for Rejection**: Unverified signal, weak evidence and flaky on
    bounded runs.

### Alternative F: Attach a warning qualifier instead of failing

*   **Pros**: No existing scenario turns red.
*   **Cons**: Qualifiers never fail a verdict (`core.go:52-56`), so the
    vacuous pass survives with a footnote.
*   **Reason for Rejection**: It was decided in ideation that a breach fails
    the run. A green result must mean the agent behaved.

--------------------------------------------------------------------------------

## Non-Functional Requirements

*   **Performance:** Each guard is one pass over the spans the comparator
    already walks: O(spans) with no allocation beyond a boolean. This is
    negligible next to trace resolution.
*   **Rollout and rollback:** There is no flag. The change is a behaviour change
    shipped in a minor release under `### Changed` in `CHANGELOG.md`. Rollback is
    a revert of one commit. No stored data, config or public type changes, so a
    revert has no migration.
*   **Security:** None.

### Additional Resources

*   `concepts_brief.md`, the brainstorm and Goldfish review that produced this
    design.
*   Tracetest Trace Analyzer concepts:
    `kubeshop/tracetest/docs/docs/analyzer/concepts.mdx`.
*   `specs/008-trace-completeness/` (the `test.span.count` sentinel) and
    `specs/016-message-ledger/` (the broker witness), the two precedents for a
    future partial-drift witness.

### Future Improvements

*   **Partial-drift witness**: an in-trace `test.tool.count` sentinel
    (following 008) or an LLM-API proxy (following 016). If it becomes
    committed work, revisit Alternative C.
*   **CEL `tools` guard** at the binding site (`cel.go:149`), if the open
    question resolves toward consistency.
*   **Token double-counting** across `invoke_agent` and `chat`, if not taken
    into 017.

--------------------------------------------------------------------------------

## Detailed Implementation Plan

### Pre-change measurement (done during drafting)

Both guards were applied to a throwaway copy of the repo in the session
scratchpad, outside the source tree:

*   **Hermetic suite:** `go test -count=1 ./...` passed in all 24 packages.
    No existing test or fixture depends on the vacuous pass, and none covers
    it.
*   **Scratch probe test**, a trace with one HTTP span and no gen_ai
    attributes:
    *   On unchanged code, the tokens, never-called and at-most comparators all
        returned `pass=true`.
    *   With the guards, all three returned an error.
    *   Service mode was unchanged in both runs.
*   **e2e lane:** not run, because it needs `make harness-up`. Every e2e agent
    target emits both operation names and usage: the researchbot plans,
    late-flush, and the sentinel scenarios at `scenarios.go:86-117` and
    `:225-245`. The service-only features (eventflow, checkout) use service
    steps only. So e2e is expected to stay green, but that is not yet observed.

### Target Files to Create/Modify

#### 1. `internal/comparator/budgets.go` (Modify)

*   **Type / Scope**: Go library, comparator.
*   **Proposed Changes**: `tokenSum` keeps a `seen` boolean. It is set when a
    span carries a non-empty input or output token attribute, and it is set
    before parsing, so a malformed value still reports its existing parse
    error. After the loop, if nothing was seen, return the error
    `tokens not available: no span carries gen_ai.usage.input_tokens or
    gen_ai.usage.output_tokens — the agent's model calls are not instrumented,
    or report usage under other keys`. The error has no "budgets:" prefix (see
    Technical Plan). The doc comment states the new rule and that a present
    `"0"` counts as seen. `TokensInOut` is unchanged.

#### 2. `internal/comparator/sequence.go` (Modify)

*   **Type / Scope**: Go library, comparator.
*   **Proposed Changes**:
    *   Add a private helper,
        `requireGenAIOps(t *trace.Trace) error`. It returns nil as soon as a
        span has a non-empty `genai.Op`. Otherwise it returns
        `tool calls not observable: none of the N spans carries
        gen_ai.operation.name — the agent is not instrumented with gen_ai
        semantic conventions, so tool assertions cannot be checked`.
    *   Call it in `Compare`'s tool branch (`Kind` is `""` or `"tool"`), before
        `toolSequence`.
    *   Do not call it from `toolSequence` or `ToolSequence`.

#### 3. `internal/comparator/retries.go` (Modify)

*   **Type / Scope**: Go library, comparator.
*   **Proposed Changes**: Call `requireGenAIOps` after the nil-trace check and
    before `toolSequence`. Wrap with the existing `"retries: %w"` style to
    match the adjacent `toolSequence` error.

#### 4. `internal/comparator/budgets_test.go` (Modify)

*   **Type / Scope**: Unit test, table-driven, `t.Parallel()`.
*   **Proposed Changes**: Add these rows:
    *   No span carries usage, so `total tokens are under N` errors and the
        error contains both keys.
    *   Usage `"0"` on `invoke_agent`, which passes.
    *   Only the input token is present, so it is seen and summed.
    *   A malformed token value still returns the parse error, not the new
        error.
    *   `TokensInOut` on a trace with no usage returns `(0, 0, nil)`.

#### 5. `internal/comparator/sequence_test.go` (Modify)

*   **Type / Scope**: Unit test, table-driven.
*   **Proposed Changes**: Add these rows:
    *   Tool-mode Forbidden on an HTTP-only trace, which errors.
    *   Tool-mode Order on an HTTP-only trace, which errors with the new
        message.
    *   Tool-mode Forbidden on a trace with only `invoke_agent` and `chat`
        spans, which passes (CUJ 3).
    *   Service-mode Forbidden on an HTTP-only trace with `service.name`,
        which is unchanged.

#### 6. `internal/comparator/retries_test.go` (Modify)

*   **Type / Scope**: Unit test, table-driven.
*   **Proposed Changes**: Add these rows:
    *   An HTTP-only trace, which errors.
    *   A trace with gen_ai operations and zero `execute_tool` spans, which
        passes with count 0.

#### 7. `internal/comparator/cel_test.go` (Modify)

*   **Type / Scope**: Unit test.
*   **Proposed Changes**:
    *   `tokens < 100` on a trace with no usage errors, and the error contains
        "binding tokens" and "tokens not available".
    *   An expression that does not reference `tokens` is unaffected on the
        same trace.
    *   A row pins today's behaviour of `tools` on an HTTP-only trace (an empty
        list, no error), named so it documents the open question. If the open
        question resolves toward a guard, that row flips.

#### 8. `internal/comparator/aggregate_cel_test.go` (Modify)

*   **Type / Scope**: Unit test.
*   **Proposed Changes**:
    *   `@runs` evidence where one non-failed run has no usage and the
        expression reads `tokens`: the aggregate errors.
    *   The same sample where that run is `Failed`: unaffected, because
        `record` returns before binding (`aggregate_cel.go:176-178`).

#### 9. `tracelab/researchbot/scenarios.go` (Modify)

*   **Type / Scope**: Lab SUT.
*   **Proposed Changes**: Add two named scenarios, following the late-flush and
    sentinel precedent (they are not YAML plans, so they need no captured
    fixture):
    *   `NoUsageScenario = "no-usage"` emits the happy run with no
        `gen_ai.usage.*` attributes.
    *   `NoGenAIScenario = "no-genai"` emits the same span tree with no
        `gen_ai.operation.name` on any span.

    Each gets an `Emit…` function and a doc comment naming the guard it proves.

#### 10. `tracelab/researchbot/scenarios_test.go` (Modify)

*   **Type / Scope**: Unit test with the in-memory exporter.
*   **Proposed Changes**: Assert that each new emitter produces the expected
    span count, and that the stripped attributes are absent on every span.
    This guards the L3 fixture against silently re-gaining instrumentation.

#### 11. `tracelab/researchbot/cmd/researchbot/main.go` (Modify)

*   **Type / Scope**: Lab SUT entrypoint.
*   **Proposed Changes**: Two new `case` arms dispatching the new scenario
    names, next to the sentinel arms (`main.go:32-56`).

#### 12. `mentat.yaml` (Modify)

*   **Type / Scope**: Harness config.
*   **Proposed Changes**: Two shell targets, `no-usage` and `no-genai`, with
    `command: ["./bin/researchbot", "--scenario", "<name>"]`, placed after the
    sentinel targets.

#### 13. `features/meta/no_usage_bad.feature` (Create)

*   **Type / Scope**: L3 meta scenario.
*   **Proposed Changes**: Target `no-usage`, a prompt run, then
    `total tokens are under 5000`. It must fail.

#### 14. `features/meta/no_genai_bad.feature` (Create)

*   **Type / Scope**: L3 meta scenario.
*   **Proposed Changes**: Target `no-genai`, a prompt run, then
    `the tool "delete_record" is never called`. It must fail.

#### 15. `e2e/meta_test.go` (Modify)

*   **Type / Scope**: e2e (`//go:build e2e`), executes `mentatBin`, runs with
    `t.Parallel()`.
*   **Proposed Changes**: Two rows in `TestBadScenariosAreCaught`:
    *   `no_usage_bad.feature` with reason `"tokens not available"`;
    *   `no_genai_bad.feature` with reason `"tool calls not observable"`.

#### 16. `internal/steps/metadata.go` (Modify), then regenerate `docs/steps.md`

*   **Type / Scope**: Step metadata, the single source for the reference.
*   **Proposed Changes**:
    *   The summaries of `toolNeverCalled` (`metadata.go:193`),
        `toolCalledAtMost` (`:200`) and `tokensUnder` (`:223`) each gain one
        sentence: the step errors when the trace carries no gen_ai operations,
        or no token usage.
    *   The `toolNeverCalled` summary also names the positive control: pair it
        with an assertion that an expected tool is called.
    *   Regenerate with `go generate ./...`. Never hand-edit `docs/steps.md`.
    *   `cmd/mentat/steps_cmd_test.go:26-32` compares the generated output
        with the committed `docs/steps.md` byte for byte. It is hermetic, so
        `make ci` catches a forgotten regeneration.

#### 17. `CHANGELOG.md` (Modify)

*   **Type / Scope**: Docs.
*   **Proposed Changes**: An entry under `## [Unreleased]` → `### Changed`
    (017). It names the three assertions that now error on missing
    instrumentation, gives the before and after behaviour for an
    uninstrumented trace, covers the `@runs` aggregate effect and the
    cache-hit case, and states the known gap (renamed tool operations).

#### 18. `internal/comparator/EGM.md` (Modify)

*   **Type / Scope**: Package doc.
*   **Proposed Changes**: Add these to the invariants list:
    *   Token and tool comparators refuse a trace that lacks their signal.
    *   `toolSequence` and `TokensInOut` stay lenient on purpose, for
        reporters.

#### 19. `docs/feature-history.md` (Modify, after the change lands)

*   **Type / Scope**: Docs.
*   **Proposed Changes**: A 017 retrospective with the probe measurement above,
    the L3 result, and the Tracetest lesson. Add a standing rule only if one
    is learned.

### Verification Plan

*   **Format and vet:** `gofmt -l .` produces no output, and `go vet ./...` is
    clean.
*   **Lint:** `golangci-lint run`, because the repo has a `.golangci.yml`.
*   **Unit tests:** `go test ./internal/comparator/... ./tracelab/researchbot/...`.
    Then `make ci`.
*   **Coverage:** `/coverage` keeps `internal/comparator` and
    `tracelab/researchbot` at 80% or above.
*   **Guard rehearsal (mutation):** for each guard in turn:
    1. Comment the guard out.
    2. Confirm the tree still builds.
    3. Watch its new unit rows and its L3 row go red.
    4. Restore the guard.
*   **E2E:** `make harness-up`, then `go test -tags e2e ./e2e/`. The two new
    meta rows fail for the named reasons, and every existing scenario stays
    green. This is the first observed confirmation of the e2e expectation in
    the measurement above.
*   **Commits:** Conventional Commits, `feat(017): …`, with files added one by
    one and no AI attribution.

--------------------------------------------------------------------------------

*Drafted with EGM*
