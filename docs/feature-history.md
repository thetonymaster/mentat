# Feature history

Retrospectives for shipped features, newest decisions last. The rules that still bind are in
`CLAUDE.md`; this file keeps the measurements and corrections behind them.

Features 001–014 are shipped. **011-comparator-gherkin-invocation**
(`specs/011-comparator-gherkin-invocation`, implemented 2026-09-10, all 37 tasks
complete) is **merged to `main`** as `ec4efbc` (#39). Both plan
invariants held: the public-surface golden changed **exactly once, by exactly two
lines**, and no `stepDefs` drift-test assertion was edited anywhere in the branch —
the operational test of D1's claim that this was Option A and not Option B.

What landed: `core.ExpectationParser` (aliased on the facade), one generic `stepDefs`
row in a new **seventh** group `Extend` (39 rows/6 groups → 40/7),
`comparatorSatisfiedByDoc` in `internal/steps/steps.go`, and `Engine.Comparators()`.

Four corrections this feature made to its own artifacts — worth knowing before
trusting the spec text:

- **godog is non-strict by default**, so an UNDEFINED step is reported and the SUITE
  STATUS is still 0. The first reading of this — that a mistyped `Then` step therefore
  passes silently in a real run — was **wrong**, and the correction is worth keeping:
  `mentat.Run` discards the suite status (`_ = suite.Run()`, `run.go`) and derives
  Results from the collector, and godog passes the After hook
  `step is undefined: <text>` as stepErr, so the scenario is recorded as FAILED. The
  collector path is what makes `mentat.Run` correct, not what breaks it.
  The gap WAS real in exactly one place — `ctl.ReplayFeature`, which derived its
  verdict from the suite status directly, so `mentatctl replay` reported success on a
  feature whose assertion never ran. Fixed with `Strict: true` there and covered by
  `TestReplayFeatureFailsOnUndefinedStep`;
  `TestUndefinedStepFailsTheRun` guards the `mentat.Run` side, since that behaviour is
  emergent from godog's hook contract rather than asserted anywhere in mentat.
- **The embedded-quote edge case cannot happen.** The spec and
  `contracts/step-grammar.md` said a name containing a quote is *truncated* at the
  quote. The pattern is anchored at both ends and `([^"]+)` cannot cross a quote, so
  such a line matches nothing at all. Pinned by
  `TestCustomComparatorPatternRejectsEmbeddedQuote`.
- **`Registry.Comparators()` did not sort** while its `Reporters()` sibling did, and
  had zero non-test callers. 011 is its first caller, and it feeds an error message,
  so the sort was added at the source.
- **`tasks.md` T009's red was not achievable as written** (assert `suite.Run() == 0`
  and expect an undefined-step failure — see the non-strict point above), and T015
  tested a guard T010 mandated, so it could never have been observed failing. Both
  were reordered so every test was seen red first.

Read the spec's **Decisions** (D1–D5) first — D1 in particular, which narrows the
feature to one generic step row plus an optional `ExpectationParser` seam and defers
comparator-contributed Gherkin phrases to 012. Three findings shrank this feature
below how 009 framed it, all in `research.md`:

- `type Expectation = any` is **not** the blocker. Six comparators already build
  typed expectations from feature-file text; only the *choice* of concrete type is
  frozen at compile time.
- No new engine plumbing. `Engine.Comparator(name)` exists and `world.eng` is a
  concrete `*engine.Engine`; the sole addition is `Engine.Comparators()`.
- **R6 corrected the spec**: the L3 red-on-bad proof belongs in `internal/steps` as
  an in-process godog suite, *not* in `e2e/` — that suite drives a prebuilt
  `cmd/mentat` binary which cannot contain a Go-registered comparator, and sits
  behind a build tag `make ci` never compiles.

The mutation rehearsals are recorded in the test files themselves
(`surface_test.go` for the nameability probe, `internal/steps/custom_comparator_test.go`
for the four step-level ones), including one that initially failed to go red because
the *mutation* had not applied — "the mutation didn't fire" and "the guard is real"
are indistinguishable from test output alone.

