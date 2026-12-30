# Goldfish Review Report: Stage 9, Implementation Readiness Test

**Target:** `specs/017-http-chains/spec.md` (lines 697-1064: Detailed Implementation Plan and Verification Plan)
**Lenses:** `implementation-readiness` (IR), `codebase-details` (CD), `style` (ST). One instance of each.
**Standard:** `implementation-readiness-standard` for IR and CD. ST used its persona's own checks.
**Repo root for evidence:** `/Users/antonio/personal/mentat/.claude/worktrees/tracelab-rest-endpoint-tests-fa4c79`

**Verdict: NOT READY.** The plan fails the Zero-Decision Rule:
- Slices 1 and 2 cannot end with `task ci` green as written.
- Merging file 21 turns GitHub CI red on every PR.
- Several steps still leave design choices to the implementer: Q6, the CEL value path, how `readsTrace` reaches `checkExp`, the line-number source, and the step patterns.

After deduplication: 5 Blockers, 15 Majors, 14 Nits.
- When IR and CD found the same defect independently, it was merged and both lenses are listed.
- `[prior]` marks a finding that an earlier stage report already raised and that the plan still does not absorb.

---

## 🔴 Blockers

### B1. File 21's e2e test turns GitHub CI red, and Q6 is still open inside the plan
* **Reviewer Lens:** IR, CD
* **Affected Scope:** Lines 979-1002 (file 21), 1047-1048, 1056-1060
* **Discrepancy:**
  - GitHub CI runs the e2e lane:
    - `.github/workflows/ci.yml:141` runs `go test -count=1 -tags e2e ./e2e/ -v -parallel 16`.
    - `.github/workflows/nightly-l3.yml:77` runs the same command.
    - Both start only `deploy/docker-compose.yml` (`ci.yml:121`, `nightly-l3.yml:55`).
  - File 21 says the test fails, without skipping, when eventflow is down. On those runners eventflow is always down.
  - Line 1048 says "CI does not compile the e2e lane". That is true of `task ci` (`Taskfile.yml:21-27`) but false of GitHub CI.
  - File 21 also says "See Q6: whether to accept this dependency". That is a decision the plan has not made.
* **Fix:** Decide Q6 in the plan. Recommended:
  - Move L3 meta-tests (b) to (f) to hermetic or harness-only tests (an `httptest` SUT plus the harness Tempo). They do not need eventflow.
  - Keep the live eventflow proof, case (a), in `verify.sh`, or behind its own build tag such as `e2e_eventflow`.
  - If eventflow stays in the e2e lane, list the edits to `ci.yml`, `nightly-l3.yml` and `Taskfile.yml`: compose up `tracelab/eventflow/compose.yaml`, wait for Tempo `/ready` on port 3210, then tear down.
  - Correct line 1048.

### B2. Slice 1 changes the public surface golden, and no step covers it `[prior]`
* **Reviewer Lens:** IR, CD
* **Affected Scope:** Lines 708-720 (file 1), 1004-1009 (file 22), spec line 205
* **Discrepancy:**
  - `mentat.go:233` declares `type HTTP = config.HTTP`.
  - `specs/007-public-extension-api/contracts/public-surface.golden:60-62` freezes fields `[00] URL`, `[01] Method` and `[02] Headers`.
  - `surface_test.go:156` gates on that golden, so adding `BaseURL` turns `go test ./...` red in slice 1.
  - File 22 files the change under "boundary 2". Boundary 2 (`docs/extending/stability.md:110-113`) covers struct tags only, not new fields.
* **Fix:**
  - Append `BaseURL` as the last field (`[03]`) so the existing ordinals stay put.
  - Add the golden to file 1 as a regenerated file.
  - Rewrite file 22 to follow the "three acts" in `stability.md:21-40`: golden, CHANGELOG, migration note.
  - Fix line 205.

### B3. The capture expression from CUJ 2 cannot compile under file 14's type rule `[prior]`
* **Reviewer Lens:** IR, CD
* **Affected Scope:** Lines 886-898 (file 14), 955 (file 19)
* **Discrepancy:**
  - `internal/cel/cel.go:46` declares `body` as `DynType`, so `body.orderId` has static type `dyn`.
  - File 14 accepts only string, int, uint, double and bool. The feature's own example capture is therefore rejected.
  - JSON numbers decode to float64 (`internal/comparator/cel.go:179-180`), and the plan does not say how a captured number is printed.
