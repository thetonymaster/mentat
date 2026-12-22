# Goldfish Review Report: Stage 5, Initial Zoom Out Review

**Target:** `specs/017-http-chains/spec.md` (lines 1-1064)
**Reviewers:** `egm-zoom-out`, two independent runs (A and B). Findings from both runs are merged and deduplicated below.
**Verdict:** Approve with changes. No Blockers.

The scope is right and fits the architecture invariants:
- the run session lives in the engine, so steps never touch the driver or the correlator (invariant 3);
- correlation stays tag-first, with one run id per scenario (invariant 5);
- the trace forest is merged (invariant 2);
- `core` and the facade are unchanged, and the feature is opt-in.

Both reviewers checked most of the spec's code citations against the code and found them accurate: `engine.go:397`, `engine.go:442`, `http.go:56-70`, `http.go:104-131`, `cel.go:87`, `config.go:311-321`, `stepargs.go:109-122`, `correlate.go:84-98`, `fulfilment.go:19-21` and `bugs.go:29`.

The findings are mostly about machinery the goal does not need, or about new mechanisms that duplicate existing ones. One finding is a wrong premise in the guard plan (finding 6).

Severity counts: 🔴 0 Blocker, 🟡 9 Major, 🟢 9 Nit.

Evidence citations come from the reviewers' reads of the code. Where a run marked a point as inferred, it is labelled **Inferred** below.

---

## Prioritized Findings (Blockers -> Major -> Nits)

### 1. A deferred "unchecked status" check where an expected-status step would do - Severity: 🟡 Major
* **Reviewer Lens:** `zoom-out` (A-M1, B-M2; both runs found this)
* **Affected Scope:** Lines 344-345, 358-366, 827-829 (file 8, `sc.After`), 853-854, 1025-1026 (research item)
* **Discrepancy Description:**
  * The design adds a `w.unchecked` world field that later steps must clear. It fails on "anything other than a status step next" and makes `sc.After` fail the verdict.
  * Today `sc.After` builds the verdict only from `stepErr` and always returns nil (`internal/steps/steps.go:162-183`). Its comment says it "never fails a scenario".
  * The spec admits (line 365) that nobody has measured whether a failure added in After makes godog's suite status non-zero. The design therefore rests on an unverified godog behaviour.
* **Rationale & Recommendation:**
  * Add one more queued setup step, for example `the next response expects status <n>`. Then the send or poll step fails at once on any non-2xx status it was not told to expect, using the same `call #k (line L)` message.
  * This removes `w.unchecked`, the After-hook change and the research item.
  * It keeps the guarantee that a 500 at call 2 cannot be hidden by a 200 at call 3, and CUJ 3 ("states that it expects 404") already fits it.
  * Check the new pattern with `Intersects` against `the response status is`.

### 2. Poll and capture should reuse the existing `cel` comparator, not new binding code in steps - Severity: 🟡 Major
* **Reviewer Lens:** `zoom-out` (A-M3, B-M4; both runs found this)
* **Affected Scope:** §7 (lines 415-427), §8 (lines 431-450), file 14 (lines 896-898), file 16 (lines 916-921)
* **Discrepancy Description:**
  * The spec never says how `internal/steps` binds `status`, `body` and `bodyText`. That binding already exists in `bindVars`, which is unexported in `internal/comparator` (`internal/comparator/cel.go:115-169`).
  * The trace-only variable set already exists as `traceVars` (`comparator/cel.go:103-110`). The comparator already fails loudly with "evidence has no trace" when one of those is used without a trace (`:116-119`).
  * The pre-check already compiles run CEL through `compileRunCEL` (`internal/steps/precheck.go:281-294`).
  * The proposed allow-list ("only `status`, `body`, `bodyText`") also conflicts with the existing split: `answer` and `exitCode` come from the output, not the trace (`comparator/cel.go:126-131`).
* **Rationale & Recommendation:**
  * Route the poll condition through `eng.Compare(..., "cel", core.Evidence{Output: attempt}, CELExpectation{Expr: ...})`, and pre-check it with `compileRunCEL`.
  * Limit the new value mode to capture, and put it as a method beside `bindVars` in `internal/comparator`, so variable binding has one source.
  * Define "reads the trace" as "references a member of `traceVars`".

