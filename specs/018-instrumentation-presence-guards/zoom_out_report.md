# Goldfish Review Report — Stage 5 (Initial Zoom Out)

> **Historical report.** It reviews the first 593-line revision, archived as
> [design_draft.md](design_draft.md), and its line numbers refer to that file.
> The spec was then numbered 017. The current version is [spec.md](spec.md).

**Target:** `specs/017-instrumentation-presence-guards/spec.md` (lines 1-593)
**Reviewers:** `egm-zoom-out` x2 (independent instances A and B). **Standard:** `zoom-out-standard.md`

**Verdict: pass with changes.** Blockers: 0. Majors: 3. Nits: 6.

The core design is the right size. The guards sit inside the comparators and reuse the `costSum` "seen" pattern (`internal/comparator/budgets.go:184-193`) and the existing step-error path (`internal/steps/steps.go:310-311`). They add no config, no failure kind and no seam. This fits CLAUDE.md invariants 1 and 4. Both reviewers checked the spec's code citations and found them accurate: budgets.go:88-107, sequence.go:62-104, retries.go:33-45, cel.go:133/149, aggregate_cel.go:154/176-200 and report/derive.go:87. Nothing in the codebase already does what `requireGenAIOps` would do. `Trace.ByOp` (`internal/trace/trace.go:111`) only filters by a single op.

## Prioritized Findings (Blockers -> Major -> Nits)

### M1. The reason given for leaving CEL `tools` vacuous is wrong, and the aggregate `tools` binding is not mentioned - Severity: Major
* **Reviewer Lens:** `zoom-out` (A and B both found this)
* **Affected Scope:** lines 86-88 (Non-Goal), 103-105 (Open Question), 360-361 (Future Improvements), 465-467 (the test row that pins the gap)
* **Discrepancy Description:** The Non-Goal says a guard "would break microservice targets" because `toolSequence` is shared. That argues against putting a guard inside `toolSequence`, which Alternative D already rejects. It does not argue against guarding at the binding site. `bindVars` computes `tools` only when an expression references it (`internal/comparator/cel.go:112-115`, `:148-153`). The `@runs` path does the same (`internal/comparator/aggregate_cel.go:199-205`). So a microservice expression that never mentions `tools` never reaches a guard. An expression that does mention it is exactly the vacuous safety check from CUJ 2, for example `!("delete_db" in tools)`. Leaving it open contradicts Alternative F's own rule that "a green result must mean the agent behaved". The aggregate binding at `aggregate_cel.go:200` is not listed anywhere: not as a Non-Goal, a Future Improvement or a test row. No feature under `features/` uses CEL `tools` today (B grepped), so nothing would break if it were guarded.
* **Rationale & Recommendation:** Call `requireGenAIOps` at `cel.go:149` and `aggregate_cel.go:200`. This is about 4 lines plus 2 unit rows. Leave `toolSequence` and `report/derive.go` untouched. Flip the row at 465-467, and drop 86-88, 103-105 and 360-361. If the author defers this anyway, rewrite the Non-Goal to give the real reason (scope), name `aggregate_cel.go:200`, and document the gap in `docs/steps.md`.

### M2. The Open Questions that scope depends on are still open, and the spec contradicts itself on double-counting - Severity: Major
* **Reviewer Lens:** `zoom-out` (B. A raised the double-counting part as a Nit, merged here)
* **Affected Scope:** lines 89-90, 92-105, 357-363
* **Discrepancy Description:** `concepts_brief.md:145-151` says the legitimate-zero and double-counting questions must be settled before drafting, but both are still open. On double-counting the spec says three different things: Non-Goals excludes it (89-90), Open Questions asks whether 017 should fix it (99-102), and Future Improvements says "if not taken into 017" (362-363). Legitimate zero also costs more than CUJ 1 suggests. Under `@runs(N)`, one cache-hit run fails the whole aggregate step (spec 165, 231-233; `aggregate_cel.go:179-183`), and CEL has no "tokens absent" escape hatch. So a team with a cached agent cannot use aggregate token budgets at all.
* **Rationale & Recommendation:** Close all three questions in the spec:
  1. Double-counting is a separate bug. Keep only the Non-Goal line, delete the "if not taken into 017" wording, and file the bug.
  2. Legitimate zero fails hard. State the `@runs` consequence and the missing escape hatch as an accepted trade-off. Add an escape hatch only when a user asks for one.
  3. CEL `tools`: resolve it as in M1.

### M3. The L3 proof adds four items of lab plumbing that an existing target and the hermetic L3 pattern already cover - Severity: Major
* **Reviewer Lens:** `zoom-out` (A)
* **Affected Scope:** lines 67-68, 478-510 (plan items 9-12), 511-529 (items 13-15), 383-387 and 584-587 (e2e "not yet observed")
* **Discrepancy Description:** The plan adds two researchbot scenarios, a scenarios_test, `main.go` case arms and two `mentat.yaml` targets. Existing pieces already cover this:
  * `mentat.yaml:50-57` already defines `checkout`, an HTTP target with no `gen_ai.*` attributes.
  * `features/meta/error_status.feature` already drives it from the meta suite.
  * Tool steps already run against service targets (`internal/steps/qualifier_test.go:193-195`).
  * A hermetic L3 pattern already exists that runs in `make ci`. Examples are `runInlineFeature` in `internal/steps/custom_comparator_test.go:316` and `steps_test.go:121-123`. The e2e lane does not run in `make ci` (CLAUDE.md, "Proving a guard").

  Each guard only tests whether its attribute is present, so a trace with no `gen_ai` attributes proves both guards. The fixture test at 494-496, which exists only to keep instrumentation out of the fixture, is pure upkeep.
