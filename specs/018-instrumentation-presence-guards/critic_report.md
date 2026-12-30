# Goldfish Review Report — Stage 7 (Critic Review)

> **Historical report.** It reviews the first 593-line revision, archived as
> [design_draft.md](design_draft.md), and its line numbers refer to that file.
> The spec was then numbered 017. The current version is [spec.md](spec.md).

**Target:** `specs/017-instrumentation-presence-guards/spec.md` (lines 1-366; Detailed Implementation Plan 367-593 read for context only)
**Reviewers:** `egm-design` (feature-spec-standard), `egm-structural` (feature-spec-standard), `egm-style` (default technical-writing standard)
**Totals after dedup:** 0 Blocker, 13 Major, 24 Nit

Repo paths below are relative to `/Users/antonio/personal/mentat/.claude/worktrees/tracetest-integration-brainstorm-d2d4d7`.

Citations the reviewers checked and found accurate: budgets.go:47, 88-107, 184-193, 200; sequence.go:62-71, 94-104; retries.go:33-45; cel.go:133, 149; aggregate_cel.go:154, 176-180; steps.go:310-311; core.go:37-41, 52-56; report/derive.go:87; docs/steps.md Selectors (396); researchbot and orderflow fixtures under testdata/traces/.

---

## Prioritized Findings (Blockers -> Major -> Nits)

No Blockers.

### M1. The required Risks & Mitigations section is missing - Severity: Major
* **Reviewer Lens:** `egm-design`, `egm-structural`
* **Affected Scope:** whole document. Risk content is scattered across 46-52, 92-105, 227-239 and 343.
* **Discrepancy Description:** feature-spec-standard requires failure modes, scale limits and security, each paired with a mitigation. The spec mentions risks in passing and gives no mitigations. concepts_brief.md:88-111 lists five risks: legitimate zero, partial drift, finish_reasons, `@runs` vacuity and bounded runs. Only some of them reach the spec, and bounded runs appear only inside Alternative E.
* **Rationale & Recommendation:** Add `## Risks & Mitigations` between Alternatives Considered and Non-Functional Requirements. Use a table with the columns Risk | Failure mode | Mitigation | Residual. Include a row for each of these:
  * bounded-run late spans (M2)
  * cache-hit legitimate zero
  * the aggregate `@runs` all-or-nothing failure (M8)
  * partial tool drift, including the multi-root forest case (N5)
  * CEL and aggregate `tools` left vacuous (M7)
  * double-counting
  * existing fixtures

  Then shrink the risk prose in The Problem and Behaviour changes to pointers into the table.

### M2. On bounded (settle-mode) runs, the guards misreport late spans as missing instrumentation - Severity: Major
* **Reviewer Lens:** `egm-design`, `egm-structural`
* **Affected Scope:** lines 192-211 (Error text) and 213-225 (failure path)
* **Discrepancy Description:** The bounded-run risk raised in concepts_brief.md:108-111 is not handled. In the reference fixture, usage sits on the `invoke_agent` root (testdata/traces/researchbot/happy.json:10-13). That root ends last, so it is the span most likely to fall outside the settle window.
  * All three guarded steps are `checkSensitive` (internal/steps/steps.go:277-284, 376, 385, 389).
  * A comparator error propagates without the bounded-window qualifier (internal/engine/engine.go:153, 159-162).
  * Today such a run is a vacuous pass that carries the qualifier. After 017 it becomes an intermittent hard error with a wrong diagnosis: "model calls are not instrumented".
* **Rationale & Recommendation:** State the risk, then pick one of two fixes:
  * (a) Extend the error text to name all three causes: "...not instrumented, report usage under other keys, or the spans carrying it arrived after the completeness window".
  * (b) Have `engine.Compare` attach the bounded qualifier to comparator errors on sensitive steps. This keeps invariant 1, because the engine does the join, not the comparator.

### M3. Open Questions, Non-Goals and Technical Plan disagree on what is decided - Severity: Major
* **Reviewer Lens:** `egm-style`, `egm-structural`, `egm-design`
* **Affected Scope:** lines 4, 86-90, 94-105, 227-233, 329-330, 360-363
* **Discrepancy Description:**
  * **Legitimate zero.** OQ1 (94-98) says "To confirm". Lines 229-230 call it "the intended change", and the Alternative F rejection (329-330) and concepts_brief.md:137 record it as decided.
  * **Double-counting.** A Non-Goal (89-90) excludes it, OQ2 (99-102) asks whether 017 should fix it, and Future Improvements (362-363) says "if not taken into 017". That is three statuses for one item.
  * **CEL `tools`.** It is a Non-Goal (86-88), OQ3 (103-105) asks whether the inconsistency is acceptable, and line 360 says "if the open question resolves toward consistency".
  * The template (design_doc.md:42-48) says to remove answered questions. concepts_brief.md:145 requires both OQs to be settled before drafting. Status is "Proposed" (line 4).
