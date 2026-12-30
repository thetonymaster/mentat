# Stage 9: Implementation Readiness, revision 2

*   **Target:** `specs/017-http-chains/spec.md`, lines 815–1349 (the
    Detailed Implementation Plan).
*   **Reviewers:** `egm-implementation-readiness`, `egm-codebase-details` and
    `egm-style`, each run in its own fresh context. Lines 1–814 were given to
    them for reference only.
*   **Goldfish context:** `correlate.go`, `precheck.go`, `core.go` and
    `concepts_brief.md`, plus every file the spec cites.
*   **Date:** 2026-12-21.
*   **Previous round:** `implementation_readiness_report.r1.md`.

## Verdict

**Not ready.** Deduplicated, the three reviewers found:

| Severity | Count |
|---|---|
| 🔴 Blocker | 4 |
| 🟡 Major | 14 |
| 🟢 Nit | 16 |

The line citations mostly hold. The two code reviewers confirmed about 30
cited lines, the stepargs counts (9/2/29, then 10/2/32, then 10/2/34) and the
`(HTTP)[03]` ordinal.

The failures fall into two groups:

*   **The L3 test harness and its mocks.** As specified, they cannot be built,
    or the mutation proofs would pass whatever the code does.
*   **Rules for how the parts connect.** Slices 2 and 3 split the CEL work in a
    way that leaves slice 2 broken. Several points where the pieces meet have
    no stated rule: the shared slot helper, the pre-check inputs, and poll
    bookkeeping.

The parent context checked four claims against the code:

*   `Engine` has no method that lists its targets;
*   `Program.Eval` returns only `(bool, error)` (`internal/cel/cel.go:132`);
*   the tests in `internal/steps` are `package steps`;
*   `stepPatternsFor` exists (`phrase.go:581`).

All four hold.

## 🔴 Blockers

**R1. Slice 2 needs CEL methods that only arrive in slice 3.** Lines 992–998,
1073–1081 and 1109–1115.
*   File 10 (slice 2) defines `ChainCEL` with three methods:
    `CompileCapture`, `CompilePoll` and `NeedsTrace`. File 15 (also slice 2)
    adds only `NeedsTrace`.
*   `NewCEL` returns `core.Comparator`. Both call sites (`sc.Before` and
    `SuiteCheck.Feature`) would therefore type-assert the cel comparator to
    `ChainCEL`, and that assertion fails in slice 2.
*   **Fix:** split the interface so slice 2 needs only `NeedsTrace`, or move
    `CompileCapture` and `CompilePoll` into file 15. Then name how `ChainCEL`
    is obtained: `Comparator("cel")` plus an interface assertion, as
    `precheck.go:281-293` already does. Say what happens when the assertion
    fails.
*   Raised by: readiness B1.

**R2. The L3 test file cannot use `mentat.Run`.** Line 1170, plus the clock
at line 1140.
*   `internal/steps` tests are `package steps`, and the root package imports
    `internal/steps` (`run.go:531`), so importing `mentat` from them is an
    import cycle.
*   An external `steps_test` package could import `mentat`, but it could not
    reach the injectable clock.
*   The world is built inside the `InitializerWithBudget` closure
    (`steps.go:110`), so no test can supply a fake clock.
*   **Fix:**
    *   drive the scenarios with `engine.Build` plus `runOneScenario`
        (`norun_test.go:50-73`);
    *   add an unexported initializer option that sets `w.now` and `w.sleep`;
    *   define where their defaults are applied.
*   Raised by: readiness M4 and codebase B1.

**R3. Guards (a) and (g) cannot fail with a gomock `Correlator`.** Lines 1176
and 1182.
*   The driver builds baggage from `spec.Tags["test.run.id"]` (`http.go:64`).
    A mocked `Inject(...).Return(id)` sets no tags, so no request ever carries
    the id, whether or not `Untraced` is dropped.
*   With `Resolve` mocked, the `TraceStore` is never consulted. That leaves
    the "store returns spans per run id" design for guard (a) with nothing to
    run on.
