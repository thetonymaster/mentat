# 018: Assertions fail when the instrumentation they read is missing

*   **Author:** Antonio Cabrera
*   **Status:** Proposed. This version was revised after a five-stage
    review: zoom out, comprehension, critic, intermediate zoom out, and
    implementation readiness. On 2026-12-30 the plan was re-checked against
    `main` at `9e4a95f` and renumbered from 017, which `specs/017-http-chains`
    took.
*   **Date:** 2026-12-21

--------------------------------------------------------------------------------

## Overview

Some Mentat assertions pass when the trace does not contain the data they read.
This breaks the repo's no-silent-fallbacks rule (CLAUDE.md, invariant 4). The
breach is worst in safety assertions such as "the agent never calls
`delete_db`".

This change makes the token and tool comparators return an error when the trace
carries none of the attributes they depend on. The error names the missing
attribute and says how to fix it. The change adds no configuration key, no new
failure kind and no new seam.

The idea came from Tracetest's Trace Analyzer. Mentat takes one narrow lesson
from it, not its lint framework: **an assertion must not pass when the
instrumentation it reads is absent.**

## The Problem

### Terms

*   **Uninstrumented trace:** a trace in which no span carries the attribute an
    assertion reads. For tokens, that attribute is `gen_ai.usage.input_tokens`
    or `gen_ai.usage.output_tokens`. For tools, it is `gen_ai.operation.name`.
    The trace may still hold many other spans, such as HTTP spans.
*   **Partial drift:** a trace that carries some gen_ai instrumentation but not
    all of it. Examples: tool spans emitted under another operation name, or a
    single tool that is not instrumented.
*   **Bounded run:** a run on a request-scoped target without strict or ledger
    completeness. Mentat resolves its trace after a fixed settle window, so
    spans exported later are not seen.
*   **Witness:** evidence that some work happened, produced by something other
    than the instrumentation under test. Examples are the `test.span.count`
    sentinel in 008 and the broker's route span in 016.

### Assertions that pass on an uninstrumented trace

A scratch probe on unchanged code confirmed every row of this table (see
Detailed Implementation Plan, "Pre-change measurement").

| Surface | Comparator | Why it passes | Code |
|---|---|---|---|
| `total tokens are under N` | `budgets` | `tokenSum` adds up `TokensInOut`, which counts a span without a token attribute as 0, so the total is 0 | `internal/comparator/budgets.go:84-96` |
| CEL `tokens`, aggregate CEL `r.tokens` | `cel`, `aggregate-cel` | They read the same `tokenSum` | `cel.go:132-136`, `aggregate_cel.go:179-184` |
| `the tool "x" is never called` | `sequence` (tool mode, Forbidden) | Tools are found only on spans whose `gen_ai.operation.name` is `execute_tool`. With none, nothing is forbidden-matched | `sequence.go:62-71, 94-104` |
| `the tool "x" is called at most N times` | `retries` | Same scan, so the count is 0 | `retries.go:31-45` |
| CEL `tools`, aggregate CEL `r.tools` | `cel`, `aggregate-cel` | Same scan, so the list is empty and `!("x" in tools)` holds | `cel.go:148-153`, `aggregate_cel.go:199-205` |

`the agent calls tools in order:` already fails on an uninstrumented trace,
because each listed tool must appear. Today its message is
`expected tool "x" not found in order; actual sequence = []`
(`sequence.go:87`). That message does not say why the list is empty.

Neighbouring cases already fail loudly and are the model for this change:

*   **Cost:** `costSum` tracks whether any span carried cost, and errors when
    none did (`costSum`, `budgets.go:147`):
    `budgets: cost not available (no gen_ai.usage.cost_usd attribute); add a pricing table or drop the cost assertion`.
*   **Unnamed tool span:** an `execute_tool` span without `gen_ai.tool.name` is
    a hard error (`sequence.go:96-100`).

### The fix

*   `tokenSum` errors when no span carries a token attribute.
*   A new helper errors when no span carries `gen_ai.operation.name`. The tool
    comparators and both CEL `tools` bindings call it.
*   Each error fails the step through the existing comparator-error path.

### What the fix does not catch

*   **Partial drift.** For example, chat spans are present but the tool spans
    are named `tool_call`. Every guard checks the whole forest. One gen_ai span
    anywhere is enough to satisfy the tools guard, and one span carrying usage
    is enough to satisfy the tokens guard. Catching partial drift needs a
    witness, which is deferred.
*   **Raw-selector absence steps.** The selector grammar defines a missing
    attribute as a non-match (`docs/steps.md`, Selectors). So
    `no span matching "gen_ai.tool.name=delete_db" exists` still passes on an
    uninstrumented trace.

For both cases, the mitigation is a positive control in the scenario (see
Goals).

## Goals

*   These surfaces return an error when no span carries
    `gen_ai.usage.input_tokens` or `gen_ai.usage.output_tokens`:
    *   `total tokens are under N`;
    *   CEL `tokens`;
    *   aggregate CEL `r.tokens`.
*   These surfaces return an error when no span carries `gen_ai.operation.name`:
    *   `the tool "x" is never called`;
    *   `the tool "x" is called at most N times`;
    *   `the agent calls tools in order:`;
    *   CEL `tools`;
    *   aggregate CEL `r.tools`.
*   Each rendered error contains the guard's own text, which is the contract
    under Technical Plan, "Error text". That text names the missing keys and
    gives a fix hint.
