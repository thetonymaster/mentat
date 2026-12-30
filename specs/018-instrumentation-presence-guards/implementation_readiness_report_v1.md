# Goldfish Review Report: Stage 9, Implementation Readiness

> **Historical report.** It reviews the first 593-line revision, archived as
> [design_draft.md](design_draft.md), and its line numbers refer to that file.
> The spec was then numbered 017. The current version is [spec.md](spec.md).

**Target:** `specs/017-instrumentation-presence-guards/spec.md` (`DetailedRange 367-593`; lines 1-366 read for context only)
**Reviewers:** `egm-implementation-readiness`, `egm-codebase-details` (implementation-readiness-standard); `egm-style` (its default technical-writing standard)
**Mode:** REVIEW. Each reviewer ran once.

## Readiness verdict: Not ready

**Why:** The cited code is accurate. Every file, line and symbol the plan names was checked against the repo and found correct, except the line-number offsets in N8. Three things still stop an engineer, or go-test-writer, from carrying out the plan without guessing:
- The plan is a flat file inventory with no red-to-green order (B1).
- The mutation rehearsal for the token guard does not compile (M1).
- The planned error-message assertions do not fit the existing test tables (M2).

All three take small edits. Once B1, M1 and M2 are fixed, the verdict becomes "Ready with changes".

**Counts:** 1 Blocker, 7 Major, 16 Nit.

**Deduplication:** Findings already raised in `zoom_out_report.md`, `comprehension_report.md`, `critic_report.md` and `intermediate_zoom_out_report.md` are left out. These include:
- the retries double prefix
- the `Run*` wrappers and scenario detail
- the `toolsInOrder` summary
- the CUJ 3 proof
- the `genai.Op` and N wording
- completeness mode
- the meta feature text
- rehearsal unit scope
- the rollback commit
- the CEL `tools` guard
- the Z-M3 alternative of using checkout or inline features

**Already verified (not findings):** `budgets.go:88-107`, `sequence.go:45-58`, `retries.go:27-36`, `cel.go:132-136`, `aggregate_cel.go:176-185`, `report/derive.go:87`, `steps.go:310-311`, `genai/keys.go:6`, `cmd/researchbot/main.go:31-56`, `steps_cmd_test.go:17-34`, `e2e/meta_test.go` (`TestBadScenariosAreCaught`, `t.Parallel`, `mentatBin`), the Makefile `ci`, `lint` and `harness-up` (which depends on `labs`) targets, `.golangci.yml`, `CHANGELOG.md ## [Unreleased]`, and `internal/comparator/EGM.md`. The guards read only `Evidence.Trace`, so no architecture invariant is violated.

---

## Blocker

### B1. The plan has no phases and no TDD order - Severity: Blocker
* **Reviewer Lens:** `egm-implementation-readiness`
* **Affected Scope:** Lines 389-589 (Target Files and Verification Plan)
* **Discrepancy Description:**
  - The plan lists files: implementation items 1-3 come before test items 4-8.
  - No item names the test to write first, what red looks like, or where the checkpoints are.
  - Docs, CHANGELOG and retrospective (items 16, 17, 19) belong to no phase.
  - Evidence:
    - CLAUDE.md:50-51 requires "red → green → refactor, one failing test at a time".
    - CLAUDE.md:107 routes behaviour changes to go-test-writer.
    - The standard's "Phasing & Checkpoints" section requires every phase to end buildable and testable.
* **Rationale & Recommendation:** Replace the flat list with ordered phases. Give each phase a failing test, a green check, a `go test` command and a commit decision:
  - **P1, token guard:** item 4 row "no usage → error naming both keys" (red), then item 1 (green). Add the item 7 and 8 token rows, and say that they pass with no further code change.
  - **P2, `sequence` guard:** item 5 rows, then item 2.
  - **P3, `retries` guard:** item 6 rows, then item 3.
  - **P4, L3 (items 9-15):** if this phase is written first, its e2e rows are red against the unguarded tree, which is the valid red. State which order the plan uses.
  - **P5, docs:** item 16 with regeneration, and items 17-18, in one commit.
  - **P6:** item 19.

