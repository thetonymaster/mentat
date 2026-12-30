# Consolidated review: spec 017, instrumentation presence guards

> **Historical report.** It reviews the first 593-line revision, archived as
> [design_draft.md](design_draft.md), and its line numbers refer to that file.
> The spec was then numbered 017. The current version is [spec.md](spec.md).

**Target:** `specs/017-instrumentation-presence-guards/spec.md` (593 lines).
FeatureRange is lines 1-366. DetailedRange is lines 367-593.

**Mode:** consolidated, five stages run in sequence. Each stage ran in fresh
reviewer contexts. Every stage read the same GoldfishContext: `CLAUDE.md`,
`concepts_brief.md` and `docs/extending/evidence.md`.

**Stage reports:**

| Stage | Lens | Report | B | M | N |
|---|---|---|---|---|---|
| 5 Initial zoom out | zoom-out ×2 | `zoom_out_report.md` (Z) | 0 | 3 | 6 |
| 6 Comprehension | comprehension ×2 | `comprehension_report.md` (C6) | 0 | 7 | 11 |
| 7 Critic, lines 1-366 | design, structural, style | `critic_report.md` (C7) | 0 | 13 | 24 |
| 8 Intermediate zoom out | zoom-out | `intermediate_zoom_out_report.md` (F) | 0 | 6 | 5 |
| 9 Implementation readiness, lines 367-593 | readiness, codebase-details, style | `implementation_readiness_report.md` (I) | 1 | 7 | 16 |

## Verdict

**The design holds. The document does not.**

No reviewer challenged the core decision: comparator-level guards, the `seen`
pattern borrowed from `costSum`, and no new config, failure kind or seam.
Reviewers checked the code citations and found them accurate, with two
misquotes and a few line offsets.

The document still needs work before it can drive implementation:

1. It contradicts itself on what is decided.
2. Its implementation plan is a flat file list with no test-first order.
3. Its L3 proof adds lab plumbing that a hermetic pattern already covers.
4. It does not cover two surfaces, the CEL `tools` bindings and the CEL
   reference row.

Stage 8 judged every Stage 6 and 7 recommendation for scope creep. This report
adopts its verdicts, so the fix list below is the narrowed one, not the sum of
every request.

Readiness: **Not ready**. It becomes **Ready with changes** after A1, A8 and A9
below are fixed.

## Action items

### 🔴 Blocker

**A1. Order the implementation plan as test-first phases.** Replace the flat
items 1-19 with phases. Each phase gets a failing test, a green check, a
`go test` command and a commit point:

| Phase | Red | Green |
|---|---|---|
| P1, token guard | the "no usage" row errors with both keys | the `tokenSum` `seen` flag; CEL and aggregate token rows then pass with no further code |
| P2, `sequence` guard | the tool-mode rows | the helper call in the tool branch |
| P3, `retries` guard | the retries rows | the helper call |
| P4, CEL `tools` (A3) | the binding rows | the helper calls at both binding sites |
| P5, hermetic L3 (A6) | inline features red against the unguarded tree | green after P1-P4 |
| P6, docs | not applicable | `metadata.go`, `steps_cmd.go`, regeneration, CHANGELOG and `EGM.md` in one commit |

The `feature-history.md` retrospective follows after merge. This order is
required by CLAUDE.md:50-51 (red → green → refactor), and behaviour changes
route to go-test-writer (CLAUDE.md:107).

### 🟡 Major

**A2. Close the three Open Questions and delete the section.**

| Question | Decision | Where it goes |
|---|---|---|
| Legitimate zero | Fails hard | Risks (A7) |
| Double-counted tokens | A separate bug, out of 017 | One Non-Goal line; delete the Open Question and the Future Improvement |
| CEL `tools` | Guarded | A3 |

Sources: Z-M2, C6-M6, C7-M3.

**A3. Guard CEL `tools` at both binding sites.** Call the helper at
`cel.go:149` and `aggregate_cel.go:200`. A binding is computed only when the
expression references it (`cel.go:112-115`), so the "would break microservice
targets" reason in the spec is wrong for binding-site guards. Then:

