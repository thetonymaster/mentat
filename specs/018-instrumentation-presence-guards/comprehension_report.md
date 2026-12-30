# Goldfish Review Report: Stage 6 (Comprehension Test)

> **Historical report.** It reviews the first 593-line revision, archived as
> [design_draft.md](design_draft.md), and its line numbers refer to that file.
> The spec was then numbered 017. The current version is [spec.md](spec.md).

**Target:** `specs/017-instrumentation-presence-guards/spec.md` (FeatureRange 1-366, DetailedRange 367-593)
**Standard:** re-implementation-standard
**Reviewers:** `egm-comprehension`, two independent runs (A and B), deduplicated below

**Verdict:** No Blockers. A re-implementer would still have to guess at 7 Major points. Both runs found that the cited code mostly matches the spec. The exceptions are listed below.

| Severity | Count |
| --- | --- |
| Blocker | 0 |
| Major | 7 |
| Nit | 11 |

## Prioritized Findings (Blockers -> Major -> Nits)

### M1. The `retries` guard error is prefixed twice - Severity: Major
* **Reviewer Lens:** `egm-comprehension` (A, B)
* **Affected Scope:** Lines 194-198 vs 418-423; Error-text block 200-208
* **Discrepancy Description:**
  * The Technical Plan says the guard text "carries no comparator prefix, because the step layer already prefixes the comparator name (`steps.go:310-311`)".
  * Item 3 says "Wrap with the existing `"retries: %w"` style". `retries.go:35` does wrap that way, and the step layer then adds `retries: ` again. The user sees `retries: retries: tool calls not observable: ...`.
  * The Error-text block shows only the `sequence` form, so a reader cannot tell which rule wins.
* **Rationale & Recommendation:** Add the exact user-visible `retries` string to the Error-text block. Then do one of these:
  * return the guard error unwrapped from `retries.go`, or
  * state that the double prefix is accepted, matching today's `retries: retries: sequence: ...`.

### M2. The new researchbot scenarios are underspecified - Severity: Major
* **Reviewer Lens:** `egm-comprehension` (A, B)
* **Affected Scope:** Lines 478-502 (items 9-11)
* **Discrepancy Description:**
  * "`NoUsageScenario` emits the happy run with no `gen_ai.usage.*`" can be read two ways:
    * strip attributes from `happy.yaml` (invoke_agent, chat and execute_tool spans), or
    * hand-build a 4-span forest like `EmitSentinel`.
  * The phrase "not YAML plans" points to the second reading. "The happy run" points to the first.
  * The spec does not say:
    * whether `gen_ai.usage.cost_usd` is also stripped;
    * whether `no-genai` keeps usage attributes and `gen_ai.tool.name`;
    * what number item 10 means by "the expected span count";
    * what answer each scenario writes to stdout.
* **Rationale & Recommendation:** For each scenario, list:
  * the spans: name, `gen_ai.operation.name`, attributes kept and attributes removed;
  * the total span count;
  * the stdout answer string;
  * whether the forest reuses the `EmitSentinel` shape or the `happy.yaml` plan.

### M3. `Run...` wrappers and the dispatch target are missing - Severity: Major
* **Reviewer Lens:** `egm-comprehension` (A, B)
* **Affected Scope:** Lines 489, 498-502
* **Discrepancy Description:**
  * Item 9 asks only for `Emit...` functions.
  * `cmd/researchbot/main.go:31-56` dispatches to `rb.Run*(ctx, exp, stdout, stderr)`. That function builds the provider, shuts it down and writes the answer.
  * Item 11's "two new case arms" does not say what they call.
* **Rationale & Recommendation:** Specify these four functions, with signatures that mirror `RunSentinelGood(ctx, exp, stdout, stderr) error`:
  * `EmitNoUsage` and `RunNoUsage`
  * `EmitNoGenAI` and `RunNoGenAI`

### M4. The scope of the tools guard is inconsistent: Order is guarded but not documented - Severity: Major
* **Reviewer Lens:** `egm-comprehension` (A, B)
* **Affected Scope:** Lines 16, 59-61, 180-183, 234-235, 531-540, 549-553
* **Discrepancy Description:**
  * The Technical Plan guards the whole tool branch of `sequence`, so `the agent calls tools in order:` also changes behaviour.
  * Goals list only `never called` and `at most N`.
  * Item 16 does not update the `toolsInOrder` summary (`metadata.go:183-186`).
  * Line 16 says "three comparators" and line 550 says "three assertions". The affected surfaces are actually six: the tokens step, CEL `tokens`, aggregate CEL `tokens`, never, at-most and order.
  * Lines 182-183 misquote today's Order failure as "tool x was not called". The real text, at `sequence.go:87`, is `expected tool %q not found in order; actual sequence = %v`.