## Major

### M1. The token-guard mutation rehearsal does not compile - Severity: Major
* **Reviewer Lens:** `egm-implementation-readiness`, `egm-codebase-details`, `egm-style`
* **Affected Scope:** Lines 394-402 (item 1) and 579-583 (rehearsal steps)
* **Discrepancy Description:**
  - Item 1 adds a local `seen` that is assigned in the loop and read only by the final `if !seen`.
  - If you comment out that check, `seen` is assigned but never read. Go rejects this with "declared and not used", so step 2 ("confirm the tree still builds") fails.
  - CLAUDE.md "Proving a guard" warns that a build failure and a real red look the same. It also requires confirming that the edit landed, and the plan leaves that step out.
* **Rationale & Recommendation:** Give the exact mutation for each unit:
  - **`tokenSum`:** change `if !seen {` to `if false && !seen {`.
  - **`sequence` and `retries`:** delete one `requireGenAIOps` call line at a time, so the helper keeps a caller and `golangci-lint unused` stays quiet.

  Then rewrite the steps as:
  1. Apply the mutation.
  2. Run `git diff` and confirm it shows only the one-line change.
  3. Run `go build ./... && go vet ./internal/comparator/`.
  4. Run the tests and confirm the new rows fail.
  5. Restore the guard.

### M2. The existing test tables cannot assert the planned error messages - Severity: Major
* **Reviewer Lens:** `egm-codebase-details`, `egm-implementation-readiness`
* **Affected Scope:** Lines 425-447 (items 4-5) and the item 6 rows
* **Discrepancy Description:**
  - `TestBudgetsCompare` (`internal/comparator/budgets_test.go:242-249`), `TestSequenceCompare` (`sequence_test.go:42-49`) and `TestRetriesCompare` (`retries_test.go:20-27`) record errors only as `wantErr bool`.
  - The plan asks for "the error contains both keys", "still returns the parse error, not the new error" and "errors with the new message". A bool cannot tell these errors apart.
  - Other placement gaps:
    - The service-mode row belongs in `TestSequenceServiceKind` (`sequence_test.go:222`).
    - No row uses `Kind: "tool"`, although line 414 guards both `""` and `"tool"`.
* **Rationale & Recommendation:**
  - Choose one approach and write it into the plan:
    - add a `wantErrSub string` column to the three tables, following `tracelab/researchbot/scenarios_failure_test.go:69`; or
    - write standalone tests modelled on `TestBudgetsMalformedOnlyCostIsInvalidNotUnavailable` (`budgets_test.go:224-240`), which already pins "invalid" versus "not available" for the cost guard.
  - Name the target test function for every row.
  - Add one `Kind: "tool"` Forbidden row.

### M3. The CEL `tokens` reference row is not generated from `metadata.go`, so it will go stale - Severity: Major
* **Reviewer Lens:** `egm-codebase-details`
* **Affected Scope:** Lines 531-544 (item 16)
* **Discrepancy Description:**
  - Item 16 calls `internal/steps/metadata.go` the single source for the reference.
  - The CEL variable table row `| tokens | int | total tokens across the trace |` is hard-coded at `cmd/mentat/steps_cmd.go:211` and rendered into `docs/steps.md:465`.
  - After 017, CEL `tokens` and aggregate `r.tokens` error on a trace with no usage. The reference will not say so, and the golden test will still pass.
* **Rationale & Recommendation:**
  - Add `cmd/mentat/steps_cmd.go` to Target Files.
  - Amend line 211 to say the variable errors when no span carries `gen_ai.usage.input_tokens` or `gen_ai.usage.output_tokens`. Consider fixing the neighbouring `cost` row at :212 as well, since it also omits its own error.
  - Regenerate the reference.