*   **Fix:** one of:
    *   the real `correlate.New` over a gomock or in-memory store; or
    *   `DoAndReturn` mocks for `Inject` and `Resolve`. `Inject` must set
        `spec.Tags` and return a new id on each call; `Resolve` must map run
        ids to spans.

    State which, and write down the mock behaviour.
*   Raised by: readiness M4 and codebase B2.

**R4. The `ship_unpaid` row in `verify.sh` depends on timing.** Lines 1224–1238
and 1284–1292.
*   Under `ship_unpaid`, shipping and payment both react to the reservation.
    The read model keeps whichever write lands last (`api.go:94-103`), and
    `orders.feature:17-18` already notes that they race.
*   When `shipped` lands first:
    *   the poll stops on `shipped`;
    *   `json-contains {"status": "cancelled"}` fails first;
    *   its message holds the words `cancelled` and `shipped`, not `shipping`,
        so `verify.sh` prints WRONG.

    This contradicts G7 and CUJ 4.
*   **Fix:** in `@chain_declined`, put `the service "shipping" is never called`
    before the `json-contains` step. That causal check is the one meant to
    fail, and it fails under either order.
*   Raised by: readiness M9 and codebase B3.

## 🟡 Majors

**R5. The shared helper in file 1 gives each chain call a fresh budget.** Lines
845–849.
*   `acquire(ctx, target, budget)` copies `driveOnce`'s
    `context.WithTimeout` (`engine.go:400-405`). §2 needs one session deadline
    applied with `WithDeadline`.
*   **Fix:** a slot-only helper whose caller builds the context, for example
    `acquireSlot(ctx, target) (release func(), err error)`. State who builds
    the `budgetTimeout` error and who releases the slot on each path.
*   Raised by: readiness M1 and codebase M1.

**R6. Session tests cannot register a gomock driver under `http`.** Lines
906–908.
*   `http` is a built-in, extras are checked for collisions (`build.go:75-88`,
    `:250`), and `BeginSession` refuses every other adapter.
*   **Fix:** choose one:
    *   build `&Engine{...}` directly with a test registry (precedent:
        `engine_test.go:188`); or
    *   use the real http driver against `httptest`, keeping gomock for
        `Correlator` and `TraceStore` only.
*   Raised by: readiness M2 and codebase M8.

**R7. The pre-check's inputs have no construction rules.** Lines 985–986,
992–994 and 1063–1068.
*   **The target map.** The engine has no method that lists target names, so
    `sc.Before` cannot build `map[string]TargetMode` from `eng.TargetMode`
    alone. Decide whether the map holds every configured target or only the
    ones a scenario names in a target step.
*   **The pattern set.** Name where `sc.Before` gets its `StepPatterns`
    (`stepPatternsFor`, `phrase.go:581`).
*   **The `steps.TargetMode` type.** It rests on a false premise: `steps`
    already imports `engine` (`precheck.go:12`). Reuse `engine.TargetMode`,
    renaming its field `BaseURL bool` to `HasBaseURL`.
*   **The `Strict` flag.** Name the config field it comes from in `run.go` and
    `validate.go`.
*   **The runtime error prefix.** Name it, for example `scenario-init: `.
*   Raised by: readiness M3, codebase M2 and M3, and style M4.

**R8. Slices 2 and 3 disagree on when `undefined-var` lands.** Lines 999–1001
and 1069–1071.
*   File 14 (slice 2) adds a `seedDefectCorpus` case for `undefined-var`,
    while file 10 defers that class to slice 3. Also, `seedDefectCorpus` has
    no rows: it is one fixed feature plus a config with a single shell target
    (`validate_test.go:47-98`).
*   **Fix:** split `undefined-var` by where the variable appears. Paths,
    headers and bodies land in slice 2; capture and poll expressions land in
    slice 3. Then list the four edits to `validate_test.go`:
    *   a chain scenario;
    *   a `base_url` target;
    *   the class list at `:133`;
    *   `wantLines` at `:145-154`.
*   Raised by: codebase M4 and style M2.

