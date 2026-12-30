# Goldfish Review Report: Stage 7 (Critic Review)

**Target:** `specs/017-http-chains/spec.md` (lines 1-696, Overview through Future Improvements)
**Reviewers:** egm-design and egm-structural (both against feature-spec-standard), and egm-style (its own five checks, because its persona names no default standard)
**Mode:** REVIEW, one instance per lens

## Summary

| Lens | Blocker | Major | Nit |
|---|---|---|---|
| egm-design | 1 | 12 | 9 |
| egm-structural | 0 | 4 | 8 |
| egm-style | 0 | 5 | 15 |
| **Consolidated (after dedupe)** | **1** | **17** | **22** |

The synthesizer checked the Blocker independently:
- `mentat.go:233` publishes `type HTTP = config.HTTP`.
- `specs/007-public-extension-api/contracts/public-surface.golden:60-62` lists the fields of `HTTP`.

Several reviewers raised the same point. Each such point appears once below, with every lens that raised it.

---

## 🔴 Blocker

### B1. Adding `base_url` changes the public surface, but the spec says it will not
* **Lens:** egm-design (verified by the synthesizer)
* **Spec lines:** 65-67 (G5), 200, 204-205, 225-239, 659-665
* **Problem:** Line 205 says the public surface golden "does not move" because `core` is untouched. But §1 (line 227) adds `BaseURL` to `config.HTTP`. That type is aliased on the facade, and the golden lists its fields, so the golden changes and the stability process applies. G5 and the Rollout bullets rely on the false claim.
* **Evidence:** `mentat.go:233`; `specs/007-public-extension-api/contracts/public-surface.golden:60-62`
* **Fix:**
  1. State that this is a public surface addition (a new field on `HTTP`).
  2. Say that the golden is regenerated.
  3. Add a stability-process note.
  4. Correct line 205 and lines 659-665.
  5. Re-check the reasoning in Alternative D (line 564), which leans on what the golden covers.

---

## 🟡 Major

### M1. The run budget, session lifetime and resolve failure are not specified
* **Lens:** egm-design
* **Spec lines:** 266-271, 286-289, 434-437
* **Problem:** The budget clock starts at `BeginSession`. It then covers every call, the time between steps and every poll, all before the lazy `Resolve`.
  - A poll can use up the budget, leaving `Resolve` no time. Ledger and strict modes may need up to the 60 s Tempo timeout.
  - Nothing cancels the session when a scenario ends without resolving, so the timer leaks until the default 5 min deadline.
  - The spec does not say how a resolve error becomes Evidence.
* **Evidence:** `internal/engine/engine.go:400-405, 442-450`; `internal/correlate/correlate.go:169`
* **Fix:**
  - Reserve time for resolve when checking a poll's `within`, or give `Resolve` its own deadline.
  - Add `Session.Close` and call it from `sc.After`.
  - State that a resolve error produces the same `Failed` / `FailureKind=resolve` Evidence as today.

### M2. Strict and settle completeness modes are not covered for chains
* **Lens:** egm-design
* **Spec lines:** 247-296
* **Problem:** In strict mode the run forest must hold exactly one `test.span.count` sentinel. When each call in a chain emits its own sentinel, strict mode hard-fails on "N sentinel spans found". In settle mode, the settle window now starts at the lazy Resolve, not when the drive returns.
* **Evidence:** `internal/correlate/correlate.go:25-30, 255-258`; `internal/core/core.go:318-333`
* **Fix:**
  - Cover each completeness mode explicitly. One option is to reject chain steps on strict-mode targets in `checkChain`.
  - State how settle and ledger modes behave across many calls.
  - Add a test for each mode.

### M3. Response-only chains have no Evidence, which breaks `checkExp` and the report
* **Lens:** egm-design
* **Spec lines:** 220, 348-356
* **Problem:**
  - `w.evs` is set only at the first trace read, but `checkExp` refuses to run when `len(w.evs)==0`. The response-only assertions the design depends on would therefore fail.
  - `sc.After` builds the report from `w.evs`, so a chain that never resolves gets a report entry with no run id or output.