### M4. "The two new meta rows fail" can be read as a red e2e test - Severity: Major
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** Lines 584-586
* **Discrepancy Description:** In `TestBadScenariosAreCaught` a row passes when its bad scenario fails. The sentence reads both ways.
* **Rationale & Recommendation:** Rewrite as: "In `TestBadScenariosAreCaught`, both new rows pass: `mentat run` exits non-zero on `no_usage_bad.feature` and `no_genai_bad.feature`, and each run's output contains the row's reason string. Every existing e2e test passes."
  - Unverified by any reviewer: whether console output for a comparator error contains the bare guard text that the reason substrings at lines 528-529 rely on. Trace the reporter's error rendering before committing to those substrings.

### M5. Item 16 does not say which sentence goes on which step - Severity: Major
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** Lines 535-538
* **Discrepancy Description:** "each gain one sentence: ... no gen_ai operations, or no token usage" reads as one either-or sentence added to all three summaries.
* **Rationale & Recommendation:** Split it by step:
  - `toolNeverCalled` and `toolCalledAtMost` gain: "errors when no span carries `gen_ai.operation.name`".
  - `tokensUnder` gains: "errors when no span carries `gen_ai.usage.input_tokens` or `gen_ai.usage.output_tokens`".

  Cite the `summary:` lines, not the `handler:` lines (see N8).

### M6. The measurement uses comparator names that do not exist - Severity: Major
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** Lines 379-382
* **Discrepancy Description:**
  - "Tokens, never-called and at-most comparators" are step phrases. The comparators are `budgets`, `sequence` and `retries`.
  - "Service mode was unchanged in both runs" does not say what stayed the same, or which two runs are meant.
* **Rationale & Recommendation:** Rewrite as: "On unchanged code, `budgets` (token limit), `sequence` (Forbidden, tool mode) and `retries` each returned `pass=true`; with the guards, each returned an error. `sequence` in service mode returned the same verdict and reason with and without the guards."

### M7. Several test rows give no expected result - Severity: Major
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** Lines 446-447, 463-464, 475-476
* **Discrepancy Description:** "Unchanged" and "unaffected" are not outcomes a test can assert.
* **Rationale & Recommendation:** State each outcome:
  - **Service-mode row:** "returns the same verdict and reason as before 017, with no error".
  - **CEL row:** "`size(output) > 0` evaluates without error".
  - **Aggregate row:** "with `Evidence.Failed` set, no binding error, because `record` returns before binding (`aggregate_cel.go:176-178`)".

## Nit

### N1. Item 4 misdescribes `budgets_test.go`, and one planned row already exists - Severity: Nit
* **Reviewer Lens:** `egm-codebase-details`, `egm-implementation-readiness`
* **Affected Scope:** Lines 427-435
* **Discrepancy Description:**
  - `TestBudgetsCompare` and `TestTokensInOut` (`budgets_test.go:188-222, 242-409`) do not call `t.Parallel()`, and `TestBudgetsCompare` keeps `tt := tt` (:395).
  - The row "`TokensInOut` returns `(0,0,nil)` with no usage" already exists as "empty trace is zero" (:204).
* **Rationale & Recommendation:**
  - Drop that row, or change it to an HTTP-only span row.
  - Correct the `t.Parallel()` claim, or say the new tests add it.
  - Reuse the existing helpers `tokenTrace(0, 0)` (:17) and `rawAttrTrace(genai.InTokens, "100")` (:31).

### N2. Items 5-7 miss existing test helpers and precedent tests - Severity: Nit
* **Reviewer Lens:** `egm-codebase-details`
* **Affected Scope:** Lines 437-467
* **Discrepancy Description:**
  - `svcTrace(names...)` (`sequence_test.go:129`) already builds HTTP SERVER spans with `service.name` and no `gen_ai.*`.
  - `TestCELTraceVars` (`cel_test.go:64-106`) calls `t.Fatalf` on any Compare error, so the new error rows cannot go into it.
  - `TestCELCostAbsentHardError` (`cel_test.go:108-122`) is the precedent for that kind of row.
* **Rationale & Recommendation:**
  - Name `svcTrace` as the builder for HTTP-only traces.
  - Name one new helper for the `invoke_agent` + `chat` trace with zero `execute_tool` spans.
  - Make the CEL rows standalone tests modelled on `TestCELCostAbsentHardError`.