* **Rationale & Recommendation:** Resolve each item and move the outcome into Goals or Non-Goals with a one-line rationale. For OQ1, cite ideation decision 2, and move the changelog wording and the aggregate effect (M8) into Behaviour changes. If an item stays open, set Status to Draft and mark the matching Non-Goal and Plan text "provisional (pending OQn)". Delete "if not taken into 017" (362).

### M4. Goals omit the ordered-assertion guard that the Technical Plan adds - Severity: Major
* **Reviewer Lens:** `egm-style`, `egm-structural`
* **Affected Scope:** lines 16, 41-44, 56-61 vs 180-184, 234-235
* **Discrepancy Description:** Guard 2 applies to `calls tools in order:` (Order), and that change is listed as user-visible. The Goals name only `never called` and `at most N`. The Overview (line 16) says "three comparators" without naming them.
* **Rationale & Recommendation:** Rewrite the Goals bullet to say that `never called`, `at most N` and `the agent calls tools in order:` fail with a named error when no span carries `gen_ai.operation.name`. Add that for Order only the message changes, because it already fails. Name `budgets`, `sequence` and `retries` in the Overview.

### M5. The error-text design misquotes its model and contradicts the existing prefixes - Severity: Major
* **Reviewer Lens:** `egm-style`, `egm-structural`, `egm-design`
* **Affected Scope:** lines 62-64, 155-156, 164, 194-208
* **Discrepancy Description:**
  * Line 63 quotes the model as `"cost not available: no span carries …"`. The real text at internal/comparator/budgets.go:190 is `budgets: cost not available (no %s attribute); add a pricing table or drop the cost assertion`.
  * Lines 196-197 forbid a hard-coded comparator prefix, yet the model itself carries `budgets:`. So do the `tokenSum` errors the spec keeps unchanged (budgets.go:98, 101; line 155).
  * The result is one function whose errors mix prefixed and unprefixed forms.
  * The rendered strings are not the ones the spec shows. `checkExp` wraps with the step's comparator name (steps.go:310-311), so the CEL path renders `cel: cel: binding tokens: …` (cel.go:135), not the `cel: binding tokens: …` shown at line 164. The retries wrap gives `retries: …` (retries.go:35), and the samples do not show it.
* **Rationale & Recommendation:** Quote budgets.go:190 exactly. Show the exact user-facing strings for every path: the budgets step, CEL, aggregate CEL and retries. Then either strip `budgets:` from the existing `tokenSum` errors in the same change, or record the mixed and doubled prefixes as a pre-existing inconsistency under Future Improvements.

### M6. Sample errors lack the fix hint that the Goals require - Severity: Major
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** lines 62, 194-195, 200-207
* **Discrepancy Description:** The samples "the agent's model calls are not instrumented, or report usage under other keys" and "so tool assertions cannot be checked" give no action. The model at budgets.go:190 does give one ("add a pricing table or drop the cost assertion"). The spec therefore fails its own Goal.
* **Rationale & Recommendation:** Append an action to each sample:
  * tokens: "— instrument the model calls to emit gen_ai.usage.input_tokens/output_tokens, or drop the token assertion"
  * tools: "— instrument the agent with gen_ai semantic conventions (operation name on every span), or drop the tool assertion"

  Keep these consistent with M2 option (a).

### M7. The rationale for not guarding CEL `tools` is wrong, and aggregate CEL `tools` is undocumented - Severity: Major
* **Reviewer Lens:** `egm-design`, `egm-structural`
* **Affected Scope:** lines 26-30, 86-88, 103-105, 188-190, 360-361
* **Discrepancy Description:**
  * `bindVars` binds a variable only when the expression references it (cel.go:112-115, 148-153). Aggregate `record` does the same (aggregate_cel.go:199-205).
  * A binding-site guard would therefore fire only on expressions that read `tools`. It would not "break microservice targets". That argument holds only for `toolSequence` itself, because of report/derive.go:86-95 (Alternative D).
  * With the current rationale, `!("delete_db" in tools)` stays a vacuous pass for the exact safety case the Overview names (12-14).
  * aggregate_cel.go:200 also calls `toolSequence` for `@runs` `tools`, and the Problem table, the Non-Goal, OQ3 and Future Improvements never mention it, although concepts_brief.md:16 did.