*   On a trace that carries the attributes, every step reaches the same verdict
    with the same reasons as before 018. Existing error messages are unchanged.
*   A hermetic L3 test in `task ci` proves that each guard turns a passing
    scenario red. One e2e row proves the same through `mentat run`.
*   The step reference documents a positive control for scenarios that expect
    at least one tool call: pair `the tool "x" is never called` with
    `a span matching "gen_ai.operation.name=execute_tool" exists`. Do not add
    it where calling no tools is a healthy result (CUJ 3), because the control
    would fail that run. It detects
    only the loss of every `execute_tool` span. A rename that leaves at least
    one correctly named tool span still passes, so partial drift needs a
    witness (Future Improvements).

## Non-Goals

*   A general OpenTelemetry or semantic-convention lint, or any rule
    catalogue.
*   A per-target YAML declaration of expected signals, or a new
    `core.Evidence` failure kind (see Alternative C).
*   Detecting partial drift, or guarding raw-selector absence steps (see The
    Problem).
*   Reading `gen_ai.response.finish_reasons` (see Alternative E).
*   Token double-counting. `tokenSum` adds usage from every span, so a SUT that
    reports usage on both `invoke_agent` and its `chat` children is counted
    twice. This is a separate bug, to be tracked on its own.
*   Changing existing error messages, including the doubled prefixes they
    already render with (for example `cel: cel: …`).

## Critical User Journeys (CUJs)

### CUJ 1: A token budget on an agent that lost its usage attributes

*   **Given**: An agent target whose SDK upgrade stopped emitting
    `gen_ai.usage.*`, and a scenario asserting `total tokens are under 5000`.
*   **When**: The user runs `mentat run`.
*   **Then**: The step fails, and the output contains
    `tokens not available: no span carries gen_ai.usage.input_tokens or gen_ai.usage.output_tokens`.
    Today the same run passes.

### CUJ 2: A safety assertion on a target with no gen_ai instrumentation

*   **Given**: A target that emits only HTTP spans, and a scenario asserting
    `the tool "delete_db" is never called`.
*   **When**: The user runs `mentat run`.
*   **Then**: The step fails, and the output contains
    `tool calls not observable: none of the 5 spans carries gen_ai.operation.name`.
    The number is the trace's span count. Today the same run passes.

### CUJ 3: A healthy agent that called no tools

*   **Given**: A fully instrumented agent target that answers a prompt without
    calling any tool. Its trace has `invoke_agent` and `chat` spans and no
    `execute_tool` span.
*   **When**: The scenario asserts `the tool "delete_db" is never called`.
*   **Then**: The step passes. A gen_ai operation is present, so the guard is
    satisfied, and zero tool calls is a real zero.

### CUJ 4: A renamed tool operation (partial drift)

*   **Given**: An agent whose tool spans use `gen_ai.operation.name=tool_call`,
    and a scenario asserting `the tool "delete_db" is never called` and
    `a span matching "gen_ai.operation.name=execute_tool" exists`.
*   **When**: The user runs `mentat run`.
*   **Then**: The never-called step passes. This is the gap the guard does not
    close. The shape step fails, so the scenario fails and shows the drift.

    A positive control is wrong for an agent that correctly calls no tools,
    as in CUJ 3. For an agent that must call a known tool, the stronger control
    is `the agent calls tools in order:` naming that tool.

## Risks

These are the residual risks accepted for v1.

| Risk | Effect | Mitigation |
|---|---|---|
| **Bounded runs.** On a request-scoped target without strict or ledger mode, the span carrying usage (in researchbot, the `invoke_agent` root, which ends last) can arrive after the settle window. | The tokens guard fires intermittently. Today the same run passes intermittently. | The tokens guard text names late arrival as a possible cause. Strict or ledger completeness avoids it. |
| **A cache hit has no usage span.** | A single run fails its token step. Under `@runs(N)`, one such run fails the whole aggregate expression that reads `tokens`. `runs.filter(...)` cannot exclude the run, because binding fails before the expression is evaluated. | Accepted: a token budget that cannot be checked must not pass. Recorded in the CHANGELOG. |
| **Partial drift.** | Never-called and at-most steps still pass. | The documented positive control catches drift that renames every tool span (CUJ 4). It does not catch one renamed span among correctly named ones. Future work: a witness. |
| **Raw-selector absence steps stay vacuous.** | `no span matching "…" exists` still passes on an uninstrumented trace. | The same positive control. The selector grammar's missing-attribute rule is unchanged. |

## Technical Plan (Architecture)

All changes are inside `internal/comparator`, apart from the generated step
reference. No seam, config type, facade type or failure kind changes. The
guards read only `Evidence.Trace`, so invariant 1 (comparators consume
Evidence only) holds.

### Guard 1: token presence, inside `tokenSum`

`tokenSum` (`budgets.go:86`) calls `TokensInOut` and adds the two counts. It
has no span loop of its own. The guard adds a private helper,
`hasTokenUsage(t *trace.Trace) bool`, which is true when any span carries a
non-empty input or output token attribute. After `TokensInOut` returns without
an error, `tokenSum` returns the tokens guard error if `hasTokenUsage` is
false.

The order matters. `TokensInOut` runs first, so its errors keep today's wording
and win over the guard: malformed values, nested usage that does not match, and
a broken parent tree (`usage.go`).

The guard lives inside `tokenSum`, not at each caller. All three token
consumers go through it, so they cannot disagree:

| Caller | Surface |
|---|---|
| `budgets.go:46` | `total tokens are under N` |
| `cel.go:133` | CEL `tokens`, bound only when the expression references it |
| `aggregate_cel.go:180` | aggregate CEL `r.tokens`, bound only for runs that did not fail |

`TokensInOut` (`budgets.go:162`) is not changed. It feeds the `report` package
and `mentatctl` output (`internal/ctl/format.go:22`). It stays lenient, like
`CostOrZero`, so a report of an uninstrumented run still renders.

A value of `"0"` counts as present. The guard asks whether the attribute is
there, not whether the total is non-zero.

### Guard 2: gen_ai operation presence, at four call sites

A private helper in the comparator package returns the tools guard error when
no span in the trace has a non-empty `gen_ai.operation.name` attribute. It is
called before the tool scan at:

| Call site | Surface |
|---|---|
| `sequence.go:46-48`, tool branch (`Kind` is `""` or `"tool"`) | never called, and calls tools in order |
| `retries.go`, before `toolSequence` | called at most N times |
| `cel.go:149`, the `tools` binding | CEL `tools` |
| `aggregate_cel.go:200`, the `tools` binding | aggregate CEL `r.tools` |

Service mode (`Kind: "service"`) is not guarded, so service-sequence steps on
microservice targets are unaffected. A microservice scenario that references
CEL `tools` or aggregate `r.tools` does change: on a trace with no gen_ai
operation, those bindings now error instead of yielding an empty list.

The helper is not placed inside `toolSequence`. `report/derive.go:87` calls
`ToolSequence` on every trace, including traces that are not from agents, and
an empty list is the correct answer there. The CEL bindings can be guarded
safely, because a binding is computed only when an expression references it
(`cel.go:112-115`, `aggregate_cel.go:199`).

### Error text

The guard text below is the contract. A test matches it as a substring of the
rendered error. Wrapping adds prefixes, such as the step layer's
`<comparator>: ` (`steps.go:310-311`) and CEL's `binding tokens: `. Those
prefixes are not part of the contract and are not changed.

Tokens guard:

```text
tokens not available: no span carries gen_ai.usage.input_tokens or gen_ai.usage.output_tokens; instrument the agent's model calls with gen_ai usage attributes, or drop the token assertion (on a request-scoped target, the spans carrying usage may also have arrived after the completeness window)
```

Tools guard, where `%d` is `len(t.Spans)`, the number of spans in the trace:

```text
tool calls not observable: none of the %d spans carries gen_ai.operation.name; instrument the agent with gen_ai semantic conventions, or drop the tool assertion
```

Both guard errors are created with no package prefix: `tokenSum` and
`requireGenAIOps` return the text above exactly, as `errors.New` /
`fmt.Errorf` with no `budgets: ` or `sequence: `. The step layer already adds
the comparator name, so a prefix at creation would print
`budgets: budgets: tokens not available…`. The `sequence` and `retries`
comparators return the tools guard error unwrapped. The `retries` comparator's
existing `"retries: %w"` wrap (`retries.go:35`) belongs to the `toolSequence`
error, and reusing it would print `retries: retries: …`. The CEL bindings keep
their existing `binding tokens: %w` and `binding tools: %w` wraps.

The span count tells an operator whether the trace was nearly empty, or large
but carrying no gen_ai spans.

### How a guard failure reaches the user

```text
 Then step ──► comparator.Compare ──► guard error
                                          │
            steps.go:310-311 prefixes the comparator name
                                          │
           step fails ──► scenario fails ──► mentat run exits non-zero
```

Every comparator error already takes this path. `mentat run` uses godog's
`pretty` formatter (`run.go:312-315`), which prints the step error. No reporter
changes are needed.

### Behaviour changes for existing users

*   A token assertion fails on a run with no usage-carrying span, including a
    cache hit (see Risks).
*   An aggregate expression that reads `tokens` or `tools` fails as a whole when
    any non-failed run lacks the attribute. There is no per-run escape (see
    Risks).
*   On a trace with no gen_ai operation, `the agent calls tools in order:` fails
    with the tools guard error. Today it fails with
    `expected tool "x" not found in order`. Both fail. Only the message
    changes.
*   No existing test or fixture changes result (see Pre-change measurement).

## Alternatives Considered

### Alternative A: Wrap Tracetest as a driver adapter

A `tracetest` driver that shells out to `tracetest run`. It was in the original
Phase 5 plan.

*   **Pros**: Teams with Tracetest YAML could run it under Mentat.
*   **Cons**:
    *   Upstream activity has stalled. The last release, v1.7.1, came out on
        2024-10-10, and the last commit to `main` on 2025-06-03. (Source:
        <https://github.com/kubeshop/tracetest>, releases and commit history,
        read 2026-12-18.)
    *   Tracetest triggers, fetches and asserts on its own, so a run would have
        two verdict sources.
*   **Reason for Rejection**: No team using Tracetest was identified. The value
    is in Tracetest's ideas.

### Alternative B: Reimplement Tracetest's Trace Analyzer as a lint

A plugin and rule framework that scores instrumentation quality against
semantic conventions, security rules and common problems.

*   **Pros**: Broad coverage, and useful beyond test assertions.
*   **Cons**: It is a second product with its own rule catalogue, tied to the
    `gen_ai.*` conventions, which are still changing.
