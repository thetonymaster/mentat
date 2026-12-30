# Goldfish Review Report: Stage 8 Intermediate Zoom Out

> **Historical report.** It reviews the first 593-line revision, archived as
> [design_draft.md](design_draft.md), and its line numbers refer to that file.
> The spec was then numbered 017. The current version is [spec.md](spec.md).

**Target:** `specs/017-instrumentation-presence-guards/spec.md` (`1-593`)
**Lens:** `egm-zoom-out` (one instance). **Standard:** `zoom-out-standard.md`
**Prior IDs:** Z = Stage 5 `zoom_out_report.md`, C6 = Stage 6 `comprehension_report.md`, C7 = Stage 7 `critic_report.md`

**Verdict: pass with changes.** The design stays minimal if the author adopts the Stage 5 items and narrows or rejects the Stage 6 and 7 additions below. Two Stage 7 options would add a new mechanism: C7-M2(b) and C7-M8(a). Several Stage 6 items add detail to plumbing that Z-M3 deletes.

Synthesizer spot-checks: `internal/engine/engine.go:153` reads "comparator error propagates unqualified (no verdict to qualify)". `internal/comparator/retries.go:35` holds the `"retries: %w"` wrap that spec line 422 tells the implementer to reuse.

## Prioritized Findings (Blockers -> Major -> Nits)

No Blockers.

### F1. Bounded-run handling: reject the engine qualifier - Severity: Major
* **Prior IDs:** C7-M2
* **Affected Scope:** Behaviour changes `227-239`; `internal/engine/engine.go:142,153`
* **Verdict:** adopt narrower
* **Discrepancy:** Option (b), where the engine attaches the bounded qualifier to comparator errors, is a new cross-cutting mechanism. It breaks the documented contract at engine.go:153, changes every sensitive comparator error (cost and service.name included), and makes reporters render qualifiers on errors. That contradicts spec 224-225 ("No reporter changes are needed") and 146-147 ("No seam ... changes").
* **Recommendation:** Keep option (a) only, as one sentence in Behaviour changes. On a bounded (request-scoped, non-strict) target, a late-exported usage or `invoke_agent` span can make the guard fire, and strict mode or a ledger avoids it. Optionally append "or the spans carrying it arrived after the completeness window" to the tokens text. Do not touch `engine.Compare`. An intermittent red with an imperfect diagnosis still honours invariant 4. Today those runs give an intermittent green.

### F2. Aggregate escape hatch adds a mechanism and breaks consumer agreement - Severity: Major
* **Prior IDs:** C7-M8, Z-M2.2
* **Affected Scope:** `158-159`, `231-233`; `internal/comparator/aggregate_cel.go:116,133-155,179-184`
* **Verdict:** reject option (a), adopt option (b) narrower
* **Discrepancy:** Option (a) needs a sentinel error plus an `errors.Is` branch in `record`. It also stretches `explainMissingBoundary` past its documented scope, which is driver-Output boundary fields, not trace-derived fields. It makes aggregate `tokens` behave differently from single-run CEL `tokens`, which contradicts spec 158-159 ("they cannot disagree"). And it conflicts with Z-M2.2 ("add an escape hatch only when a user asks").
* **Recommendation:** Add no new Alternative section. Extend the bullet at 231-233 by one clause: this is an accepted trade-off, and `runs.filter(...)` cannot exclude the run because binding fails before evaluation. That one clause closes C7-M8 and Z-M2.2 together.

### F3. Risks section as proposed over-specifies and contradicts other fixes - Severity: Major
* **Prior IDs:** C7-M1 (conflicts with Z-M1, C7-M7(a), Z-M2.1, C7-M3, Z-N4, C6-N8, C7-N3)
* **Affected Scope:** Problem `46-52`, Behaviour changes `227-239`, Non-Goals
* **Verdict:** adopt narrower
* **Discrepancy:** The seven-row table, plus turning the existing prose into pointers, duplicates content that already has a home. Three of its rows describe risks that other recommendations remove:
  - The "CEL/aggregate `tools` vacuous" row: Z-M1 and C7-M7(a) guard those bindings.
  - The "double-counting" row: Z-M2.1 and C7-M3 make it a separate bug.
  - The "existing fixtures" row: the measurement at 374-376 already settles it.
