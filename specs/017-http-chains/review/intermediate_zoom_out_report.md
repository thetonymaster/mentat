# Goldfish Review Report: Stage 8, Intermediate Zoom Out

**Target:** `specs/017-http-chains/spec.md` (`1-1064`), unedited since Stage 5
**Reviewer lens:** `egm-zoom-out` (one instance)
**Inputs:** `review/zoom_out_report.md` (Stage 5), `review/comprehension_report.md` (Comp), `review/critic_report.md` (Critic)
**Verdict:** approve with changes. No new Blocker.

**Main point.** Many Comprehension and Critic fixes add detail to mechanisms that Stage 5 already proposed to delete or shrink. Apply the Stage 5 simplifications first, especially F1, F8, F12, F13 and F15. About a dozen later findings then go away instead of growing the spec.

**Counts:** 🔴 0 · 🟡 17 · 🟢 5 (includes 1 process item)

**Verification.** The reviewer read the code it cites below. The synthesizer re-read two of those spots, `steps.go:162-183` (the After hook gets its verdict only from `stepErr` and returns nil) and `comparator/cel.go:181-189` (`parseBody` is shared and decodes numbers as float64). Both match the reviewer's account. Claims marked *inferred* are reasoning, not reads.

---

## Severity changes to prior findings

| Finding | From | To | Why |
|---|---|---|---|
| Stage 5 F13 (query in the path) | 🟢 | 🟡 | It removes the query step, `pendingQuery`, the `?` ban, a pre-check case and most of Comp M10 (see A5) |
| Stage 5 F1 (expected-status setup) | 🟡 | 🟡, apply first | It absorbs Comp M4, Critic M12 and part of Comp M5 (see A1) |
| Critic B1 (`base_url` changes the public surface) | 🔴 | 🟡 | The claim is right but the design is unaffected: one additive field, a corrected sentence and a regenerated golden (see A18) |
| Comp B1 (target-step rule) | 🔴 | 🟡 | One pre-check rule using an existing step closes it (see A19) |
| Stage 5 F8 (masking) | 🟡 | 🟡 | Unchanged. It also absorbs Critic M9 and Comp Nit 1 (see A10) |

---

## 🟡 Major

### A1. Do the F1 swap and drop the edge-case design for `unchecked`
* **Scope:** spec 344-345, 358-366, 827-829, 1025-1026. Concerns Comp M4, Comp M5 (part), Critic M12, Stage 5 F1.
* **Problem:** Comp M4 wants four additions to the deferred status check:
  - a list of the steps allowed between a call and its status check;
  - a status range;
  - named handlers;
  - a fallback design in case a failure in `After` does not affect godog's exit status.
  
  Critic M12 promotes the After-hook doubt to Q7. Verified: the hook gets its verdict only from `stepErr` and always returns nil (`steps.go:162-183`). So the design depends on behaviour nobody has checked.
* **Fix:**
  - Adopt F1: an expected-status setup step, and the send fails at once on any non-2xx status it was not told to expect.
  - A poll never triggers this guard, because its condition is the check.
  - This removes Comp M4, Critic M12, the M5 question about `unchecked` during a poll, the `w.unchecked` field and the research.md item.

### A2. Reject the poll count key; cut the timing text to one sentence
* **Scope:** spec 451-454, 652-653. Concerns Comp M6, Critic N18, Stage 5 F18.
* **Problem:** the proposed key is "status plus each top-level `body.<ident>` the condition references, %q, `error=<msg>`". That is new CEL reference analysis whose only consumer is an error message. The need in the brief is to tell a slow system from one stuck in the wrong state (`concepts_brief.md:100-102`). A histogram of status codes plus the last body meets that need (*inferred*).
* **Fix:**
  - The timeout error lists the number of attempts, the elapsed time, a count per status code and the last response.
  - Timing takes one sentence: "the first attempt is immediate, attempts are sent `every` apart, the deadline context bounds both the loop and any in-flight attempt, and the maximum is ⌊within/every⌋+1 attempts."
  - No pseudocode.

