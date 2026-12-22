# Stage 9: Implementation Readiness, revision 2 re-audit

*   **Target:** `specs/017-http-chains/spec.md`, lines 858–1525.
*   **Reviewers:** `egm-implementation-readiness`, `egm-codebase-details`,
    `egm-style`. Each ran in a fresh context.
*   **Date:** 2026-12-21.
*   **Previous reports:**
    *   `implementation_readiness_report.r1.md` (revision 1);
    *   `implementation_readiness_report.r2a.md` (revision 2, first pass);
    *   `goldfish_review_report.r2a.md` (the 34 fixes applied in between).
*   **Re-audit cap:** this was the one re-audit Stage 9 allows.

## Verdict

**Not ready, but the plan is converging.** Deduplicated:

| Severity | Count |
|---|---|
| 🔴 Blocker | 3 |
| 🟡 Major | 9 |
| 🟢 Nit | 14 |

*   **All four earlier Blockers are fixed.** The reviewers confirmed about 45
    citations, including every line number the last round asked to change.
*   **All three new Blockers came from my fixes in the last round.** I wrote
    them without checking the code they depend on:
    *   a `checkExp` parameter that already exists;
    *   a store method that does not exist;
    *   a test config that falls back to the 5 s settle window.
*   **Verification.** I checked all three against the code in this context, and
    all three claims hold. The source for each is cited under its item below.
*   **Majors.** Most are seams in the API that the plan uses but never
    defines: how the steps get the URL, the session deadline and `Capture`.

## 🔴 Blockers

**S1. The new `checkExp` parameter collides with an existing one.** Item 9,
§4.

*   **Code:** `checkExp(name, exp, sensitive bool)` already exists
    (`steps.go:295`).
    *   `check` passes `false` and `checkSensitive` passes `true`
        (`steps.go:273-284`).
    *   `comparatorSatisfiedByDoc` passes `true` (`steps.go:709`).
*   **What breaks:** "checkOutput = checkExp(name, exp, false)" is just `check`,
    and "existing callers pass true" would make every `check` call sensitive.
*   **Fix:**
    *   Change the signature to `checkExp(name, exp, sensitive, needTrace bool)`.
    *   `check` becomes `(…, false, true)` and `checkSensitive` becomes
        `(…, true, true)`.
    *   `comparatorSatisfiedByDoc` becomes `(…, true, true)`.
    *   `checkOutput` is `(…, false, false)`.
    *   The `the run satisfies` handlers (`steps.go:618`, `:625`) call
        `checkExp("cel", exp, false, needs)`, where `needs` comes from
        `NeedsTrace`.

Raised by: readiness B1, codebase B1.

**S2. `recordingStore` does not implement `core.TraceStore`.** Item 20.

*   **Code:** the interface has `FetchPayload`, `DecodePayload`, `Query` and
    `Caps` (`core.go:297-311`). It has no `GetByID`.
*   **What breaks:** the stability poll compares payload bytes, so they must be
    deterministic.
*   **Fix:** name the four methods. Copy the canonical `json.Marshal`
    encoding and the `DecodePayload` logic from `InMemStore`
    (`filestore.go:115-165`), and guard the map with a mutex.

Raised by: readiness M6, codebase B2.

**S3. The L3 target falls back to a 5 s settle window, so guard (a) fails
before any mutation.** Item 20.

*   **Code:** an http target with no `completeness` block settles for 5 s
    (`config.go:194-197`). The correlator waits for that window
    (`correlate.go:329`), but item 20 sets `PollConfig.Timeout` to 1 s.
*   **Fix:** give the exact `config.Config` literal:
    *   target `api`;
    *   `base_url` set to the server URL;
    *   `Completeness.SettleRaw: "0s"`;
    *   `MaxConcurrency: 1`;
    *   `OTLPEndpoint: "x"`.

    It must pass through `mustResolve`.

Raised by: readiness M6, codebase B3.

## 🟡 Majors

**S4. `acquireSlot` cannot build the error it promises.** Item 1.

*   `budgetTimeout(ctx, runCtx, target, "drive", budget)` needs both contexts
    and the `RunBudget` (`engine.go:407-431`, `:461-466`).
*   **Fix:**
    *   Signature: `acquireSlot(parent, run context.Context, target, phase string, budget config.RunBudget) (release func(), err error)`.
    *   The helper also does the re-check after acquiring
        (`engine.go:424-431`).
    *   Cite `:407`.

Raised by: readiness M1, codebase M1.

**S5. The steps cannot render `<url>` in their errors.** §4, §7, items 8 and
18.

*   `Session.Call` returns only `core.Output`, and the URL join lives inside
    the session.
*   **Fix:** add `func (s *Session) URL(path string) (string, error)` to §2 and
    test it in item 6. `Call` uses the same function.

Raised by: readiness M2.

**S6. The poll cannot see the session deadline, and a timeout in flight has
no defined error.** §7, item 18.

*   **Fix:**
    *   add `Session.Deadline() (time.Time, bool)`;
    *   the poll's deadline is the earlier of `start + within`, measured with
        `w.now`, and the session deadline;
    *   each attempt runs under a real `context.WithDeadline`;
    *   a deadline error during a poll produces the §7 timeout message, not
        the transport-error row.

Raised by: readiness M4, codebase M2.

**S7. `doCall` has no signature, and the poll cannot reuse it as described.**
Items 8 and 18.