* **Evidence:** `internal/steps/steps.go:170, 258-266, 295-298`
* **Fix:**
  - Define the "has driven" predicate for chain mode.
  - Set `w.evs` to `{RunID, Output: w.last}` after every call, and add the Trace when it resolves.
  - State what the report holds for a chain that never resolves.

### M4. Error line numbers are promised where none are available
* **Lens:** egm-design
* **Spec lines:** 68-75 (G6), 188-190 (CUJ 5), 362, 382-383, 451, 460
* **Problem:** Every chain error, including those from the `sc.Before` pre-check, is promised to carry "line L". The scenario-init path has no line information: `Source.Line` is nil there, and the pickle steps carry only AST node ids.
* **Evidence:** `internal/steps/precheck.go:29-46`
* **Fix:** Name the mechanism, for example mapping node ids to lines from the GherkinDocument the way validate does. Otherwise weaken the promise to the step text plus the call number.

### M5. The chain pre-check runs only in the runner, not in the static validator
* **Lens:** egm-design
* **Spec lines:** 368-386
* **Problem:** `checkChain` runs only in `sc.Before`, so `mentat validate` and `mentat.Validate` report CLEAN on files the runner rejects. precheck.go names this exact class of defect. The spec also does not say how `NoRunFindings` treats `effectCapture`.
* **Evidence:** `internal/steps/precheck.go:15-21, 141-143, 203-226`
* **Fix:** Write `checkChain` as a function that returns `[]Finding` and call it from both paths. Use classes such as `chain-mix`, `undefined-var` and `drive-after-trace`.

### M6. Captured numbers lose precision and type without any error
* **Lens:** egm-design
* **Spec lines:** 339, 401-411, 415-421
* **Problem:** CEL decodes the JSON `body` into float64, so ids above 2^53 are rounded or printed as `1e+21`, and the next request is sent with a different id. This breaks invariant 4 (no silent fallbacks). Also, `vars map[string]string` drops the type, so the rule that "numbers pass through unchanged" cannot be applied.
* **Evidence:** `internal/comparator/cel.go:179-189`
* **Fix:**
  - Decode with `UseNumber`, or reject doubles that are not integral or are out of range with a named error.
  - Store the type next to the string.
  - Define exactly how ints and doubles are formatted.

### M7. Body substitution ignores where the placeholder sits
* **Lens:** egm-design
* **Spec lines:** 401-403
* **Problem:** JSON-string escaping is correct only inside a JSON string literal.
  - Outside quotes (`"qty": {{n}}`), a string value produces invalid JSON or injected structure.
  - Bodies that are not JSON are silently corrupted.
* **Fix:** Pick one explicit rule and fail loudly when it is broken: substitute only inside string literals, choose escaping by Content-Type, or substitute verbatim and document the risk. If non-JSON bodies are out of scope, list them in Non-Goals.

### M8. Queued headers and query values that no call uses are silently dropped
* **Lens:** egm-design
* **Spec lines:** 312-316, 346
* **Problem:** A setup step that is never followed by a send or poll loses its values without an error. The spec also does not say whether queued values apply to every poll attempt.
* **Fix:**
  - Add a pre-check rule: a setup step must lead to a chain drive step.
  - Add an `After` check for anything still queued.
  - State that queued values apply to every poll attempt.

### M9. The secrets and masking guarantee is stronger than the design delivers
* **Lens:** egm-design; egm-style N9 adds that the CUJ wording is vague
* **Spec lines:** 143-144, 458-474, 647-650
* **Problem:**
  - The NFR says no captured value reaches the report.
  - But step errors become `Verdict.Reasons` in the report. Those errors include final URLs with substituted values, and the poll-timeout dump holds up to 512 body bytes.
  - Masking covers only `Authorization`, `Cookie` and `Set-Cookie`, so a token in `X-Api-Key`, in a path or in a body leaks.
  - CUJ line 144 says only "auth header values masked".
* **Evidence:** `internal/steps/steps.go:163-171`
* **Fix:**
  - Either mask every captured value wherever it appears, or reword the NFR to the real guarantee and list the gap as a risk.
  - In CUJ line 144, name the masked headers or point to §9.