* **Fix:**
  - At compile time, accept `dyn` or a scalar type.
  - At evaluation, reject null, list and map with a named error.
  - Fix the number format: print integral floats without a decimal point, and return an error above 2^53.
  - Split file 15's "list and map" case into a compile-time case (statically typed lists such as `tools`) and an evaluation-time case (`body.items`).

### B4. `TestStepEffectsMatchWhatHandlersDo` fails as soon as slice 2 adds the chain rows `[prior, partly]`
* **Reviewer Lens:** IR, CD (ST N8 raises the same file-11 framing)
* **Affected Scope:** Lines 789-797 (file 6), 856-867 (file 11)
* **Discrepancy:**
  - The probe in `internal/steps/norun_test.go:246-284` classifies rows like this:
    - drive only when `len(w.evs) > 0`;
    - setup only when `w.target != "web"`.
  - It runs against a `url:` target (`:260`) and passes a fixture path for every string argument (`:217-241`).
  - Chain rows do not fit that model:
    - Chain sends set `w.calls` and `w.last`, not `w.evs`.
    - The header and query setup rows only queue values and never change `w.target`.
    - A method argument receives a file path.
    - A `time.Duration` parameter fails the probe outright.
  - As a result, every new row is misclassified in slice 2.
  - File 11 frames this edit as "Modify only if the tests require it" and defers it to slice 3.
* **Fix:** Write the probe rewrite into slice 2:
  - Add a `base_url` target.
  - Give each parameter a valid value: method, `/path`, `100ms`, a CEL expression.
  - Detect drive with `len(w.calls) > 0 || len(w.evs) > 0`.
  - Detect setup by a change in the pending headers or query.
  - Observe `effectCapture` through `w.vars`.
  - Declare the poll durations as strings and parse them inside the handler.
  - Drop the conditional heading on file 11.

### B5. The error messages need step line numbers that nothing provides at scenario-init `[prior]`
* **Reviewer Lens:** CD
* **Affected Scope:** Lines 836-837, 848-849, and every runtime `call #k (line L)` message
* **Discrepancy:**
  - `internal/steps/precheck.go:29-33` states that a scenario-init `Source{}` carries no lines.
  - Lines exist only in `SuiteCheck.Feature`, which builds its own `lineMap` and `newIDGen` (`internal/steps/suite.go:116-123`).
  - godog pickles in `sc.Before` carry only `AstNodeIds`.
* **Fix:** Pick one mechanism:
  - Implement the check as `ChainFindings(pats, steps, src) []Finding`, which gets lines under validate, and use step ordinals at runtime.
  - Or name an exact way to re-parse `scenario.Uri` to recover lines.

---

## 🟡 Majors

### M1. No step says how capture and poll evaluate CEL against the response
* **Reviewer Lens:** IR, CD
* **Affected Scope:** Lines 886-898, 910-921
* **Discrepancy:**
  - `internal/cel` must import neither `core` nor `trace` (`cel.go:27-29`), and `Program.Eval` takes `map[string]any` (`cel.go:132`).
  - So file 14's `ValueProgram.Eval(output)` either breaks that package rule or is wrong.
  - Binding `status`, `body` and `bodyText` happens in the unexported `bindVars` and `parseBody` (`internal/comparator/cel.go:115-190`).
  - Steps reach CEL only through `eng.Comparator("cel")`, type-asserted to `Compile(string) error` (`precheck.go:281-293`).
* **Fix:** Name the path. Either:
  - add `CompileValue` and `EvalValue(expr, core.Output)` to the cel comparator, reusing `bindVars`, and name the interface that steps asserts against; or
  - export a narrow `comparator.BindOutputVars`.

  Also evaluate the poll condition through `Compare` with `Evidence{Output: attempt}`. Do not write a second JSON binder in steps.

### M2. `readsTrace` has no path from the row to `checkExp`, and the existing guard blocks output-only checks `[prior]`
* **Reviewer Lens:** IR, CD
* **Affected Scope:** Lines 790-795, 818-830
* **Discrepancy:**
  - The handlers can't see their row's flag:
    - Handlers are bound closures (`metadata.go:29`).
    - `checkExp(name, exp, sensitive)` (`steps.go:295`) receives only a comparator name, not the row.
    - The zero value `false` means "output only", so a forgotten flag is unsound.
  - The existing guard blocks output-only checks: `steps.go:296-297` returns "no run driven" when `len(w.evs) == 0`, and in a chain `w.evs` stays empty until `Resolve`. So every output-only assertion in a chain is refused.
  - The report breaks too: `report.Derive` builds `Runs` and `RunIDs` only from `evs` (`internal/report/derive.go:48-66`). A chain that never resolves the trace reports no run id, and Call or Resolve failures never become failed Evidence.