* **Rationale & Recommendation:**
  * Add Order to Goals.
  * Replace "three" with an explicit list of the steps and CEL bindings that change.
  * Add a `toolsInOrder` summary sentence to item 16.
  * Make the CHANGELOG entry name the same list.
  * Quote the real Order message.

### M5. CUJ 3 and the "healthy SUT stays green" Goal have no runnable proof - Severity: Major
* **Reviewer Lens:** `egm-comprehension` (A, B)
* **Affected Scope:** Lines 67-68, 125-132, 511-529
* **Discrepancy Description:**
  * CUJ 3 runs "the researchbot target, fully instrumented, on a prompt it answers without tools".
  * Researchbot output depends on the scenario, not on the prompt. No existing scenario emits zero `execute_tool` spans: the existing scenarios are bad_answer, over_budget, wrong_order, happy and extra_tool.
  * The detailed plan adds no green L3 feature. The CUJ is covered only by unit row 3 of item 5.
  * A reader may add an unplanned scenario and an e2e row to cover it.
* **Rationale & Recommendation:** Choose one:
  * add a zero-tool researchbot scenario with a green feature and an e2e assertion, or
  * restate CUJ 3 and the Goal as proven by the unit row plus the existing green features (`features/research_agent.feature`, `strict_completeness.feature`).

### M6. Token double-counting is both excluded and left open - Severity: Major
* **Reviewer Lens:** `egm-comprehension` (B)
* **Affected Scope:** Lines 89-90, 99-102, 362-363
* **Discrepancy Description:**
  * Non-Goals excludes fixing double-counting.
  * Open Questions asks "whether to fix this in 017".
  * Future Improvements says "if not taken into 017".
  * A reader cannot tell whether `tokenSum`'s summation should change.
  * The other two Open Questions (legitimate zero, and CEL `tools` staying vacuous) are in fact decided later in the spec, by the CHANGELOG entry and the `cel_test` row, but they are still listed as open.
* **Rationale & Recommendation:** Close all three Open Questions with explicit decisions, or mark the spec as blocked on them.

### M7. The quoted model error does not exist, and its real form has the prefix the spec forbids - Severity: Major
* **Reviewer Lens:** `egm-comprehension` (A as Nit, B as Major; kept at Major because it changes the error text a reader would write)
* **Affected Scope:** Lines 62-64, 194-195
* **Discrepancy Description:**
  * Goals quote `budgets.go:190` as `"cost not available: no span carries ..."`.
  * The real text is `budgets: cost not available (no gen_ai.usage.cost_usd attribute); add a pricing table or drop the cost assertion`.
  * The real text carries the `budgets:` prefix that line 195 forbids for the new errors. A reader told to copy "the style of budgets.go:190" gets contradictory guidance.
  * Line 62's "each error names the comparator" also conflicts with the design, which leaves the name out of the error and relies on the step wrapper.
* **Rationale & Recommendation:**
  * Quote the real text verbatim.
  * State that the new errors deliberately differ from it by having no prefix.
  * Reword line 62 to "the step layer prefixes the comparator name".

### N1. The CEL and aggregate CEL user-visible strings are wrong or incomplete - Severity: Nit
* **Reviewer Lens:** `egm-comprehension` (A, B)
* **Affected Scope:** Lines 164, 213-221
* **Discrepancy Description:**
  * Single-run CEL actually shows `cel: cel: binding tokens: ...`, from `cel.go:135` plus `steps.go:311`.
  * Aggregate CEL goes through `checkRuns` (`steps.go:649`), not through `steps.go:310-311`. It shows `aggregate-cel: aggregate-cel: run %d (%s): binding tokens: ...`.
  * The flow diagram omits the aggregate path.
* **Rationale & Recommendation:** Show the full strings, or say "contains". Add the aggregate path to the diagram.

### N2. The no-prefix rationale ignores the existing `budgets:` errors - Severity: Nit
* **Reviewer Lens:** `egm-comprehension` (A)
* **Affected Scope:** Lines 155, 196-197
* **Discrepancy Description:** `tokenSum`'s existing parse and range errors already hard-code `budgets:` (`budgets.go:98,101`), and the spec keeps them.
* **Rationale & Recommendation:** Acknowledge this inconsistency, or state that the old errors are deliberately left unchanged.

### N3. The helper wording is loose - Severity: Nit
* **Reviewer Lens:** `egm-comprehension` (A, B)
* **Affected Scope:** Lines 205-211, 408-413
* **Discrepancy Description:**
  * "none of the N spans" does not define N. A one-span trace would read "none of the 1 spans".
  * "a span has a non-empty `genai.Op`" treats an attribute-key constant as if it were a value.
* **Rationale & Recommendation:**
  * Define N as `len(t.Spans)` across the whole forest, formatted `%d`, and decide how the singular reads.
  * Write `s.Attr(genai.Op) != ""`.