- delete Non-Goal 86-88, Open Question 3 and Future Improvement 360-361;
- add one Behaviour-changes sentence: under `@runs` the guard fails all or
  nothing, the same as tokens;
- reject the extended non-goal from C6-N11.

Sources: Z-M1, C7-M7, F4.

**A4. Fix the error-text contract.**

- Make only the guard's own text a verbatim contract. Say the rendered message
  contains it.
- Do not strip `budgets:` from existing `tokenSum` errors (`budgets.go:98,
  101`). Stripping them would break the byte-identical goal for malformed
  values.
- Return the retries guard error without the `"retries: %w"` wrap
  (`retries.go:35`). The current item 3 produces `retries: retries: …`.
- Quote `budgets.go:190` exactly as it reads.
- Note the existing doubled prefixes (`cel: cel:`) as out of scope in one line.
- Make every sample error carry the fix hint the Goals require.

Sources: Z-N1, Z-N2, C6-M1, C6-M7, C6-N1, C6-N2, C7-M5, C7-M6, F6.

**A5. Document the ordered-assertion guard.** Add `calls tools in order:` to
Goals. List every guarded surface: budgets, sequence Forbidden, sequence Order,
retries, CEL `tools` and aggregate CEL `tools`, plus `tokens` in both CEL paths.
Quote the real Order failure message (spec line 182 misquotes it). Add a
`toolsInOrder` summary sentence. Sources: Z-N3, C6-M4, C7-M4.

**A6. Make the L3 proof hermetic and drop the researchbot plumbing.** Delete
plan items 9-12: the two emitters, the scenarios test, the `main.go` arms and
the `mentat.yaml` targets. Researchbot YAML plans cannot strip usage
(`emit.go:21-22` always writes it), so a variant would need new Go code.

Instead, prove both guards with inline features through `runInlineFeature`
(`internal/steps/custom_comparator_test.go:133`) over a stub trace that has no
gen_ai attributes. These run in `make ci`.

At most one e2e row remains, against the existing `checkout` target
(`mentat.yaml:50-57`). Before committing its reason substring, confirm that the
console output contains the bare guard text (I-M4, so far unverified). The
spec must state the trade-off: there is no literal end-to-end replay of CUJ 1.

CUJ 3 is proven by the unit row plus the existing green features. Do not add
a zero-tool scenario.

Sources: Z-M3, F5, C6-M5(b), C7-N2. The Stage 6 detail on the deleted items
(C6-M2, C6-M3, C6-N6, I-N4, I-N6) is withdrawn.

**A7. Add a Risks section of at most four accepted residual risks.**

1. **Bounded runs.** Late-exported usage or `invoke_agent` spans make the guard
   fire. Mitigation: append "or the spans carrying it arrived after the
   completeness window" to the tokens text, and name strict and ledger modes as
   the avoidance.
2. **A cache hit fails a `@runs` aggregate as a whole.** `runs.filter(...)`
   cannot exclude the run, because binding fails before evaluation. This is an
   accepted trade-off.
3. **Partial tool drift.** State that the guards cover the whole forest.
4. **Raw-selector absence steps stay vacuous.**

Leave the existing prose where it is.

Rejected for adding a mechanism:

- an engine qualifier on comparator errors, which breaks `engine.go:153`;
- an aggregate escape hatch, which breaks "they cannot disagree" at spec
  158-159.

Sources: C7-M1, C7-M2(a), C7-M8(b), C7-N5, F1, F2, F3.

**A8. Make the test plan executable.** The tables `TestBudgetsCompare`,
`TestSequenceCompare` and `TestRetriesCompare` carry only a `wantErr bool`.
Either add a `wantErrSub string` column, or write standalone tests modelled on
`TestBudgetsMalformedOnlyCostIsInvalidNotUnavailable` (`budgets_test.go:228`).

- Name the target test function for every row.
- Put the service-mode row in `TestSequenceServiceKind`.
- Add a `Kind: "tool"` row.
- Replace "unchanged" and "unaffected" with outcomes a test can assert.
- Add a direct row that keeps `ToolSequence` lenient.
- Drop the planned row that already exists.

Sources: I-M2, I-M7, I-N1, I-N2, I-N3, I-N14.

**A9. Give a mutation rehearsal that compiles.**