* **Rationale & Recommendation:** Pick one of two options:
  * (a) Guard the `tools` binding at cel.go:149 and aggregate_cel.go:200, with the same helper, at the binding site only.
  * (b) Keep it out of scope with an honest reason such as "deferred to limit the change".

  Either way, name aggregate CEL `tools` explicitly. Add a Problem-table row for CEL and aggregate `tools` marked "not fixed in 017" if option (b) is chosen.

### M8. Aggregate `@runs` with `tokens` fails as a whole, and users have no escape - Severity: Major
* **Reviewer Lens:** `egm-design`
* **Affected Scope:** lines 165, 231-233
* **Discrepancy Description:** When the expression mentions `tokens`, aggregate_cel.go:179-185 binds it for every non-failed run. It errors from `record` before CEL evaluates. One cache-hit run therefore aborts the step, even when the expression would filter that run out, and `has(r.tokens)` offers no opt-out. The repo already handles this for boundary fields: they are left unbound and the missing-field read is explained (`explainMissingBoundary`, aggregate_cel.go:133-148, 157-163). The spec does not weigh that precedent.
* **Rationale & Recommendation:** Pick one of two options and record the decision:
  * (a) Leave `tokens` unbound on a run with no usage. An unguarded read becomes a CEL missing-field error, which `explainMissingBoundary` explains by naming the run, and `has(r.tokens)` becomes the user's explicit opt-out. This stays loud by default.
  * (b) Keep the hard error, add an Alternative explaining why (a) was rejected, and widen the legitimate-zero decision to cover aggregates.

### M9. The positive control for renamed tool operations is weak - Severity: Major
* **Reviewer Lens:** `egm-design`
* **Affected Scope:** lines 46-52, 69-71, 134-142 (CUJ 4)
* **Discrepancy Description:** The spec admits that a renamed tool operation is the likelier drift. Its only mitigation is to pair `never called` with `calls tools in order:` naming some tool. Many safety scenarios have no tool the agent must call. Naming one couples the safety test to unrelated behaviour, and the test stays green if a different op name hides the tool. A generic control already exists: `a span matching "gen_ai.operation.name=execute_tool" exists` (steps.go:728; docs/steps.md:404).
* **Rationale & Recommendation:** Document the shape-existence step as the default positive control, with the tool-specific order step as the stronger option. Rewrite CUJ 4 to use it. Note that any positive control is pointless where calling zero tools is correct.

### M10. Core terms are inconsistent or undefined - Severity: Major
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** lines 38-39, 46-52, 69-71, 79, 134, 182, 238, 357
* **Discrepancy Description:**
  * "Empty trace" (38-39, 182) is used for a trace with no `execute_tool` spans. A zero-span trace already fails at resolve (concepts_brief.md:20).
  * "Uninstrumented trace" and "a trace with no gen_ai operations" also compete for the same meanings.
  * "Partial drift" (79, "see The Problem") is never defined in The Problem, which describes two cases. "Tool drift" and "the more likely drift" are used as well.
  * "Vacuous pass" first appears at 238 without a definition.
* **Rationale & Recommendation:** Define these once in The Problem:
  * "An *uninstrumented trace* is one where no span carries `gen_ai.operation.name`."
  * "*Partial drift*: (a) tool spans emitted under an operation name other than `execute_tool`, or (b) one tool left uninstrumented."
  * "A *vacuous pass* is an assertion that passes because the data it reads is absent."

  Replace "empty trace" at 38-39 and 182 with "a trace with no `execute_tool` spans". Use "partial drift" everywhere, including 69, 79 and 357, and drop "tool drift".

### M11. Alternative F's rejection says "fails the run" and appeals to history rather than a reason - Severity: Major
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** lines 324-330
* **Discrepancy Description:** "Failed run" has a defined meaning in this repo (`Evidence.Failed`, `FailureKind`; docs/extending/evidence.md:80-95), and line 18 rules out a new failure kind. "It was decided in ideation" is not a technical reason, and "the agent behaved" cannot be measured.
* **Rationale & Recommendation:** Replace with: "Reason for Rejection: a qualifier leaves the step green, so the vacuous pass this spec targets remains. A guarded assertion must fail the step when its input attributes are absent."