### M10. "The request stays on the configured host" is false, because redirects are followed
* **Lens:** egm-design
* **Spec lines:** 91, 241-245
* **Problem:** The driver uses a default `http.Client`, which follows up to 10 redirects, including to other hosts.
  - Baggage carrying the run id can be forwarded to another host.
  - A 3xx never reaches the unexpected-status guard.
* **Evidence:** `internal/driver/http.go:40`
* **Fix:** Set `CheckRedirect` to return `http.ErrUseLastResponse` for session calls. That is a driver change, so update the "no driver change" claim. Otherwise weaken the guarantee and record the behaviour.

### M11. The required Risks & Mitigations section is missing
* **Lens:** egm-structural (M1), egm-design (M11)
* **Spec lines:** the whole document; the section belongs between Alternatives (ends near line 641) and NFR (line 645)
* **Problem:** The standard requires failure modes, security implications and scalability limits, each with a mitigation. Risk material is scattered and never paired with a mitigation. Examples:
  - Q1/Q2: the real system's auth and tracing are unknown.
  - The After-hook verdict (see M12).
  - Scope creep toward a full REST tool (`concepts_brief.md:157-167`).
  - Q3: CEL value mode becomes hard to undo once feature files depend on it.
  - Hurl's baggage handling is unverified.
  - Strict mode (M2), redirects (M10), lost capture types (M6) and the CI proof gap (M14).
* **Evidence:** feature-spec-standard.md lines 20-24, 35-36
* **Fix:** Add an H2 "Risks & Mitigations" with a table: Risk, Likelihood/impact, Mitigation or accepted limit.

### M12. An open question about the After hook is hidden inside §4
* **Lens:** egm-style (M5), egm-structural (part of M1)
* **Spec lines:** 365-366
* **Problem:** "*To verify while building:* a failure added in `After` must also make godog's suite status non-zero." G6's end-of-scenario guard depends on this. In current code the After hook builds the verdict only from `stepErr` and always returns nil, so the mechanism is unproven.
* **Evidence:** `internal/steps/steps.go:162-182`
* **Fix:** Move it to Open Questions as Q7, or name the mechanism that guarantees a non-zero exit.

### M13. Open Questions do not show which ones are already decided
* **Lens:** egm-structural (M3), egm-design (N14), egm-style (N6)
* **Spec lines:** 102-130, against 415-427, 440-441, 476-487
* **Problem:**
  - Q3 and Q4 say "Proposed, pending review", and §7 repeats this.
  - Q2 asks "default or rule", but §8 and CUJ 2 already make untraced polling an unconditional rule.
  - Q5 is answered in §10 without a marker.
  - Q6 decides whether G7 runs in CI, and the spec does not say so.
* **Fix:** Mark each question Open, Proposed (with a § link) or Resolved (with a § link), and keep the status in one place.

### M14. The red-path proof (G7, CUJ 4) may never run in CI
* **Lens:** egm-design
* **Spec lines:** 76-78, 127-130, 168-181
* **Problem:** CLAUDE.md makes the L3 meta-test mandatory. Q6 leaves the live eventflow proof possibly living only in `verify.sh`, which CI does not run.
* **Fix:** Decide Q6 in the spec, or add a hermetic L3 variant (httptest server plus in-memory store) that runs in `task ci`.

### M15. G6 promises a capture failure the chosen design cannot produce
* **Lens:** egm-structural (M4)
* **Spec lines:** 71, against 404-411, 415-427
* **Problem:** "a capture path with no match or more than one match" describes JSONPath or gjson behaviour. CEL value mode never returns more than one match. Its real failure classes are:
  - a result that is null, a list or a map;
  - a missing key;
  - a body that is not JSON.
* **Fix:** Reword the G6 bullet to the CEL failure classes listed in §6.