* **Fix:**
  - Invert the flag to `outputOnly`. For `the run satisfies`, make it a function of the expression.
  - Add `w.checkOutput(...)` next to `w.check` and `w.checkSensitive`.
  - Change the guard to `len(w.evs) == 0 && len(w.calls) == 0`.
  - In `sc.After`, when the session was never resolved, set `w.evs = []Evidence{{RunID: sess.RunID(), Output: w.last}}`. This needs a `Session.RunID()` accessor in file 3.
  - State how Call and Resolve failures set `Failed` and `FailureKind`.

### M3. "Output-only" is defined three ways and disagrees with the existing `traceVars`
* **Reviewer Lens:** CD, IR, ST
* **Affected Scope:** Lines 790-795, 851, 896-898, 908, 921
* **Discrepancy:**
  - `internal/comparator/cel.go:102-110` already defines `traceVars`. Its complement holds five output variables: status, exitCode, body, bodyText, answer.
  - The plan's helper accepts only status, body and bodyText, so `answer == 'x'` would fetch the trace for no reason.
  - The prose calls the same class of assertion "output", "response", "trace-derived" and "trace variables".
  - "`json-contains` and `matches schema`" also matches the trace-reading rows at `metadata.go:313` and `:327`.
  - Whether `the result means` reads the trace is left open.
* **Fix:**
  - Define output-only once, as "references ∩ traceVars = ∅".
  - Move `traceVars` into `internal/cel` so the comparator and steps share it.
  - List the `outputOnly` rows by line: `metadata.go:250, 257, 264, 271, 278, 285, 292, 299`, plus the CEL rule.
  - Say whether capture and poll may use `answer` and `exitCode`.
  - Use one term throughout.

### M4. The slice order is impossible as written, and the cross-references point at the wrong files
* **Reviewer Lens:** IR, ST, CD
* **Affected Scope:** Lines 774-781, 783-882, 794-795, 869-882, 897-898, 910-920
* **Discrepancy:**
  - Slice 2 depends on slice 3:
    - File 6 (slice 2) and pre-check rule 5 need file 14's output-only helper (slice 3).
    - Rule 6, "variable used before capture", cannot pass a test before any capture row exists.
    - `effectCapture` lands in slice 2 but is first used in slice 3, so the `unused` linter may flag it.
  - The cross-references are wrong:
    - Line 795 says "see file 9", but the helper is in file 14.
    - Line 898 cites "file 9's capture rule", but file 9 has none. The compile check is in file 16.
    - File 16's heading omits `internal/steps/chain_check.go`.
  - Slice 3 does not redo the generated docs. It adds rows but never regenerates `docs/steps.md`, which `cmd/mentat/steps_cmd_test.go:26-32` fails on, and never reruns the goldens.
  - The refactor order contradicts the numbering. File 5 is to be "done before the session code uses it", yet it comes after files 3 and 4.
* **Fix:**
  - Move the references helper into slice 2, or move rules 5-6 and the CEL decision into slice 3. State which rules slice 2's tests cover.
  - Fix both cross-references, and add `chain_check.go` to file 16's heading.
  - Add "repeat files 12 and 13" at the end of file 16.
  - Renumber file 5 as the first step of slice 1.

### M5. `checkChain` needs engine accessors that file 5 rules out, and how it finds the target is unspecified `[prior, partly]`
* **Reviewer Lens:** IR, CD
* **Affected Scope:** Lines 774-781, 832-838
* **Discrepancy:**
  - `e.pinned` is unexported, and only `PinRun` exists (`engine.go:39, 229`).
  - No accessor exposes a target's URL mode. Only `Adapter()` exists (`engine.go:235-238`).
  - The parameter `adapterAndURLMode` has no type.
  - The target is set by a runtime step, so the pre-check must find it statically through `reTarget` (`precheck.go:73`). The plan does not cover zero or several target steps.
* **Fix:**
  - Add `Engine.Pinned()` and `Engine.TargetMode(name) (adapter string, baseURL bool, ok bool)` to file 5, with tests.
  - Give `checkChain` a concrete signature.
  - Rule: the last target step before each chain step decides the mode. A chain step with no target step before it reports "no target set".