### N3. No direct test keeps `ToolSequence` lenient, and the name is never introduced - Severity: Nit
* **Reviewer Lens:** `egm-implementation-readiness`, `egm-style`
* **Affected Scope:** Lines 416, 465-467
* **Discrepancy Description:**
  - The only pin is the CEL `tools` row, and the intermediate report's F4 proposes flipping that row.
  - `TestToolSequence_Exported` (`sequence_test.go:182-199`) has no row for a trace with no tools.
  - The plan never explains how the exported `ToolSequence` differs from `toolSequence`.
* **Rationale & Recommendation:**
  - Add a `TestToolSequence_Exported` row: an HTTP-only trace returns an empty result and `nil` error.
  - Write "its exported wrapper `ToolSequence`, used by the reporter (`report/derive.go:87`)".

### N4. The new researchbot runners have no failure-path tests (if items 9-11 survive Z-M3) - Severity: Nit
* **Reviewer Lens:** `egm-implementation-readiness`
* **Affected Scope:** Lines 478-502
* **Discrepancy Description:**
  - `TestScenarioRunnersPropagateFailures` (`scenarios_failure_test.go:30-117`) pins the build, flush and shutdown error exits of every runner.
  - Its doc comment calls a quietly failing runner "the worst possible outcome".
  - Item 10 adds tests only to `scenarios_test.go`.
* **Rationale & Recommendation:** Add item 10b: rows in `scenarios_failure_test.go` for the new runners. Keep them serial, because the existing rows use `t.Setenv`.

### N5. `go generate ./...` also runs mockgen - Severity: Nit
* **Reviewer Lens:** `egm-implementation-readiness`, `egm-codebase-details`
* **Affected Scope:** Line 541
* **Discrepancy Description:** `internal/core/core.go:3` has a mockgen directive. Running it needs mockgen v0.6.0 and can rewrite `internal/core/mocks/mock_core.go`. The steps directive is at `cmd/mentat/steps_cmd.go:3`.
* **Rationale & Recommendation:** Use `go generate ./cmd/mentat/` and state that no other generated file should change.

### N6. The `mentat.yaml` entries leave out `adapter`, and no hermetic check is named - Severity: Nit
* **Reviewer Lens:** `egm-implementation-readiness`
* **Affected Scope:** Lines 504-509, 570-576
* **Discrepancy Description:**
  - Every existing target declares `adapter: shell` (`mentat.yaml:6, 26, 39`).
  - `TestLoadRepoMentatYAML` (`internal/config/config_test.go:1188-1200`) strict-decodes the repo config.
* **Rationale & Recommendation:**
  - Give the literal YAML for both targets, including `adapter: shell`.
  - Add `go test ./internal/config/ -run TestLoadRepoMentatYAML` to the unit-test step.

### N7. The coverage step names a skill instead of a command - Severity: Nit
* **Reviewer Lens:** `egm-implementation-readiness`, `egm-style`
* **Affected Scope:** Lines 577-578
* **Discrepancy Description:** `/coverage` is a Claude skill, not a shell command. Also, a tool reports coverage; it does not "keep" packages at 80%.
* **Rationale & Recommendation:** Write: "Run `go test ./internal/comparator/ ./tracelab/researchbot/ -coverprofile=cover.out && go tool cover -func=cover.out`; each package reports 80% or more."

### N8. Line citations point at handler lines and cut code blocks - Severity: Nit
* **Reviewer Lens:** `egm-codebase-details`
* **Affected Scope:** Lines 384-386, 535-537
* **Discrepancy Description:**
  - `metadata.go:193, 200, 223` are the `handler:` lines. I checked: the `summary:` fields are at :191, :198 and :222.
  - `scenarios.go:86-117` and `:225-245` each start one line inside the root span and end before the block closes.
* **Rationale & Recommendation:** Cite `metadata.go:191, 198, 222` and `scenarios.go:85-121, 224-246`, or cite the function names (`EmitLateFlush`, `EmitSentinel`) instead of line numbers.