### A3. Treat the capture-typing findings as one small rule set
* **Scope:** spec 401-413, 417-419, 892-893. Concerns Comp M7, Comp M8, Critic M6, Critic M7, Stage 5 F7.
* **Reject three proposed fixes:**
  - **`UseNumber` (Critic M6).** `parseBody` is shared with the existing `the run satisfies` path (`cel.go:181-189`, verified). Decoding into `json.Number` would change how existing numeric CEL expressions evaluate, which breaks G5 (*inferred*).
  - **Storing the type next to the string (Critic M6, Comp M7 option 2).** It is a second representation that only exists to make "numbers pass through unchanged" true.
  - **Choosing the escaping by Content-Type (Critic M7).** This is speculative, since every CUJ body is JSON.
* **Fix (one paragraph in the spec):**
  - The compile step accepts `dyn` or a scalar type. Evaluation checks that the result is a scalar (F7).
  - Allowed types are string, int, uint, double and bool.
  - A double that is a whole number within ±2^53 is formatted with `FormatFloat(v,'f',-1,64)`. Any other double is a named error. This closes the precision loss on large ids without changing the decoder.
  - Values are always inserted with JSON-string escaping and no added quotes, so the author writes the quotes. `"qty":{{n}}` works because a numeric string escapes to itself.
  - Add "non-JSON bodies with substituted values" to Non-Goals.

### A5. Put the query in the path (F13); shrink the RunSpec table
* **Scope:** spec 256-282, 308, 312-316, 346. Concerns Comp M10, Stage 5 F13, Stage 5 F9, Critic M8.
* **Problem:** most of Comp M10's query sub-questions exist only because of the separate query setup step:
  - Add vs Set for repeated names;
  - `?` on an empty query;
  - pending query values left over at the end.
