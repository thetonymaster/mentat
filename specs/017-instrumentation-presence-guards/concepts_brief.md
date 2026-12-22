# Guarding assertions against missing instrumentation

* **Author:** Antonio Cabrera
* **Date:** 2026-12-21
* **Status:** brainstorm, after one Goldfish review (6 lenses). The v1 scope is
  decided (the minimal comparator fix). Not yet a spec.

## Overview

Some Mentat assertions pass when the trace simply lacks the data they read. Two
are confirmed in code:

| Assertion | Why it can pass with nothing checked | Evidence |
|---|---|---|
| `total tokens are under N`, CEL `tokens` | `tokenSum` skips spans with no token attribute, so an uninstrumented trace totals 0 | `internal/comparator/budgets.go:88-107` |
| `the tool "x" is never called`, `is called at most N times`, CEL `tools` | Tools are found only through spans with `gen_ai.operation.name=execute_tool`. If that name is missing or different, no tool is seen and "never" is true | `internal/comparator/sequence.go:62-71, 94-104` |

Already guarded today: cost (`budgets.go:184-193` errors when no span carries
cost), `service.name` (`sequence.go:129-132`), malformed token values, and
runs with zero spans (resolve fails).

The idea came from Tracetest's Trace Analyzer, a plugin-based lint for
instrumentation quality. The lesson that carries over to Mentat is narrow: **an
assertion must not pass against instrumentation that is absent, and the error
must say what was missing and how to fix it.** A general lint is not the goal.