*   **Fix:** split `doCall` into two helpers:
    *   `beginCall() (k int, sess *engine.Session, err error)`, which
        increments the counter, begins the session and consumes the pending
        setup;
    *   `finishCall(k int, req engine.Request, out core.Output, err error) error`,
        which sets the evidence and builds the error.

    Sends apply the status rule between the two calls; the poll loops between
    them.

Raised by: readiness M3, codebase M9.

**S8. The timeout message format is not exact enough to assert.** §7, item 19.

*   **Fix:**
    *   statuses are listed in ascending code order;
    *   `<elapsed>` is `time.Duration.Round(time.Millisecond).String()`;
    *   the body is cut to its first 512 bytes, then passed through
        `strconv.Quote`.

Raised by: readiness M4.

**S9. The capture handler has no typed path to `Capture`, and capture errors
have no text.** Item 18.

*   **Fix:**
    *   add `Capture(expr string, out core.Output) (string, error)` to
        `ChainCEL`;
    *   the error format is `call #k: save %q from %s: %v`.

Raised by: readiness M5.

**S10. Finding messages have no templates.** §5, items 10, 13 and 20.

*   The L3 tests match on the class, but the runtime error carries only the
    message.
*   **Fix:** every chain message starts with its class, as `<class>: …`. Give
    one template per class in §5.

Raised by: readiness M7.

**S11. Two oracles are specified wrongly: the routing test and the probe's
group check.** Items 11 and 12.

*   **Routing test (item 12):**
    *   restrict it to rows with `effect == effectAssert`, excluding the
        capture row;
    *   prime the world with one send;
    *   test the `the run satisfies` rows with the fixed expressions
        `status == 200` (zero `Resolve` calls) and `tokens < 10` (one);
    *   the oracle is zero `Resolve` calls if and only if `outputOnly`.
*   **Probe group check (item 11):** the new condition is that rows matching
    `^\^I (send|poll) ` must not be `effectAssert`. The capture row is in the
    Chain group and is an assert by design.

Raised by: readiness M8, codebase M4, codebase M5.

**S12. In `validate.go`, `cfg` is out of scope at line 167.** Item 14.

*   **Fix:**
    *   compute `modes := engine.TargetModes(cfg)` in the success branch at
        `:117`, beside `known`;
    *   `run.go` uses `eng.TargetModes()`.

Raised by: readiness N2, codebase M3.

## 🟢 Nits

1.  **Chain-row examples.** They must hold no `{{`. Pin the literal examples.
    The probe drops the keyword and uses only the first line. (Readiness N4,
    codebase N1.)
2.  **Chain group position.** Pin it before the Extend row. (Codebase N2.)
3.  **`golden-green.txt`.** It has no update switch; it is regenerated by
    hand. (Codebase N3.)
4.  **Reserved-header rationale.** The driver overwrites only `baggage` (and
    only when non-empty) and `X-Scenario`. The `%q` in the error is the
    canonical key. (Codebase N4.)
5.  **Trailing slash.** Use `strings.TrimRight(u, "/")`. The URL check uses
    `url.Parse`:
    *   scheme is `http` or `https`;
    *   `Host` is not empty;
    *   no query (`RawQuery` empty and `ForceQuery` false);
    *   no fragment.

    (Readiness N7, codebase N5.)
6.  **Missing files in item 6.** It also touches `engine.go`, for the new
    field, and `build.go:141`. (Readiness N3.)
7.  **`queueHeader`.** It canonicalizes the name on insert, and the last write
    wins. (Readiness N6.)
8.  **Unstated error texts.** These still need exact wording:
    *   a transport error on a step;
    *   `BeginSession` failing as a step error;
    *   `ensureTrace` failing;
    *   `every` or `within` rejected;
    *   each `substitute` error.

    (Readiness N5.)
9.  **`chainCEL` scope.** `cel` is a built-in that cannot be replaced
    (`build.go:266`), so this is an invariant. State that a failure fails
    every scenario, and that validate reports it once. (Readiness N1.)
10. **`verify.sh`.** Give the literal `suite()` line, and add `feature` to the
    `read -r` line. (Readiness N8.)
11. **G5 baseline.** Compare each line's status and label. Match the reason
    on the `want` text, because reasons include measured values.
    (Readiness N9.)
12. **Mutation proofs in item 18.** List the guards they cover in slice 3.
    (Style M3.)
13. **Outcomes for every test row.** Item 17 (capture inputs), item 13
    (`substitute` inputs) and item 19 (the 404 then 200 case) need an outcome
    on each row. (Style M2, N13.)
14. **Wording.** Slice 2 classes (S10 resolves it), one noun for "mutation",
    "VERIFY log", "immediately after", "Follow-up", "Implement §2, which
    covers", "capitalization", "expected values", sentence order in item 8,
    the context-aware sleep, the duplicate sentence in item 20, and the three
    phrasings at lines 1465/1474/1523. (Style M1, N4–N12, N14–N16.)

## Traceability

| Item | Readiness | Codebase | Style |
|---|---|---|---|
| S1 | B1 | B1 | |
| S2 | M6 | B2 | |
| S3 | M6 | B3 | |
| S4 | M1 | M1 | |
| S5 | M2 | | |
| S6 | M4 | M2 | |
| S7 | M3 | | |
| S8 | M4 | | |
| S9 | M5 | | |
| S10 | M7 | | M1 |
| S11 | M8 | M4, M5 | |
| S12 | N2 | M3 | |
| Nits | N1, N3–N9 | N1–N6 | M2, M3, N4–N16 |