*   **Reason for Rejection**: A lint finding does not change any assertion's
    result. The problem is narrower: specific assertions pass when their data
    is missing.

### Alternative C: Per-target signal declaration with a new `instrumentation` failure kind

Each target declares in YAML which signals its traces carry. The engine checks
each run against the declaration and fails a breach with a new failure kind.

*   **Pros**: A distinct failure label in reports, and a place to attach a
    future witness.
*   **Cons**:
    *   A rule of the form "tool spans look like X" is met by a trace with zero
        tool spans, so it leaves the tools hole open.
    *   The first token rule drafted, "chat spans carry tokens", would have
        failed Mentat's own healthy researchbot fixture. That fixture puts
        usage on `invoke_agent` (`testdata/traces/researchbot/happy.json:10-13`).
    *   A new failure kind with a trace would break the documented rule that a
        failed run carries no trace (`core.go:37-41`). Every consumer that
        relies on that rule would need auditing.
    *   It overlaps 016's ledger span contract, which already reports the same
        concern as a `resolve` failure.
    *   It adds two public commitments that are hard to undo: a YAML key, which
        older binaries reject under strict decoding, and a failure-kind value.
*   **Reason for Rejection**: It costs far more than the comparator guards and
    closes no confirmed gap that they leave open. It is deferred until a
    partial-drift witness is committed work.

### Alternative D: Put the tools guard inside `toolSequence`

One guard inside the shared tool scan.

*   **Pros**: One call site.
*   **Cons**: `report/derive.go:87` calls the scan on every trace. A guard there
    would make reports error on microservice targets.
*   **Reason for Rejection**: The guard goes at the four call sites that make
    claims about tools.

### Alternative E: Cross-check `gen_ai.response.finish_reasons`

A `chat` span whose finish reason requests tools would require matching
`execute_tool` spans.

*   **Pros**: It would catch tool spans emitted under another operation name.
*   **Cons**:
    *   No Mentat code reads the attribute. The fixtures store it as a
        JSON-encoded string.
    *   Its semantic-convention status and its values ("tool_calls" or
        "tool_use") are unverified.
    *   The same library emits both spans, so it is not a witness.
    *   On bounded runs the tool span can arrive late, which makes the check
        flaky.
*   **Reason for Rejection**: The signal is unverified, the evidence is weak,
    and the check is flaky on bounded runs.

### Alternative F: Attach a warning qualifier instead of an error

The guard would attach a qualifier to the verdict and leave the result alone.

*   **Pros**: No existing scenario turns red.
*   **Cons**: Qualifiers never change a verdict's pass or fail (`core.go:52-56`).
*   **Reason for Rejection**: The step would still pass with nothing checked,
    with only a note attached. That is the defect this spec exists to remove.

--------------------------------------------------------------------------------

## Non-Functional Requirements

*   **Performance:** Each guard adds at most one extra pass over the trace's
    spans per guarded surface, with no allocation beyond a counter. This is
    small next to trace resolution, which waits on network polling.
*   **Rollout and rollback:**
    *   There is no flag. The change ships under `### Changed` in
        `CHANGELOG.md`, labelled `BREAKING (assertions)` because a suite that
        passed before may now fail.
    *   Rollback is reverting the 018 commits. No stored data, config or public
        type changes, so a revert needs no migration.
*   **Security:** No new exposure. The guards read attributes already present
    in `Evidence.Trace`, and add no I/O and no new data path. Error text quotes
    attribute names and a span count, never attribute values.

--------------------------------------------------------------------------------

### Additional Resources

*   Tracetest: <https://github.com/kubeshop/tracetest>. Its Trace Analyzer
    concepts page is in that repository at
    `docs/docs/analyzer/concepts.mdx`.
*   [Spec 008, trace completeness](../008-trace-completeness/): the
    `test.span.count` sentinel, a precedent for a witness.
*   [Spec 016, message ledger](../016-message-ledger/): the broker witness and
    the ledger span contract.

### Future Improvements

*   **Partial-drift witness:** an in-trace `test.tool.count` sentinel
    (following 008) or an LLM-API proxy (following 016). If one becomes
    committed work, revisit Alternative C.

--------------------------------------------------------------------------------

## Detailed Implementation Plan

### Pre-change measurement

This was a one-off probe on the merge of `main` at `9e4a95f`, and is not
committed. It replaces an earlier probe on `20e38bf`, which predates the
rewrite of `tokenSum` that counts nested usage once. To reproduce it:

1.  Copy the tree outside the repo.
2.  Add the comparator tests of Phases 1-4 and the hermetic test of Phase 5.
    The probe left out three rows that only pin existing behaviour or repeat a
    covered path: the new `TestBudgetsCompare` row, and the rows added to
    `TestTokensInOut` and `TestToolSequence_Exported` (the last two were
    checked by direct calls).
3.  Run them on the unguarded code, then add both guards at all their call
    sites and run them again.
4.  Run `go test ./...`, the linter, and the six mutations under Mutation
    rehearsal.

Results:

*   **Unchanged code:** on the HTTP-only trace, `tokenSum` returned 0 with no
    error, and CEL `tokens`, aggregate `r.tokens`, `sequence` with
    `Forbidden`, `retries`, CEL `tools` and aggregate `r.tools` each returned
    `pass=true` with no error. `sequence` with `Order` failed with
    `expected tool "search" not found in order; actual sequence = []`.