* **Rationale & Recommendation:** (a) Point the meta features at the existing `checkout` target and drop items 9-12, and/or (b) move the main L3 proof into hermetic inline features in `internal/steps` over an HTTP-only stub trace, keeping at most one e2e row. This trades away a literal match for CUJ 1 (an agent that lost its usage attributes). The spec should state that trade-off if it keeps the researchbot variant. Note: B found that the YAML plans cannot strip usage, because `tracelab/researchbot/emit.go:21-22` always writes the token attributes. So a researchbot variant does need Go emitters. That makes option (a) or (b) cheaper still.

### N1. The error-prefix rule is applied inconsistently, and retries would print a double prefix - Severity: Nit
* **Reviewer Lens:** `zoom-out` (A and B)
* **Affected Scope:** lines 62-64, 194-208, 396-401, 421-423
* **Discrepancy Description:** Lines 194-197 drop the comparator prefix because the step layer adds it (`steps.go:311`). But:
  * The Goals (62) say each error "names the comparator".
  * The neighbouring `tokenSum` errors keep `budgets:` (`budgets.go:98`, `:101`), so one function would return errors in two styles.
  * Item 3 (421-423) wraps the retries guard with `"retries: %w"`. With the step prefix (`steps.go:385`, `:311`), users would see `retries: retries: tool calls not observable`.
* **Rationale & Recommendation:** Pick one rule. B's suggestion: unprefixed guard text, and no extra wrap in retries. Reword Goal 62 to say the step layer adds the name, and update the example text at 200-207. Optionally strip `budgets:` from the existing `tokenSum` errors in the same change.

### N2. The style model is misquoted - Severity: Nit
* **Reviewer Lens:** `zoom-out` (A)
* **Affected Scope:** lines 63-64
* **Discrepancy Description:** The spec quotes `budgets.go:190` as "cost not available: no span carries ...". The actual string is `budgets: cost not available (no %s attribute); add a pricing table or drop the cost assertion`.
* **Rationale & Recommendation:** Quote the real string, or write "in the spirit of".

### N3. The Goals leave out the guard on `calls tools in order:` - Severity: Nit
* **Reviewer Lens:** `zoom-out` (B. A considered it and accepted it as in scope)
* **Affected Scope:** lines 59-61 vs 180-184, 234-235, 414-415
* **Discrepancy Description:** The Technical Plan guards both the Forbidden and Order modes. The Goals list only "never called" and "at most N". The brief scoped the guard to "when a never rule is set" (`concepts_brief.md:73`). The change itself is harmless: Order already fails, and only its message changes.
* **Rationale & Recommendation:** Add it to the Goals explicitly. A recommends this over a `len(exp.Forbidden) > 0` split, because one guard site per comparator is simpler.

### N4. The fixture-impact section contradicts the measurement - Severity: Nit
* **Reviewer Lens:** `zoom-out` (B)
* **Affected Scope:** lines 236-239 vs 374-376
* **Discrepancy Description:** Lines 236-239 say affected fixtures "will turn red" and the implementation must fix them. Lines 374-376 report that all 24 packages pass and no fixture depends on the vacuous pass.
* **Rationale & Recommendation:** Replace 236-239 with the measured result, and keep only the e2e caveat.

### N5. Alternatives A and B record the Tracetest brainstorm, and the Phase 5 roadmap is not updated - Severity: Nit
* **Reviewer Lens:** `zoom-out` (A and B; merged)
* **Affected Scope:** lines 243-267
* **Discrepancy Description:** A and B record the history of the Tracetest integration idea, which is already in `concepts_brief.md`. They are not alternatives to "make three comparators refuse missing data". Meanwhile the design of record still lists the Phase 5 Tracetest adapter as roadmap: `docs/superpowers/specs/2026-06-16-trace-behaviour-test-framework-design.md:90, 115, 462-463`.
* **Rationale & Recommendation:**
  1. Shrink A and B to one line each that points to `concepts_brief.md`.
  2. Add a target item, or a line in the item-19 feature-history retrospective, that marks the Phase 5 adapter as dropped, with a pointer to 017.

### N6. The Detailed Implementation Plan fixes details that should stay illustrative - Severity: Nit
* **Reviewer Lens:** `zoom-out` (B; A judged the altitude acceptable)
* **Affected Scope:** lines 393-402, 408-416, 428-467
* **Discrepancy Description:** The plan fixes the private helper's name and signature, the order in which the `seen` flag is set relative to parsing, and individual test rows. Readers may treat these as contract.
* **Rationale & Recommendation:** Mark the user-visible error text as contract, and mark the helper name and the test-row list as illustrative.

## Considered and not flagged
* The `@runs` failure already names the run (`aggregate_cel.go:96` wraps the error with the run index and RunID). The cache-hit case can therefore be diagnosed.
* Alternative C (per-target YAML declaration plus a new failure kind) is rejected for sound reasons.
* Keeping `TokensInOut` and `toolSequence` lenient for the reporter is correct.
