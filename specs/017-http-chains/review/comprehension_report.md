# Goldfish Review Report: Stage 6, Comprehension Test

**Target:** `specs/017-http-chains/spec.md`. FeatureRange is lines 1-696 and DetailedRange is lines 697-1064. Both were reviewed.
**Reviewers:** two independent instances of `egm-comprehension` (A and B), working from `agents/comprehension.md` and `resources/document_standards/re-implementation-standard.md`.
**Verdict:** the spec cannot yet be re-implemented without guessing. There is 1 Blocker, 14 Majors and 10 Nits after deduplication.

The tags (A), (B) and (A+B) show which instance raised each finding. A finding both instances raised independently has the highest confidence. I spot-checked these claims against the files: the "Pattern (shortened)" header (line 303), "200 ms" (line 150), the bare `readsTrace bool` (lines 320 and 790), the two different `checkChain` signatures (lines 370 and 835), the universal error prefix (line 460), the "Numbers pass through unchanged" wording (lines 401-403), and precheck.go:31-33, where the scenario-init hook leaves `Line` nil. All of them are accurate.

---

## 🔴 Blocker

### B1. Nothing says how a chain scenario picks its target (A+B)
* **Lines:** 212, 252, 266-271, 375-376, 835
* **Problem:** `BeginSession(ctx, target)` needs a target name, and pre-check rule 1 needs to know whether that target uses `url` or `base_url`. The chain step patterns (lines 305-310) carry no target name, and no CUJ shows where the name comes from. A re-implementer would guess that the existing `the service target "X"` step chooses it (metadata.go:141, precheck.go `reTarget`), but nothing confirms this. Four cases are left undefined:
  * the scenario has no target step;
  * the target step comes after the first chain step;
  * the target changes mid-chain;
  * the target step counts as an "old drive step" under rule 2.

  The `adapterAndURLMode` parameter in the signature at line 835 is never defined.
* **Evidence:** line 212 has "`sess = BeginSession(target)`". Line 375 has "chain steps on a target that has `url` and no `base_url`".
* **Fix:** state the rule. For example: "a chain scenario must contain exactly one `the service target "X"` step before its first chain step. X must be an http target with `base_url`. Anything else is a pre-check error that names the line." Then define how `adapterAndURLMode` is derived.

---

## 🟡 Major

### M1. Exact step regexes are not specified (A+B)
* **Lines:** 303-310, 796-797, 914-915
* **Problem:** the table header says "Pattern (shortened)" and uses placeholders such as `<CEL>`, `<dur>`, `<METHOD>` and `<path>`. That leaves these questions open:
  * Greedy or lazy matching when the CEL text contains `as "` or `within`.
  * The duration grammar. CUJ 2 at line 150 writes `200 ms` and `10 s`, which `time.ParseDuration` rejects.
  * Whether the body row and the no-body row share one method set.
  * Whether `HEAD ... with body:` is allowed.
  * Whether capture names must match `[A-Za-z_][A-Za-z0-9_]*`. If not, a name like `as "order-id"` can never be referenced.

  These patterns are the public contract: `docs/steps.md`, the `Intersects` overlap checks and the drift test all depend on them.
* **Fix:** give the full anchored Go regex for each of the six rows, with capture groups, the duration sub-regex and the name rule, plus one example sentence per row. Fix CUJ 2 to write `200ms`.

### M2. No source for step line numbers in pre-check and runtime errors (A+B)
* **Lines:** 69, 189, 342, 362, 382-383, 460, 836-837
* **Problem:** every chain error must name "line L". precheck.go:31-33 says the scenario-init hook leaves `Line` nil. godog's Before and step hooks receive pickles, which carry AST node ids but no lines. Nothing says how `checkChain` or the runtime `call #k (line L)` obtains a line number.
* **Fix:** name the source, for example a node-id-to-line map built from the parsed GherkinDocument, and say who passes it to `sc.Before` and to the step handlers. The alternative is to relax the requirement to step text plus step index.

### M3. `readsTrace bool` has an unsafe zero value and cannot decide per expression (A+B)
* **Lines:** 320-329, 790-795, 824-826, 896-898
* **Problem:** two separate faults.
  * A new Go bool defaults to `false`, which means "response-only". Any row nobody updates, now or later, silently skips the trace fetch. That breaks invariant 4 (no silent fallbacks).
  * `the run satisfies` is said to "decide per expression" (line 794), which one static field on a row cannot express.