*   **With the guards:** every new test passed. Each surface above returned its
    guard error, and the service-mode row still passed.
*   **Full hermetic suite:** all 24 packages that have tests passed with the
    guards applied. No existing test or fixture changes result.
*   **Lint:** `golangci-lint run ./internal/...` reported no issues with the
    guards applied, so `.golangci.yml` needs no new baseline entry.
*   **Mutations:** each of the six built, passed `go vet`, and turned its
    listed tests red.
*   **Coverage:** `internal/comparator` 96.4%, `internal/steps` 93.7%.
*   **e2e lane:** not run, because it needs `task harness-up`. By reading, every
    e2e agent target emits both `gen_ai.operation.name` and usage attributes.
    These are the researchbot YAML plans and the spans emitted by
    `EmitLateFlush` and `EmitSentinel` (`tracelab/researchbot/scenarios.go`).
    The eventflow and checkout features assert only service-sequence steps. So
    the e2e lane is expected to stay green. Phase 5 is where that is first
    observed.
*   **triagebot labs:** not run. Their features assert tools and total tokens
    but are outside `task ci` and the e2e lane. `tracelab/triagebot/EGM.md`
    lists both the operation and usage attributes on its spans. For
    `triagebot-langchain`, usage on the exported spans was not confirmed.

### Phases

Each phase is red → green → check, carried out by the `go-test-writer` agent
(CLAUDE.md, Testing rules). Refactor inside a phase only if the green code
needs it. Each phase ends with the touched packages building and passing, and
with one commit.

Use the helper name `requireGenAIOps` and the test names marked *(new)*. If
you rename one, update every reference to it in this plan. Only the guard text
must match exactly.

Terms used in every phase:

*   **HTTP-only trace:** the one-span trace
    `{Name: "GET /", Attrs: {"http.method": "GET"}}`. Add it once as
    `httpOnlyTrace()` *(new)* in `internal/comparator/budgets_test.go`; the
    comparator test files share one package, so later phases reuse it.
*   **Tokens guard text** and **tools guard text:** the two strings under
    Error text. Tests match them as substrings. With the tools guard text on
    the HTTP-only trace, match `tool calls not observable: none of the 1 spans`.

#### Phase 1: token guard

1.  **Red:** `internal/comparator/budgets_test.go` *(modify)*.
    *   Add `TestTokensGuard` *(new)*, a standalone table-driven test that
        calls `tokenSum` directly (the test is in-package). Columns:
        `tr *trace.Trace`, `wantTotal int`, `wantErrSub string`.

        | Row | Trace | Expected result |
        |---|---|---|
        | 1 | `httpOnlyTrace()` | error containing the tokens guard text |
        | 2 | `tokenTrace(0, 0)` (`budgets_test.go:17`) | total 0, no error |
        | 3 | `rawAttrTrace(genai.InTokens, "10")` (`:31`) | total 10, no error |
        | 4 | `rawAttrTrace(genai.InTokens, "abc")` | error containing `invalid gen_ai.usage.input_tokens`, and not the tokens guard text |

    *   In `TestBudgetsCompare` (`:242`), add a row: `MaxTokens: IntPtr(1000)` on
        `httpOnlyTrace()`, `wantErr: true`.
    *   In `TestTokensInOut` (`:188`), add a row: `httpOnlyTrace()` returns
        in 0, out 0, no error. This pins `TokensInOut` as lenient.

    Run `go test ./internal/comparator/ -run 'TestTokensGuard|TestBudgetsCompare'`.
    Only `TestTokensGuard` row 1 and the new `TestBudgetsCompare` row fail.
2.  **Green:** `internal/comparator/budgets.go` *(modify)*:
    *   Add `hasTokenUsage(t *trace.Trace) bool` *(new)*. It returns true at
        the first span whose input or output token attribute is non-empty.
    *   In `tokenSum`, after the `TokensInOut` error check and before
        `addCounts`, add `if !hasTokenUsage(t) {` and return the tokens guard
        text, unprefixed. Do not put the check in `TokensInOut` or
        `countTokens`: reports and `mentatctl` use those.
    *   `hasTokenUsage` needs no nil check. All three callers of `tokenSum`
        reject or skip a nil trace first.
    *   State the presence rule in `tokenSum`'s doc comment.
3.  **Add tests that pass with the Step 2 change alone:**
    *   `internal/comparator/cel_test.go` *(modify)*: add `TestCELTokensGuard`
        *(new)*, modelled on `TestCELCostAbsentHardError` (`cel_test.go:110`).
        `TestCELTraceVars` cannot hold these rows, because it stops on any
        Compare error (`cel_test.go:95-97`).

        | Row | Evidence | Expected result |
        |---|---|---|
        | 1 | `tokens < 100` on `httpOnlyTrace()` | error containing the tokens guard text |
        | 2 | `size(answer) > 0` on `httpOnlyTrace()`, `Output.Answer: "ok"` | pass, no error (the guard binds only when `tokens` is referenced) |

    *   `internal/comparator/aggregate_cel_test.go` *(modify)*: add
        `TestAggregateCELTokensGuard` *(new)*. Call
        `NewAggregateCEL(nil).Aggregate(ctx, evs, AggregateCELExpectation{Expr: …})`
        with the expression `runs.filter(r, !r.failed).all(r, r.tokens < 100)`
        and two runs. Run A carries `tokenTrace(10, 5)` (total 15).

        | Row | Run B | Expected result |
        |---|---|---|
        | 1 | `httpOnlyTrace()`, `Failed: false` | error containing the tokens guard text |
        | 2 | `Failed: true`, `FailureKind: core.FailureKindDriver`, no trace | pass, no error |

        Keep the `!r.failed` filter. `record` binds no trace fields for a
        failed run (`aggregate_cel.go:176-178`), so without the filter row 2
        fails on the unbound field `tokens` instead of passing.
