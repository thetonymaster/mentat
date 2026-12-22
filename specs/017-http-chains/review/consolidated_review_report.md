# Consolidated Review: `specs/017-http-chains/spec.md`

*   **Date:** 2026-12-21
*   **Mode:** consolidated report (Stages 5–9 run in sequence, with no edits between stages)
*   **Target:** `specs/017-http-chains/spec.md`, 1064 lines. FeatureRange is lines 1–696, DetailedRange is lines 697–1064.
*   **Stage reports:**
    *   [zoom_out_report.md](./zoom_out_report.md)
    *   [comprehension_report.md](./comprehension_report.md)
    *   [critic_report.md](./critic_report.md)
    *   [intermediate_zoom_out_report.md](./intermediate_zoom_out_report.md)
    *   [implementation_readiness_report.md](./implementation_readiness_report.md)

## Verdict

**The spec is not ready to implement.** The architecture holds up, and no reviewer
asked to replace it:

*   The engine session gives one run id and fetches the trace once.
*   Chaining is opt-in.
*   The HTTP driver and `core` stay unchanged.

The problems sit one level down:

*   **Two claims are false and will turn CI red.** The public-surface golden does
    change, and GitHub CI does run the e2e lane.
*   **Three mechanisms are left undecided:** how a chain picks its target, where
    error line numbers come from, and how a capture expression is typed.
*   **Several mechanisms are larger than the goal needs.** These are the deferred
    status check, the call log in every error, masking, the query step and the
    `{{{{` escape.

**Fix in this order: delete first, then clarify.** Stage 8 estimated that about a
dozen Comprehension and Critic findings go away once the simplifications in §2 are
applied. If those findings are patched one by one instead, the spec grows by
about a third, mostly to describe mechanisms that are later deleted.

| Stage | Blocker | Major | Nit |
|---|---|---|---|
| 5. Initial Zoom Out | 0 | 9 | 9 |
| 6. Comprehension | 1 | 14 | 10 |
| 7. Critic (design, structural, style) | 1 | 17 | 22 |
| 8. Intermediate Zoom Out | 0 | 17 | 5 |
| 9. Implementation Readiness | 5 | 15 | 14 |
| **Consolidated action items (below)** | **6** | **22** | **8 groups** |

**Checked against the code myself (synthesizer), not only by reviewers:**

| Claim | Evidence |
|---|---|
| `config.HTTP` is on the public surface | `mentat.go:232` aliases it; `public-surface.golden:60-62` lists its fields |
| GitHub CI runs the e2e lane | `.github/workflows/ci.yml:141` runs `go test -count=1 -tags e2e ./e2e/` |
| `body` is dynamically typed | `internal/cel/cel.go:46` declares it `DynType` |
| The scenario-init `Source` has no line | `internal/steps/precheck.go:29-33` |
| The After hook never fails a scenario | `steps.go:162-183` takes the verdict only from `stepErr` and returns nil |
| `parseBody` is shared and decodes numbers as float64 | `internal/comparator/cel.go:181-189` |

Every other citation comes from the reviewers' own reads.

---

## 1. 🔴 Blockers: fix before any implementation

### C1. Adding `base_url` changes the public surface golden

*   **Problem:** spec line 205 says the surface golden does not move.
    *   `type HTTP = config.HTTP` (`mentat.go:232`) puts the struct's fields in
        `specs/007-public-extension-api/contracts/public-surface.golden:60-62`,
        and `surface_test.go` gates on that golden.
    *   Slice 1 turns `go test ./...` red.
    *   File 22 also files the change under stability boundary 2, which covers
        struct tags, not new fields.
*   **Fix:**
    *   Append `BaseURL` as field `[03]`, so the existing ordinals stay put.
    *   Add a regenerated golden to file 1.
    *   Rewrite file 22 to follow the three steps in `stability.md:21-40`:
        golden, CHANGELOG entry, migration note.
    *   Correct line 205, G5 and the Rollout section.
*   **Severity:** kept as a Blocker, although Stage 8 downgraded it. It is a
    small fix, but as written the plan cannot get past slice 1.