- `tokenSum`: change `if !seen {` to `if false && !seen {`. Commenting it out
  leaves `seen` unused, and Go then refuses to compile.
- `sequence`, `retries` and the CEL sites: delete one helper call at a time.

Steps:

1. Apply the mutation.
2. Run `git diff` and confirm the change is one line.
3. Run `go build ./... && go vet ./internal/comparator/`.
4. Watch the new rows fail.
5. Restore.

Sources: I-M1, C6-N9, F9.

**A10. Cover every generated reference surface.**

- Add `cmd/mentat/steps_cmd.go:211`. The CEL `tokens` row is hard-coded there,
  so the golden test won't catch it.
- Give the sentence per step:
  - `toolNeverCalled` and `toolCalledAtMost`: no `gen_ai.operation.name`;
  - `tokensUnder`: no usage keys;
  - `toolsInOrder`: per A5.
- Cite `summary:` lines, not `handler:` lines.
- Note that `go generate ./...` also runs mockgen.
- Don't pin verbatim summary text: the golden compares output from the same
  tree with itself.

Sources: I-M3, I-M5, I-N5, I-N8, F7.

**A11. Name one positive control.** The default is the existing step
`a span matching "gen_ai.operation.name=execute_tool" exists`, with the ordered
step as the stronger option. Note that a positive control is wrong for agents
where zero tools is correct (CUJ 3). Change only CUJ 4's Then clause. Sources:
C7-M9, F8. C6-N4's alternative is not taken.

**A12. Define terms once.** Define "uninstrumented trace" and "partial drift"
in The Problem, and replace "empty trace" at lines 38-39 and 182. Add one-line
glosses for "settle/bounded" and "witness". Sources: C7-M10, C6-N11 (first
bullet), F11.

**A13. Give reasons where the spec gives history.**

- Alternative F: use the technical reason. Qualifiers never fail a verdict, so
  a vacuous pass would survive. Do not say "decided in ideation", and do not
  say "fails the run".
- Security: state why there is no exposure. The guards read attributes already
  in `Evidence` and add no I/O.
- Additional Resources:
  - Give a plain repo URL for Tracetest.
  - Turn the 008 and 016 references into relative links.
  - Drop `concepts_brief.md`, which is untracked, or inline its relevant
    point.
  - Source Alternative A's dates.

Sources: C7-M11, C7-M12, C7-M13, C7-N9.

**A14. Restate the measurement precisely.**

- Use comparator names (`budgets`, `sequence`, `retries`), not step phrases.
- Say what "service mode unchanged" compared.
- Replace the stale fixture-impact bullet (lines 236-239) with the measured
  result.
- Give the measurement's reproduction steps, or mark it as a one-off probe.
- Rewrite "the two new meta rows fail" as "both rows pass: `mentat run` exits
  non-zero, and each run's output contains its reason string".

Sources: I-M6, I-M4, Z-N4, C6-N8, C7-N3, I-N10, I-N11.

### 🟢 Nit

**A15. Structural and style sweep.** None of these changes scope:

- the rollback text ("revert of one commit"; C6-N10, C7-N1);
- `TokensInOut` attribution (C7-N4);
- the missing horizontal rule (C7-N6);
- description sentences for Alternatives D and F (C7-N8);
- filler, emphasis, jargon and fragment fixes (C7-N10 to C7-N24);
- helper wording (C6-N3, narrowed by F9);
- the helper name and test rows marked illustrative (Z-N6);
- shrinking Alternatives A and B, and marking the Phase 5 Tracetest adapter
  dropped in the framework design doc (Z-N5);
- the coverage command, not the skill name (I-N7);
- the CHANGELOG section and breaking-change form (I-N9);
- unclear terms in the e2e paragraph (I-N12);
- item 1 voice (I-N13);
- reused words in item 10, which A6 removes (I-N15);
- item 19 actor and criterion (I-N16);
- the CUJ 2 text matching the sample error (C7-N19);
- "two judges" colliding with `Judge` (C7-N22);
- Alternative C's cons (C7-N23);
- the NFR performance wording (C7-N24).

## Rejected recommendations

