Status: resolved (2026-12-21: auto accept; 26 fixes applied, 0 contested, 0 left open; Stage 9 re-audit cap reached)

# Goldfish Annotated Review Report (re-audit)

*   **Target:** `specs/017-http-chains/spec.md`, lines 858–1525, plus the §2,
    §4, §5 and §7 text those lines depend on.
*   **Source:** [implementation_readiness_report.md](./implementation_readiness_report.md)
    (S1–S12 and Nits 1–14).
*   **Suggestions:** 26 items, every one a PROPOSE FIX; 0 are contested.

Before proposing any fix, I read the code it depends on in this context:

*   `steps.go:274, 283, 295, 618, 625, 709`;
*   `engine.go:33-45, 405-432, 461`;
*   `build.go:136-141`;
*   `validate.go:108-132`;
*   `core.go:297-311`;
*   `config.go:194-197`;
*   `correlate.go:329`.

The last round's three regressions came from fixes written without that
check.

## Prioritized Findings & AI Suggestions

Each S-item's proposed edit is the **Fix** line of the same item in
`implementation_readiness_report.md`, applied where that item says. The
changes and additions this check produced are listed below.

### [S1] [`implementation-readiness`, `codebase-details`] - Severity: High
*   **Affected Scope:** item 9 and §4 "Lazy trace fetch".
*   **AI Suggestion:** PROPOSE FIX, as written.
*   **Proposed Edit:** there are exactly four `checkExp` call sites today:
    `:274`, `:283`, `:709` and the definition at `:295`.
    *   The `the run satisfies` handlers (`runSatisfies` and
        `runSatisfiesDoc`, `:617-626`) stop calling `w.check`. They call
        `w.checkExp("cel", exp, false, needs)` directly.

### [S2] [`implementation-readiness`, `codebase-details`] - Severity: High
*   **Affected Scope:** item 20, Harness.
*   **AI Suggestion:** PROPOSE FIX, as written.

### [S3] [`implementation-readiness`, `codebase-details`] - Severity: High
*   **Affected Scope:** item 20, Harness.
*   **AI Suggestion:** PROPOSE FIX, as written.

### [S4] [`implementation-readiness`, `codebase-details`] - Severity: Medium
*   **Affected Scope:** item 1.
*   **AI Suggestion:** PROPOSE FIX, as written.
*   **Proposed Edit:** `driveOnce` calls the helper with
    `phase = "drive"`, and `Session.Call` calls it with `phase = "call"`.
    *   `budgetTimeout` already takes the phase as a parameter
        (`engine.go:461`).
    *   When `budgetTimeout` returns nil, the helper builds the fallback
        `engine: <phase> %q: %w`.

### [S5]–[S10] [`implementation-readiness`, `codebase-details`] - Severity: Medium
*   **AI Suggestion:** PROPOSE FIX, as written.

### [S11] [`implementation-readiness`, `codebase-details`] - Severity: Medium
*   **AI Suggestion:** PROPOSE FIX, as written.

### [S12] [`implementation-readiness`, `codebase-details`] - Severity: Medium
*   **Affected Scope:** item 14.
*   **AI Suggestion:** PROPOSE FIX, with one change.
*   **Proposed Edit:**
    *   **`validate.go`.** Declare `var modes map[string]engine.TargetMode`
        before the if/else chain (`validate.go:108`). Set
        `modes = engine.TargetModes(cfg)` in the final `else` branch, next to
        the `known` loop (`:118-120`), because `cfg` is in scope there.
    *   **`run.go`.** It uses `eng.TargetModes()`.

### [Nit 6] [`implementation-readiness`] - Severity: Low
*   **AI Suggestion:** PROPOSE FIX, changed: drop the new field instead of
    adding one.
*   **Justification:** `Engine` already keeps `cfg` (`engine.go:35`), so
    `Engine.TargetModes()` can return `TargetModes(e.cfg)` with no new field
    and no change to `build.go`.

### [Nits 1–5, 7–14] [all three reviewers] - Severity: Low
*   **AI Suggestion:** PROPOSE FIX, as written in the readiness report.