### C2. File 21 turns GitHub CI red, and Q6 is still open

*   **Problem:**
    *   `ci.yml:141` and `nightly-l3.yml:77` run the e2e lane with only
        `deploy/docker-compose.yml` started.
    *   A test that fails when eventflow is down therefore fails on every PR.
    *   Line 1048 ("CI does not compile the e2e lane") is true only of
        `task ci`.
*   **Fix:**
    *   Close Q6 as **no**.
    *   Move L3 guards (a), (b), (c), (e) and (f) into a hermetic
        `internal/steps/chain_meta_test.go`, using an `httptest` SUT plus gomock
        `Correlator` and `TraceStore` through `engine.Build`. That pattern
        already exists in `norun_test.go:249-262`.
    *   Keep the live eventflow proof in `verify.sh` (see C19).
    *   Delete file 21 and fix line 1048.

### C3. Nothing says how a chain scenario picks its target

*   **Problem:** `BeginSession(target)` and pre-check rule 1 need a target name.
    The chain steps carry none, and `adapterAndURLMode` is never defined.
*   **Fix:** add one pre-check rule. A chain scenario has exactly one
    `the service target "X"` step, placed before its first chain step. X must be:
    *   an `http` target;
    *   with `base_url` set;
    *   not in strict completeness mode (see C11).

    Pre-check rules 1 and 2 then merge into this one. The engine needs a single
    accessor, `TargetMode(name)`, added in file 5. Drop rule 4 (pinned run),
    since `BeginSession` already refuses a pinned run, so no `Pinned()` getter is
    needed.

### C4. The CUJ 2 capture cannot compile under file 14's type rule

*   **Problem:** `body` is `DynType`, so `body.orderId` has static type `dyn`.
    File 14 accepts only static scalar types, so it rejects the spec's own
    example. How a float64 number becomes a string is also never stated.
*   **Fix:**
    *   At compile time, accept `dyn` or a scalar type.
    *   At evaluation time, reject a null, list or map result with a named
        error.
    *   A double that is a whole number within ±2^53 is formatted with
        `strconv.FormatFloat(v, 'f', -1, 64)`. Any other double is a named
        error.
    *   Do not switch to `json.Number`: `parseBody` is shared with the existing
        `the run satisfies` path, and changing the decoder would break G5.
    *   Remove "type-checked" from the case for Alternative F. The real reason
        is one language, with the same variables and the same errors.

### C5. Error line numbers have no source, and `mentat validate` skips the new pre-check

*   **Problem:**
    *   At scenario-init, `Source.Line` is nil (`precheck.go:29-33`). Lines
        exist only in the validator's `lineMap` (`suite.go:116-123`).
    *   `checkChain` is wired only into `sc.Before`, so `mentat validate` would
        report CLEAN on a chain that the runner rejects.
*   **Fix:**
    *   Implement the check as `ChainFindings(pats, steps, src Source) []Finding`,
        with stable classes such as `undefined-var`, `chain-mixed-steps`,
        `drive-after-trace`, `unused-request-setup` and `chain-target`.
    *   Call it from both `sc.Before` and `SuiteCheck.Feature`, the same shape as
        every existing pre-check.
    *   Validate reports line numbers. Runtime errors name the step text and
        `call #k` instead of a line.
    *   Change G6, CUJ 5 and every `(line L)` message to match.

### C6. The effect probe misclassifies every new row in slice 2

*   **Problem:**
    *   `TestStepEffectsMatchWhatHandlersDo` (`norun_test.go:246-284`) treats a
        row as a drive only when `len(w.evs) > 0`, and as setup only when
        `w.target` changes.
    *   It runs against a `url` target and passes file paths for string
        arguments.
    *   File 11 claims the test picks up the new rows on its own, and defers the
        edit to slice 3.
    *   `stepargs_test.go:117` hard-codes row counts.
*   **Fix:**
    *   Drop `effectCapture`. Capture becomes `effectAssert` with
        `outputOnly=true` (see C8).
    *   Rewrite the probe in slice 2:
        *   add a `base_url` probe target;
        *   give each parameter a valid value (method, `/path`, duration, CEL);
        *   count a row as a drive when the session's call counter grows;
        *   count a row as setup when the pending headers or expected status
            change.
    *   Name `norun_test.go`, `stepargs_test.go` (with its new counts) and
        `metadata_test.go:324,471` in the plan. Remove `disjoint_test.go` from
        it.

