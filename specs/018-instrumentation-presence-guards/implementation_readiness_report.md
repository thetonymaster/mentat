# Stage 9 re-audit: Implementation Readiness — spec 017

> **Historical report.** It reviews a 2026-12-21 revision, when the spec was
> numbered 017; its line numbers refer to that revision, which was not
> committed. The current version is [spec.md](spec.md). R6 no longer applies:
> `tokenSum` has no span loop now, and the spec checks for usage after
> `TokensInOut` instead.

*   **Target:** `specs/017-instrumentation-presence-guards/spec.md`, lines 416-690
    (Detailed Implementation Plan).
*   **Date:** 2026-12-21. Second and final pass (the one-re-audit cap is now used).
*   **Reviewers:** implementation readiness, codebase details, style. Run in
    parallel, fresh contexts.
*   **First pass:** `implementation_readiness_report_v1.md` (verdict then: Not
    ready, one Blocker B1, seven Majors).

## Verdict: Ready with changes

No Blocker. Every v1 Blocker and Major is resolved. The remaining Majors are
places where an engineer following the plan literally would hit a failed step
(compile, vet) or would have to pick something. None changes the design. Each
fix is one or two sentences in the spec.

| Reviewer | Verdict | Blocker | Major | Nit |
|---|---|---|---|---|
| Implementation readiness | Ready | 0 | 0 | 10 |
| Codebase details | Ready with changes | 0 | 4 | 11 |
| Style | (no verdict) | 0 | 11 | 25 |