### M6. `mentat validate` will not run the new pre-check
* **Reviewer Lens:** IR
* **Affected Scope:** Lines 832-838
* **Discrepancy:** Every existing scenario-init check is shared with validate through `SuiteCheck.Feature` (`suite.go:126-138`, `steps.go:813-828`). `checkChain` is wired only into `sc.Before`.
* **Fix:** Use a collect-all `ChainFindings` called from both places. This is the same shape as B5. Rules that need config (1 and 4) run only when `CheckTargets` is set. If validate parity is out of scope, say so explicitly.

### M7. The new rows have no literal patterns, summaries or examples
* **Reviewer Lens:** IR, CD
* **Affected Scope:** Lines 796-798, 914-915
* **Discrepancy:**
  - The rows are described only in words, and the table at lines 303-310 is marked "shortened".
  - The regexes decide several things the plan leaves open:
    - whether a path may contain `"`;
    - how CEL text is delimited (the poll example contains `["shipped", ...]`);
    - whether `<CEL> as "<name>"` matches greedily or lazily;
    - the duration syntax;
    - whether `Intersects` passes.
  - `decidedCollisions` calls `t.Fatalf` when the decider refuses a pattern (`metadata_test.go:441-446`). The poll pattern is the likeliest to hit that.
  - `TestStepDocsGroupsAreContiguous` (`docs_test.go:45`) requires the capture and poll rows to stay inside the Chain group.
* **Fix:**
  - Give the literal regex, summary, example, handler name and effect for all six rows.
  - Mark the header and query rows `effectSetup`.
  - Insert the slice 3 rows inside the Chain group.

### M8. Existing tests that file 11 does not name will go red
* **Reviewer Lens:** CD
* **Affected Scope:** Lines 856-867
* **Discrepancy:**
  - `internal/steps/stepargs_test.go:117` hard-codes `{"docstring": 9, "data table": 2, "": 29}`.
  - File 11 names the wrong files:
    - The effect test is in `norun_test.go:246`, not `metadata_test.go`.
    - The disjointness gates are in `metadata_test.go:324` and `:471`.
    - `disjoint_test.go` tests only the decider.
* **Fix:**
  - Add `stepargs_test.go` to the scope, with counts 10/2/32 after slice 2 and 10/2/34 after slice 3.
  - List `norun_test.go` and `metadata_test.go`, and drop `disjoint_test.go`.

### M9. Config edge cases and error strings are left open
* **Reviewer Lens:** IR, CD
* **Affected Scope:** Lines 712-732
* **Discrepancy:**
  - These existing tests pin `http.url is required` and `http.method is required`:
    - `internal/config/config_test.go:941, 953, 966, 979`
    - `internal/config/resolve_test.go:626`
  - The plan gives no new text for the "neither url nor base_url" case.
  - It also leaves three cases open:
    - `base_url` on a non-http adapter;
    - `method` on a `base_url` target. Silently ignoring it would break invariant 4.
    - whether a trailing `/` is normalised at load time or at join time.
* **Fix:**
  - Give the exact error strings and update those tests explicitly.
  - Make each open case a named load error, or state the rule.
  - Add the cases as rows in file 2.

### M10. Whether an unchecked status fails the suite is left to research
* **Reviewer Lens:** IR
* **Affected Scope:** Lines 828-829, 1024-1027
* **Discrepancy:** The verdict is built from `stepErr`, and the hook returns nil (`steps.go:162-183`). The plan says the step "marks the verdict failed" and defers whether godog's suite status follows.
* **Fix:**
  - When `w.unchecked != nil`, set `v.Pass = false`, append the named reason before `report.Derive`, and return the error from the hook.
  - Say what happens when `stepErr` is already set.
  - Add an L3 test that asserts a non-zero exit code.

### M11. The `verify.sh` CASES row cannot select `chain.feature`
* **Reviewer Lens:** IR, CD
* **Affected Scope:** Lines 964-977
* **Discrepancy:**
  - The loop reads four fixed columns, `bug|tag|want|alone` (`tracelab/eventflow/verify.sh:63-80`).
  - `suite()` hard-codes `features/orders.feature` (`:41`). So `oversell|@chain_rejected|shipped` looks for a tag that orders.feature does not contain.
  - The `sed` and `grep` edits for the new `base_url` value are not written out.