### N4. The positive-control step is not named - Severity: Nit
* **Reviewer Lens:** `egm-comprehension` (A, B)
* **Affected Scope:** Lines 69-71, 139-142, 539-540
* **Discrepancy Description:** "An assertion that an expected tool *is* called" names no step, and no built-in "is called" step exists.
* **Rationale & Recommendation:** Name `the agent calls tools in order:` in Goals and in the item 16 summary text.

### N5. The metadata summary sentences are not given verbatim - Severity: Nit
* **Reviewer Lens:** `egm-comprehension` (A, B)
* **Affected Scope:** Lines 531-540
* **Discrepancy Description:** `docs/steps.md` is generated and byte-compared (`steps_cmd_test.go:26-33`), so two implementers would produce different goldens.
* **Rationale & Recommendation:** Give each new summary sentence verbatim.

### N6. The new `mentat.yaml` targets have no completeness mode - Severity: Nit
* **Reviewer Lens:** `egm-comprehension` (A, B)
* **Affected Scope:** Lines 504-509
* **Discrepancy Description:** Neighbouring targets declare `settle` (late-flush) or `strict` (sentinels). The spec says nothing for the new ones.
* **Rationale & Recommendation:** State "no completeness block, same as `research-agent`", or name the mode.

### N7. The meta features are only sketched - Severity: Nit
* **Reviewer Lens:** `egm-comprehension` (A)
* **Affected Scope:** Lines 513-521
* **Discrepancy Description:** "Target `no-usage`, a prompt run" gives no exact step text.
* **Rationale & Recommendation:** Give the full feature text, following the pattern of `features/meta/late_flush_bad.feature`.

### N8. The fixture statements contradict each other - Severity: Nit
* **Reviewer Lens:** `egm-comprehension` (A, B)
* **Affected Scope:** Lines 65-66, 236-239, 371-376
* **Discrepancy Description:**
  * Goals say results are byte-identical and fixtures stay green.
  * The Technical Plan says affected fixtures "will turn red; the implementation must list and fix these".
  * The measurement says no fixture depends on the vacuous pass.
  * "Byte-identical" has no defined scope: console, JSON, JUnit, HTML, or verdicts only.
* **Rationale & Recommendation:**
  * Reword lines 236-239 as "measured: none found; re-check in CI".
  * Define the scope of "byte-identical".

### N9. The mutation rehearsal units are not listed - Severity: Nit
* **Reviewer Lens:** `egm-comprehension` (B)
* **Affected Scope:** Lines 579-583
* **Discrepancy Description:**
  * "For each guard in turn" does not say whether the `sequence` and `retries` call sites are rehearsed separately.
  * `at most N` and CEL `tokens` have no L3 row, so "its L3 row" does not exist for them.
* **Rationale & Recommendation:** List each rehearsal unit (the `tokenSum` guard, the `sequence` call, the `retries` call) and the test expected to go red for each, for example `TestBadScenariosAreCaught`.

### N10. The rollback text disagrees with the commit plan - Severity: Nit
* **Reviewer Lens:** `egm-comprehension` (A, B)
* **Affected Scope:** Lines 340-341 vs 588-589
* **Discrepancy Description:** "Revert of one commit" conflicts with a TDD flow that will likely produce several commits.
* **Rationale & Recommendation:** Say "squash-merged; revert the PR merge commit".

### N11. Several terms are undefined, and one non-goal is incomplete - Severity: Nit
* **Reviewer Lens:** `egm-comprehension` (A, B)
* **Affected Scope:** Lines 66, 86, 280-295, 319-320
* **Discrepancy Description:**
  * These terms appear without a definition: `checkSensitive`, "016's ledger span contract", `resolve`, "orderflow fixtures", "settle-mode", "bounded runs", "witness" and "partial-drift witness".
  * The CEL `tools` non-goal does not mention that aggregate CEL `tools` (`aggregate_cel.go:199-205`) also stays unguarded.
* **Rationale & Recommendation:**
  * Add a one-line gloss or a link for each term.
  * Extend the non-goal to cover aggregate CEL `tools`.

## Citations verified accurate (both runs)

`budgets.go:88-107, 184-193, 200`; `sequence.go:62-71, 94-104`; `retries.go:33-45`; `cel.go:133, 149`; `aggregate_cel.go:154, 176-180`; `report/derive.go:87`; `steps.go:310-311`; `metadata.go:193, 200, 223`; `core.go:37-41`; `cmd/researchbot/main.go:32-56`; `scenarios.go` (usage on `invoke_agent`); `steps_cmd_test.go:26-33`; the `docs/steps.md` Selectors section; the CHANGELOG `## [Unreleased]` section. Not verified: the "24 packages" measurement, which cannot be checked read-only.