| ID | Recommendation | Why rejected (Stage 8) |
|---|---|---|
| C7-M2(b) | Engine attaches the bounded qualifier to comparator errors | New cross-cutting mechanism; breaks `engine.go:153`; forces reporter changes |
| C7-M8(a) | Aggregate escape hatch through a sentinel error | New mechanism; makes aggregate `tokens` disagree with single-run |
| C6-M5(a) | New zero-tool researchbot scenario plus feature plus e2e row | Scope creep; the unit row plus existing features prove CUJ 3 |
| C6-N11 (second bullet) | Extend the CEL `tools` non-goal | Conflicts with A3 |
| C6-M1 option 2 | Keep the retries wrap and prefix the guard | Re-creates the double prefix |
| C6-N5 | Pin metadata sentences verbatim | The golden is self-consistent within a tree |
| C7-N7 | Add a Key Decisions section | It would state D1-D3 a third time |
| C6-M2, C6-M3, C6-N6, I-N4, I-N6 | More detail on researchbot plumbing | That plumbing is deleted under A6 |

## Traceability matrix

| Raw finding | Action |
|---|---|
| Z-M1 | A3 |
| Z-M2 | A2 |
| Z-M3 | A6 |
| Z-N1 | A4 |
| Z-N2 | A4 |
| Z-N3 | A5 |
| Z-N4 | A14 |
| Z-N5 | A15 |
| Z-N6 | A15 |
| C6-M1 | A4 |
| C6-M2 | rejected (A6) |
| C6-M3 | rejected (A6) |
| C6-M4 | A5 |
| C6-M5 | A6, option (b) |
| C6-M6 | A2 |
| C6-M7 | A4 |
| C6-N1 | A4 |
| C6-N2 | A4 |
| C6-N3 | A15 |
| C6-N4 | A11, not taken |
| C6-N5 | rejected |
| C6-N6 | rejected (A6) |
| C6-N7 | A6, narrowed to the Then text of the e2e row |
| C6-N8 | A14 |
| C6-N9 | A9 |
| C6-N10 | A15 |
| C6-N11 | A12 (first bullet); second bullet rejected |
| C7-M1 | A7 |
| C7-M2 | A7, option (a) |
| C7-M3 | A2 |
| C7-M4 | A5 |
| C7-M5 | A4 |
| C7-M6 | A4 |
| C7-M7 | A3 |
| C7-M8 | A7, option (b) |
| C7-M9 | A11 |
| C7-M10 | A12 |
| C7-M11 | A13 |
| C7-M12 | A13 |
| C7-M13 | A13 |
| C7-N1 | A15 |
| C7-N2 | A6 |
| C7-N3 | A14 |
| C7-N4 | A15 |
| C7-N5 | A7 |
| C7-N6 | A15 |
| C7-N7 | rejected |
| C7-N8 | A15 |
| C7-N9 | A13 |
| C7-N10 to C7-N24 | A15 |
| F1 | A7 |
| F2 | A7 |
| F3 | A7 |
| F4 | A3 |
| F5 | A6 |
| F6 | A4 |
| F7 | A10 |
| F8 | A11 |
| F9 | A9 |
| F10 | rejected (C7-N7) |
| F11 | A12 |
| I-B1 | A1 |
| I-M1 | A9 |
| I-M2 | A8 |
| I-M3 | A10 |
| I-M4 | A6, A14 |
| I-M5 | A10 |
| I-M6 | A14 |
| I-M7 | A8 |
| I-N1 | A8 |
| I-N2 | A8 |
| I-N3 | A8 |
| I-N4 | rejected (A6) |
| I-N5 | A10 |
| I-N6 | rejected (A6) |
| I-N7 | A15 |
| I-N8 | A10 |
| I-N9 | A15 |
| I-N10 | A14 |
| I-N11 | A14 |
| I-N12 | A15 |
| I-N13 | A15 |
| I-N14 | A8 |
| I-N15 | A15 |
| I-N16 | A15 |

## Not yet checked by anyone

- **The e2e reason substring.** No one has confirmed that console output for a
  comparator error contains the bare guard text (I-M4). Check it before writing
  the e2e row in A6.
- **The 24-package measurement.** It was observed only in this session's
  scratch probe. It is not reproducible from the repo until A14 adds the steps.