---

## 2. 🟡 Simplifications: apply before the clarifications

### C7. Replace the deferred status check with an expected-status setup step

*   **Problem:** `w.unchecked` plus a failure added in `sc.After` depends on a
    godog behaviour nobody has measured. The hook returns nil today.
*   **Fix:**
    *   Add a setup step, for example `the next response has status <n>`.
    *   A send fails at once on any non-2xx status that was not declared.
    *   A poll is never subject to this check, because its condition is the
        check.
*   **This removes:**
    *   the `w.unchecked` field, the After-hook change, the research item and Q7;
    *   the edge-case questions in Comprehension M4 and M5;
    *   Implementation Readiness M10.

### C8. Reuse the existing CEL binding, and turn `readsTrace` into `outputOnly`

*   **Problem:** the plan implies new binding code in `internal/steps`, but that
    code already exists:
    *   `bindVars`, `traceVars` and the no-trace error live in
        `internal/comparator/cel.go:103-169`;
    *   `compileRunCEL` lives in `precheck.go:281-294`.

    `internal/cel` cannot import `core` (`cel.go:27-29`). And the zero value of
    `readsTrace` (false) silently skips the trace fetch on any row nobody marked.
*   **Fix:**
    *   **Poll condition:** evaluate through
        `eng.Compare(…, "cel", Evidence{Output: attempt}, …)`.
    *   **Capture:** add a value-mode method on the cel comparator, next to
        `bindVars`, behind a small interface that steps type-asserts.
    *   **Flag:** rename it to `outputOnly bool`, whose zero value means "reads
        the trace". List the output-only rows by name: `metadata.go:250, 257,
        264, 271, 278, 285, 292, 299` (to be checked when building).
    *   **CEL rows:** a CEL row is output-only when its references share nothing
        with `traceVars`. Capture and poll may use the five output variables:
        `status`, `exitCode`, `body`, `bodyText` and `answer`.
    *   **No new helper:** drop file 14's "references only
        status/body/bodyText" helper.

### C9. Response-only chains need Evidence, and failures need a kind

*   **Problem:** `checkExp` returns "no run driven" when `len(w.evs) == 0`
    (`steps.go:296-297`), so every output-only assertion in a chain would be
    refused. `report.Derive` builds run ids only from `evs`
    (`derive.go:48-66`).
*   **Fix:**
    *   After every call, set `w.ev = w.evs[0] = {RunID, Output: w.last}`.
        `ensureTrace` then only fills in `Trace`.
    *   Add `Session.RunID()`.
    *   Map errors to failure kinds:
        *   a call error sets `Failed` with `FailureKind=driver`;
        *   a resolve error sets `FailureKind=resolve`, as at `engine.go:443-449`.
    *   A resolve error is cached and not retried.
    *   A trace assertion that comes before any traced send is a pre-check
        error.

### C10. Session lifetime: store a deadline, not a context

*   **Fix:**
    *   The session stores `deadline time.Time`. Each `Call` and each `Resolve`
        derives its own `context.WithDeadline`, so there is nothing to close.
    *   State that the run budget covers calls, polls and the trace fetch.
    *   Drop the check that `within` fits the remaining budget; the deadline
        cancels an over-long poll.

### C11. Reject chains on strict-mode targets

*   **Problem:** strict mode fails hard on two or more sentinels
    (`correlate.go:255-258`).
*   **Fix:**
    *   Make a chain on a `completeness.mode: strict` target a pre-check error
        (part of C3), add it to Non-Goals, and add one test.
    *   Add one sentence saying that settle and ledger both start at the lazy
        `Resolve`.

### C12. Put the query string in the path, and drop the query step

*   **Fix:**
    *   Allow a literal `?k={{v}}` in the path. Substituted values are escaped
        by position: `PathEscape` before `?`, `QueryEscape` after it.
    *   This removes a step row, `pendingQuery`, the `?` ban, one pre-check
        case, and most of Comprehension M10.
    *   Host safety still comes from the `://` ban and the base join.
    *   The remaining mapping from `Request` to `RunSpec` fits in three bullets:
        *   the body goes into `Input`;
        *   `Command` is empty;
        *   request headers are applied after `http.CanonicalHeaderKey`, and on
            a clash the request value wins.