4.  **Check:** `go test ./internal/comparator/`.

#### Phase 2: `sequence` guard

1.  **Red:** `internal/comparator/sequence_test.go` *(modify)*.
    *   Add `TestSequenceToolsGuard` *(new)* with a `wantErrSub` column:

        | Row | Expectation and trace | Expected result |
        |---|---|---|
        | 1 | Kind `""`, `Forbidden: ["delete_db"]`, `httpOnlyTrace()` | error containing the tools guard text |
        | 2 | Kind `"tool"`, `Forbidden: ["delete_db"]`, `httpOnlyTrace()` | same error |
        | 3 | Kind `""`, `Order: ["search"]`, `httpOnlyTrace()` | same error, and not `expected tool "search" not found` |
        | 4 | Kind `""`, `Forbidden: ["delete_db"]`, `traceWithTools()` (`aggregate_cel_test.go:15`; one `invoke_agent` span, no tool spans) | pass, no error (CUJ 3) |

    *   In `TestSequenceServiceKind` (`sequence_test.go:222`), add a row:
        Kind `"service"`, `Forbidden: ["delete_db"]`, `svcTrace("checkout")`
        (`sequence_test.go:129`). Expected: pass, no error.
    *   In `TestToolSequence_Exported` (`sequence_test.go:182`), add a row:
        `httpOnlyTrace()` returns an empty list and no error. This pins
        Alternative D.

    Run `go test ./internal/comparator/ -run 'TestSequenceToolsGuard'`. Rows
    1-3 fail; row 4 passes.
2.  **Green:** `internal/comparator/sequence.go` *(modify)*:
    *   Add `requireGenAIOps(t *trace.Trace) error`. It returns nil at the
        first span whose `gen_ai.operation.name` attribute is non-empty.
        Otherwise it returns the tools guard text, unprefixed, with
        `len(t.Spans)`.
    *   In `Compare`'s tool branch (`sequence.go:46-48`), call it before
        `toolSequence` and return its error unwrapped.
3.  **Check:** `go test ./internal/comparator/`.

#### Phase 3: `retries` guard

1.  **Red:** `internal/comparator/retries_test.go` *(modify)*. Add
    `TestRetriesToolsGuard` *(new)*:

    | Row | Expectation and trace | Expected result |
    |---|---|---|
    | 1 | `Max: 1`, `httpOnlyTrace()` | error containing the tools guard text, not starting with `retries: ` |
    | 2 | `Max: 1`, `traceWithTools()` | pass, no error |

    Run `go test ./internal/comparator/ -run TestRetriesToolsGuard`. Row 1
    fails; row 2 passes.
2.  **Green:** `internal/comparator/retries.go` *(modify)*. Call
    `requireGenAIOps` after the nil-trace check (`retries.go:27-29`), and
    return its error unwrapped.
3.  **Check:** `go test ./internal/comparator/`.

#### Phase 4: CEL `tools` guards

1.  **Red:**
    *   `internal/comparator/cel_test.go` *(modify)*: add `TestCELToolsGuard`
        *(new)*. `!("delete_db" in tools)` on `httpOnlyTrace()` errors with
        the tools guard text.
    *   `internal/comparator/aggregate_cel_test.go` *(modify)*: add
        `TestAggregateCELToolsGuard` *(new)*. `runs.all(r, !("x" in r.tools))`
        over one non-failed run on `httpOnlyTrace()` errors with the tools
        guard text.

    Run `go test ./internal/comparator/ -run 'TestCELToolsGuard|TestAggregateCELToolsGuard'`.
    Both fail.
2.  **Green:**
    *   `internal/comparator/cel.go` *(modify)*: call `requireGenAIOps`
        before `toolSequence` at `cel.go:149`.
    *   `internal/comparator/aggregate_cel.go` *(modify)*: call
        `requireGenAIOps` before `toolSequence` at `aggregate_cel.go:200`.
    *   Keep each existing `binding tools: %w` wrap around the returned error.
3.  **Check:** `go test -cover ./internal/comparator/`. The `coverage:` line
    reports 80% or above.

#### Phase 5: L3 proof

1.  **Hermetic, in `task ci`:** `internal/steps/instrumentation_guard_test.go`
    *(create)*. Add `TestInstrumentationGuardsGoRed` *(new)*. For each row:
    *   Build the engine with `eng := runsEngine(t, tr)`
        (`internal/steps/steps_test.go:810`). It stubs the store to return
        `tr` and defines the shell target `"bot"`. `degradedTrace()` is
        already used with it at `steps_test.go:1058`.
    *   Run the feature with `runInlineFeature(eng, …)`
        (`custom_comparator_test.go:133`). Each feature is:

        ```gherkin
        Feature: instrumentation guard
          Scenario: guard
            Given the agent target "bot"
            When I run scenario "happy"
            <Then lines from the row>
        ```

    | Row | Then lines | Trace | Expected result |
    |---|---|---|---|
    | 1 | `Then total tokens are under 5000` | `degradedTrace()` (`steps_test.go:44`), one span with no attributes | `runInlineFeature` status non-zero; output contains `tokens not available` |
    | 2 | `Then the tool "delete_db" is never called` | `degradedTrace()` | status non-zero; output contains `tool calls not observable` |
    | 3 | `Then total tokens are under 5000` and `And the tool "delete_db" is never called` | `happyTrace()` (`steps_test.go:32`), with operations and usage | status 0: the healthy trace stays green |

    Before the guards exist, the features in rows 1 and 2 exit 0. Those rows
    fail, so the test is red against the unguarded tree. If you write this
    phase before Phases 1-4, that red is the starting state.