* **Related problem:** "`json-contains` and `matches schema`" (lines 323 and 792) matches several rows in metadata.go (292, 299, 313, 327). The tool-result and span-attribute rows read spans. "`result` matchers whose source is the output" (lines 324 and 793) names no rows at all.
* **Fix:**
  * Invert the flag to `outputOnly bool` so the zero value is the safe one, or require a drift test that every assert row sets the flag.
  * Define the `satisfies` override as a function of the CEL references.
  * List the exact patterns that are marked output-only.

### M4. The unchecked-status rule is ambiguous at its edges, and the plan does not say where it is enforced (A+B)
* **Lines:** 344-345, 358-366, 814, 827-829, 853-854, 1025-1026
* **Problem:** "anything other than a status step comes next" leaves these cases open:
  * whether header or query setup steps and output-only assertions such as `json-contains` on a 404 body may come between a non-2xx call and its status check;
  * whether 1xx and 3xx count as "not 2xx" (redirects are not followed, so a 302 would trip the rule);
  * which exact pattern counts as "the status step";
  * whether a failing `the response status is 200` on a 404 clears the marker.

  Files 7 and 8 only say "sets and clears" and "sc.After marks failed". No file says which handlers check `w.unchecked`, or whether `After` stays quiet when an earlier step already failed. The design also rests on an unverified godog property (lines 365-366) and gives no fallback.
* **Fix:**
  * List the step effects that may sit between a call and its status check.
  * Define the status range.
  * Name the handlers that perform the check.
  * Say that `After` checks only when nothing has failed yet.
  * Give a fallback design if a failure in `After` does not turn the suite status non-zero.

### M5. How a poll interacts with call numbering, the call log and `unchecked` (A+B)
* **Lines:** 340-345, 358-361, 440-450, 469-471
* **Problem:** four things are unstated:
  * whether each poll attempt gets its own `call #k`, `callRecord` and `chain.call` log line;
  * whether intermediate non-2xx attempts set `unchecked`, given that line 445 says a 404 during a poll is expected;
  * whether a match on a non-2xx response (`until status == 404`) leaves `unchecked` set;
  * whether `w.last` is updated on timeout.
* **Fix:** state, for example: "a poll is one callRecord with an attempt count. Each attempt is logged. Only the matching attempt feeds `unchecked`. On timeout, `w.last` holds the final attempt."

### M6. Poll timing semantics and the "values seen" error are undefined (A+B)
* **Lines:** 434-454, 652-653, 918, 934-935
* **Problem:** the timing rules are missing:
  * whether the first attempt runs immediately;
  * whether `every` is measured start-to-start or end-to-start;
  * whether an attempt still in flight at the deadline is cancelled;
  * whether there is a per-attempt timeout.

  The NFR bound "at most `within / every` requests" is off by one if the first attempt is immediate. It is also unclear whether the `every`/`within` range checks run in the pre-check or at runtime: line 385 versus test line 935.

  The timeout example `status=200 body.status="paid" ×47` assumes Mentat knows which fields the condition reads, but no counting key is defined for an arbitrary CEL condition, and nothing says how evaluation errors are counted.
* **Fix:**
  * Write the loop as pseudocode, with the deadline check.
  * Correct the NFR bound and say which checks are static.
  * Define the count key, for example "status plus each top-level `body.<ident>` the condition references, rendered with %q; evaluation errors are counted as `error=<msg>`".
  * Give a full sample timeout message.

### M7. Body substitution escaping contradicts itself (A+B)
* **Lines:** 401-403, 406-407
* **Problem:** captures are "stored as its string form" (line 407), so the integer 123 and the string "123" become indistinguishable. "Numbers pass through unchanged" therefore cannot be applied. Three things are unstated:
  * whether substitution adds quotes or only escapes;
  * what happens to a value placed outside quotes, as in `"qty": {{n}}`;
  * whether non-JSON bodies still get JSON escaping.
* **Fix:** say that values are always inserted with JSON-string escaping and no added quotes, so the author writes the quotes. Alternatively, keep the CEL type with each variable and define escaping per type. Add worked examples for:
  * `"id":"{{id}}"`
  * `"qty":{{n}}`
  * a value containing `"`
  * a form body