* **Fix:**
  - Allow a literal `?k={{v}}` in the path and escape each value by its position. This removes one step row, `pendingQuery`, the `?` ban, a pre-check case and half of the leftover-setup problem.
  - The rest of M10 fits in three bullets:
    1. `Body` goes to `RunSpec.Input`.
    2. `Command` is empty, which defines the `X-Scenario` value (*inferred*; based on Comp's citation of `core.go:231`, not re-read).
    3. Request headers are overlaid after `http.CanonicalHeaderKey`.
  - Worked URL examples go in the existing session_test table (spec 765-769), not in the main text.

### A7. No `Session.Close()` and no reserved time for resolve; adopt F12
* **Scope:** spec 266-271, 286-289, 435-437. Concerns Comp M12, Critic M1, Stage 5 F12.
* **Problem:** Comp M12 and Critic M1 both add `Session.Close()`, and Critic also wants a slice of the budget reserved for resolve.
* **Fix:**
  - The session stores a `deadline time.Time` and derives `context.WithDeadline` for each `Call` and each `Resolve`. No long-lived context exists, so nothing needs closing.
  - No reservation is needed:
    - Resolve already runs under the run budget today (`engine.go:442`, verified).
    - The correlator has its own `Poll.Timeout` deadline (`correlate.go:169`, verified).
    - Dropping the "within fits the remaining budget" check (F12) is simpler than adding a reservation.
  - Two more sentences cover the rest:
    - A resolve error maps to `Failed/FailureKind=resolve` exactly as at `engine.go:443-449`. The error is cached and not retried.
    - An assertion that reads the trace with no earlier traced send is a pre-check error (this folds in Critic N12).

### A8. Make chains on strict-mode targets a pre-check error
* **Scope:** spec 247-296. Concerns Critic M2.
* **Problem:** strict mode fails hard on two or more sentinels (`correlate.go:255-258`, verified), so a chain with several calls breaks. Critic's fix, "cover each mode explicitly, add a test for each mode", is more than needed.
* **Fix:**
  - Reject chain steps on targets with `completeness.mode: strict`, and list this under Non-Goals.
  - Add one sentence each on settle and ledger: both start at the lazy `Resolve` after the last call, which is what the brief wanted (`concepts_brief.md:45-46`).
  - Add one test, for the strict-mode rejection.

### A9. Redirects: fix the wording, not the driver
* **Scope:** spec 91, 243-245. Concerns Critic M10.
* **Problem:** the driver uses a default `http.Client` (`http.go:40`, verified). Adding `CheckRedirect` only for session calls needs a new driver option, which breaks the "driver: no change" row. Changing it for all requests breaks G5 for existing `url` targets (*inferred*).
* **Fix:**
  - Reword line 244 to "the request is sent to the configured host; redirects are followed as for today's targets".
  - Keep "redirects" as a Non-Goal. The final status is the one judged, as today.

### A10. Do not mask every captured value; merge with F8
* **Scope:** spec 458-474, 647-650. Concerns Critic M9, Stage 5 F8, Comp Nit 1.
* **Problem:** Critic M9 wants every captured value masked wherever it appears. Tracking captured values through every rendered string is real machinery. v1 has no designed path that captures a secret: response headers cannot be captured (Q1), and login and token flows are a Non-Goal (line 89).
* **Fix:**
  - Drop `MaskHeaders` (F8).
  - Change the NFR to two statements:
    - no error or log includes request header values;
    - captured values and URLs appear unmasked in errors and the report, so secrets must not go there in v1.
  - Record the second statement in the risk table (A12).

### A11. Drop the call log from every error message
* **Scope:** spec 143-144, 342-343, 413, 460, 469-472. Concerns Comp M11, Comp Nit 5, Critic N17, Stage 5 F8.
* **Problem:**
  - CUJ 1 promises that every failure lists all calls made so far. That needs `calls []callRecord`, a block format, an owner for it, and masking.
  - The same data is already logged as `chain.call` through the opt-in logger (§9).
* **Fix:**
  - A call error names only its own call: `call #k: METHOD url → status`.
  - A poll timeout names its attempts (A2).
  - Pre-check errors keep the `scenario-init:`/Finding form.
  - `calls` becomes a counter, and the claim that it "records both captures" is removed.
  - Only two runtime error formats remain (call and poll), so Comp M11's per-class format catalogue is no longer needed.

### A12. Add a Risks & Mitigations section with four or five rows
* **Scope:** new section. Concerns Critic M11.
* **Problem:** the standard requires the section. Most of the risks Critic lists are already resolved by A1, A3, A8 and A9, so they should not be listed.
* **Fix:** add these rows:
  1. Q1/Q2: the real system's auth and tracing are unknown.
  2. Scope creep toward a general REST tool (`concepts_brief.md:157-167`). Mitigation: the Non-Goals.
  3. The CEL capture syntax becomes hard to change once feature files depend on it.
  4. The live proof runs outside CI. Accepted, because the L3 tests are hermetic (F3).
  5. The unmasked-values statement from A10.

### A14. Do not put full regexes in the spec; put the CEL last in the capture step
* **Scope:** spec 303-310. Concerns Comp M1.
* **Problem:**
  - Full anchored regexes are low-level detail. `docs/steps.md` is generated from `stepDefs`, and the drift and `Intersects` tests already guard the patterns.
  - The only real ambiguity is free CEL text in the middle of a pattern, as in capture: `I save the response value <CEL> as "<name>"`.
* **Fix:**
  - Change capture to `I save "<name>" from <CEL>`, with `<name>` matching `[A-Za-z_][A-Za-z0-9_]*`. This mirrors poll and removes the greedy/lazy question.
  - Specify the duration token: `ParseDuration` syntax, no spaces. Fix CUJ 2's `200 ms` and `10 s` to match.
  - Leave exact regexes to the code and tests.

### A15. Line numbers: relax the runtime promise instead of building a map
* **Scope:** spec 69, 189, 362, 382-383, 460. Concerns Comp M2, Critic M4.
* **Problem:** at runtime `Source.Line` is nil. Only validate fills it, from the GherkinDocument (`precheck.go:29-39`, verified). Comp and Critic would add a node-id-to-line map in the runner to keep the promise.
* **Fix:**
  - With F5 (`ChainFindings` returns `[]Finding`), `mentat validate` reports line numbers through the existing `Source`.
  - Runtime errors name the step text and `call #k` instead.
  - Change G6 and CUJ 5 to match. No new mechanism.

### A16. Invert `readsTrace` to `outputOnly`; reject the drift test
* **Scope:** spec 320-329, 790-795, 896-898. Concerns Comp M3, Stage 5 F2.
* **Fix:**
  - Use `outputOnly bool`, so the zero value means "reads the trace", which is the safe default. Keep the closed list of output-only rows short and name each one.
  - For `the run satisfies`, output-only means the expression references no member of `traceVars` (`cel.go:103`, verified). File 14's new "references only status/body/bodyText" helper is then unnecessary.
  - Reject the alternative drift test that every assert row sets the flag.

### A17. Fill `w.ev` and `w.evs[0]` after every call so `checkExp` needs no chain branch
* **Scope:** spec 348-356, 824-826. Concerns Critic M3, Comp M12 (the `w.evs` part).
* **Problem:** `checkExp` returns "no run driven" when `len(w.evs)==0` (`steps.go:296-297`, verified).
* **Fix:**
  - After every chain call, set `w.ev = w.evs[0] = {RunID, Output: w.last}`, and let `ensureTrace` fill in `Trace`.
  - `checkExp` then only calls `ensureTrace` for rows that are not output-only.
  - The report gets a run id and an output even for chains that never resolve.

### A18. `base_url` does change the public surface; correct the sentence
* **Scope:** spec 200-205, 225-239, 659-665. Concerns Critic B1 (downgraded from 🔴).
* **Problem:** `mentat.go:233` aliases `config.HTTP`, and the golden lists its fields (`public-surface.golden:60-62`), both verified. So line 205 is false.
* **Fix:** correct the sentence and say the golden gets regenerated. The change is one additive field, which the existing stability process handles.

### A19. Merge Comp B1 and Critic N11 into one pre-check rule
* **Scope:** pre-check rules. Concerns Comp B1 (downgraded from 🔴), Critic N11, Stage 5 F16.
* **Fix:** add the rule: "a chain scenario has exactly one `the service target "X"` step, before its first chain step. X must be an http target with `base_url` and not in strict mode (A8)."
  - The target step is already `effectSetup`, so rule 2 is unaffected.
  - Rules 1 and 2 then collapse into one (F16).

### B2. Rewrite §4's world state after the deletions, not field by field
* **Scope:** spec 336-346.
* **Problem:** applying A1, A5, A11 and A17 removes `unchecked`, `pendingQuery`, `calls` and the special evidence path in `checkExp`. The fields that remain are `sess`, `vars`, `last`, `pendingHeaders`, one expected-status value and a call counter.
* **Fix:** rewrite §4 once, after those decisions. Patching it now would attach the Comprehension edge-case answers to fields that are about to disappear.

---

## 🟢 Nit

### A4. Shrink the tokenizer grammar to one rule and drop the escape
* **Scope:** spec 390-393. Concerns Comp M9, Critic M16 (escape part), Stage 5 F15.
* **Fix:** use one rule: "every `{{` must begin a valid `{{name}}`; anything else is an error naming the text. Rule 6 scans the text and docstring of every chain step."
  - Dropping `{{{{` (F15) also removes Critic's questions about how to write `}}` and what `{{{{x}}` produces.
  - No catalogue of messages per case.

### A6. Leftover setup steps: keep the pre-check, drop the After check
* **Scope:** spec 312-316. Concerns Critic M8.
* **Fix:** keep only the static pre-check. An After check duplicates it and brings back the After-hook failure that A1 removes. State that pending headers apply to every attempt of a poll.

### A13. No new Alternatives J, K and L
* **Scope:** spec 489-641. Concerns Critic M16.
* **Fix:** do not add three Pros/Cons/Reason blocks for decisions that each take one line.
  - Fold Q4 (the existing equals/contains matchers) into Alternative F as one bullet.
  - Q5 is already in §10.
  - Explain the `{{name}}` token choice in one sentence citing `concepts_brief.md:106-108`.

### A20. Poll evaluation errors: use F14, not N13
* **Scope:** poll section. Concerns Critic N13.
* **Fix:** fail at the first evaluation error on a 2xx response (Stage 5 F14). Critic's "fail after N errored attempts" adds a counter and a threshold that nothing justifies.

### B1. Delete pre-check rule 4 (pinned run)
* **Scope:** spec 380, 748. Concerns Critic N10.
* **Problem:** `BeginSession` already refuses a pinned run (spec 267-268). The static validator has no pinned run to check. Rule 4 is the only reason anyone would need a getter for the private `Engine.pinned` field.
* **Fix:** delete rule 4 and keep only the runtime refusal.

---

## Process: B3. Make deletions before clarifications in the next revision

Apply Stage 5 F1, F3, F8, F12, F13 and F15 first. These later findings then disappear:
- Comprehension: M4, M9 (escape part), M10 (query part), M11, M12 (`Close` part) and M14 (Q6).
- Critic: M1 (`Close` part), M8 (After check), M9, M12, M14 and M16 (escape part).

If those findings are patched one by one first, the spec grows by about a third, mostly to specify mechanisms it later deletes (*inferred* from the overlap).