* **Recommendation:** Add a `## Risks` section of at most four rows, listing only accepted residual risks. Leave the existing prose in place.
  1. Bounded-run late spans (F1).
  2. Cache-hit legitimate zero, including the `@runs` all-or-nothing effect (F2).
  3. Partial tool drift, including the forest-wide scope (C7-N5).
  4. Raw-selector absence steps staying vacuous (Non-Goal 80-84).

### F4. Guard CEL `tools`; drop the extended non-goal - Severity: Major
* **Prior IDs:** C7-M7, C6-N11 (second bullet), Z-M1, C7-M1
* **Affected Scope:** `12-14`, Non-Goal `86-88`, OQ3 `103-105`, Future Improvement `360-361`
* **Verdict:** adopt Z-M1 / C7-M7(a). Reject the C6-N11 second bullet.
* **Discrepancy:** C6-N11 extends the deferral, while Z-M1 removes it. They conflict. Guarding at the binding sites (`cel.go:149`, `aggregate_cel.go:200`) reuses the helper, fires only when an expression reads `tools` (`aggregate_cel.go:199`), adds no mechanism, and closes the safety case the spec names at 12-14.
* **Recommendation:** Guard both bindings. Delete Non-Goal 86-88, OQ3 and Future Improvement 360-361, and drop the matching risk row. Add one Behaviour-changes sentence: under `@runs` the guard is all-or-nothing, the same as tokens.

### F5. Stage 6 test-plumbing detail conflicts with deleting that plumbing - Severity: Major
* **Prior IDs:** C6-M2, C6-M3, C6-N6, C6-N7, C6-M5, Z-M3, C7-N2
* **Affected Scope:** Plan items 9-12; e2e reason match `527-529`
* **Verdict:** resolve Z-M3 first, then:
  - C6-M2, C6-N6: reject.
  - C6-M3: reject.
  - C6-N7: adopt narrower.
  - C6-M5: take option (b).
* **Discrepancy:** C6-M2 (span listing, span counts, stdout strings), C6-M3 (`Run*` wrappers) and C6-N6 all add detail to plan items 9-12. Z-M3 deletes those items in favour of the `checkout` target or hermetic `runInlineFeature`. Adopting both directions over-specifies plumbing that should not exist. C6-M5(a), a new zero-tool researchbot scenario plus a feature plus an e2e row, is scope creep in the same direction.
* **Recommendation:**
  - Take C6-M5(b): CUJ 3 is proven by the unit row in item 5 plus the existing green features. This agrees with C7-N2.
  - C6-N7 narrower: pin only the exact Then step text per meta feature. That is the only load-bearing part for 527-529.
  - If the researchbot variant survives against Z-M3, adopt C6-M3 only (name the four functions) and skip C6-M2's detail.

### F6. Rendered strings: pin only the guard text, and do not touch existing errors - Severity: Major
* **Prior IDs:** C7-M5, Z-N1 (optional strip), C6-M1, Z-N6, C6-N1
* **Affected Scope:** Goal `65`, `155-156`, item 3 `421-423`; `budgets.go:98,101`; `retries.go:35`
* **Verdict:** adopt narrower
* **Discrepancy:**
  - Stripping `budgets:` from the existing `tokenSum` errors changes the text for traces that are instrumented but carry a malformed value. That breaks spec 65 ("byte-identical") and 155-156 ("keep their order and wording").
  - Pinning "exact user-facing strings for every path" pins wrappers that sit outside the change (`cel: cel:`, `aggregate-cel: aggregate-cel: run %d (%s):`).