### C13. A request setup step that no request uses is an error

*   **Fix:** add a pre-check rule. A header or expected-status setup step must
    be followed, with only setup steps in between, by a send or poll. State that
    pending headers apply to every attempt of a poll. Do not add an After-hook
    check.

### C14. Masking: state rules instead of building them

*   **Fix:**
    *   Drop `MaskHeaders`. No designed output carries header values, so there
        is nothing to mask.
    *   Replace the masking text with two rules:
        *   No error or log ever includes request header values. Add a test.
        *   URLs and captured values appear unmasked, so in v1 secrets must not
            go there. This also becomes a row in the Risks table (C20).

### C15. Drop the call log from every error

*   **Fix:**
    *   There are two runtime error formats:
        *   a call error: `call #k: METHOD url → status`;
        *   a poll timeout (C17).
    *   Pre-check errors use the Finding form.
    *   `calls []callRecord` becomes a counter.
    *   The full call list stays in the opt-in `chain.call` log.
    *   Update CUJ 1.

---

## 3. 🟡 Clarifications that remain after §2

### C16. Step grammar

*   **Capture:** change the capture step to `I save "<name>" from <CEL>`, so the
    CEL text comes last, as it does in poll, and greedy versus lazy matching no
    longer matters.
*   **Durations:** use `ParseDuration` syntax with no spaces. Fix CUJ 2's
    `200 ms` and `10 s`.
*   **Where the regexes go:** the literal regex, summary, example, handler and
    effect of each row go in file 6 of the Detailed Plan, not in the Technical
    Plan.
    *   Stage 9 requires them for a zero-decision plan.
    *   Stage 8 objected to them in the high-level section.
    *   Putting them in file 6 satisfies both.
*   **Grouping:** keep the slice 3 rows inside the Chain group
    (`TestStepDocsGroupsAreContiguous`).

### C17. Poll timing and the timeout error

*   **Timing**, in one sentence: the first attempt is sent at once, later
    attempts are sent `every` apart, the deadline bounds both the loop and any
    attempt in flight, and there are at most ⌊within/every⌋+1 attempts.
*   **Timeout error:** it lists the number of attempts, the elapsed time, a count
    per status code and the last response. It uses a fixed prefix,
    `call #k: poll GET <url>: timed out after …`.
*   **Failed condition:** a condition that fails to evaluate on a 2xx response
    fails at once, for example a typo such as `body.stauts`. On non-2xx
    responses it counts as false.

### C18. Body substitution

*   **Fix:**
    *   Values are always inserted with JSON-string escaping and no added quotes,
        so the author writes the quotes. `"qty":{{n}}` works, because a number
        string escapes to itself.
    *   Bodies that are not JSON and contain substituted values go in Non-Goals.
    *   Use one tokenizer rule: every `{{` must start a valid `{{name}}`, and
        anything else is an error. Drop the `{{{{` escape.

### C19. The live proof must show the defect, not a timeout

*   **Problem:** `late_ship_unpaid` goes red only because 12 s is more than
    `within 10s`; `within 15s` would turn it green. That contradicts the spec's
    own rule that a time window never decides a pass.
*   **Fix:**
    *   **Defect proof:** a declined-card chain. POST, poll until a terminal
        state, assert `cancelled`, then assert that no `shipment.create` span
        exists. This relies on the ledger wait bringing the delayed shipment
        into the forest; that is inferred, so confirm it in `verify.sh`.
    *   **Poll timeout:** keep it only as the proof for guard (d).
    *   **`verify.sh` mechanics:**
        *   `suite FEATURE [flags]`, with the call sites at 56, 65, 86 and 93
            updated;
        *   a fifth `feature` column in `CASES`;
        *   the exact `sed` and `grep` lines for `base_url`;
        *   `chain.feature` written out word for word.
    *   **L3 table:** for each guard, give the bad-scenario file, the mutation
        (file:line), the test that must go red, and the expected exit code and
        text.
    *   **Guard (a):** it needs two traced POSTs in one chain.