The people who benefit are Mentat users writing safety assertions ("the agent
never calls `delete_db`") who need a green result to mean the agent behaved, not
that the trace was empty.

## Analysis

### What the first hypothesis got wrong

The reviewed hypothesis was a per-target YAML declaration ("tool calls are
`execute_tool` spans with `gen_ai.tool.name`; tokens are on chat spans"),
checked every run, failing with a new `instrumentation` failure kind. Five of
six reviewers found that it does not close the hole it targets.

1. **A shape rule cannot detect missing tool calls.** "Tool spans look like X"
   is trivially met by a trace with zero tool spans. The malformed case is
   already an error (`sequence.go:96-100`). What is missing is a per-run
   *positive witness* that tools ran, which no shape rule provides.
2. **The token example was wrong.** In the reference trace
   (`testdata/traces/researchbot/happy.json:10-13`), tokens sit on the
   `invoke_agent` span, and the chat spans carry none. A rule "chat spans carry
   tokens" would fail Mentat's own healthy fixture. There is also a separate,
   unguarded bug: a SUT that emits tokens on both layers is double-counted
   without error.
3. **A new failure kind breaks written invariants.** Today a failed run carries
   no trace (`core.go:37-41`, `docs/extending/evidence.md:86-95`). An
   instrumentation breach has a real trace and real output, and dropping them
   throws away the diagnostic. The aggregate CEL code lets only `resolve` keep
   its output bindings (`aggregate_cel.go:154`). The kind is also a public value
   (facade constants, public-surface golden).
4. **016 already has a per-target span contract** (`correlate/ledger.go:159-190`),
   written for the same reason. Its breaches surface as `resolve`. A new kind
   would put one class of failure under three mechanisms.
5. **Copying the per-target YAML repeats facts the scenario already states.**
   The steps layer already marks which assertions are sensitive to missing data
   (`checkSensitive`, `internal/steps/steps.go:277-302`). A target-level list is
   a second, forgeable statement of the same fact, a pattern the repo rejected
   before (`core.go:141-144`).

### The minimal fix the reviewers converged on (no config, no new kind)

1. **Tokens.** Make `tokenSum` return an error when no span in the forest
   carries an input or output token attribute. This mirrors the `seen` flag
   cost already uses. It fixes `total tokens are under`, CEL `tokens` and
   aggregate CEL at once. The reporter keeps its lenient `TokensInOut` path,
   like `CostOrZero`. Estimated at about 10 lines plus table tests and one L3
   meta-test.
2. **Tools.** In the sequence comparator when a "never" rule is set, and in the
   retries comparator, return an error when the forest has no span carrying
   `gen_ai.operation.name` at all. Put the guard in those comparators, not in
   the shared `toolSequence`, because the reporter and CEL call that on
   non-agent traces.
3. **Drift of the operation name itself.** A trace that has gen_ai spans but
   names its tool spans something other than `execute_tool` still passes.
   Comparator code cannot catch that. Document the positive-control pattern:
   pair `never called "x"` with an assertion that some expected tool *is*
   called.

These failures surface as comparator errors, which already fail the step and
scenario, wrapped with the comparator's name (`steps.go:310-311`). A new failure
kind is added only when a second consumer needs to group these failures apart.

### Risks that remain even with the minimal fix

* **Legitimate zero.** An agent that answers from cache, with no chat and no
  tool spans, now fails `total tokens are under N`. That is arguably right (the
  budget cannot be checked), but it changes today's results and needs a
  changelog line.
* **Partial drift.** If only one tool is uninstrumented, every guard above
  still passes. Only a per-run witness from outside the instrumented library
  would catch it, for example a sentinel count like 008's `test.span.count`, or
  an LLM-API proxy in the style of 016's broker witness. Both cost more.
* **The `finish_reasons` cross-check** (a chat span that asked for tools implies
  `execute_tool` spans) is weaker than it looks. No Mentat code reads it. The
  fixtures store it as a JSON string. Its semantic-convention status and values
  are not verified. It shares a failure mode with what it checks, because the
  same library emits both spans. 016 D2 rejected self-reported obligations on
  these grounds.
* **`@runs(N)`.** If guarded runs become failed samples,
  `runs.filter(r, !r.failed).all(...)` over an all-failed sample is true. The
  vacuous pass returns one level up, so the aggregate step must refuse such a
  sample.
* **Bounded runs.** On http targets in settle mode, a chat span can arrive
  inside the window and its tool span after it. Any cross-span rule is flaky
  there unless it is restricted to complete runs or carries the bounded
  qualifier.

## Goals vs. Non-Goals

* **In-scope goals:**
  * `total tokens are under N` and CEL `tokens` fail loudly when no span carries
    token usage.
  * `never called` and `called at most N` fail loudly when the trace carries no
    gen_ai operation names at all.
  * Error messages name the target, the assertion, the missing key and a fix
    hint, in the style of `budgets.go:190` and `sequence.go:99`.
  * An L3 meta-test proves each guard goes red on a SUT with that
    instrumentation removed, and that the healthy SUT stays green.
* **Out-of-scope non-goals:**
  * A general OpenTelemetry or semantic-convention lint (Tracetest Analyzer's
    plugin and rule framework).
  * Security or "common problems" rules.
  * Monitors, scheduling and webhooks.
  * Detecting partial tool drift in v1.
  * Reading `gen_ai.response.finish_reasons` in v1.

## Key Decisions & Staging for Next Steps

Decided during ideation:

1. Adopt the lesson, not Tracetest's mechanism: anti-vacuity, not lint.
2. A breach fails the run; it is not a warning.
3. **v1 is the minimal comparator-level fix** (decided 2026-12-21). There is no
   YAML key and no new failure kind. A breach is a comparator error that names
   the missing key. The per-target declaration is deferred. It comes back only
   if partial-drift detection with an external witness becomes committed work,
   because that witness is the only thing the declaration would carry that the
   minimal fix cannot.

Open, and these must be settled before `/egm-draft`:

1. **Legitimate zero:** confirm that a run with no token-bearing span fails
   `total tokens are under N`, rather than being skipped. Add a changelog line
   for the behaviour change.
2. **Double-counted tokens** (usage on both `invoke_agent` and `chat`): fix it
   in v1, or park it as its own bug.
3. **Spec numbering:** 017, following 016's layout (Problem, Decisions,
   Alternatives rejected, Results). 015 stays reserved for the CLI.

Deferred, and these matter only if the declaration returns:

1. **If a new failure kind ever ships:** it keeps the trace and output
   (one-way door). The kind-equality checks become a property check such as
   "driver succeeded". Decide whether 016 ledger breaches move under it.
2. **Partial-drift witness:** sentinel attribute, proxy witness or nothing. In
   v1 it is nothing, documented as an accepted gap.
3. **Placement if a pre-verdict check is added:** a pure engine-side function
   in a new leaf package (for example `internal/instrument`, importing only
   `trace` and `genai`), called from both the live and the pinned/replay
   paths. It is wired at `engine.Build`. It must not go in `internal/genai`
   (import cycle) or the correlator.

Sizing (reviewer estimates, unmeasured):

* Minimal fix: about one afternoon including the L3 test.
* Full declaration-based gate: about 1.5k-2.5k lines with tests, near 008's
  size, in three phases.
