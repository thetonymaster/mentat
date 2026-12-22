Status: resolved (2026-12-21: auto accept; 34 fixes applied, 0 contested, 0 left open)

# Goldfish Annotated Review Report

*   **Target:** `specs/017-http-chains/spec.md`, lines 815–1349 (the Detailed
    Implementation Plan). Some fixes also touch the Technical Plan sections
    that the plan cites.
*   **Source:** [implementation_readiness_report.r2a.md](./implementation_readiness_report.r2a.md),
    items R1–R18 and Nits 1–16.
*   **Suggestions:**
    *   34 items get a PROPOSE FIX: 18 numbered items and 16 nits;
    *   0 items are contested.

    I checked the claims I could check against the code before writing any
    fix. Every claim I checked held, so nothing is contested.

## Prioritized Findings & AI Suggestions

### [R1] [`implementation-readiness`] - Severity: High
*   **Affected Scope:** [Lines 992-998, 1073-1081](../spec.md#L992-L1081)
    (items 10 and 15).
*   **Discrepancy:** `ChainCEL` needs `CompileCapture` and `CompilePoll` in
    slice 2, but they arrive only in slice 3.
*   **AI Suggestion:** PROPOSE FIX.
*   **Proposed Edit:**
    *   **Slice 2.** In item 10, `ChainCEL` has one method,
        `NeedsTrace(expr) (bool, error)`.
    *   **Slice 3.** Item 18 adds `CompileCapture(expr) error` and
        `CompilePoll(expr) error` to that interface.
    *   **How it is obtained.** At both call sites, `Comparator("cel")`
        followed by a type assertion to `ChainCEL`, the same pattern as
        `precheck.go:281-293`. If the comparator is missing or the assertion
        fails, the call returns a hard error
        `chain pre-check: cel comparator does not implement ChainCEL`, never a
        skipped check.

### [R2] [`implementation-readiness`, `codebase-details`] - Severity: High
*   **Affected Scope:** [Lines 1140, 1169-1172](../spec.md#L1140-L1172)
    (items 18 and 20).
*   **Discrepancy:** an import cycle blocks `mentat.Run` in package `steps`,
    and no test can inject a fake clock.
*   **AI Suggestion:** PROPOSE FIX.
*   **Proposed Edit:**
    *   **Harness.** Item 20 drives every guard through `engine.Build` plus
        `runOneScenario` (`norun_test.go:50-73`).
    *   **Clock option.** Item 18 adds an unexported option `withClock(now
        func() time.Time, sleep func(ctx context.Context, d time.Duration)
        error)`. `InitializerWithBudget` accepts it; tests reach it through
        `runOneScenario`.
    *   **Defaults.** When no clock is given, the poll handler uses `time.Now`
        and a sleep that respects the context. It nil-checks `w.now` and
        `w.sleep`, so a world built in a test without a clock still works.

### [R3] [`implementation-readiness`, `codebase-details`] - Severity: High
*   **Affected Scope:** [Lines 1174-1182](../spec.md#L1174-L1182) (item 20,
    guards (a) and (g)).
*   **Discrepancy:** a mocked `Inject` sets no tags, so the mutations cannot
    be observed.
*   **AI Suggestion:** PROPOSE FIX.
*   **Proposed Edit:**
    *   **Correlator.** Item 20 uses the real
        `correlate.New(seqID, PollConfig{Interval: 1ms, StableFor: 1, Timeout: 1s})`.
        `seqID` returns `r1`, `r2` and so on.
    *   **Store.** A hand-written `recordingStore` in the test file, safe for
        concurrent use. The httptest handler reads `test.run.id` from each
        request's `baggage` header and appends one span named after the
        request (`POST /things`) to that run's trace. `Query` and `GetByID`
        read from that map.
    *   **Guard (a).** Two traced POSTs give `exactly 2 spans`. Under the
        mutation, each POST gets its own id, and the check fails with
        `found 1`.
    *   **Guard (g).** The handler counts requests that carry `test.run.id`.
        Dropping `Untraced` makes that count non-zero.

### [R4] [`implementation-readiness`, `codebase-details`] - Severity: High
*   **Affected Scope:** [Lines 1224-1238, 1284-1292](../spec.md#L1224-L1292)
    (items 22 and 23).
*   **Discrepancy:** under `ship_unpaid`, payment and shipping race. When
    `shipped` wins, the json-contains check fails first, and its message
    lacks "shipping".
*   **AI Suggestion:** PROPOSE FIX.
*   **Proposed Edit:**
    *   **Scenario.** In `@chain_declined`, put
        `And the service "shipping" is never called` directly after the poll,
        before the `json-contains` step.
    *   **Item 23.** Add a sentence: the causal check comes first because the
        race (`orders.feature:17-18`) decides which status the poll sees, but
        never whether `shipping` ran.

### [R5] [`implementation-readiness`, `codebase-details`] - Severity: Medium
*   **Affected Scope:** [Lines 845-849](../spec.md#L845-L849) (item 1).
*   **Discrepancy:** `acquire` copies the per-run `WithTimeout`.
*   **AI Suggestion:** PROPOSE FIX.
*   **Proposed Edit:**
    *   **Helper.** Item 1 adds
        `acquireSlot(ctx context.Context, target string) (release func(), err error)`.
        It waits for the target's semaphore under the `ctx` the caller already
        built.
    *   **Errors.** On `ctx.Err()` it returns the same `budgetTimeout` error
        `driveOnce` builds today, and it has taken no slot.
    *   **Release.** The caller calls `release()` the moment `drv.Run`
        returns.
    *   **Callers.** `driveOnce` keeps its own `WithTimeout`. `Session.Call`
        uses `WithDeadline(sessionDeadline)`.

### [R6] [`implementation-readiness`, `codebase-details`] - Severity: Medium
*   **Affected Scope:** [Lines 906-908](../spec.md#L906-L908) (item 6).
*   **AI Suggestion:** PROPOSE FIX.
*   **Proposed Edit:** session tests use the real http driver against
    `httptest.Server`, with gomock for `Correlator` and `TraceStore`. The
    server records each request's method, path, headers and `baggage`. The
    tests assert on those records instead of on a driver mock.

### [R7] [`implementation-readiness`, `codebase-details`, `style`] - Severity: Medium
*   **Affected Scope:** [Lines 314-317, 985-994, 1063-1068](../spec.md#L314-L1068)
    (§2, items 9, 10 and 14).
*   **AI Suggestion:** PROPOSE FIX.
*   **Proposed Edit:**
    *   **One type.** Replace `TargetMode(name)` with:
        *   `func TargetModes(cfg config.Config) map[string]TargetMode` in
            `internal/engine`;
        *   `func (e *Engine) TargetModes() map[string]TargetMode`, which
            returns the map captured at `Build`.

        `TargetMode{Adapter string; HasBaseURL, Strict bool}` has
        `Strict = t.Completeness.Mode == "strict"`.
    *   **No duplicate.** Delete `steps.TargetMode`; `steps` already imports
        `engine` (`precheck.go:12`).
    *   **Call sites:**
        *   `sc.Before` passes `eng.TargetModes()`;
        *   `run.go` and `validate.go` pass `engine.TargetModes(cfg)`;
        *   `sc.Before` gets its patterns from
            `stepPatternsFor(w.eng.ContributedPhrases())`, computed once in
            `InitializerWithBudget`;
        *   the runtime error prefix is `scenario-init: `.

### [R8] [`codebase-details`, `style`] - Severity: Medium
*   **Affected Scope:** [Lines 999-1001, 1069-1071](../spec.md#L999-L1071)
    (items 10 and 14).
*   **AI Suggestion:** PROPOSE FIX.
*   **Proposed Edit:**
    *   **Slice 2, item 10.** Item 10 checks `undefined-var` in send paths,
        header values and docstrings. Item 18 adds `bad-cel` and the checks on
        poll paths.
    *   **Item 14.** It lists the four edits to `validate_test.go`:
        *   add a chain scenario that uses `{{nope}}` to `defectsFeature`;
        *   add an `api` target with `base_url` to the seeded config;
        *   add `undefined-var` to the class list at `:133`;
        *   add its line to `wantLines` at `:145-154`.

### [R9] [`implementation-readiness`, `codebase-details`] - Severity: Medium
*   **Affected Scope:** [Lines 1105-1115](../spec.md#L1105-L1115) (item 17).
*   **AI Suggestion:** PROPOSE FIX.
*   **Proposed Edit:**
    *   **New type.** `internal/cel` gains a `ValueProgram` type with
        `Eval(vars map[string]any) (any, error)`, and
        `CompileValue(expr) (*ValueProgram, error)`.
    *   **Separate cache.** The cel comparator keeps a second cache,
        `values map[string]*cel.ValueProgram`, so a capture and a
        `the run satisfies` step with the same text never share an entry.

### [R10] [`codebase-details`] - Severity: Medium
*   **Affected Scope:** spec §6 [lines 538-543](../spec.md#L538-L543);
    [lines 1117-1118](../spec.md#L1117-L1118) (item 17).
*   **AI Suggestion:** PROPOSE FIX.
*   **Proposed Edit:**
    *   **Bound.** §6 changes "at most 2^53" to "strictly less than 2^53".
    *   **Tests.** Item 17 uses body fixtures:
        *   `{"n": 9007199254740993}` is an error;
        *   `{"n": 9007199254740991}` gives `"9007199254740991"`;
        *   `{"n": 1.5}` is an error.

### [R11] [`codebase-details`] - Severity: Medium
*   **Affected Scope:** [Lines 976-979](../spec.md#L976-L979) (item 9).
*   **AI Suggestion:** PROPOSE FIX.
*   **Proposed Edit:** `checkExp` gains a parameter, `needTrace bool`.
    *   `checkOutput(name, exp)` is `checkExp(name, exp, false)`, so it keeps
        judge spend, qualifiers and the `@runs` and no-run guards.
    *   Only the call to `ensureTrace` depends on `needTrace`.

### [R12] [`implementation-readiness`] - Severity: Medium
*   **Affected Scope:** [Lines 980-984](../spec.md#L980-L984) (item 9).
*   **AI Suggestion:** PROPOSE FIX.
*   **Proposed Edit:**
    *   `checkRuns` calls `ensureTrace` first when `w.sess != nil`.
    *   Both `the runs satisfy` rows count as reading the trace for
        `drive-after-trace`.

### [R13] [`implementation-readiness`, `codebase-details`] - Severity: Medium
*   **Affected Scope:** [Lines 961-967, 1139-1142](../spec.md#L961-L1142)
    (items 8 and 18).
*   **AI Suggestion:** PROPOSE FIX.
*   **Proposed Edit:**
    *   **Numbering.** `w.calls` is incremented before the request is sent,
        and `#k` is its new value. A poll is one call: its attempts share one
        `#k`. The engine log adds an `attempt` field and counts session
        `Call`s in `seq`.
    *   **Evidence on failure.** Every failure sets `w.ev` and `w.evs[0]` to
        `Failed: true`, `FailureKind: driver` and `FailureMsg` set to the
        error text, before the error is returned. `Output` holds the last
        response when there is one. Failures that count:
        *   `BeginSession`;
        *   a transport error;
        *   the status rule;
        *   a poll evaluation error;
        *   a poll timeout.
    *   **Item 8.** A table: outcome → `calls` → `#k` → evidence.

### [R14] [`implementation-readiness`, `codebase-details`, `style`] - Severity: Medium
*   **Affected Scope:** [Lines 1005-1020](../spec.md#L1005-L1020) (item 11).
*   **AI Suggestion:** PROPOSE FIX.
*   **Proposed Edit:**
    *   **World.** Chain rows run with `w.target = "api"`. "Setup" means the
        target is not `"api"`, or `pendingHeaders` or `pendingStatus` is set.
    *   **Server.** The probe server answers `200 {"status":"shipped"}`.
    *   **Clock.** The nil-clock defaults from R2 apply.
    *   **Slices.** Slice 2's group check covers the send rows; item 18 adds
        the poll row to it.

### [R15] [`implementation-readiness`] - Severity: Medium
*   **Affected Scope:** spec §2 [line 355](../spec.md#L355);
    [line 915](../spec.md#L915) (item 6).
*   **AI Suggestion:** PROPOSE FIX.
*   **Proposed Edit:**
    *   §2 canonicalizes both the cloned target keys and the request keys.
    *   The precedence test adds a row: target key `content-type`, request
        key `Content-Type`.

### [R16] [`implementation-readiness`, `codebase-details`, `style`] - Severity: Medium
*   **Affected Scope:** spec §1 and §2; [lines 902-905, 922-923](../spec.md#L902-L923)
    (item 6).
*   **AI Suggestion:** PROPOSE FIX.
*   **Proposed Edit:**
    *   **`BeginSession` errors:**
        *   `engine: unknown target %q`
        *   `engine: target %q: chain steps need adapter http, got %q`
        *   `engine: target %q: chain steps need http.base_url`
        *   `engine: target %q: chains cannot run in strict completeness mode`
        *   `engine: chains cannot be replayed without recorded outputs`
    *   **Path errors:**
        *   `engine: path %q must start with "/"`
        *   `engine: path %q must not contain "://"`
        *   `engine: path %q must not contain "#"`
    *   **Config.** The `base_url`-without-http rule moves out of the http
        branch into the per-target checks before it. Rules are checked in the
        order of the §1 table, and the first match is the error.

### [R17] [`style`, `codebase-details`] - Severity: Medium
*   **Affected Scope:** [Line 829](../spec.md#L829) (mutation rule).
*   **AI Suggestion:** PROPOSE FIX.
*   **Proposed Edit:**
    *   **When it runs.** The proof runs in the slice that adds the guard's
        code, and again in slice 4 against the L3 test.
    *   **Steps.** Five, now including "confirm the edit landed": break,
        confirm, build, watch the test fail, revert.

### [R18] [`style`] - Severity: Medium
*   **Affected Scope:** [Lines 1169-1182](../spec.md#L1169-L1182) (item 20).
*   **AI Suggestion:** PROPOSE FIX.
*   **Proposed Edit:**
    *   **Columns:** Guard, Scenario, Expected result (unmutated), Mutation
        that must make the test fail.
    *   **Intro sentence:** "(b)–(f) fail with the given text; (a) and (g)
        pass."

### [Nits 1–16] [all three reviewers] - Severity: Low
*   **AI Suggestion:** PROPOSE FIX for every nit.
*   **Proposed Edits:**

    | Nit | Change |
    |---|---|
    | 1 | List only `config_test.go:941`, `:966` and `resolve_test.go:626`. |
    | 2 | Update the golden with `MENTAT_UPDATE_GOLDEN=1 go test -run TestPublicSurfaceGolden .` |
    | 3 | Correct the citations: `mentat.go:233`, `norun_test.go:246-292`, `steps.go:827-832` and `suite.go:111-140`. |
    | 4 | Keep the stated stepargs counts and drop "recount". Update the comment at `stepargs.go:131`. |
    | 5 | Test the list-type rule with `[1, 2]`. |
    | 6 | Add a table test: the rows marked `outputOnly` are exactly those whose handlers call `checkOutput`. |
    | 7 | Add `shift` in `suite()`. Label the second healthy check `healthy chain.feature`. |
    | 8 | Under the G5 baseline, only the new `chain.feature` lines may differ. |
    | 9 | Drop "reset in `sc.Before`". |
    | 10 | Item 15's heading lists `internal/comparator/cel.go` only. |
    | 11 | Rename "file N" to "item N". Define "§N" once at the top of the plan. |
    | 12 | Spell out the agents ("the go-test-writer agent") and name the CLAUDE.md section. |
    | 13 | Replace the four vague verdict lines with outcomes that can be checked. |
    | 14 | State why the reserved-header test uses mixed case: to prove case-insensitive matching. |
    | 15 | Use "extend" for the CHANGELOG entry in both places. |
    | 16 | Use status "Implemented". Rewrite the retrospective wording. Remove the duplicate test rule and "*Drafted with EGM*". |