### C20. Add the required Risks & Mitigations section

Five rows:

1.  Q1 and Q2: the real system's auth and tracing are unknown.
2.  Scope creep toward a general REST tool. The mitigation is the Non-Goals.
3.  The CEL capture syntax becomes hard to change once feature files depend
    on it.
4.  The live proof runs outside CI. This is accepted, because the L3 tests are
    hermetic.
5.  URLs and captured values are unmasked (C14).

### C21. Redirects

The sentence "the request stays on the configured host" is false: the driver's
default `http.Client` follows redirects. Reword it as "sent to the configured
host; redirects are followed as for today's targets". Keep redirects as a
Non-Goal, and leave the driver unchanged.

### C22. Open questions and goal wording

*   Move Q3, Q4 and Q5 to a "Decisions" list. Keep Q1 and Q2 open, and close Q6
    (C2).
*   G6 says "no match or more than one match". Use CEL's failure modes instead:
    a missing key, or a null, list or map result.
*   The Overview and G2 say "every call", but poll attempts are untraced. Say
    "every traced call".

### C23. Slice order and cross-references

*   **File 5:** the refactor becomes the first step of slice 1. Its helper
    returns `(runCtx, cancel)`, and the caller keeps the `<-sem` release.
*   **Slice 2 depends on slice 3:**
    *   Rules 5 and 6 need the CEL decision and a capture row.
    *   Either move them into slice 3, or move the output-only rule (now
        `traceVars`, C8) into slice 2.
    *   State which rules slice 2's tests cover.
*   **Cross-references:** fix line 795 ("file 9" should be file 14) and line 898
    ("file 9's capture rule"). Add `chain_check.go` to file 16's heading.
*   **Slice 3:** repeat files 12 and 13 (regenerate `docs/steps.md`, rerun the
    goldens).
*   **File 24:** `spec.md` is Modify, `research.md` is Create.

### C24. Config edge cases and error strings

*   **Strings:** give the exact error strings, and update the tests that pin the
    current ones:
    *   `config_test.go:941, 953, 966, 979`;
    *   `resolve_test.go:626`.
*   **New load errors:** make each of these a named load error, and add each as
    a row in file 2:
    *   `base_url` on an adapter other than `http`;
    *   `method` on a `base_url` target (ignoring it silently would break
        invariant 4).
*   **Trailing `/`:** state whether it is normalised at load time or at join
    time.

### C25. Wording that can be read two ways

*   **Header precedence:** "when target and request set the same header, the
    request value is sent; a reserved header in a request is rejected".
*   **Mutation rule**, four steps:
    1.  Break the guard.
    2.  Confirm `go build ./...` succeeds.
    3.  Watch the guard's test fail.
    4.  Revert, and watch the test pass.
*   **"Slot":** rename the substitution parameter to `part`, and keep "slot" for
    the concurrency slot only.
*   **VERIFY lines:** record both the FAIL and the PASS lines, in a named place
    (the `research.md` log).

### C26. Alternatives: fold in, don't add

Don't add the alternatives J, K and L that Critic M16 asked for. Fold the
existing-matchers option for Q4 into Alternative F as one bullet, and explain the
`{{name}}` token choice in one sentence.

---

## 4. 🟢 Nits (grouped; details in the stage reports)

*   **Definitions:**
    *   Define "Q" (the author).
    *   Define "L3", "e2e lane" and "goes red" on first use.
    *   Name the source of "Mentat's own rule" (`concepts_brief.md`).
*   **Contradictions:**
    *   The Problem says "no workaround", but Alternatives A and C are
        workarounds.
    *   CUJ 3's title does not match its example.
    *   The spec says "four layers" next to a six-row table.
    *   The poll request count is off by one.