* **Fix:**
  - Add a fifth column, `feature`, defaulting to `features/orders.feature`.
  - Change the function to `suite FEATURE [flags]` and update the call sites at lines 56, 65, 86 and 93.
  - Write out the exact `sed` and `grep` lines.

### M12. Nothing guarantees the failure text that `verify.sh` matches on
* **Reviewer Lens:** IR
* **Affected Scope:** Lines 959-960, 974-976
* **Discrepancy:**
  - `@chain_rejected` says "assert `rejected`" but names no step, so the `shipped` substring in the reason is not guaranteed.
  - The `late_ship_unpaid` case expects `poll` in the reason, but the wording of the poll timeout is never fixed.
* **Fix:**
  - Write `chain.feature` verbatim, or at least every assertion step in it.
  - Fix the timeout prefix, for example `call #k (line L): poll GET <url>: timed out after ...`.

### M13. The L3 meta-tests are underspecified
* **Reviewer Lens:** IR, CD, ST
* **Affected Scope:** Lines 993-1002, 702-703
* **Discrepancy:**
  - No bad-scenario files, exec arguments or `-config tracelab/eventflow/mentat.yaml` are listed. The existing convention is `features/meta/<lab>/*.feature` with `cmd.Dir = ".."` (`e2e/orderflow_meta_test.go:24-28`).
  - Case (a) names no assertion.
  - Case (c) leaves a choice open: "counting proxy, or zero spans".
  - "Asserting that Mentat fails" doesn't say which failure it means. Cases (c), (e) and (f) fail at pre-check; (a), (b) and (d) fail at run time.
  - The mutation rule does not list the guards or their mutations.
* **Fix:**
  - List each bad-scenario file, for example `features/meta/eventflow/chain_*.feature`, with its exit code and expected substring.
  - Pick one mechanism for (c).
  - Add a table of guard, mutation (file:line), and the test that must go red.
  - Move (c), (e) and (f) to hermetic tests. This also helps B1.

### M14. The header merge rule can be read both ways
* **Reviewer Lens:** ST
* **Affected Scope:** Line 763 (against §2 line 275)
* **Discrepancy:** "Header precedence: target, then request" can mean that the target wins or that the request wins. §2 says the request overlays the target.
* **Fix:** "When target and request set the same header, the request value is sent. A reserved header in a request is rejected."

### M15. Process wording cannot be followed literally
* **Reviewer Lens:** ST
* **Affected Scope:** Lines 702-703, 744/779 against 808, 1049-1050
* **Discrepancy:**
  - "Make the edit" in the mutation rule has no antecedent, and there is no step to revert the mutation.
  - "Slot" names both the concurrency slot and the part of the request being substituted (`substitute(slot, ...)`).
  - The red-before-green rule cites a PASS-only `VERIFY` marker and does not say where it is recorded.
* **Fix:**
  - Mutation rule: (1) break the guard, (2) confirm `go build ./...` succeeds, (3) watch the guard's test fail, (4) revert the mutation and confirm the test passes.
  - Rename the substitution parameter to `part` (path, query, header or body) and keep "slot" for concurrency only.
  - Record both `Result: FAIL` and `Result: PASS` lines, in a named location.

---

## 🟢 Nits

1. **Query assembly is unstated** (IR; lines 739-740). Add `base + path` plus `"?" + Query.Encode()` when the query is non-empty, with a test row.
2. **Who measures call duration is unstated** (IR; line 807). `Session.Call` returns only `core.Output`. Return a `CallInfo`, or say who measures the duration.
3. **File 23 names the wrong driver** (IR; lines 1014-1017). It says "always the built-in `http` adapter", but consumers can override it with `WithDriver`. Say "the driver registered for `http`".
4. **File 24 is marked Create, but `spec.md` exists** (IR, ST; lines 1019-1023). Mark `spec.md` Modify and `research.md` Create.
5. **Lint line** (IR, ST; lines 1051-1052).
   - `go vet` duplicates golangci-lint (`ci.yml:41-44`).
   - Add "zero findings" as the pass condition.
   - Consider adding `go vet -tags e2e ./e2e/` to `task ci`.