### M12. Security is "None." with no reasoning - Severity: Major
* **Reviewer Lens:** `egm-structural`, `egm-style`
* **Affected Scope:** line 343
* **Discrepancy Description:** The standard requires security implications to be addressed, not dismissed.
* **Rationale & Recommendation:** Replace with: "The new errors carry only attribute keys and a span count, never attribute values, so no prompt or tool payload reaches console, JSON, JUnit or HTML reports. No new input surface."

### M13. Additional Resources references will not resolve for a fresh reader - Severity: Major
* **Reviewer Lens:** `egm-structural`
* **Affected Scope:** lines 347-353
* **Discrepancy Description:**
  * `concepts_brief.md` is an untracked file at the repo root (`??` in git status). It will dangle once merged, and a relative path from specs/017-…/ would be wrong anyway.
  * `kubeshop/tracetest/docs/docs/analyzer/concepts.mdx` is neither a URL nor a repo path.
  * The references to specs 008 and 016 are code spans, not links.
* **Rationale & Recommendation:**
  * Move the brief into the spec folder (for example `specs/017-instrumentation-presence-guards/research.md`) and link it relatively, or drop the reference.
  * Use a pinned URL: `https://github.com/kubeshop/tracetest/blob/<sha>/docs/docs/analyzer/concepts.mdx`.
  * Turn the spec references into links: `[008](../008-trace-completeness/spec.md)`, `[016](../016-message-ledger/spec.md)`.

---

### N1. "Revert of one commit" does not match the change - Severity: Nit
* **Reviewer Lens:** `egm-design`, `egm-structural`, `egm-style`
* **Affected Scope:** lines 339-342
* **Rationale & Recommendation:** The change touches about 19 files, including lab scenarios, `mentat.yaml` targets and meta features, and the commit guidance (589) implies several commits. Reverting only the guard commit leaves the L3 rows red. Write "revert the 017 commit(s), including the meta-test rows", or commit to a single squash commit.

### N2. CUJ 3 relies on a researchbot scenario that does not exist - Severity: Nit
* **Reviewer Lens:** `egm-design`
* **Affected Scope:** lines 125-132
* **Rationale & Recommendation:** tracelab/researchbot/scenarios/ has only happy, bad_answer, over_budget, wrong_order and extra_tool. Reword the Given as "a fully instrumented trace with `invoke_agent` and `chat` spans and no `execute_tool` spans", or add the scenario.

### N3. The fixture-impact statement is stale - Severity: Nit
* **Reviewer Lens:** `egm-design`
* **Affected Scope:** lines 236-239
* **Rationale & Recommendation:** It says fixtures "will turn red" and must be listed. The spec's own measurement (line 374) found that no hermetic test depends on the vacuous pass. Replace it with that result, and add "e2e expected green, not yet observed".

### N4. `TokensInOut` is attributed to the reporter - Severity: Nit
* **Reviewer Lens:** `egm-design`
* **Affected Scope:** lines 167-169
* **Rationale & Recommendation:** The only caller is internal/ctl/format.go:22, and internal/report/ never calls it. Say "mentatctl (`ctl/format.go:22`)".

### N5. The guards' forest-wide scope is not stated - Severity: Nit
* **Reviewer Lens:** `egm-design`
* **Affected Scope:** lines 41-44, 174-178
* **Rationale & Recommendation:** The guard checks all of `Evidence.Trace.Spans`, and the Trace is a forest (CLAUDE.md invariant 2). One instrumented sub-agent therefore satisfies the guard even when the agent under test emits nothing. State this, and list it as a partial-drift row in the Risks table (M1).

### N6. The horizontal rule before Additional Resources is missing - Severity: Nit
* **Reviewer Lens:** `egm-structural`
* **Affected Scope:** lines 343-345
* **Rationale & Recommendation:** The template has a `----` rule there (design_doc.md:119). Without it, Additional Resources and Future Improvements read as children of Non-Functional Requirements. Insert the rule after line 343.

### N7. The spec departs from the layout the brief committed to, and has no Decisions record - Severity: Nit
* **Reviewer Lens:** `egm-structural`
* **Affected Scope:** whole document
* **Rationale & Recommendation:** concepts_brief.md:152-153 says 017 follows 016's layout (Problem / Decision / Alternatives rejected / Results). The ideation decisions (concepts_brief.md:134-143) have no home in the spec. Add a short `### Key Decisions` (D1-D3) under Technical Plan, or correct the brief.

### N8. Alternatives D and F lack a description sentence - Severity: Nit
* **Reviewer Lens:** `egm-structural`
* **Affected Scope:** lines 297-299, 324-326
* **Rationale & Recommendation:** A, B, C and E each open with a sentence describing the option. Add one to D and to F.