2.  **e2e, one row:** `features/meta/orderflow/no_genai_tools.feature`
    *(create)*:

    ```gherkin
    Feature: meta - tool assertion on an uninstrumented target must fail
      Scenario: never-called cannot pass without gen_ai instrumentation
        Given the service target "checkout"
        When I run scenario "happy"
        Then the tool "delete_db" is never called
    ```

    In `e2e/orderflow_meta_test.go` *(modify)*, add a row to
    `TestOrderflowBadScenariosAreCaught`:

    ```go
    {"no gen_ai trips the tools guard", "features/meta/orderflow/no_genai_tools.feature", "tool calls not observable"}
    ```

    The `checkout` target (`mentat.yaml:50-57`) emits no gen_ai attributes, so
    no `tracelab` code changes.

    The trade-off is that no end-to-end run replays CUJ 1, an agent that lost
    only its usage. The hermetic row 1 covers it.
3.  **Check:**
    *   `go test -cover ./internal/steps/`. The `coverage:` line reports 80%
        or above.
    *   `task harness-up`, then `go test -tags e2e ./e2e/`. In
        `TestOrderflowBadScenariosAreCaught`, the new row passes: `mentat run`
        exits non-zero, and its output contains `tool calls not observable`.
        Every other e2e test passes.

#### Mutation rehearsal (after Phase 5, before any Phase 6 edit)

Run it on a clean tree: `git status --short` shows no modified tracked file.
For each of the six guard units in turn:

| Unit | Mutation | Tests that must fail |
|---|---|---|
| `budgets.go`: `tokenSum` | change `if !hasTokenUsage(t) {` to `if false && !hasTokenUsage(t) {` | `TestTokensGuard` row 1; the new `TestBudgetsCompare` row; `TestCELTokensGuard` row 1; `TestAggregateCELTokensGuard` row 1; `TestInstrumentationGuardsGoRed` row 1 |
| `sequence.go`: tool branch | delete the whole `if err := requireGenAIOps(…); err != nil { … }` block | `TestSequenceToolsGuard` rows 1-3; `TestInstrumentationGuardsGoRed` row 2 |
| `retries.go`: `Compare` | delete the whole `requireGenAIOps` `if` block | `TestRetriesToolsGuard` row 1 |
| `cel.go`: `tools` binding | delete the whole `requireGenAIOps` `if` block | `TestCELToolsGuard` |
| `aggregate_cel.go`: `tools` binding | delete the whole `requireGenAIOps` `if` block | `TestAggregateCELToolsGuard` |
| `sequence.go`: `requireGenAIOps` | replace the whole function body with `return nil` | `TestSequenceToolsGuard` rows 1-3; `TestRetriesToolsGuard` row 1; `TestCELToolsGuard`; `TestAggregateCELToolsGuard`; `TestInstrumentationGuardsGoRed` row 2 |

Why these mutations: `if false &&` disables the token check but keeps
`hasTokenUsage` in use, so the linter does not report dead code. Inserting
`return nil` above the `requireGenAIOps` loop would leave the loop unreachable,
and `go vet` reports it. That would look like a red in `go test` without
proving the guard.

For each unit:

1.  Apply the mutation.
2.  Run `git diff -- <file>` and confirm it shows exactly that one change.
3.  Run `go build ./... && go vet ./internal/comparator/`, and confirm both
    succeed.
4.  Run `go test ./internal/comparator/ ./internal/steps/`, and confirm that
    every test in the "Tests that must fail" column fails.
5.  Run `git checkout -- <file>`, then confirm `git diff` is empty.

#### Phase 6: documentation and changelog

1.  `internal/steps/metadata.go` *(modify)*. Append one sentence to four
    `summary:` fields. These are double-quoted Go strings, so write each
    inner `"` as `\"`. Text to append, verbatim:

    | Line | Step | Sentence appended (Go source) |
    |---|---|---|
    | 184 | `the agent calls tools in order:` | ` Errors if no span carries gen_ai.operation.name.` |
    | 191 | `the tool "…" is never called` | ` Errors if no span carries gen_ai.operation.name. If the scenario expects at least one tool call, pair it with a span matching \"gen_ai.operation.name=execute_tool\" exists to catch a trace whose tool spans were all renamed; one renamed span among correctly named ones still passes.` |
    | 198 | `the tool "…" is called at most N times` | ` Errors if no span carries gen_ai.operation.name.` |
    | 221 | `total tokens are under N` | ` Errors if no span carries gen_ai.usage.input_tokens or gen_ai.usage.output_tokens.` |