### N9. The CHANGELOG section and breaking-change form are unspecified - Severity: Nit
* **Reviewer Lens:** `egm-codebase-details`
* **Affected Scope:** Lines 546-553
* **Discrepancy Description:**
  - `## [Unreleased]` has several `### Changed` blocks (`CHANGELOG.md:103, 295, 357`).
  - The precedent for a change that turns green suites red uses a `**BREAKING (authoring): …**` lead and "A suite that passed before may now fail." (:113-135).
* **Rationale & Recommendation:** Say "add to the first `### Changed` block (:103)" and lead the entry with `**BREAKING (assertions): …**`.

### N10. The pre-change measurement cannot be reproduced - Severity: Nit
* **Reviewer Lens:** `egm-codebase-details`, `egm-style`
* **Affected Scope:** Lines 369-376
* **Discrepancy Description:**
  - "24 packages passed" could not be verified read-only.
  - A spot-check of the riskiest tests found nothing that would turn red.
  - The text is passive, uses "session scratchpad" and "throwaway", and names no commit.
* **Rationale & Recommendation:** Write: "The author applied both guards to a scratch copy at commit `20e38bf`…", and record the package list or a diff hash.

### N11. "None covers it" is ambiguous - Severity: Nit
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** Lines 375-376
* **Rationale & Recommendation:** Write: "No existing test failed with the guards applied, so none relies on the vacuous pass. No existing test runs a guarded comparator on a trace without the guarded attributes."

### N12. "Both operation names" and "service steps" are unclear - Severity: Nit
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** Lines 383-387
* **Rationale & Recommendation:** Write: "emits `gen_ai.operation.name` and `gen_ai.usage.*`". Replace "service steps" with "only service-mode `sequence` steps". Give the full path `tracelab/researchbot/scenarios.go`.

### N13. Item 1 mixes voice, and "the doc comment" and "the new rule" have no referent - Severity: Nit
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** Lines 394-402
* **Rationale & Recommendation:**
  - Write: "`tokenSum` sets `seen` before parsing, so a malformed value returns the existing parse error."
  - Write: "Update the `tokenSum` doc comment: it errors when no span carries either token attribute; a present `"0"` counts as seen."

### N14. Undefined "HTTP-only trace", and row phrasing is inconsistent in items 4-5 - Severity: Nit
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** Lines 428-447, 453, 465
* **Rationale & Recommendation:**
  - Define "HTTP-only trace" once: spans with HTTP attributes and no `gen_ai.*` attributes.
  - Write every row as input → expected, with explicit attribute values.
  - Word every error row the same way, for example "returns the `tool calls not observable` error".

### N15. Item 10 reuses "guards" and "fixture" in new senses - Severity: Nit
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** Lines 495-496
* **Rationale & Recommendation:** Write: "This test fails if a later change adds the stripped attributes back to either emitter."

### N16. Item 19 has no actor or criterion, and other wording drifts - Severity: Nit
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** Lines 521, 563-568, and the "e2e" spellings at 383, 525 and 584
* **Discrepancy Description:**
  - **Item 19:**
    - "Lands" is jargon.
    - "The probe measurement" does not match the heading "Pre-change measurement".
    - "The Tracetest lesson" is undefined.
    - "If one is learned" gives no test for adding a standing rule.
    - CLAUDE.md, not `feature-history.md`, holds the standing rules.
  - **Other drift:**
    - Line 521 uses `delete_record`, but the spec elsewhere uses `delete_db`. `delete_record` is the existing example at `metadata.go:192`, so pick one name on purpose.
    - "e2e" is spelled inconsistently.
* **Rationale & Recommendation:**
  - Rewrite item 19 as: "(After the 017 PR merges) add a 017 retrospective with the Pre-change measurement, the e2e meta-row result, and the lesson that an assertion must error when the attributes it reads are absent. If the implementation finds a constraint later features must follow, add it to CLAUDE.md under 'Standing rules from shipped features'."
  - Use lowercase "e2e" throughout.