### N9. Alternative A's dates are unsourced - Severity: Nit
* **Reviewer Lens:** `egm-structural`
* **Affected Scope:** lines 249-250
* **Rationale & Recommendation:** Link the v1.7.1 release and the 2025-06-03 commit, or state when and how the dates were checked.

### N10. "Two assertion families" introduces a three-row table - Severity: Nit
* **Reviewer Lens:** `egm-structural`
* **Affected Scope:** lines 24-30
* **Rationale & Recommendation:** Write "Three assertions, in two families (tokens, tools), can pass…".

### N11. Filler wording - Severity: Nit
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** line 11
* **Rationale & Recommendation:** Change "pass when the trace simply does not contain" to "pass when the trace does not contain".

### N12. Subjective emphasis - Severity: Nit
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** lines 12-14
* **Rationale & Recommendation:** Change "in the place where it matters most: safety assertions such as" to "including safety assertions such as".

### N13. Context a fresh reader lacks - Severity: Nit
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** lines 19-20, 245
* **Rationale & Recommendation:** Change line 19-20 to "The approach comes from Tracetest's Trace Analyzer; Alternative B covers why its lint framework is not adopted." For "The original Phase 5 plan", cite the roadmap document or remove the phrase.

### N14. "Loud" used as jargon - Severity: Nit
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** line 32
* **Rationale & Recommendation:** Change "Three neighbouring cases are already loud" to "Three related cases already fail with an error:".

### N15. Filler, and an unsupported claim of likelihood - Severity: Nit
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** lines 46-47
* **Rationale & Recommendation:** Drop "stated plainly". Change "the more likely drift" to "a second form of drift", unless there is data showing it is likelier.

### N16. Undefined shorthand - Severity: Nit
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** lines 50-52, 68, 273-274
* **Rationale & Recommendation:**
  * Say once that "v1" means this spec (017).
  * Expand "SUT" on first use: "system under test (SUT)".
  * Change "a witness outside the instrumented library" to "an independent count of tool calls, taken outside the library that emits the spans".
  * Change "the Goldfish review" to "the design review (concepts_brief.md)".

### N17. "Byte-identical results" is an ambiguous measure - Severity: Nit
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** line 65
* **Rationale & Recommendation:** Write "For traces that carry the guarded attributes, verdicts, reasons and reporter output are unchanged."

### N18. Open Question 1 is a sentence fragment - Severity: Nit
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** lines 96-98
* **Rationale & Recommendation:** If OQ1 survives M3, rewrite it as "This spec treats the failure as intended (the budget cannot be checked, so it must not pass) and records it in the changelog. Owner to confirm."

### N19. CUJ 2's expected text does not match the sample error - Severity: Nit
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** lines 122-123 vs 205
* **Rationale & Recommendation:** Align the wording with the final error text from M5 and M6.

### N20. Imprecise subject - Severity: Nit
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** line 171
* **Rationale & Recommendation:** Change "A span with a value of `"0"` counts as seen" to "A token attribute with the value `"0"` counts as seen."

### N21. Informal wording - Severity: Nit
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** lines 210-211, 237
* **Rationale & Recommendation:** Change "the trace is empty-ish" to "a trace with few spans". Change "will turn red" to "will fail".

### N22. "Two judges" collides with the `Judge` interface - Severity: Nit
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** line 250
* **Rationale & Recommendation:** `Judge` is a core interface (CLAUDE.md). Write "both Tracetest and Mentat would produce verdicts for the same run".

### N23. Alternative C's cons state facts without consequences, and one is inaccurate - Severity: Nit
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** lines 286-293
* **Rationale & Recommendation:**
  * "Far more than the minimal fix" has nothing to compare against. Add the brief's estimate: "about one afternoon including the L3 test (reviewer estimate)".
  * "Aggregate CEL keeps output bindings only for `resolve` failures" needs its consequence: "so a new kind would lose the run's output bindings in `@runs(N)` expressions."
  * The `checkSensitive` claim is inaccurate: it marks completeness-sensitive steps, not instrumentation needs (steps.go:277-284). Reword to "the step already names the attributes its comparator reads".

### N24. NFR performance claim does not match the design - Severity: Nit
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** lines 336-338
* **Rationale & Recommendation:** Guard 2 is a new helper, so it adds a pass. Write "Each guard adds at most one O(spans) pass with no allocation beyond a boolean." Drop "negligible next to trace resolution", or measure it.