### M8. Capture types, their string forms and the CEL entry points are inconsistent (A+B)
* **Lines:** 406-411, 417-425, 892-893
* **Problem:**
  * §6 lists string, integer, double and bool. §7 and file 14 add uint.
  * No string form is given for doubles (`1e+06` or `1000000`, `1.0` or `1`) or for uint.
  * With `body` dynamically typed, list and map results can only be rejected at evaluation time, but file 14 reads like a compile-time check.
  * It is not stated that the poll condition uses `Compile` (bool) while capture uses `CompileValue`.
  * Neither the evaluation entry point over `core.Output` nor the pre-check's compile path is named (the `cel` comparator, as `compileRunCEL` uses at precheck.go:281, or `internal/cel`).
* **Fix:**
  * Give one type list.
  * Give a formatting rule per type, for example `strconv.FormatFloat(v,'g',-1,64)`.
  * Say for each check whether it runs at compile time or at runtime.
  * Name the compile and evaluation functions.

### M9. Malformed placeholders have no defined behaviour (A+B)
* **Lines:** 390-395, 847
* **Problem:** only `{{name}}` and `{{{{` are defined. Behaviour is unstated for:
  * `{{ id }}` with spaces;
  * `{{1x}}`;
  * an unmatched `{{`;
  * a stray `}}`;
  * a JSON body that legitimately contains `{{`.

  It is also not stated whether pre-check rule 6 scans docstring bodies and setup steps.
* **Fix:** give the tokenizer grammar, the error message for each malformed case, and the exact scope of the rule 6 scan.

### M10. `Request` to `RunSpec` mapping and pending header/query semantics are incomplete (A+B)
* **Lines:** 256-282, 307-316, 346, 399
* **Problem:**
  * The `Call` bullets do not say that `Body` goes into `RunSpec.Input`.
  * They do not say what `Command` is set to. The http adapter derives `X-Scenario` from `--scenario` in it (core.go:231), so the header value on chain calls is undefined.
  * They do not say which `test.scenario` and `test.case` tags are copied. `cor.Inject` sets only `test.run.id` (correlate.go:92-96).
  * They do not say how `Target`, `Adapter`, `KillGrace` and `Extract` are filled.
  * `HTTPSpec` has no query field (core.go:252-256). Line 399 says the query uses "`url.Values` encoding" but says nothing about repeated names (Add or Set) or `?` on an empty query.
  * Headers have no rule for repeated names, case-insensitive overlay onto target headers (`map[string]string` would send both `content-type` and `Content-Type`), whether polls apply pending values to every attempt, or setup steps left pending at the end of the scenario.
* **Fix:** add a field-by-field `RunSpec` table and one worked URL example, for base `http://h/api/v2/` plus `/orders/{{id}}` plus query `a=1&b=x y`. Add rules for repeated names, canonical header overlay and leftover pending setup, the last as a pre-check rule.

### M11. Error formats conflict with each other, and the call-log attachment is never planned (A+B)
* **Lines:** 143-144, 189-190, 266-268, 460, 472, 835-837
* **Problem:** "Every chain error starts with `call #k (line L): METHOD <url>`" cannot hold for these errors, because no call exists when they fire:
  * pre-check errors, which use `scenario-init:`;
  * `BeginSession` refusals;
  * duration validation errors;
  * `Resolve` errors.

  CUJ 1 and §9 say failure messages list the calls made so far. Neither the block's format nor which failures carry it (trace assertions from `checkExp`?) is given, and no detailed file implements it.
* **Fix:** define one error format per class (pre-check, session, call, capture, poll, resolve) with a literal example of each. Define the appended call-log block. Assign the work to file 7 or file 8.

### M12. Resolve failure, untraced-only chains and the session lifetime are unspecified (A+B)
* **Lines:** 252-271, 286-289, 352-356, 435-437, 745, 771, 812-813
* **Problem:**
  * It is not said whether a `Resolve` error becomes `Evidence.Failed` with `FailureKind: "resolve"` as today, or whether a second trace assertion retries it or gets the cached error.
  * "Before any Call" (line 288) does not cover a session whose calls were all untraced polls. Tempo would then time out with "no trace".
  * It is not said what `w.evs` and `report.Derive` receive for a chain that never reads the trace.
  * When the budget clock starts is not stated.
  * Behaviour with no run budget set is not stated.
  * No error text is given for budget exhaustion.
  * It is not said whether `Resolve` runs under the session deadline.
  * `Session` has no `Close`/`cancel`, so nothing releases the deadline context.
  * The diagram sets `w.ev.Output = w.last` (line 220), but `Resolve` returns only `RunID` and `Trace`.
* **Fix:** state each behaviour above. Add `Close()` called from `sc.After`. Say that the step layer fills `Output`.