### 3. Move the L3 guards into hermetic tests; drop the eventflow e2e lane and close Q6 - Severity: 🟡 Major
* **Reviewer Lens:** `zoom-out` (A-M4, B-M6; both runs found this)
* **Affected Scope:** Q6 (lines 127-130), file 21 (lines 979-1002), lines 1056-1060
* **Discrepancy Description:**
  * File 21 adds a standing e2e dependency on RabbitMQ and eventflow's own Tempo (port 3210), which `harness-up` does not start.
  * Today no e2e test depends on eventflow: a grep of `e2e/` finds none, and eventflow has its own stack (`tracelab/eventflow/mentat.yaml:1`).
  * Guards (c) undefined variable, (e) `baggage` header and (f) drive after a trace assertion all fire before any request.
  * Guards (a) and (b) need only an HTTP server and a trace. The repo already does this hermetically with `httptest` plus gomock `Correlator`/`TraceStore` through `engine.Build` (`internal/steps/norun_test.go:249-262`).
  * CLAUDE.md requires tests to be hermetic by default.
* **Rationale & Recommendation:**
  * Put L3 (a), (b), (c), (e) and (f) in a hermetic `chain_meta_test.go` in `internal/steps` (and `internal/engine` where needed).
  * Keep the live async proof, (d) poll timeout, in `verify.sh`, which is the established live check for that lab.
  * Drop or defer `e2e/eventflow_chain_test.go`, and close Q6 as "no".

### 4. The `late_ship_unpaid` proof shows a timeout, not the defect - Severity: 🟡 Major
* **Reviewer Lens:** `zoom-out` (A-M5, B-M7; both runs found this)
* **Affected Scope:** CUJ 4 (lines 168-181), file 20 (lines 974-975), line 1059
* **Discrepancy Description:**
  * Under this bug, shipping subscribes to `inventory.reserved` (`bugs.go:43-47`) and sleeps 12 s before shipping (`fulfilment.go:19-21`).
  * With a valid card the order still ends `shipped` (`api.go:17-24`). The chain goes red only because 12 s is more than `within 10s`, so `within 15s` would turn it green.
  * That contradicts the spec's own premise that "a time window never decides a pass" (lines 39-40).
  * With a declined card, the poll as designed stops at `cancelled` and passes, and the bad shipment arrives 12 s later.
* **Rationale & Recommendation:**
  * Prove the defect causally with a declined-card chain: POST, poll until a terminal status, assert `cancelled`, then assert that no `shipment.create` span exists. Alternatively, reuse the causal check at `orders.feature:19`.
  * The ledger wait in `Resolve` should bring the delayed shipment into the merged forest. **Inferred** from the ledger rules at `correlate.go:307-328`; confirm it in `verify.sh`.
  * Keep the poll-timeout red only as the proof for guard (d).

### 5. `checkChain` bypasses the `Finding` pattern, so `mentat validate` would report CLEAN on chains the runner rejects - Severity: 🟡 Major
* **Reviewer Lens:** `zoom-out` (A-M2)
* **Affected Scope:** §5 (lines 368-386), file 9 (lines 832-838)
* **Discrepancy Description:**
  * Every existing authoring pre-check returns `[]Finding` (stable class, file and line). The same code serves both `sc.Before` and `mentat validate` (`internal/steps/precheck.go:15-27`, `179`, `203`, `243`, `260`).
  * `checkChain` is designed as a runtime-only error with a `scenario-init:` prefix. So `mentat validate` would pass a feature with an undefined `{{orderid}}`. That is the gap described at `precheck.go:141-143`.
  * CUJ 5 promises line numbers, but the runtime `Source` carries no line information (`precheck.go:29-33`).
* **Rationale & Recommendation:**
  * Write the check as `ChainFindings(..., src Source) []Finding`, with classes such as `undefined-var`, `chain-mixed-steps` and `drive-after-trace`.
  * Wire it into both `sc.Before` and `mentat validate`.