**R9. The CEL value mode has no way to evaluate a value, and its cache can
collide.** Lines 1105–1115.
*   `Program.Eval` returns only a bool (`cel.go:132-141`). Name the method
    that returns a value, for example `EvalValue(vars) (any, error)`, or a
    separate `ValueProgram` type.
*   `celComparator.programs` is keyed by expression text alone. A capture and
    a `the run satisfies` step with the same text, such as `body.ok`, would
    share one entry.
*   **Fix:** use a separate cache, or put the mode in the key.
*   Raised by: readiness M8 and codebase M5.

**R10. The 2^53 bound silently loses precision.** Spec lines 538–543, plan
lines 1117–1118.
*   `parseBody` decodes JSON numbers to float64, so the id
    `9007199254740993` decodes to exactly 2^53. That passes "at most 2^53" and
    is stored as the wrong id.
*   **Fix:**
    *   make the bound strictly less than 2^53;
    *   replace the test `2^53 + 1.0`, which is not valid CEL (CEL has no
        `^` operator), with a body fixture value.
*   Raised by: codebase M6.

**R11. `checkOutput` must keep what `checkExp` does.** Lines 976–979.
*   `checkExp` records judge spend and qualifiers, and enforces the `@runs`
    and "no run driven" guards (`steps.go:295-317`).
*   `the result means` is output-only and uses the judge. A separate path
    would drop these silently and break G5 for scenarios that are not chains.
*   **Fix:** implement `checkOutput` as `checkExp` with the trace fetch
    suppressed, for example through a parameter.
*   Raised by: codebase M7.

**R12. `the runs satisfy` skips the lazy fetch.** Lines 980–984.
*   `checkRuns` (`steps.go:639-655`) aggregates `w.evs` directly and never
    goes through `checkExp`.
*   **Fix:** call `ensureTrace` in `checkRuns` when `w.sess != nil`, and
    classify both `runs` rows as reading the trace for `drive-after-trace`.
*   Raised by: readiness M7.

**R13. Poll and call bookkeeping is left open.** Lines 961–967 and 1139–1142.
*   **Questions to settle:**
    *   whether a poll goes through `doCall`;
    *   whether `w.calls` counts attempts or whole polls;
    *   which `#k` the timeout message uses;
    *   when `w.calls` is incremented relative to the status check;
    *   whether a failed send, an immediate poll failure or a failed
        `BeginSession` sets `w.ev` and `w.evs`, and with which `FailureKind`.
*   **Fix:** a table: outcome → `calls` → `#k` → evidence.
*   Raised by: readiness M6 and codebase M9.

**R14. The effect-probe changes leave three things unspecified.** Lines
1005–1020.
*   **Target.** Chain rows must start with `w.target = "api"`, and "setup"
    must be defined relative to that starting value.
*   **Server body.** The probe server returns an empty 200 body, so
    `body.status` fails to evaluate. Name the body, for example
    `{"status":"shipped"}`, so the poll ends on its first attempt.
*   **Clock.** A probe-built world has a nil clock; it needs the defaults
    from R2.

Separately, "Drive row" in slice 2 covers the poll row, which only exists in
slice 3.

*   Raised by: readiness M5, codebase N7 and style M3.

**R15. Header precedence depends on map order when only the case differs.**
Line 915.
*   Only the request headers are canonicalized. With a target key
    `content-type` and a request key `Content-Type`, both reach
    `req.Header.Set` in random order.
*   **Fix:** canonicalize the cloned target keys too, and add a test row with
    mixed case.
*   Raised by: readiness M10.

**R16. Session and URL-join errors have no text.** Lines 902–905 and 922–923.
*   "A named error" is not enough: list the sentinel or format string for each
    of these:
    *   unknown target;
    *   wrong adapter;
    *   no `base_url`;
    *   strict mode;
    *   no leading `/`;
    *   `://` in the path;
    *   `#` in the path.
*   The config rule for `base_url` on an adapter other than http also cannot
    sit inside the http branch (`config.go:311-322`). State which error wins
    when several apply.
*   Raised by: readiness M11, codebase N6 and style N5.