### M13. `checkChain` signature, the old-step classes and `mentat validate` integration (A+B)
* **Lines:** 82-84, 232-233, 368-386, 832-838
* **Problem:**
  * §5 gives `checkChain(steps)` while file 9 gives `checkChain(steps, n, pinned, adapterAndURLMode)`.
  * "Old drive steps" and "old body steps" are never listed, though rules 1 and 2 depend on them. Nothing says what an old non-body drive step does against a `base_url` target, where the URL would be empty.
  * Existing pre-checks return `Finding`s with stable `Class` keys that `mentat validate` shares. It is not said whether `checkChain` does the same, which classes it uses, or whether validate runs it.
  * `NoRunFindings`' default branch would misreport `effectCapture`, and a capture before any call, as "asserts on a run".
  * It is not said whether `@runs(1,parallel)` passes rule 3.
* **Fix:** use one real signature with named types. Define the old-step classes by effect, for example "every `effectDrive` row outside the Chain group". Name the finding classes. State validate's behaviour and the `NoRunFindings` change.

### M14. Open questions leave the detailed plan undecided, and the verification step fails as written (A+B)
* **Lines:** 104-130, 979-992, 1057
* **Problem:**
  * Q6 is open, but file 21 creates an e2e dependency on the eventflow stack. `task harness-up` does not start that stack (lines 985-986), so the Verification Plan command fails.
  * Q2 asks "default or rule", yet the design hard-codes `Untraced: true` with no opt-out.
  * Q3, Q4 and Q5 say "pending review" while §7, §8 and §10 treat them as resolved.
* **Fix:** resolve Q6, or mark file 21 as conditional and make verification start the compose stack. Update the Q2-Q5 text to match the body.

---

## 🟢 Nit

1. **The masking scope is overstated (A+B), lines 461-462, 648-649, 749-751.**
   * The NFR claims masking covers captured values and the poll timeout dump, but §9 masks only the `Authorization`, `Cookie` and `Set-Cookie` header values. The URL and the 512-byte body dump can still carry tokens.
   * The `chain.call` log has no header fields, yet file 3 says headers are masked there.
   * Neither the `MaskHeaders` signature nor its case-insensitivity is given.
   * It is not said whether the 512-byte cut is UTF-8-safe.
2. **The G6 wording is left over from JSONPath (A+B), line 71.** "No match or more than one match" does not apply to CEL. Align it with lines 409-411.
3. **Variable names are inconsistent (A), lines 150 and 955-957.** CUJ 2 uses `orderId`, while file 19 captures `body.orderId` but polls `{{id}}` and omits the condition text.
4. **URL join edge cases are missing (A), lines 241-245, 739-740, 765-769.** The join table has no rows for path `/` alone, an empty path, validation before or after substitution, or a literal `%XX` in the path.
5. **The capture log claim has no backing field (B), line 413 against lines 340-343.** "The call log records both captures", but `callRecord` has no capture fields.
6. **The custom driver statements contradict each other (B), lines 1015-1016.** One says chain steps always drive the `http` adapter. The next says a custom driver receives one `RunSpec` per call.
7. **`effectCapture` arrives a slice early (B), lines 789 and 865.** It is added in slice 2 but first used in slice 3. golangci-lint `unused` may then fail `task ci` at the end of slice 2.
8. **The `CASES` row format is unexplained (A+B), line 976.** The columns of `oversell|@chain_rejected|shipped` are not explained, and the `sed` lines are not shown.
9. **"Chain scenario" is never defined (A), lines 348, 824, 830.** Suggested definition: "a scenario containing at least one Chain-group step".
10. **Undefined or unlinked terms (A+B).** Each needs a one-line gloss or a link:
    * eventflow (35)
    * forest / merged forest (21, 98)
    * completeness contract / ledger (287, 678)
    * pinned run / replay (85, 267)
    * goldens (66)
    * L3 tests (78, 993)
    * contributed phrases (329)
    * `Intersects` and its cost bound (331)
    * invariant 2 (520)
    * boundary 2 (565, 1008)
    * "Q" as the decision-maker (508, 529)
    * go-test-writer / the go-coder route / the `/coverage` skill (701, 780, 1055)
    * `task ci` (699)
    * `world`, `w.ev` and `w.evs` (336, 353)
    * run budget (270)
    * the "counting proxy" (999), which does not exist
    * the citation `fulfilment.go:38-49` without its path (177-179)