### 6. The effect test does need new signals, and `effectCapture` is unnecessary - Severity: 🟡 Major
* **Reviewer Lens:** `zoom-out` (B-M1; A-M2 makes the related point about `NoRunFindings`)
* **Affected Scope:** Lines 317-319, 789, 856-865 (file 11)
* **Discrepancy Description:**
  * Line 860 says the effect tests "pick up the new rows from `stepDefs` on their own". That is false.
  * `TestStepEffectsMatchWhatHandlersDo` infers each row's effect from side effects (`internal/steps/norun_test.go:271-284`): drive if `len(w.evs) > 0`, setup if `w.target != "web"`, otherwise assert. It probes every row against a `url` target (`:260`).
  * None of the new rows would show the right effect to that test:
    * chain send and poll set `w.last` and `w.sess`, not `w.evs`, so they look like asserts;
    * the header and query setup steps leave `w.target` alone, so they also look like asserts;
    * chain steps are rejected on a `url` target, so the probe errors.
  * `NoRunFindings` treats any effect that is neither setup nor drive as an assertion (`precheck.go:203-226`). That is already what capture means: it needs an earlier call, reads only the response and judges nothing.
* **Rationale & Recommendation:**
  * Drop `effectCapture`, and give capture `effectAssert` with `readsTrace=false`.
  * Rewrite file 11: the effect probe must learn the chain drive and setup signals and a `base_url` probe target.
  * Move that work into slice 2.

### 7. `CompileValue`'s scalar-type rule would reject every body capture - Severity: 🟡 Major
* **Reviewer Lens:** `zoom-out` (B-M3; A-N1 rated it Nit. Kept at Major because a literal implementation breaks CUJ 2)
* **Affected Scope:** §7 (lines 404-427), Alternative F (lines 597-600), file 14 (lines 890-895)
* **Discrepancy Description:**
  * `body` is declared `DynType` (`internal/cel/cel.go:46`), so `body.orderId` has the static output type `dyn`.
  * A compile-time scalar check in the style of `cel.go:87` would therefore reject the capture that CUJ 2 depends on.
  * For the same reason, Alternative F's claim that CEL "is checked before the scenario runs" holds only for syntax and the non-dyn variables. Body paths are checked no better than gjson paths would be.
  * Number formatting is unspecified: `parseBody` decodes JSON numbers to float64 (`comparator/cel.go:179-189`).
* **Rationale & Recommendation:**
  * Accept `dyn` or a scalar type at compile time, and check for a scalar at evaluation.
  * Rest the Q3 rationale on "one language, same variables and errors", not on "type-checked".
  * Pin how a captured double becomes a string, for example `strconv.FormatFloat(v, 'f', -1, 64)`, so that 42 becomes "42".

### 8. `MaskHeaders` masks a path that does not exist - Severity: 🟡 Major
* **Reviewer Lens:** `zoom-out` (A-M6)
* **Affected Scope:** CUJ 1 (lines 143-144), §9 (lines 461-468), NFR security (lines 648-650), file 3 (lines 749-751), file 7 (lines 815-816)
* **Discrepancy Description:**
  * None of the outputs the spec defines carry header values:
    * `callRecord` (lines 342-343);
    * the `chain.call` log (lines 469-471);
    * the poll dump (lines 451-454).
  * So the exported `engine.MaskHeaders` and the cross-package rule are YAGNI.
  * Meanwhile, captured tokens can appear in the URL and the body, which the spec says are unmasked (line 463). That leak path is not covered.
* **Rationale & Recommendation:**
  * Drop `MaskHeaders`. State the rule "no error or log ever includes request header values", and add a test that a header value never appears in an error.
  * Decide explicitly whether captured values in URLs need treatment.

### 9. Unused request setup steps are silently dropped - Severity: 🟡 Major
* **Reviewer Lens:** `zoom-out` (B-M5)
* **Affected Scope:** Lines 312-316, 346
* **Discrepancy Description:**
  * `pendingHeaders` and `pendingQuery` are consumed by "the next send or poll". Nothing says what happens if the next step is a capture, an assertion, or the end of the scenario.
  * In those cases the value is lost without an error, which violates invariant 4 (no silent fallbacks).
* **Rationale & Recommendation:** Add a §5 pre-check rule: a request setup step must be followed, with only other setup steps in between, by a chain send or poll. Otherwise reject it, naming the line.

---

### 10. Q3, Q4 and Q5 are still listed as open - Severity: 🟢 Nit
* **Reviewer Lens:** `zoom-out` (A-N7, B-N1)
* **Affected Scope:** Lines 113-125, which §7, §8 and §10 already answer
* **Rationale & Recommendation:** Move them to a "Decisions" list, so only the questions that are really open remain.