* **Recommendation:**
  - Make only the guard's own text a verbatim contract, and say the rendered message *contains* it.
  - Record the pre-existing doubled and mixed prefixes as out of scope in one line.
  - For retries, take Z-N1 / C6-M1 option 1: return the guard error without the `"retries: %w"` wrap. Reject C6-M1 option 2. Item 3 currently introduces the double prefix.

### F7. Verbatim metadata summary sentences - Severity: Nit
* **Prior IDs:** C6-N5, Z-N6
* **Affected Scope:** item 16 `535-540`
* **Verdict:** reject
* **Rationale:** The golden test (`steps_cmd_test.go`) compares regenerated output with the committed `docs/steps.md` from the same tree, so any wording is self-consistent and there is nothing to pin across implementers. Item 16 already specifies what each sentence must say. That is enough.

### F8. Positive-control step: pick one - Severity: Nit
* **Prior IDs:** C6-N4 vs C7-M9
* **Affected Scope:** CUJ 4 Then clause; `internal/steps/metadata.go:366-368`
* **Verdict:** adopt C7-M9, drop C6-N4's choice
* **Rationale:** The existing step `a span matching "gen_ai.operation.name=execute_tool" exists` catches a renamed operation without tying a safety test to an unrelated tool. Docs only:
  - Name the shape step as the default control and the order step as the stronger option.
  - Note that a control is wrong when calling zero tools is correct (CUJ 3).
  - Change only CUJ 4's Then clause.

### F9. Code-level wording and per-unit tables - Severity: Nit
* **Prior IDs:** C6-N3, C6-N9
* **Verdict:** adopt narrower
* **Rationale:**
  - C6-N3: keep the `%d` definition and drop "decide how the singular reads". That is code-level wording (standard section 3).
  - C6-N9: one line naming the three rehearsal units is enough: the tokenSum guard, the sequence call and the retries call. Skip the per-unit tables.

### F10. Key Decisions section - Severity: Nit
* **Prior IDs:** C7-N7, C7-M11, C7-M13
* **Verdict:** reject
* **Rationale:** D1-D3 are already stated:
  - "Lesson, not lint" is in Non-Goals and Alternative B.
  - "Fails, not warns" is in Alternative F, reworded per C7-M11.
  - "Minimal fix" is at 17-18 and in Alternative C.

  A Decisions section would state them a third time. `concepts_brief.md` is an untracked working note, and C7-M13 already handles the reference to it.

### F11. Vocabulary sweep - Severity: Nit
* **Prior IDs:** C7-M10, C6-N11 (first bullet)
* **Affected Scope:** `38-39`, `182`
* **Verdict:** adopt narrower
* **Rationale:** Define "uninstrumented trace" and "partial drift" once in The Problem, then replace "empty trace" at 38-39 and 182. Add one-line glosses only for `settle`/bounded and `witness`. "Vacuous pass" needs no definition.

## Safe to adopt as-is
- Z-M1 (see F4), Z-M2 / C6-M6 / C7-M3 (close the Open Questions), Z-M3 (reuse `checkout` or inline features, drop items 9-12).
- Z-N1 without the optional strip (F6). Z-N2 / C6-M7 (quote budgets.go:190). Z-N3 / C6-M4 / C7-M4 (Order in Goals, list the surfaces, `toolsInOrder` sentence, real Order message).
- Z-N4 / C6-N8 / C7-N3 (replace 236-239 with the measured result). Z-N5 (shrink Alternatives A and B, mark Phase 5 dropped). Z-N6 (error text is contract, the rest is illustrative).
- C6-N1, C6-N2, C6-N10 / C7-N1, C7-M6, C7-M11, C7-M12, C7-M13 (plain repo URL if no SHA), C7-N2, C7-N4, C7-N5.
- C7-N6 and C7-N8 to C7-N24: structural and style nits with no scope impact.