6. **Name the golden tests** (CD; lines 875-880): `TestGoldenHermeticStdout` (`mentat_golden_test.go:70`) and `TestGoldenStdoutSilentByDefault` (`e2e/golden_test.go:64`, e2e only). Retitle the heading to "Modify only if a golden test fails".
7. **Readiness wait** (CD; line 988). `/healthz` does not mean Tempo is up. Also poll `http://localhost:3210/ready`, as `verify.sh:54` does.
8. **Refactor range** (CD; lines 779-781).
   - The cited range `engine.go:400-430` ends at 431, and the release happens at 434.
   - Say the helper returns `(runCtx, cancel)` and the caller keeps the `<-sem` release.
9. **Citation off by one** (CD; line 713). `config.go:311-321` should be 311-322.
10. **E2e trigger is vague** (ST; lines 699-700). "Whenever it changes step registration or stdout" should be "when the slice adds or changes step rows or changes Mentat's stdout".
11. **Unclear referents** (ST; lines 760-761, 946-947, 968-975).
    - "passes the same run id": say it goes to `Driver.Run`.
    - "the same `completeness`...": say it is copied from the existing `eventflow` target.
    - "lines 19-22": write `verify.sh` lines 19-22.
    - Name the guard `grep` and the output field that holds the reason.
12. **Unstated expected results and choices** (ST; lines 771, 929-930).
    - The budget test should state that the error wraps `context.DeadlineExceeded` and names the call number.
    - For poll timing, pick a fake clock or real durations. If a fake clock, name the injection point (`now` and `sleep` funcs on `world`).
13. **Inverted cause and effect, and duplicate names** (ST; lines 809-811, 814 against 827). Call the runtime unknown-name check the backstop, not the guard. Use `w.unchecked` consistently.
14. **Wording** (ST; lines 703-704, 739, 872-873, 1032-1034, 1060).
    - Drop the duplicate "design record" sentence.
    - Line 739: say what "one `/` normalisation" means.
    - Lines 872-873: "run `go generate ./cmd/mentat/` from the repo root".
    - Use one term for the legacy, old and existing drive steps.
    - Line 1060: name the G5 baseline comparison command.

---

## Files a fix touches that the plan does not list

- `specs/007-public-extension-api/contracts/public-surface.golden`, plus the CHANGELOG and migration note (B2)
- `internal/steps/norun_test.go`, `internal/steps/stepargs_test.go` and `internal/steps/metadata_test.go` (B4, M8)
- `internal/steps/suite.go` (B5, M6)
- `internal/comparator/cel.go` and `internal/cel/cel.go` (M1, M3)
- `.github/workflows/ci.yml`, `.github/workflows/nightly-l3.yml` and `Taskfile.yml`, if eventflow joins the e2e lane (B1)
- `features/meta/eventflow/*.feature` bad-scenario fixtures (M13)
- `internal/config/config_test.go` and `internal/config/resolve_test.go`, for the error strings (M9)

## References verified correct (CD)

- **Engine:**
  - `Engine` fields and the private `resolve` and `completenessContract` (`engine.go:34-110`).
  - `driveOnce` and `budgetTimeout`.
  - No import cycles: steps already imports engine, and `internal/cel` imports nothing internal.
  - No existing masking helper, so `MaskHeaders` duplicates nothing.
- **Correlation, mocks and driver:**
  - `Correlator.Inject` (`correlate.go:84-98`).
  - The gomock mocks generated from `core.go:3`.
  - The `http.go` header order (56-70) and empty-run-id baggage (107-131).
- **Steps:**
  - `checkExp` is at `steps.go:295`; the cited 286 is its doc comment.
  - `sc.Before` and `sc.After` (132, 162), `precompileScenario`, the `stepDef` fields and effects (`metadata.go:14-50`).
  - `handlerArgumentKind` (`stepargs.go:109-122`) and `Intersects` (`disjoint.go:63`).
- **Config, CEL and generation:**
  - `KnownFields(true)` (`config.go:209`) and the CEL bool requirement (`cel.go:87`).
  - The `go:generate` directive at `cmd/mentat/steps_cmd.go:3`.
- **Tasks, skills and docs:**
  - The Taskfile `ci`, `test` and `harness-up` tasks, the `/coverage` skill and `.golangci.yml`.
  - The goldens, the extending docs, `feature-history.md` and the CLAUDE.md sections.
- **e2e and eventflow:**
  - `mentatBin` in `e2e/main_test.go:18-35`.
  - eventflow: a separate module, its `mentat.yaml` fields, the `verify.sh` sed and grep (19-22), the defects, the API routes, the ports and the `sold-out` SKU.