**Roadmap, renumbered by 011's D1:** 012 is comparator-contributed Gherkin phrases
(Option B, a superset of 011 — nothing 011 builds is discarded); CLI/`mentatctl` UX
moves from 012 to 013. The 009 roadmap line
(`specs/009-extension-surface-integrity/spec.md:143`) was corrected on 2026-09-10,
along with its `:65` sibling that cited the range `010–012`.

**Renumbered again 2026-09-11, by 012's convergence:** **013 is built-in step-pattern
disjointness**, and CLI/`mentatctl` UX moves from 013 to **014**. See the roadmap entry
after 012 below for why 013 exists. *(Appended 2026-09-11 by the renumber below: the
"014" this paragraph assigns to CLI UX is now **015**. The wording is left as written
because it records what the decision said at the time.)*

**Renumbered a third time 2026-09-11, by a defect found in merged 012:** **014 is
freezing contributed phrases at engine composition**
(`specs/014-freeze-contributed-phrases`), and CLI/`mentatctl` UX moves from 014 to
**015**. 013 is unaffected. Before 014, `Engine.ContributedPhrases` re-invoked comparator
code on every call, contradicting the once-per-build contract the facade documents. See the
014 entry below.

**012-comparator-gherkin-phrases** (`specs/012-comparator-gherkin-phrases`, implemented
2026-09-11, all 69 tasks complete) is merged to `main` as `f6bb402` (#41).

What landed: two OPTIONAL seams in `internal/core` — `PhraseContributor` (a comparator
declares the Gherkin sentences that invoke it) and `CaptureParser` (its captures become
the comparator's own Expectation) — plus `ContributedPhrase`, `Engine.ContributedPhrases`,
a `reflect.MakeFunc` handler bridge in `internal/steps/phrase.go`, `mentat.Validate`, and
`Strict: true` on `mentat.Run`'s godog options. Convergence added two finding classes:
`step-argument` (Phase 9) and `ambiguous-step` (Phase 10) — see the godog notes below, since
both are consequences of measured godog behaviour rather than design choices.

The headline guarantee is **equivalence**: a contributed phrase and 011's generic step
produce identical pass/fail, identical reason text, identical qualifiers and an identical
expectation value (`custom_phrase_facade_test.go`). 011's path is provably untouched — the
`Extend` row and `comparatorSatisfiedByDoc` are byte-identical, and the only edit to its
test file is one mechanical `mustInit(...)` wrap.

Four corrections this feature made to its own artifacts — the same shape as 011's, and
worth reading before trusting the spec text:

- **R10: the ambiguity defect is LATENT, not live.** R1's first draft claimed it was
  "reachable between two built-in patterns today". Measured false — the 40 built-in
  patterns are **pairwise disjoint** across 1530 generated sentences covering every
  alternation branch, and registration is single-pathed. Contributed phrases are what
  make it reachable, so `Strict` is a prerequisite of 012 rather than a separable bugfix.
  Pinned by `TestBuiltinStepPatternsArePairwiseDisjoint`, which nothing asserted before.
- **R11: the nameability sweep does NOT demand the new aliases.** R2 claimed 010 would
  pay for itself here. Measured false — `TestFacadeNameabilitySweep` is SEEDED from the
  aliases that already exist, so removing one removes its seed and nothing fires; and both
  new seams are optional, so no published type references them. SC-008 still holds, via
  the public-surface golden plus the external-package compile-time witnesses — the same
  pair 011 used. **A gate's coverage is a property to measure, not to infer from its name.**
- **`StepBindingFindings` had ONE non-test caller, not two** (`cmd/mentat/validate.go`).
  Which is also why its `sync.Once` never bit: its only consumer was a single-shot CLI
  process.
- **Both stdout goldens captured godog's step-definition SOURCE LINE**
  (`# metadata.go:75 -> *world`), so documenting `registerSteps` churned them with no
  change to rendered output. Both normalizers now collapse the line number and keep the
  filename. The e2e one was caught only by running `go test -tags e2e` — `make ci` does
  not compile that lane.

Three design decisions worth knowing before extending this:

- `registerSteps` takes its phrases as a **parameter**, not from `w.eng`. The drift test
  drives it with a zero `world` whose `eng` is nil; nil-guarding would be the silent
  fallback that makes a drift test assert over an empty set while believing otherwise.
- The drift gate became a **partition** (every registered pattern is either a `stepDefs`
  row or a member of the supplied contributed set, counts adding up) rather than being
  relaxed into an unchecked superset.
- Validation lives in `internal/steps`, not `engine.Build`: `internal/engine` cannot import
  `internal/steps`, and V4 (collision with a built-in) is a statement about `stepDefs`.
  It runs at composition, so no scenario executes when a phrase is malformed.

`docs/extending/phrases.md` is the authoring guide. `mentat steps` and `docs/steps.md`
remain **built-in only** — a compiled binary cannot see a consumer's registrations, which
is structural; use `mentat.Validate` and the engine-scoped renderer from your own test
binary.

Read `research.md` before touching anything godog-related. Everything below was
**measured** against the pinned `godog v0.15.1`, and every one of these corrected a claim
someone had previously asserted without testing:

- **godog reports an ambiguous match only under `Strict`** (`suite.go:547-553`), and
  `mentat.Run` did not set it (`run.go:411-419`). Measured: two patterns matching one
  step resolve **silently to the first-registered one and the scenario PASSES** — the
  After hook receives a nil `stepErr`. 011's D1 asserted the opposite. Enabling `Strict`
  surfaces it through the existing After-hook path as a FAILED scenario naming every
  matching expression — no new mechanism needed. The branch was **latent, not live**, at
  `0f9dcea` (see R10 above); built-ins register first, so the phrase a contributed
  collision would silently swallow is always the contributed one.
- **godog SILENTLY DISCARDS any step argument the handler did not declare** — the
  conversion loop runs `i < numIn`, so a step carrying a docstring **or a data table**,
  matched by a phrase that takes none, runs on its captures alone and the scenario
  reports **PASSED** with the argument never read. **Now closed for BOTH sources** by
  `StepArguments` (`internal/steps/stepargs.go`) at scenario init, in `mentat.Validate`
  and in the `mentat validate` binary, with an unrecognised argument kind rejected by
  default so the next argument type godog adds is refused rather than silently joining
  the list of things that vanish.

  It took **three** attempts, each aimed at an instance rather than the mechanism, and
  review found the same hole one step over every time: docstrings on phrases → data
  tables on phrases (one struct field away) → **all 40 built-in steps** (no comparator
  needed to reach it at all). The built-in half is the one worth remembering: it was
  pre-existing on `main`, reachable by anyone who types a docstring under the wrong step,
  and it survived two rounds of fixing *this exact defect* because each fix was scoped to
  where the defect had been found rather than to what caused it.

  The expected argument is **derived by reflection from each `stepDefs` row's handler
  signature**, never listed beside it — a hand-kept list would be a second source of truth
  for the thing `stepDefs` exists to be the only source of, and it would drift silently
  back into the same unearned green. Pinned end-to-end by
  `TestBuiltinStepWithSurplusArgumentMakesTheRunRed`, rehearsed against the pre-fix state
  (`stepArgs := StepArguments{}` → suite status 0, "1 scenarios (1 passed)").

  Two review rounds on the FIX found the same defect class inside it, twice: the comment
  claiming godog delivers an argument only into `*godog.DocString`/`*godog.Table`
  (**false** — a plain `string` parameter receives it too, so a drifting handler would
  false-RED every scenario using its step; now an arity invariant, `checkBuiltinArity`),
  and a message promising a silent pass in cases that actually fail loudly. Chasing the
  second exposed a real panic: `toolsInOrder`/`servicesInOrder` dereferenced a typed-nil
  `*godog.Table`, unlike all nine docstring handlers. Both now nil-guard.
- **Enabling `Strict` churns zero goldens**, measured on both surfaces (`go test ./...`
  and `go test -tags e2e` with the harness up). `make ci` does not compile the e2e lane,
  so it is not evidence for this on its own.
- godog accepts no `[]string` or variadic step handler (`internal/models/stepdef.go:222-233`)
  and **silently discards surplus captures** (`stepdef.go:58`), so contributed phrases need
  a `reflect.MakeFunc` bridge with arity derived from the pattern's `NumSubexp()`.
- **godog's ambiguity check reduces to a per-sentence multi-match, so the static check is the
  SAME predicate and not an approximation** (R15). `matchStepTextAndType`
  (`suite.go:511-556`) returns `ErrAmbiguous` under `Strict` when more than one registered
  expression matches, and its `keywordMatches` filter (`suite.go:558-560`) is **inert for every
  Mentat step** — `ScenarioContext.Step` registers with `formatters.None`
  (`test_context.go:255-257`) and `registerSteps` uses `reg.Step` for both halves
  (`metadata.go:107,110`). Had any step registered via `Given`/`When`/`Then`, a static check
  ignoring the keyword would false-RED valid files; a repo-wide grep confirms none does.

  This closed the last Validate/Run asymmetry: `mentat.Validate` used to report **CLEAN** on a
  step `Run` refuses as ambiguous, i.e. a validator certifying a suite the runner rejects —
  the drift D7 exists to remove. `StepBindingFindings` (`internal/steps/precheck.go`) now
  classifies every step by how many patterns match: `0` → `unbound-step`, `1` → clean, `>1` →
  **`ambiguous-step`** naming every match in registration order. One function answers all three
  because it is one question; a separate ambiguity check is how the two would drift apart again.

  Reachable because pattern validation rejects only **identical** patterns, so two
  distinct-but-overlapping contributed phrases coexist legally. It reaches suites through
  `mentat.Validate`; from the binary it is unreachable **as measured, not structurally** — the
  disjointness test substituted nine fixed fillers, so it was evidence, not proof. **013 retired this hedge**: built-in disjointness is now DECIDED, and `pattern-overlap` reports contributed overlap with no corpus at all.

  **Neither `ambiguous-step` nor godog computes regex overlap.** Both classify per sentence,
  so a collision on a sentence the corpus does not contain is invisible to both. As
  originally written this said "neither Mentat nor godog", and reported by "nobody" — true
  at `0f9dcea` and retired by 013, which added `Intersects` and reports the pattern-pair
  question with no corpus at all.

All five are properties of the **pinned** `godog v0.15.1`; a bump re-opens them.

**014-freeze-contributed-phrases** (`specs/014-freeze-contributed-phrases`, implemented
2026-09-11) is merged to `main` as `6df9895` (#42).

What landed: an unexported `phrases []PhraseBinding` field on `Engine`, captured once by
`capturePhrases` in `engine.Build` between `reg.Seal()` and the return;
`Engine.ContributedPhrases()` reduced to `return slices.Clone(e.phrases)` with its `error`
dropped (the defensive registry-inconsistency check moved into `Build`, message intact);
and the single production caller at `internal/steps/phrase.go` simplified accordingly.
`resolvePhrases` keeps its own error return — V1–V5 are untouched. **No public API
changed**, and `mentat.go` was never opened.

The headline guarantee is **one vocabulary per engine**: the seam is consulted exactly
once per `Build`, and every later surface reads that snapshot rather than re-asking.

**The most important thing to know before trusting this feature's first framing: the
defect was LATENT, not live.** Each facade entry point builds its **own** engine —
`mentat.Run` via `buildEngine`, `Validate` and `StepReference` via `buildEngineForInspection`
(`run.go`) — and each consulted the seam exactly once. A shared stateful contributor
measured `calls=1,2,3` across the three entry points **both before and after** the fix, so
no shipped path ever observed drift, and a facade-level test of this cannot go red in
either direction. It is fixed because the published contract says once per build and
because the first shared engine would make it live. See spec D2 / research R11.

Four corrections this feature made to its own artifacts, in the order they were caught:

- **R10 — counting callers is not counting contracts.** R2 measured "one production caller"
  correctly and concluded the work was small. It never asked which tests *assert* the old
  behaviour. `TestPhrasesAddedAfterResolutionDoNotAffectTheBuiltEngine`
  (`internal/steps/phrase_test.go`) asserted `after == 2` — "resolution must reflect the
  comparators as they are when called" — and would have met an implementer at the last task
  with no licence to touch it. Inverted deliberately as **D1**, the feature's only authorized
  assertion change, justified because the test contradicted its own name and doc comment
  (both already described a snapshot). A green suite proves no test disagrees with the
  **code**, not that none disagrees with the **plan**.
- **R8 — the two-copies claim was wrong.** The first draft required a copy at capture and
  another on return. Measured false: the capture builds `[]PhraseBinding` element-wise from
  a ranged value, and every field in the graph is a `string`, so the transform already *is*
  the copy. The capture task was a no-op, and its paired test could not go red where it was
  filed — it is red *before* the freeze and green after, so it moved to the US1 phase.
- **R11/D2 — latent, not live** (above), which also relocated the cross-surface test from
  the facade to `internal/steps`, where one engine genuinely serves three surfaces.
- **"The e2e lane is the only byte-identity oracle" was false.** `TestGoldenHermeticStdout`
  (`mentat_golden_test.go`) is in the root package with **no build tag** and already runs
  under `make ci`. A plan step was resting on a wrong claim about the gate while a cheap
  oracle sat unclaimed.

Two guards are the feature's real legacy, both proved by mutation rehearsal:

- **`TestPhraseSnapshotStructsHoldOnlyValueTypes`** (`internal/engine/engine_test.go`) walks
  the field graph of `core.ContributedPhrase` and `engine.PhraseBinding` and fails on any
  slice, map, pointer, interface, chan or func. It exists because **both copies silently stop
  being copies** the moment a reference-typed field appears. Measured: a `*string` field
  compiles fine and every behavioural test still passes — only this guard and
  `TestPublicSurfaceGolden` fire, and the golden is blind to `PhraseBinding` and reports
  "the surface changed" rather than naming the real breakage. A `[]string` field instead
  breaks *compilation* via existing `!=` comparisons, which is an accident of how those
  tests are written, not a guarantee.
- **`TestAnEmptyContributorIsIndistinguishableFromANonContributor`** is the only test that
  catches `make`+`copy` replacing `slices.Clone`. That substitution is a *correct* copy that
  leaves every other test in the feature green; only the `ContributedPhrases() == nil`
  assertion sees it, because `slices.Clone(nil)` is nil while `make` allocates per call.

One rehearsal lesson worth keeping, recorded at
`TestContributedPhrasesConsultsEachContributorOncePerEngine`: the first attempt to revert
the freeze left `slices` imported-and-unused, so the package failed to **compile** and all
four guards reported FAIL with zero assertions run. A build failure and a real red are
indistinguishable at `go test`'s package line. 012's "the mutation didn't fire" lesson
arriving by a different door — asserting the edit landed on disk is not enough, the mutated
tree must also build.

**Roadmap after 012:**

- **013 — built-in step-pattern disjointness: SHIPPED.** The property is now **decided**, and
  no code path relies on it being true.

  What landed: `Intersects` (`internal/steps/disjoint.go`), a lazy product automaton over
  `regexp/syntax` deciding emptiness-of-intersection for a pattern pair with zero
  dependencies; a CI gate over every built-in pair; a `pattern-overlap` finding class
  reported by `mentat.Validate` for overlap involving a contributed pattern; and
  `matchingDefinitions`, which replaced `matchBuiltin`/`matchPhrase` so the step-argument
  check decides by match COUNT rather than by registration position.

  **Measured: 780 pairs over 40 patterns in ~17ms, zero intersecting.** The prototype
  baseline (0.36s) included compilation. Cost is reported by the gate, never asserted as a
  ceiling — a slow runner must not false-RED a claim about pattern disjointness.

  Five corrections this feature made to its own artifacts, each measured rather than argued:

  - **D1's central argument was wrong.** It said "a proof is a snapshot of 40 patterns; the
    41st reopens it", which is true of a hand proof and false of a decision procedure wired
    as a **gate** — the gate decides whatever set exists, every build. That conflation was
    the only reason the exact-decision route sat in *Out of Scope*.
  - **D2's cost estimate was wrong.** It said the route needed "a DFA library or hand-rolled
    automata". A ~250-line stdlib prototype disproved it in one sitting.
  - **`FoldCase` is the one alphabet `syntax` does not materialize.** `(?i)[a-c]` compiles to
    explicit ranges; `(?i)abc` compiles to single-rune instructions carrying `FoldCase` in
    `Inst.Arg`. A reader of `Inst.Rune` alone sees `'A'` and concludes the program cannot
    match `'a'`. The prototype shipped that defect and reported `^(?i)abc$` and `^abc$`
    disjoint. Found by the known-verdict corpus, not by reading the code — which is the
    argument for why the falsifiability story is not optional.
  - **FR-014 named a function on the run path.** An earlier draft placed the contributed
    check at `resolvePhrases`, which has three callers including `steps.go:101` — scenario
    init. The check lives in `EngineStepChecks`, whose sibling `stepPatternsFor` has exactly
    one caller. And a second draft claimed unexporting the helper was what kept it off the
    run path: **it is not**, since scenario init is in the same package. The guarantee is
    the call graph, not the name.
  - **SC-005 was false as written.** "Every existing suite produces byte-identical findings"
    does not survive FR-014: 012's ambiguity test drives two genuinely overlapping phrases
    and now reports the pattern-pair overlap as well as the per-sentence ambiguity. Narrowed
    to suites whose patterns do not overlap.

  Two things about the guards themselves, both worth knowing before extending this:

  - **The agreement check would have been vacuous.** Over the real built-in set the sentence
    corpus yields 1530 sentences and **zero** multi-matches, so "every sentence matching two
    patterns must be reported intersecting" iterates an empty set. It carries a positive
    control (1531 sentences, 1 multi-match) so the assertion is provably executed. The
    differential sampler carries one for the same reason.
  - **One mutation stayed green, correctly.** Dropping the rune-class UPPER boundaries in the
    alphabet partition reddens nothing — and that is right: the partition keeps every range's
    lower bound, so it can only over-approximate, never under, and a false "intersect" is
    caught loudly by witness re-verification. The upper cuts buy precision, not correctness.
    Collapsing the alphabet to a single class *does* under-approximate and reddens four rows.
    The obvious reading of that green ("the alphabet is unguarded") is wrong.

  `TestBuiltinStepPatternsArePairwiseDisjoint` is kept and reframed as an independent
  sentence-corpus cross-check (D3) — a promotion, since two mechanisms of different kinds
  mean a disagreement proves one is broken. Its name is unchanged; see **D6**, added by
  the convergence phase, which records that decision against T035's rename directive.

  This paragraph said "six references point at it" and `tasks.md` T035 said six rename
  sites. **Measured 2026-09-11: 18**, outside 013's own `tasks.md` — 5 in `internal/steps`,
  2 here, 3 in merged 012 artifacts, 8 across 013's own. Two of them decide the question:
  FR-005 names the test *by name*, so a rename edits a requirement, and the merged-012
  references sit in contracts T048 deliberately annotated rather than rewrote. A rename
  costed at six sites was costed at a third of its reach.

  **Convergence (Phase 8, T059–T063) found five gaps, and four were the same shape as the
  defect 013 was raised to fix, one level out: claims about a GUARD's reach that nobody had
  run.** Behaviour was converged — every FR and Constitution principle was satisfied in
  code — and the verification layer was not.

  - **SC-011 had no test.** FR-017 held by call graph, which is true and is not a
    measurement. The only root-package overlap test called `mentat.Validate`, which never
    enters scenario init, while its own doc comment claimed FR-017 was pinned — a claim
    that could not have failed however the run path behaved. Now measured by
    `TestOverlappingPhrasesDoNotPerturbASuiteOutsideTheOverlap`.
  - **"Byte-identical run output" was unmeetable as written.** godog's formatter ends every
    run with an elapsed time, so two runs of an unchanged suite already differ. Same
    correction SC-005 needed; SC-011 now says "up to the trailing duration line".
  - **A predicted red was wrong.** `custom_phrase_facade_test.go` predicted that deleting
    `run.go`'s fold-in "would leave the suite green". Rehearsed: **two** root-package tests
    catch it, and `internal/steps` stays green. The structural half was right, the coverage
    half was not — which is why FR-007 asks for a transcript and not a prediction.
  - **`quickstart.md` named a test that never existed** (`TestClosureRefuses`). `go test
    -run 'A|B'` exits 0 when only `A` matches, so the documented command passed while half
    its named coverage was imaginary. All twelve `-run` patterns re-audited against the
    actual `func Test…` set; it was the only bad one.

  The general lesson, and the one worth carrying into 014: **this feature's own discipline
  had to be applied to this feature's own tests.** A guard's coverage is a property to
  measure — 012's R11 — and that applies to the guards a feature adds while removing
  someone else's unmeasured claim.

  **PR review (#43) then made the same point three more times, and the record should say
  so rather than let this entry read as a feature that fixed the failure mode cleanly.**
  Each round fixed the instance in front of it and shipped the identical error one level
  out:

  | Round | Shipped | Wrong because |
  | --- | --- | --- |
  | 1 | no bound on the product search, declined because "no blowup could be produced (best attempt 532µs)" | evidence mistaken for proof. One deliberate construction refuted it: `^[ab]*a[ab]{n}$` vs `^[ab]*b[ab]{n}x$` grows ~15× per +4 and both patterns are legal and anchored |
  | 2 | a per-pair state bound | bounded the **search**, not the **work** — N phrases give N(N−1)/2 + 40N pairs, each handed a fresh budget |
  | 3 | a per-pair *report* of the unchecked remainder | bounded the work, not the **output** — Θ(N²) findings to say one thing, which the same function already rejects for an undecidable pattern ten lines above |

  Two things worth keeping from that. **The fix for "I could not produce a failure" is to
  try harder at producing one, not to write the limitation down** — 013 documented the
  unbounded path honestly in `contracts/decider.md` and that honesty did nothing, because
  a recorded limitation is still a limitation. And **a bound is not one decision**: cost
  has an inner loop, an outer loop and an output, and fixing whichever one review names
  leaves the other two. The decider now carries `maxProductStates` (per pair),
  `maxValidationStates` (per analysis) and a single summary finding for the remainder,
  because each was needed and none implied the others.

  Read `specs/013-builtin-pattern-disjointness/research.md` R1–R8 before touching the
  decider, and `contracts/decider.md` for what a negative verdict does and does not mean.

- **014 — freeze contributed phrases at engine composition: SHIPPED** as `6df9895` (#42).
  The fix is the per-engine snapshot described in the 014 entry above — explicitly *not* a
  package-level `sync.Once` cache, which 012 deleted for breaking engine isolation and which
  `TestContributedPhrasesAreScopedToTheirEngine` guards in both construction orders.

- **016 — message ledger completeness.** Implemented on branch `016-message-ledger`,
  numbered after 015 so the roadmap is not renumbered again. Design and evidence:
  `specs/016-message-ledger/spec.md`.

  The question was how to know an event-driven run is finished. Four approaches were
  built and measured on `tracelab/eventflow` before one was chosen, and the measurements
  overturned two of them. A `receive` span at message pickup caught a slow consumer, but
  under the parallel suite the late message was still waiting in the consumer's queue
  and had no span at all, so the false green came back in 3 of 4 runs. A pending-work
  gate over those spans failed the same way. A broker-wide "queues are empty" check
  cannot work in parallel: other runs keep the queues busy and it cannot say whose
  message is pending. What worked is making the broker report, per message, which
  destinations owe work, into the run's own trace.

  Two lessons worth keeping. **Anything the application emits about itself cannot
  catch a misrouting**, because the defect that misroutes the message also misreports
  it: the obligations have to come from the broker. And **every "drop it if nothing
  reads it" rule is a fallback**: the first witness dropped queues with no consumer at
  routing time, which would erase a restarting consumer's work and pass the run. The
  witness now drops only declared sinks; an absent consumer leaves the ledger open and
  the run fails loudly.

  Before changing the ledger, read the contract; the rule must keep reading span
  attributes only, so the correlator stays free of any broker dependency.

- **017 — HTTP chains.** Implemented 2026-12-30, tickets #66 to #73. Design, deviations and
  evidence: `specs/017-http-chains/spec.md` and `research.md`.

  A scenario can send several HTTP requests as one run, save values from a response, and poll
  until a response meets a condition. The proof is seven hermetic guards, each seen red under
  a mutation, and four eventflow scenarios. They pass on the healthy app, and `ship_unpaid`,
  `late_ship_unpaid` and `oversell` fail them. The results of `orders.feature` did not change.

  What differed from the plan:

  - **A red scenario was weaker proof than the spec assumed.** The spec said that the
    declined-card chain fails under `late_ship_unpaid` because the ledger wait brings the
    shipment in, made 12s late. With shipping idle, the same chain in settle mode (5s) failed
    too: shipping's `receive` span exists milliseconds after the order. An assertion on
    `shipment.create` separates the two modes: found 1 in ledger mode, 0 in settle mode.
    Behind a backlog of two orders the original chain does too: settle mode passed it, ledger
    mode failed it.
  - **"Header values never appear" covers what Mentat writes.** godog's console output prints
    steps as written.
  - **Go's HTTP client drops or quotes some request headers**, so chain steps refuse them.

  Rules learned: **run the control.** To claim that a mechanism causes a failure, turn that
  mechanism off and see the failure go away. And **match a failure on text that only the
  causal failure has**: `shipping` is also in the message of a ledger timeout.

- **015 — CLI/`mentatctl` UX.** Renumbered from 013 to 014 on 2026-09-11, then from 014 to
  015 the same day by the entry above.

- **Nested usage counted once (2026-12-18).** `tokenSum`, `deriveCost` and `TokensInOut`
  added usage over every span, so one Normandy 2.6.0 call was reported three times. The
  rule is now match or error (`internal/comparator/usage.go`, invariants in
  `internal/comparator/EGM.md`).

  Two looser rules were rejected. Accepting an agent total lower than its calls would keep
  Normandy runs with a context summary or a failed billed call working (its run total
  leaves both out), but would silently drop an agent's own extra usage. Counting only the
  outermost `chat` spans never errors, so it hides every mismatch. The strict rule can be
  loosened later without changing a passing result; the reverse is not true.

  Known limit: extra usage that happens to equal the sum below it looks like a
  restatement and is counted once.

- **018 — instrumentation presence guards.** Verified 2026-12-30 on the integration branch
  `claude/implement-spec-0018-ca228b`, before its merge to `main`. Design and
  alternatives: `specs/018-instrumentation-presence-guards/spec.md`.

  Token and tool assertions passed on a trace that did not carry the attributes they read.
  The spec's probe on unguarded code gave an HTTP-only trace to each surface: `tokenSum`
  returned 0 with no error, and CEL `tokens`, aggregate `r.tokens`, `never called`,
  `at most N times`, CEL `tools` and aggregate `r.tools` all passed. Only
  `calls tools in order:` failed, with a message that did not say why the list was empty.
  All of them now return an error that names the missing attribute.

  **The lesson came from Tracetest, not the tool.** Its Trace Analyzer checks the
  instrumentation itself. Mentat dropped the planned Tracetest adapter and kept one rule:
  an assertion must not pass when the instrumentation it reads is absent.

  Observed on the combined code:
  - Mutations: each of the spec's six built, passed `go vet`, and turned every test the
    spec lists for it red. Each one also turns the L3 test in `internal/steps` red, which
    drives all eight surfaces; the spec had planned L3 rows for two of them.
  - e2e: the full lane passed, including the new row, where `mentat run` goes red on a target
    with no gen_ai spans. The spec had predicted this only by reading.
  - `triagebot-langchain`: the spec left its usage attributes unconfirmed. Its scripted model
    was run through the real export path and the spans were read back from Tempo. Both `chat`
    spans carry `gen_ai.usage.input_tokens` and `gen_ai.usage.output_tokens`, and the
    `@deploy` scenario passes its token budget. No live model was called.

  Known limit: the guards look at the whole forest, so one correctly instrumented span
  satisfies them. Partial drift still passes and needs a witness, as in 008 and 016.

  Two traps when several worktrees share one machine, neither a defect in the guards:
  - golangci-lint's cache is shared, and returned paths from other worktrees that defeat the
    exclusions: 79 false findings, until each worktree set its own `GOLANGCI_LINT_CACHE`.
  - The Docker harness is shared too, and Tempo keeps its traces in the container. During this
    verification another worktree recreated Tempo, and a run in progress failed to resolve
    with a Tempo HTTP 500. The old container and its traces were gone. `task harness-up` can
    do this; `docker compose -f deploy/docker-compose.yml up -d --no-recreate` does not.