**R17. When the mutation proof runs is unclear.** Line 829.
*   Guards are added in slices 1–3, but the guard table is in slice 4.
*   **Fix:** run the proof in the slice that adds the guard's code, and again
    in slice 4 against the L3 test. Add CLAUDE.md's "confirm the edit landed"
    step.
*   Raised by: style M6 and codebase N9.

**R18. The L3 table's columns do not fit rows (a) and (g).** Lines 1169–1182.
*   Those two rows expect a pass, not a failure message.
*   **Fix:** rename the columns "Scenario", "Expected result (unmutated)" and
    "Mutation that must make the test fail".
*   Raised by: style M1.

## 🟢 Nits

1.  **Wrong citations at line 876.** `config_test.go:953` and `:979` pin
    `http.method is required`. Only `:941`, `:966` and `resolve_test.go:626`
    change. (Readiness N1, codebase N1.)
2.  **Golden update mechanism, line 884.** The golden is updated with the
    environment variable `MENTAT_UPDATE_GOLDEN=1`, not a flag. (Codebase N2.)
3.  **Line drift.**
    *   the alias is at `mentat.go:233`;
    *   the probe test spans `norun_test.go:246-292`;
    *   `precompileScenario` is at `steps.go:827-832`;
    *   `Feature` spans `suite.go:111-140`.

    (Codebase N3–N5.)
4.  **Stepargs counts, lines 1026–1029.** The stated counts are correct, so
    drop "recount". Also update the `stepargs.go:131` comment. (Readiness N2,
    style M7, codebase N9.)
5.  **Line 1123.** `tools` is rejected by the trace-variable rule anyway. Use
    `[1, 2]` to test the list-type rule. (Codebase N8.)
6.  **No routing test.** Nothing checks that the rows marked `outputOnly` are
    exactly the ones routed through `checkOutput`. (Readiness N3.)
7.  **`suite FEATURE [flags]`.** It needs a `shift` before `"$@"`. Also give
    the label of the second healthy check. (Readiness N4.)
8.  **G5 baseline.** Say which lines are expected to differ. (Readiness N4.)
9.  **Line 975.** "Reset in `sc.Before`" is redundant, because a new world is
    built for each scenario. (Readiness N4.)
10. **Item 15 heading.** It names `internal/cel/cel.go`, which item 15 does
    not change. (Style M8.)
11. **Numbering.** Plan entries are called "file N", but several cover more
    than one file. Call them "items", and define "§N" once. (Style M5.)
12. **Agent names.** Spell out the agent names and the CLAUDE.md section
    names. (Style N6.)
13. **Vague verdict lines.** "Correctly", "any other diff means a mistake",
    "review line by line" and "record the first measured reasons" each need
    an outcome that can be checked. (Style N1, N3, N8, N9.)
14. **Mixed-case reserved headers.** The test uses them, but the reason
    (proving case-insensitive matching) is not stated. (Style N2.)
15. **CHANGELOG wording.** Line 896 and line 1329 use different verbs for the
    same task. (Style N4.)
16. **Status and leftovers.**
    *   use "Implemented", not "Approved", when slice 4 lands;
    *   reword "what surprised us";
    *   remove the duplicate test rule in the Verification Plan;
    *   drop "*Drafted with EGM*".

    (Style N10–N13.)

## Traceability

| Item | Readiness | Codebase | Style |
|---|---|---|---|
| R1 | B1 | | |
| R2 | M4 | B1 | |
| R3 | M4 | B2 | |
| R4 | M9 | B3 | |
| R5 | M1 | M1 | |
| R6 | M2 | M8 | |
| R7 | M3 | M2, M3 | M4 |
| R8 | | M4 | M2 |
| R9 | M8 | M5 | |
| R10 | | M6 | |
| R11 | | M7 | |
| R12 | M7 | | |
| R13 | M6 | M9 | |
| R14 | M5 | N7 | M3 |
| R15 | M10 | | |
| R16 | M11 | N6 | N5 |
| R17 | | N9 | M6 |
| R18 | | | M1 |
| Nits | N1–N4 | N1–N5, N8, N9 | M5, M7, M8, N1–N4, N6, N8–N13 |