### M16. Alternatives Considered leaves out decided alternatives
* **Lens:** egm-structural (M2), egm-design (N21)
* **Spec lines:** 113-125, 425-427, 476-487, 489-641
* **Problem:** Line 426 says the alternatives are recorded, but only the capture dialect (Alternative F) is. Three decisions have no entry:
  - Q4: using the existing `equals`/`contains` matchers as the poll condition.
  - Q5: server-span-only latency, wall time, or a new step.
  - The `{{name}}` token over `${x}`, `<x>` and `$.x`, which the brief argues (`concepts_brief.md:106-108`).

  The `{{{{` escape rules are also incomplete. The spec does not say how `}}` is written, or what `{{{{x}}` produces.
* **Fix:** Add Alternatives J, K and L, each with Pros, Cons and Reason for Rejection, and state the escape rules exactly.

### M17. Overview and G2 say "every call", but poll attempts are untraced
* **Lens:** egm-style (M1), egm-structural (N8), egm-design (N15)
* **Spec lines:** 20-21, 56-58, against 262, 440-441, 156, 484-485
* **Problem:** The Overview and G2 say the merged trace covers every call. Poll attempts send no run id and add no spans.
* **Fix:** Write "every traced call" (or "every call except poll attempts") in both places.

---

## 🟢 Nit

### N1. The Problem statement contradicts Alternatives A and C
* **Lens:** egm-style (M2), egm-design (N22). Downgraded from Major because it is a wording fix.
* **Spec lines:** 25-27, against 500, 549-550
* **Problem and fix:** The Problem says "there is no workaround", but Alternatives A and C each describe one. Change it to "no workaround is in use today" and add one clause saying why A and C are not used.

### N2. "Q" is never defined
* **Lens:** egm-style (M3), egm-structural (N3). Downgraded from Major.
* **Spec lines:** 508, 529
* **Fix:** Name the role, or state the technical reason without naming a person. Line 527-529 already gives the reason ("breaks G5").

### N3. Undefined jargon: "L3", "e2e lane", "goes red"
* **Lens:** egm-style (M4). Downgraded from Major.
* **Spec lines:** 76-78, 127-130, 168
* **Fix:** Define L3 once with a link to CLAUDE.md, and retitle G7 and CUJ 4 to something like "Mentat fails on a faulty system".

### N4. A stray blank line splits the Q5 and Q6 bullets
* **Lens:** egm-style (N7), egm-structural (N2)
* **Spec lines:** 125-127
* **Fix:** Remove the blank line.

### N5. Citations that point to the wrong place or overstate
* **Lens:** egm-structural (N6), egm-design (N16), egm-style (N10)
* **Spec lines:** 179, 281, 291-293, 315, 348, 637
* **Problem and fix:**
  - `buildBaggage` is at `internal/driver/http.go:107-131`, not 115-135.
  - `stepargs.go:109-122` is `handlerArgumentKind`. The one-argument-per-step limit comes from godog.
  - `checkExp` is at `steps.go:295`, not 286.
  - The driver never sets `traceparent` or `tracestate`, so "would silently overwrite them" applies only to baggage and X-Scenario. Reserving `traceparent` still makes sense, because a user-set value would join a foreign trace.
  - Line 179's `fulfilment.go:38-49` needs its full path under `tracelab/eventflow/`.

### N6. The boundary count does not match stability.md
* **Lens:** egm-structural (N7)
* **Spec lines:** 674-675
* **Fix:** Write "its three open boundaries" (`docs/extending/stability.md:96-98`).

### N7. Additional Resources and Future Improvements sit under NFR
* **Lens:** egm-structural (N1)
* **Spec lines:** 667-693
* **Fix:** Promote both to H2. Use horizontal rules consistently (today they appear only at lines 7, 643, 667 and 695).

### N8. Alternative F has no one-line description
* **Lens:** egm-structural (N4)
* **Spec lines:** 587-600
* **Fix:** Add a sentence such as "Capture with a path expression instead of CEL."

### N9. Go signatures are tagged `text` and `ctx` has no type
* **Lens:** egm-structural (N5)
* **Spec lines:** 251-264
* **Fix:** Tag the block `go` and write `ctx context.Context`, or label it as a sketch.