*   **Structure:**
    *   Additional Resources and Future Improvements sit under the NFR heading.
    *   Alternative F has no one-line description.
    *   A stray blank line splits the Q5 and Q6 bullets.
    *   The boundary count does not match `stability.md`.
*   **Code blocks:** Go signatures are tagged `text`, and `ctx` has no type.
*   **Citations:**
    *   `config.go:311-321` should be 311-322.
    *   `checkExp` is at `steps.go:295`, not 286.
    *   The refactor range should end at 431, with the release at 434.
    *   Name the golden tests: `TestGoldenHermeticStdout` and
        `TestGoldenStdoutSilentByDefault`.
*   **Plan details:**
    *   Say who measures call duration.
    *   File 23 should say "the driver registered for `http`".
    *   `go vet` duplicates golangci-lint.
    *   Name the G5 baseline comparison command.
*   **Mid-section detail** (Stage 5 F18): move byte limits and message formats
    into tests or a `contracts/` note.
*   **Tone:** remove judgement words and repeated text (Critic N20–N22).

---

## 5. Still unverified

*   **`engine.Session`:** whether exporting it trips `TestFacadeNameabilitySweep`
    (`surface_test.go`). The engine is not facade-aliased today, so this is
    probably safe, but it has not been checked.
*   **Delayed shipment:** whether the ledger wait brings the delayed shipment
    into the merged forest (C19). This is inferred from `correlate.go:307-328`.
*   **Output-only row list:** the line numbers in C8 come from Stage 9 and have
    not been re-read.
*   **`stepargs_test.go:117` counts:** the counts after each slice (10/2/32 and
    10/2/34) assume the original six rows. C12, C13 and C16 change the row set,
    so recount once the rows are final.
*   **Alternative B's claim:** the synthesizer checked it earlier this session.
    No `.feature` file outside `.claude/` has more than one drive step in a
    scenario.

---

## 6. Traceability matrix

| Action | Stage 5 (zoom out) | Stage 6 (comprehension) | Stage 7 (critic) | Stage 8 (zoom out 2) | Stage 9 (readiness) |
|---|---|---|---|---|---|
| C1 surface golden | – | – | B1 | A18 | B2 |
| C2 e2e lane / Q6 | F3 | M14 | M14 | – | B1, M13 |
| C3 target selection | F16 | B1 | N10, N11 | A19, B1 | M5 |
| C4 capture typing | F7 | M8 | M6, M15 | A3 | B3 |
| C5 lines / validate | F5 | M2, M13 | M4, M5 | A15 | B5, M6 |
| C6 effect probe | F6 | – | – | – | B4, M8 |
| C7 expected status | F1 | M4, M5 | M12 | A1 | M10 |
| C8 CEL reuse / outputOnly | F2 | M3 | – | A16 | M1, M2, M3 |
| C9 Evidence for response-only chains | – | M12 | M3 | A17 | M2 |
| C10 session deadline | F12 | M12 | M1, N12 | A7 | – |
| C11 strict mode | – | – | M2 | A8 | – |
| C12 query in path | F13 | M10 | – | A5 | Nit 1 |
| C13 unused setup steps | F9 | M10 | M8 | A6 | – |
| C14 masking | F8 | Nit 1 | M9 | A10 | Nit (MaskHeaders) |
| C15 call log | F8 | M11, Nit 5 | N17 | A11 | Nit 2 |
| C16 step grammar | – | M1 | – | A14 | M7 |
| C17 poll timing / errors | F14 | M6 | N13, N18 | A2, A20 | M12 |
| C18 body substitution | F15 | M7, M9 | M7, M16 | A3, A4 | – |
| C19 live proof / verify.sh | F4, F17 | – | – | – | M11, M12, M13 |
| C20 Risks section | – | – | M11 | A12 | – |
| C21 redirects | – | – | M10 | A9 | – |
| C22 open questions / goals | F10, F11 | M14 | M13, M15, M17, N14 | – | – |
| C23 slices / cross-refs | – | – | – | – | M4, Nits 4, 8 |
| C24 config edges | – | – | – | – | M9 |
| C25 ambiguous wording | – | – | – | – | M14, M15 |
| C26 alternatives | – | – | M16 | A13 | – |