2.  `cmd/mentat/steps_cmd.go` *(modify)*. The CEL variable rows are hard-coded
    in the raw string `grammarMarkdown`, which writes each backtick as `@BT@`
    (`steps_cmd.go:78`). A literal backtick ends the raw string and breaks the
    build. Replace two whole lines:

    | Line | Old line | New line |
    |---|---|---|
    | 211 | `\| @BT@tokens@BT@ \| int \| total tokens across the trace; usage repeated on nested spans counts once, and nested usage that does not match is an error \|` | `\| @BT@tokens@BT@ \| int \| total tokens across the trace; usage repeated on nested spans counts once, and nested usage that does not match is an error; errors if no span carries @BT@gen_ai.usage.input_tokens@BT@ or @BT@gen_ai.usage.output_tokens@BT@ \|` |
    | 215 | `\| @BT@tools@BT@ \| list(string) \| tool-call names, in call order \|` | `\| @BT@tools@BT@ \| list(string) \| tool-call names, in call order; errors if no span carries @BT@gen_ai.operation.name@BT@ \|` |

    In the aggregate-binding paragraph (`steps_cmd.go:218-223`), append one
    sentence after `@BT@services@BT@ (list(string)).`:
    `@BT@tokens@BT@ and @BT@tools@BT@ error as in the single-run table.`
    `textGrammar` (`steps_cmd.go:271-276`) lists names only and does not
    change.
3.  `docs/steps.md` *(regenerate)*. Run `go generate ./cmd/mentat/`, which runs
    only the docs generator (`steps_cmd.go:3`) and needs no `mockgen`.
    `cmd/mentat/steps_cmd_test.go:26-33` fails `task ci` if `docs/steps.md` is
    stale. `specs/017-http-chains` also edits `metadata.go` and regenerates
    this file. If it lands first, re-check the line numbers in items 1 and 2,
    and regenerate instead of merging `docs/steps.md` by hand.
4.  `CHANGELOG.md` *(modify)*. Add an entry under `## [Unreleased]` →
    `### Changed` (line 121), in the form of the existing BREAKING entry at
    `CHANGELOG.md:153`. It opens:
    `**BREAKING (assertions): token and tool assertions error on an uninstrumented trace (018).** A suite that passed before may now fail.`
    It then covers:
    *   the before and after behaviour of the eight surfaces listed under
        Goals;
    *   the cache-hit failure and its effect on `@runs(N)` aggregates (see
        Risks);
    *   the new message for `the agent calls tools in order:`;
    *   the positive control, that it applies only to scenarios that expect a
        tool call, and that it catches only the loss of every
        `execute_tool` span, not one renamed span among others.
5.  `internal/comparator/EGM.md` *(modify)*. Add invariants:
    *   The token and tool comparators, and both CEL bindings, return an
        error on a trace without their attribute.
    *   `ToolSequence` and `TokensInOut` stay lenient, because reports use
        them.
6.  `docs/superpowers/specs/2026-06-16-trace-behaviour-test-framework-design.md`
    *(modify)*. Below each of lines 90, 115, 462 and 467, add this note, with
    the date of the Phase 6 commit:
    `> YYYY-MM-DD: The Tracetest adapter is dropped. Spec 018 adopts its lesson instead: an assertion must not pass when the instrumentation it reads is absent.`
    Lines 44-87 are the original analysis of Tracetest and stay as written.
7.  `docs/architecture/mentat-architecture.html` *(modify)*:
    *   Line 231: change the node name to `tracetest adapter (dropped, see spec 018)`
        and keep its badges.
    *   Line 232: change the description to
        `Dropped. Spec 018 adopts Tracetest's lesson instead: assertions error when their instrumentation is absent.`
    *   Line 385: change the chip to `tracetest: · dropped (018)`.
    *   Line 460: delete `<li>optional <b>tracetest</b> adapter</li>`.
    *   Line 466 stays: the legend lists projects Mentat borrows from, and 018
        still borrows from Tracetest.
8.  **Check:** confirm the Mutation rehearsal above passed, then run
    `task ci`.

#### After merge

*   Add a 018 retrospective to `docs/feature-history.md` *(modify)*. It
    records the pre-change measurement, the Phase 5 results and the Tracetest
    lesson.
*   Standing rules live in `CLAUDE.md`, under "Standing rules from shipped
    features". Add one only if 018 hit a mistake that a written rule would
    have prevented, and record the mistake in the retrospective.

### Verification Plan

*   **Format and vet:** `gofmt -l .` prints nothing, and `go vet ./...` is
    clean.
*   **Lint:** `task lint` reports no issues, with no new baseline entry in
    `.golangci.yml`. If it stops on `export data version` typecheck errors, the
    installed linter is older than the local Go: run
    `GOTOOLCHAIN=go1.26.2 golangci-lint run ./...` instead.
*   **Unit and L3:** `task ci`.
*   **Coverage:** each of `internal/comparator` and `internal/steps` reports
    80% or above in the `coverage:` line of
    `go test -cover ./internal/comparator/ ./internal/steps/`.
*   **Mutation rehearsal:** all six units, as above.
*   **e2e:** `task harness-up`, then `go test -tags e2e ./e2e/`, with the result
    described in Phase 5.
*   **Commits:**
    *   Conventional Commits, one per phase, for example
        `feat(018)!: token guard in tokenSum`. Phases 1-4 each change a
        passing result to an error, so mark them breaking with `!`; the
        release version bump reads it (`docs/releasing.md`).
    *   Stage files by explicit path (`git add <file>`), never `git add .` or
        `git add -A`.
    *   No AI attribution.

--------------------------------------------------------------------------------

*Drafted with EGM*