### N10. `checkChain` needs an accessor for the pinned run
* **Lens:** egm-design (N17)
* **Spec lines:** 266-268, 380
* **Evidence:** `Engine.pinned` is private (`internal/engine/engine.go:39, 229`).
* **Fix:** Mention the new getter.

### N11. One target per session is assumed but not enforced
* **Lens:** egm-design (N18)
* **Spec lines:** 212, 266
* **Fix:** Add a pre-check rule: one target per chain scenario.

### N12. A trace assertion after only untraced polls waits the full Tempo timeout
* **Lens:** egm-design (N19)
* **Spec lines:** 286-289, 355
* **Fix:** Reject this in the pre-check. It can be detected statically.

### N13. A poll condition that always errors uses the whole `within` window
* **Lens:** egm-design (N20)
* **Spec lines:** 448-450
* **Fix:** Fail fast when the condition has errored on every 2xx attempt up to some N.

### N14. G6 bullet is narrower than the design
* **Lens:** egm-style (N4)
* **Spec line:** 72
* **Fix:** Write "a non-2xx status that no status step checked".

### N15. CUJ 3's title does not match its example
* **Lens:** egm-style (N8)
* **Spec lines:** 158-166
* **Fix:** Add calls before and after the GET, or retitle it "Expected non-2xx status".

### N16. "four layers" sits next to a six-row table
* **Lens:** egm-style (N11)
* **Spec lines:** 196-205
* **Fix:** Write "four layers change; the driver and core do not".

### N17. The call log claims to record captures, but `callRecord` has no capture field
* **Lens:** egm-style (N15)
* **Spec lines:** 342, 413
* **Fix:** Add the field or drop the claim.

### N18. The poll request count is off by one
* **Lens:** egm-style (N15)
* **Spec lines:** 652-653
* **Fix:** Write "at most `within / every` + 1", or say when the first attempt is sent.

### N19. "Mentat's own rule" has no source
* **Lens:** egm-style (N2)
* **Spec lines:** 39-40
* **Fix:** Cite the CLAUDE.md invariant.

### N20. Judgment and informal words
* **Lens:** egm-style (N1, N3, N5, N15)
* **Spec lines:** 42 ("obvious"), 68 ("loud"), 87-88 ("nothing should rule this out"), 537-538 ("mature"), 639 ("hard to read"), 671-672 ("six-lens Goldfish")
* **Fix:** Replace each with a measurable statement, or name the seam or constraint meant.

### N21. Repeated text and voice
* **Lens:** egm-style (N12, N13); egm-design (N21) on the Alternative A rationale
* **Spec lines:** 237-239 and 664-665 repeat the release note; 314-316 uses first person and repeats Alternative I; 326 uses "tells us"; 508 says "Q decided"
* **Fix:** State each fact once and point to it. Use neutral voice. Keep the goal-based reason in Alternative A and drop the attribution.

### N22. Open-ended list of rejected variables
* **Lens:** egm-style (N14)
* **Spec line:** 424
* **Fix:** Define the rule as "any variable other than `status`, `body`, `bodyText`".

---

## Checks that passed
* **Structure:** Every required section other than Risks is present. No heading levels are skipped, and every code block is closed.
* **Format:** All five CUJs use Given/When/Then. All nine Alternatives use Pros/Cons/Reason for Rejection, apart from N8.
* **Links:** Every Additional Resources link resolves: `concepts_brief.md`, `CLAUDE.md`, `docs/extending/stability.md`, `docs/feature-history.md` and `specs/016-message-ledger/`.
* **Code citations confirmed by egm-structural or egm-design:**
  - `engine.go:397/442`
  - `steps.go:145/164/239-244/254-259`
  - `config.go:209/311-321`
  - `cel.go:87`
  - `http.go:56-70`
  - `budgets.go:67-71`
  - `go.mod:42`
  - `fulfilment.go:38-49`
  - `bugs.go:29` (`lateShipDelay` = 12s)
  - `disjoint.go:63`
  - `norun_test.go:246`
  - `Taskfile.yml:83`
* **Prose:** egm-style found no hyperbole or buzzwords. The Non-Goals are specific and bounded.