The readiness reviewer graded the same issues lower than the codebase reviewer
(for example, the backtick compile error is its Nit 5 and the codebase
reviewer's Major 4). This report uses the higher grade where a step would fail.

## What I checked myself (orchestrator)

| Claim | Result | Evidence |
|---|---|---|
| `steps_cmd.go` table is a raw string using `@BT@` for backticks | Confirmed | `cmd/mentat/steps_cmd.go:78`, `:211-223` |
| `go generate ./...` also runs mockgen | Confirmed | `internal/core/core.go:3` |
| Repo labels suite-turning-red changes `**BREAKING …**` | Confirmed | `CHANGELOG.md:113` |
| `runsEngine(t, tr)` already exists and takes the trace | Confirmed | `internal/steps/steps_test.go:810` |
| `go vet` runs the `unreachable` analyzer by default | Confirmed | `go doc cmd/vet`, line 55 |
| The spec does not say whether the guard text is prefixed where it is created | Confirmed | spec lines 237-258 say wrapping prefixes are not contract; silent on origin |

## 🟡 Major — fix before handing to go-test-writer

| # | Spec lines | Problem | Fix |
|---|---|---|---|
| R1 | 609-614 | The new `tools` row text has literal backticks inside a raw string: compile error. Aggregate paragraph (`steps_cmd.go:218-223`) not addressed. | Give the exact line: `@BT@tools@BT@ … errors if no span carries @BT@gen_ai.operation.name@BT@`; same form for `tokens`. Say the aggregate paragraph is unchanged (or add a clause). |
| R2 | 649-665 | Helper mutation "return nil" as first statement makes the loop unreachable; rehearsal step 3 (`go vet`) fails, so a vet failure looks like a red. Call-site mutations say "delete the line" but each is a 3-line `if` block. | Helper: replace the whole body with `return nil`. Call sites: delete the whole `if err := requireGenAIOps(…) {…}` block. |
| R3 | 237-258, 476, 513 | Open decision: does the guard error carry `budgets: ` / `sequence: ` where it is created? Either passes the substring tests; it changes rendered output. | **Recommendation:** bare text at origin for both guards. The step layer already adds the comparator name (`steps.go:311`), so a prefix at origin prints `budgets: budgets: tokens not available…`. State: "`tokenSum` and `requireGenAIOps` return the guard text with no prefix; `sequence` and `retries` return it unwrapped." |
| R4 | 552-555 | Phase 5 asks for a new engine builder; `runsEngine(t, tr)` (`steps_test.go:810`) already does it and is used with `degradedTrace()` at `:1058`. Inline feature shows only the Then line. | "`eng := runsEngine(t, tr)`, then `runInlineFeature(eng, …)` with `Given the agent target "bot"` / `When I run scenario "x"` / `Then <row step>`." |
| R5 | 422-438 | Reproduction steps are out of order (the unchanged-code measurement is listed after the guards are applied) and Guard 1 is placed "at the sequence and retries sites". | Reorder: copy tree → scratch test on the HTTP-only trace, record → apply guards (Guard 1 in `tokenSum`) → `go test ./...` → rerun scratch test. |
| R6 | 475 | "Add the `seen` flag, set before parsing" does not say what sets it. | "Inside the span loop, set `seen = true` when a span carries a non-empty input or output token attribute, before parsing, so a malformed value still returns its parse error." |
| R7 | 494-539 | Phases 2-4 never say "run it and watch it fail"; only Phase 1 does. Phase 4 names no test functions; `TestCELTraceVars` cannot hold error rows (`cel_test.go:95-97` `t.Fatalf`). | End each red step with the `go test -run <Name>` line and which rows fail. Name `TestCELTokensGuard`, `TestCELToolsGuard` and aggregate equivalents, modelled on `TestCELCostAbsentHardError` (`cel_test.go:110`). |
| R8 | 647-669 | Mutation rehearsal sits after "After merge" though it gates the Phase 6 commit; "the unit's new rows fail" is unspecified; `git diff` scope is muddy with Phase 6 edits pending. | Move it before Phase 6 (or Phase 6 Check = "run the rehearsal, then `make ci`"). Add a "tests that must fail" column. Use `git diff -- <file>`. |
| R9 | 634-638 | Tracetest note: no exact text, no date, and "same change" to the HTML node is undefined. Other mentions missed (HTML `:385`, `:460`, `:466`; design doc `:467-468`). | Give the note text verbatim, pick remove vs relabel for the node, and list every mention or say only roadmap entries are annotated. |
| R10 | 482-489 | Aggregate row: the usage-carrying run must total under 100 or the expression is false, not passing. | Specify `tokenTrace(10, 5)`. Split the bullet as the style reviewer proposed. |
| R11 | 453-454 | Names "illustrative" but later steps and the rehearsal depend on them. | "Use these names; if you rename one, update every reference. Only the guard text must match exactly." |

## 🟢 Nits worth folding in (each under a minute)

1.  `go generate ./...` → `go generate ./cmd/mentat/` (no mockgen needed; drop the mocks-diff check).
2.  CHANGELOG: follow the `**BREAKING (assertions): …**` precedent (`CHANGELOG.md:113`) or say why 017 differs.
3.  `metadata.go:191` sentence contains `"…=execute_tool"` inside a double-quoted Go string: write `\"`.
4.  Phase 1 table: rows 1-4 call `tokenSum` directly (needs `wantTotal`); move the `TokensInOut` row to `TestTokensInOut` using the HTTP span. Name existing builders `tokenTrace`, `rawAttrTrace` (`budgets_test.go:17, :31`), `svcTrace` (`sequence_test.go:129`), `traceWithTools` (`aggregate_cel_test.go:15`).
5.  Coverage check: use `go test -cover ./internal/comparator/ ./internal/steps/` so each package's figure is visible.
6.  `size(answer) > 0` row: state the expected verdict (false, no error) or set `Answer`.
7.  `scenarios.go` ranges off by one: cite `EmitLateFlush` / `EmitSentinel` by name.
8.  Say `%d` is `len(t.Spans)`; say the CEL sites were checked by inspection, not probed.
9.  "pass" used both ways at 564-566; one name per guard ("tokens guard text", "tools guard text"); define "HTTP-only trace" once in the Phases intro.
10. Mock regen and rehearsal restore: say what to do on a non-empty diff; "Restore" → `git checkout -- <file>` then `git diff` empty.

The remaining style Nits (wording, voice, "on purpose", "the author adds") are
in the reviewers' raw output and do not affect execution.

## v1 findings status (merged from both re-audits)

| v1 | Status |
|---|---|
| B1 no phases / TDD order | RESOLVED (Phases 1-6, red → green → check → commit) |
| M1 token mutation does not compile | RESOLVED (`if false && !seen`); new vet issue is R2 |
| M2 bool-only tables | RESOLVED (`wantErrSub`, standalone tests) |
| M3 CEL `tokens` row not generated | RESOLVED; backtick hazard is R1 |
| M4 e2e fail wording / output rendering | RESOLVED (`run.go:313` pretty; `TestCustomComparatorParseError`) |
| M5 sentence per step | RESOLVED |
| M6 measurement comparator names | RESOLVED; step order is R5 |
| M7 rows without outcome | RESOLVED; aggregate value is R10 |
| N1, N2, N5, N8, N10 | PARTLY RESOLVED (Nits 1, 4, 7, 8 above) |
| N9 CHANGELOG BREAKING form | Declined without reason (Nit 2) |
| N16 standing-rule criterion | PARTLY RESOLVED (no criterion; standing rules live in CLAUDE.md) |
| N3, N4, N6, N7, N11-N15 | RESOLVED or obsolete |

## Not observed

*   The e2e lane (`go test -tags e2e ./e2e/`, needs `make harness-up`) has not
    been run with the guards applied. The "e2e stays green" claim rests on a
    grep of every gen_ai emitter and feature, done by two reviewers independently.
*   The CEL guard sites were not exercised in the probe; checked by inspection.