### 11. G6 still uses JSONPath wording - Severity: 🟢 Nit
* **Reviewer Lens:** `zoom-out` (B-N2)
* **Affected Scope:** Lines 70-71, compared with §6 (lines 408-411)
* **Rationale & Recommendation:** "No match or more than one match" should become CEL's failure modes: a missing key, or a null, list or map result.

### 12. Session lifetime and budget: store a deadline, and drop the "`within` fits the remaining budget" check - Severity: 🟢 Nit
* **Reviewer Lens:** `zoom-out` (A-N2, A-N3, B-N3)
* **Affected Scope:** §2 (lines 266-271), §8 (lines 435-437), lines 744-745, file 17 (line 936)
* **Discrepancy Description:**
  * `BeginSession` keeps a context across godog steps, and nobody is named to cancel it.
  * `Resolve` shares the same budget, since `driveOnce` resolves under `runCtx` (`engine.go:442`). A poll that uses the whole remaining budget starves the ledger wait, and the failure then reads as a misleading "run timeout (phase: resolve)".
* **Rationale & Recommendation:**
  * Store `deadline time.Time` on the session, and derive `context.WithDeadline` per `Call` and per `Resolve`.
  * State that the budget covers calls, polls and the trace fetch.
  * Drop the fit check, and let the budget context cancel an over-long poll.

### 13. The query step and the `?` ban could be a literal query in the path - Severity: 🟢 Nit
* **Reviewer Lens:** `zoom-out` (A-N4, B-N4)
* **Affected Scope:** §1 (lines 241-245), line 308, lines 739-740
* **Rationale & Recommendation:**
  * Allow `?k=v` in the path, and escape substituted values by position (`PathEscape` before `?`, `QueryEscape` after).
  * Host safety comes from the `://` ban and the base join, not from the `?` ban.
  * This is optional: the current design is safe.

### 14. A poll condition that fails to evaluate on a 2xx response should fail at once - Severity: 🟢 Nit
* **Reviewer Lens:** `zoom-out` (A-N6, B-N5)
* **Affected Scope:** §8 (lines 448-450)
* **Rationale & Recommendation:**
  * A typo such as `body.stauts` currently burns the whole timeout before it surfaces.
  * Treat an evaluation error as false only on non-2xx responses, and fail at once on 2xx. That matches capture's hard error on a missing key.

### 15. The `{{{{` escape has no named need - Severity: 🟢 Nit
* **Reviewer Lens:** `zoom-out` (A-N5, B-N6)
* **Affected Scope:** Line 391
* **Rationale & Recommendation:** Reject a stray `{{` that is not a valid variable, and add an escape when a real case needs it.

### 16. Pre-check rules 1 and 2 overlap - Severity: 🟢 Nit
* **Reviewer Lens:** `zoom-out` (A-N5)
* **Affected Scope:** §5 rules 1-2 (lines 375-377)
* **Rationale & Recommendation:** With one target per scenario, rule 2 follows from rule 1. Merge the two rules, or state when they differ.

### 17. L3 guard (a) has no stated way to make two traced calls - Severity: 🟢 Nit
* **Reviewer Lens:** `zoom-out` (B-N7)
* **Affected Scope:** Line 995
* **Rationale & Recommendation:**
  * eventflow traces only `POST /orders` (`tracelab/eventflow/api.go:43-44`), and polls are untraced.
  * A forest that passes on the first call but fails on the merged one therefore needs two POSTs in one chain.
  * Say so, or build the guard hermetically (finding 3).

### 18. The middle sections drop to implementation level - Severity: 🟢 Nit
* **Reviewer Lens:** `zoom-out` (A-N8)
* **Affected Scope:** §6 escaping table (lines 396-403), §8 512-byte limit and `xN` format (lines 451-454), file 7 function names (lines 804-812)
* **Rationale & Recommendation:** Move the byte limits and message formats into a `contracts/` note or into the tests.

---

## Unverified items to confirm before slice 1
- **Facade seam sweep.** Neither run checked whether an exported `engine.Session` type enters the facade seam sweep (`TestFacadeNameabilitySweep`, `surface_test.go`).
- **Alternative B.** Nobody checked the claim that "no scenario in the repo has more than one drive step".
- **Delayed shipment in the forest.** Finding 4 assumes the ledger wait pulls the delayed shipment into the merged forest. This is inferred, not tested.
