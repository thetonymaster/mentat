# Changelog

All notable changes to this project are documented here. The format is based on
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres
to [Semantic Versioning](https://semver.org/spec/v2.0.0/).

## [Unreleased]

## [0.1.0] - 2026-12-31

### Added

- **HTTP chains (017): `http.base_url` and chain steps.** An HTTP target can set
  `http.base_url` instead of `http.url` and `http.method`; each chain step then names its
  own method and path. The two forms are mutually exclusive. In code the new field is
  `HTTP.BaseURL`.
  - `I send GET "/things/7"` and `I send POST "/things" with body:` send one request each
    (`GET`, `POST`, `PUT`, `PATCH` or `DELETE`). All sends of a scenario share one run id
    and one trace. A non-2xx response fails the step unless the scenario declared it.
  - Checks that read only the response (status, body, result) judge the latest response
    and do not wait for the trace, so a scenario can check a response and then send again.
    The first check that needs the trace fetches it, once; a send after that is an error.
    `the run satisfies` decides from its expression: `status == 200` needs no trace,
    `tokens < 10` does.
  - `the next request has header "X" set to "v"` and `the next response has status 404`
    shape the next request only. The header replaces the target's header of the same name;
    the status must match exactly. Correlation headers, and headers the HTTP client manages
    (such as `Host`), cannot be set. Errors and reports do not show header values, a mistyped header step's included, but the
    console output prints each step as written, so a real token belongs in the target's
    `headers` in `mentat.yaml`.
  - `I save "id" from body.id` keeps a value of the latest response, and `{{id}}` puts it
    into the path, query, header values or JSON body of a later request of the same
    scenario, escaped for that place. The expression is CEL and may only select, as in
    `body.items[0].id`. Integers keep every digit; a missing key, null, a list, a map or a
    number that is not an exact 64-bit integer is an error.
  - `I poll GET "/things/{{id}}" every 200ms within 20s until body.status == "shipped"`
    repeats a request until its response meets a CEL condition, and later checks judge that
    response. The interval is at least 100ms and shorter than the time limit. A non-2xx
    response that the condition cannot read is tried again; such a 2xx response, or a request
    that gets no response, fails at once. Running out of time fails the scenario with the
    number of attempts, the statuses seen and the last response. The attempts carry no run
    id, so they are never part of the trace.
  - A chain is refused on a target that is not HTTP, has no `base_url`, or is in `strict`
    completeness mode; under `@runs(N>1)`; when replaying a saved run; and in a scenario
    that also uses an existing drive step. An existing drive step on a `base_url` target
    is an error.
  - A password in a target's URL is hidden in errors and in the log.
  - `mentat validate` and `mentat.Validate` check chains, and a run fails a scenario with
    the same message before it sends anything. The finding classes are `chain-target`,
    `chain-mixed-steps`, `chain-runs`, `drive-after-trace` (a send or a poll after an
    assertion that reads the trace), `trace-without-traced-call`, `unused-request-setup` (a header or
    status step that no send or poll follows), `status-on-poll` (a declared status before a
    poll), `legacy-step-on-base-url`, `undefined-var` (a
    `{{name}}` that no earlier step saved), `bad-placeholder` and, for the expression of a
    save or a poll, `bad-cel`.
  - `tracelab/eventflow` has four chain scenarios (`features/chain.feature`), and its
    `verify.sh` shows that three injected defects fail them for the right reason.
  - An older Mentat binary rejects a config that uses `base_url`, with an unknown-field
    error at load.
  - An HTTP target with neither key now fails with `http.url (one endpoint) or
    http.base_url (chain steps) is required when adapter is http`, replacing `http.url is
    required when adapter is http`.
  - Migration: an *unkeyed* `mentat.HTTP` literal no longer compiles, because the struct
    has a fourth field. Convert it to keyed fields. Keyed literals are unaffected.

- **Completeness mode `ledger` for event-driven systems (016).** A request-scoped
  target that hands work to a broker answers before the work happens, so a settle
  window can close before a consumer acts and an absence assertion passes over a
  partial trace. In ledger mode a run is judged only when every message the broker
  routed for it has been processed: a broker witness adds a `route` span listing the
  destinations that owe work (`test.ledger.consumers`), and each consumer's `process`
  span with `test.ledger.outcome=done` settles its item (a `requeued` one does not). No time window decides a pass; an open ledger at the poll
  timeout is an error naming what is still owed, and a messaging span missing a
  required attribute is an immediate error. Each run closes on its own `test.run.id`,
  so it works with parallel scenarios.

  **Measured on `tracelab/eventflow`** (RabbitMQ), with shipping acting 12s late on an
  unpaid order: settle 5s passed the scenario that forbids shipping; ledger mode
  failed it in 3 of 3 runs of the full suite at concurrency 8, including behind a
  backlog. The healthy suite ran in 10–11s against 15s in settle mode, because no
  fixed window is sat out. Contract: `specs/016-message-ledger/contracts/ledger-contract.md`.

- **`tracelab/eventflow`, an event-driven lab system** (REST API, RabbitMQ, five
  services and the reference broker witness) with eight scenarios and `verify.sh`,
  which proves each of nine injected defects fails its scenario for the named reason.

- **`tracelab/triagebot`, a real LLM agent as a lab system**: an SRE triage agent built
  with Normandy (Elixir) and Claude. Five scenarios check its diagnosis, the tools it used
  or avoided, tokens and cost. `verify.sh` proves with scripted models, without an API
  key, that each kind of misbehaviour fails its scenario for the named reason.
  `climb.sh` repeats ten harder incidents and reports pass rate and cost per version of the
  agent, to tell whether a prompt or model change is an improvement. It is why triagebot
  runs Haiku 5.5: 99 of 100 runs passed against 100 of 100 on Opus 5.5, at about 1/34 of
  the cost. The comparison is in `tracelab/triagebot/EGM.md`. Twelve harder incidents in the
  `hard-*` splits left room to improve: two rules added to the prompt took Haiku from 28 of
  40 to 120 of 120 on `hard-test`, which played no part in choosing them.

- **`tracelab/triagebot-langchain`, the same agent built with LangChain**, to compare
  frameworks on one task with the same scenarios. Both passed equally often and took about
  the same time; LangChain cost 44% more per run because it does not cache the prompt by
  default. `TRIAGE_AGENT=langchain` selects it in `climb.sh` and `verify.sh`, and
  `trace_stats.py` saves the time, tokens and billed cost of every run from its trace. Report:
  `docs/experiments/2026-12-18-triagebot-prompt-and-framework.md`.

- **Built-in step-pattern disjointness is now DECIDED, not sampled.** A lazy product
  automaton over `regexp/syntax` decides emptiness-of-intersection for a pattern pair
  using only the standard library, and a CI gate applies it to every pair of the 40
  built-in patterns. **Measured: 780 pairs decided in ~17ms, zero intersecting.**

  This replaces a sentence-corpus check as the basis for the claim. That check generates
  sentences from each pattern's own syntax tree but substitutes nine fixed fillers into
  capture groups, so two built-ins colliding only on a string no filler produces would
  have passed it — the claim was *evidence, not proof*. The generated-sentence test
  remains as an independent cross-check of a different kind, which is a promotion: two
  mechanisms now check one property, so a disagreement between them proves one is broken.

  A positive verdict carries a **witness string**, re-verified against both patterns
  before it is reported, so a caller need not trust the decider. A negative verdict
  cannot prove itself the same way and is never described as proof of disjointness.

  The decider **refuses** what it cannot model — word boundaries, multi-line anchors, and
  any empty-width assertion outside the set `regexp/syntax` defines today — with an error
  naming the pattern and the construct. Answering "disjoint" for a construct it misreads
  would be a silent fallback inside the gate built to remove one.

- **New finding class `pattern-overlap`**, reported by `mentat.Validate` for two step
  patterns that can both match the same step, where at least one is comparator-contributed.
  It carries the witness and names the contributing comparator, has no file or line (the
  defect is in the pattern pair, not in any file), and — unlike `ambiguous-step` — fires
  for an overlap **no feature file has yet used**.

  It is reported, never fatal. Overlap between two independently-authored comparators is a
  potential failure, real only for a sentence inside the overlap, which still fails loudly
  at run time. Refusing to build would make two otherwise-usable comparators mutually
  exclusive for a consumer whose feature files never enter the overlap. Built-in overlap
  is treated differently — it fails the build — because we own that table and can simply
  not ship an overlapping pair.

- **New finding class `pattern-undecidable`.** The decider models whole-text-anchored patterns
  without word boundaries or multi-line anchors. A contributed phrase may legally contain those —
  anchoring validation admits them and godog runs such a step correctly — so a phrase the decider
  cannot reason about is reported and skipped rather than failing validation. `mentat.Validate`
  keeps returning the suite's other findings; the message says the step still runs but is excluded
  from overlap checking, because that is a real gap in coverage.

- **New finding class `no-run`**, reported by `mentat validate` and `mentat.Validate` for the
  first assertion in a scenario that no `When` step precedes. It is not reported when an
  earlier step is unbound or ambiguous, since that step may be the intended `When` and
  already has its own finding.

### Fixed

- **An assertion with no `When` before it no longer passes.** Such a step was compared
  against empty evidence, so `the result equals ""`, `the response status is 0` or
  `the run satisfies "true"` passed without anything having run. It now fails with
  `no run driven; use a When ... step first`, for built-in steps, the generic comparator
  step and contributed phrases. A scenario that relied on this will now fail: add the
  missing `When`, or move the assertion after it.

- **`mentat validate` no longer certifies a config that `mentat run` refuses at startup.** It
  now reports, as `config` findings, a target whose adapter has no driver, an unknown
  `store`, an unknown `judge.backend`, and a malformed `poll.interval` or `poll.timeout`.
  Each used to give `validate: no issues found`. The binary sees built-ins only: a config
  naming an adapter, store or judge registered with `WithDriver`, `WithStore` or
  `WithJudge` now gets a finding, and should be checked with `mentat.Validate`. The
  directory of a `file` store is still not read, so a missing one is found only by `run`.

- **A custom factory can no longer change the configuration others see.** Every factory
  received a `Config` whose maps and slices were shared with the engine and the other
  factories, and some of them with the caller. Writing to `cfg.Targets` in a `WithDriver`
  factory, for example, changed the command the engine ran. Each factory now gets its own
  copy. A factory that relied on this has no effect now: change the `Config` before passing
  it to `mentat.Run`. Likewise, a custom driver that writes to `spec.HTTP.Headers` no
  longer changes the headers of later runs.

### Changed

- **BREAKING (assertions): token and tool assertions error on an uninstrumented trace (018).**
  A suite that passed before may now fail. When no span carries the attribute an assertion
  reads, the assertion has checked nothing, so it is now an error that names the missing
  attributes and how to fix them.

  **Tokens.** `total tokens are under N`, CEL `tokens` and aggregate CEL `r.tokens` used to
  read a trace with no `gen_ai.usage.input_tokens` or `gen_ai.usage.output_tokens` as a
  total of 0, and passed. They now error with `tokens not available: …`. An explicit `0`
  counts as present, malformed or mismatched usage keeps its own error, and expressions
  that do not read `tokens` are unaffected. Reports and `mentatctl` still render such a run.

  A run answered from a cache has no usage span, so its token assertion now fails. Under
  `@runs(N)`, one such run fails the whole aggregate expression that reads `tokens`, and
  `runs.filter(...)` cannot exclude it. Runs that failed are not checked. On a
  request-scoped target without strict or ledger completeness, a usage span that arrives
  after the settle window has the same effect.

  **Tool steps.** On a trace where no span carries `gen_ai.operation.name`, no tool call can
  be seen, so `the tool "x" is never called` and `the tool "x" is called at most N times`
  counted zero calls and passed. They now error with `tool calls not observable: …`.
  `the agent calls tools in order:` already failed there, with
  `expected tool "x" not found in order`; it now fails with the same error as the other two.
  An instrumented agent that called no tools still passes the first two. Service steps are
  unaffected, and reports still render traces from non-agent targets.

  **CEL `tools`.** CEL `tools` and aggregate CEL `r.tools` read an empty list on such a
  trace, so `!("x" in tools)` passed. They now error with the same
  `tool calls not observable: …`. An instrumented agent that called no tools still gets an
  empty list, and expressions that do not read `tools` are unaffected. Under `@runs(N)`,
  one uninstrumented run fails the whole aggregate expression that reads `r.tools`, and
  `runs.filter(...)` cannot exclude it. Runs that failed are not checked. This also reaches
  microservice scenarios: an expression that reads `tools` or `r.tools` on a target with no
  gen_ai spans now errors, so drop the reference there.

  The check needs only one gen_ai span, so it does not notice tool spans recorded under
  another operation name. If a scenario expects at least one tool call, add a positive
  control: pair `the tool "x" is never called` with
  `a span matching "gen_ai.operation.name=execute_tool" exists`. Leave it out where calling
  no tools is a healthy result, because it would fail that run. It catches only the loss of
  every `execute_tool` span, not one renamed span among correctly named ones.

- **Tokens and cost repeated on nested spans are counted once.** Mentat added
  `gen_ai.usage.*` over every span, so instrumentation that puts one call's usage on the
  agent run, the call and the provider request was counted three times. Measured with
  Normandy 2.6.0's OpenTelemetry bridge: a call of 994 input and 48 output tokens came out
  as 2982 and 144.

  When a span and the spans below it both carry a count, the span's value must now equal
  the sum below it, with or without nested `invoke_agent` spans, and only the spans below
  are counted. Emitted `gen_ai.usage.cost_usd` follows the same rule, and an outer emitted
  cost replaces the derived cost of the calls it covers instead of adding to it. Budget
  steps, `tokens` and `cost` in CEL, the report and `mentatctl` all share it.

  **This changes existing assertions.** Totals drop for traces that repeat usage, so a
  budget tuned to the inflated number is now loose. A trace whose nested usage does not
  match, which used to produce a sum, is now an error naming the span and both totals.
  That includes Normandy runs with a context summary or a failed call that was billed,
  because the run total leaves those out. `invoke_agent` spans nested in each other follow
  the same rule: equal usage counts once, different usage with no calls to explain it is an
  error. Totals are unchanged when no span with usage sits under another, as with a single
  `invoke_agent` total, sibling calls and several roots. A token sum that overflows `int` is
  now an error too.

- **The step-argument check now defers on ANY multiply-matched step, by match count.**
  It previously deferred only when a built-in *and* a contributed phrase both matched;
  two built-ins, or two contributed phrases, were resolved by registration **position**
  and diagnosed against whichever came first. That message was not merely misdirecting
  but false: under `Strict` godog binds neither definition, so the step never runs and no
  argument of it is ever read. The decision is now the match count across both sources,
  with no per-source case for a future third source to miss.

- **BREAKING (authoring): a step carrying an argument its definition cannot receive is
  now rejected.** godog discards any argument a step handler did not declare — the
  conversion loop runs `i < numIn` — so a docstring or data table written under a step
  that takes neither was dropped in silence and the scenario reported **PASSED** with the
  expectation never read. Measured on the pinned `godog v0.15.1`: `the result contains
  "hi"` with a surplus docstring gave suite status 0, `1 scenarios (1 passed)`.

  This applies to all 40 built-in steps and to comparator-contributed phrases. A built-in
  row's expected argument is derived by reflection from the handler it registers, never
  from a list kept beside it; a contributed phrase declares its own through the `:$`
  pattern convention. Rejection happens at scenario init, before any SUT is driven, and
  statically in `mentat.Validate` and `mentat validate` (a new `step-argument` finding
  class).

  The opposite direction moved earlier too: a step that OMITS a docstring its definition
  requires used to fail when the step ran, with godog's own
  `func expected more arguments than given`. It is now caught at scenario init, naming the
  step and what it expects.

  **A suite that passed before may now fail.** That is the point: the step it fails on was
  reporting a verdict that never read your expectation. The fix is to move the argument to
  the step that takes it, or remove it. `docs/steps.md` shows the argument every built-in
  step accepts, and `mentat validate` names the file, the line and the step.

### Added

- **A comparator can contribute the Gherkin sentences that invoke it.** A feature file can
  read in your domain language —

  ```gherkin
  Then the revenue floor is 4 USD
  ```

  — instead of naming a registry key and handing it a payload. Two new **optional** seams,
  discovered by type assertion: `PhraseContributor` declares the sentences, `CaptureParser`
  turns a sentence's regex captures into the comparator's own `Expectation`. A comparator that
  implements neither is completely unaffected. Phrases are declared with `ContributedPhrase`
  (pattern, group, summary, example) and need no separate registration — the phrase resolves
  *through* the comparator that declared it, so there is nothing to keep in sync.

  `CaptureParser` is the **sibling** of the previous release's `ExpectationParser`, not its
  replacement: one receives a docstring body, the other the captures. Which seam serves a
  phrase is decided once, at engine build, from the shape of the pattern — never guessed at
  runtime from what the comparator happens to implement.

  Both routes produce **identical verdicts**: same pass/fail, same reason text, same
  completeness qualifiers, same expectation value. Contributing a phrase adds an invocation
  route, not a second semantics.

  Every pattern rule is enforced when the engine is built, before any scenario runs, and every
  error names the comparator and the offending value: the pattern must compile, must be
  anchored (a trailing `\$` and top-level alternation both look anchored and are not), must
  not duplicate another contributed pattern or a built-in's, and must carry a non-blank group,
  summary and example.

  Phrases are scoped to the engine that registered them: two suites in one binary never see
  each other's sentences. See `docs/extending/phrases.md`.

- **`mentat.Validate` and `mentat.StepReference`.** `mentat validate` builds no engine, so it
  cannot reach a consumer's `WithComparator` registrations and reports a suite written in
  contributed phrases as unbound — structural, not an omission. Both new entry points accept
  the same `Option`s as `mentat.Run`, so they answer about **exactly** the engine the run will
  use: `Validate` returns the same `Finding` values the CLI prints, and `StepReference` renders
  the step reference for your own engine, built-ins plus your phrases. `StepReference` returns
  an error rather than a partial list if any phrase is malformed.

- **`mentat.Run` now sets godog's `Strict`.** Without it, two patterns matching one step
  resolved silently to the first registered and the scenario **passed** — a green verdict
  nobody wrote. Measured to churn zero goldens on both the hermetic and e2e surfaces.

- **A step matching more than one step definition is now reported statically**, as a new
  `ambiguous-step` finding class naming every pattern that matched. Under `Strict`, godog
  refuses such a step at match time and fails the scenario; `mentat.Validate` used to
  report the same suite CLEAN, so the validator certified a suite the runner would refuse.

  The case is reachable because pattern validation rejects only *identical* patterns: a
  contributed `^the (\w+) reading is fine$` coexists with a contributed or built-in
  `^the alpha reading is fine$`, and both match the same sentence.

  `ambiguous-step` itself is **not** regex-overlap analysis. It classifies per sentence,
  so a collision on a sentence no scenario contains is invisible to it. It reaches suites
  through `mentat.Validate`, which sees the engine's contributed phrases; the `mentat
  validate` binary sees built-in patterns only.

  Mentat **does** now compute regex overlap, and the sentence above used to say it does
  not. See the `pattern-overlap` entry below: that claim was true when written and is
  what the next feature was raised to retire.

- **Custom comparators are drivable from a `.feature` file.** A comparator registered
  with `WithComparator` could be composed but not *invoked* by an authored step: every
  `Then` step chose its comparator and its expectation type at compile time. One generic
  step now takes both from the scenario —
  `Then the "revenue-shape" comparator is satisfied by:` followed by a docstring. The
  quoted name resolves through the same registry the built-in steps use, and the
  docstring goes to the comparator's own parser. The step inherits everything a built-in
  step gets: completeness qualifiers, judge-usage accounting, and the `@runs(N>1)` guard.
  Three failure modes are loud and specific — an unregistered name (the error lists the
  names that *are* registered), a comparator that cannot be driven from Gherkin, and a
  parser error (wrapped, never converted into a failing verdict, because a parse failure
  is not an assertion failure).
- **`ExpectationParser` on the facade.** The optional companion to `Comparator`:
  `ParseExpectation(text string) (Expectation, error)`. Implement it and your comparator
  becomes reachable from Gherkin; omit it and nothing changes. It is discovered by type
  assertion, so `Comparator` itself is unchanged and every existing implementation —
  including `examples/kafkaecho` — compiles and behaves identically. It takes text and
  nothing else: no context, no target, no `Evidence`, so it cannot become a second
  channel to run data alongside `Evidence`.
- **`Engine.Comparators()`** lists the registered comparator names, sorted, so an
  unknown-name error can name the alternatives instead of just rejecting the input.

- **Custom reporters — `WithReporter`.** A caller-supplied `Reporter` can now be
  registered for a run and selected by name through `WithReports`, exactly as a built-in
  json/html/junit reporter is. It receives the same `Results` a library caller receives
  from `Run`, so a custom reporter can render everything the built-ins do. Registration
  is scoped to one `Run`: two concurrent runs may register different reporters under the
  same name and each uses its own. A name already taken by a built-in or an earlier
  registration is a loud collision error, never a silent overwrite.
- **`ExtractPolicy`, `HTTPSpec`, `AggregateDetail`, `RunRecord` on the facade.** These
  were frozen on the public surface but had no facade name, so an external module could
  not write them — a driver author could not populate `RunSpec.Extract` or `RunSpec.HTTP`,
  and a comparator author could not attach `Verdict.Detail`.
- **`ExtractWhole`, `ExtractMarker`, `ExtractPattern` on the facade.** The legal values of
  `ExtractPolicy.Mode`. Naming the struct was not enough on its own: `Mode` is a plain
  string, so without these a driver author writes `Mode: "pattern"` as a literal and a
  typo becomes a run-time extraction error rather than a compile error.
- **`Results` carries the full run outcome.** `Total`, `StartedAt` and `Duration` at the
  suite level; `Tags`, `Qualifiers`, `Sequence`, `Runs` and `Aggregate` per scenario. The
  facade's result types were previously lossy against what the built-in reporters saw.
- **Mechanical nameability gate.** `TestFacadeNameabilitySweep` walks the reachable set —
  now including seam method parameter and result types, not only data reachable from
  `Config`/`Results` — and fails on any type the facade cannot name, reporting the type
  *and* the position that reaches it. This closes stability boundary 4, which had been a
  hand-performed check.

- **Public extension API — extend without forking.** A root `github.com/thetonymaster/mentat`
  package re-exports the seam interfaces (`Driver`, `TraceStore`, `Comparator`, `Judge`,
  plus `Correlator`/`Reporter` as types), the `Evidence`/`Verdict`/`Output`/`Config`
  contract types, and the trace-forest types (`Trace`/`Span`) as zero-cost aliases, so a
  third-party module can implement a custom adapter without importing anything under
  `internal/`. Custom seams register at the `mentat.Run` call via `WithDriver`/`WithStore`/
  `WithComparator`/`WithJudge` (a duplicate name is a loud collision naming both
  registrants, never a silent overwrite); `Run(ctx, Config, opts...)` embeds a suite
  in-process and returns structured `Results`/`ScenarioResult`, and `LoadConfig` reads the
  `mentat.yaml` surface. `docs/extending/` documents each seam and the pre-1.0 stability
  policy; `examples/kafkaecho` is a standalone module proving the surface suffices.
  (Registering a custom *comparator* composed but could not yet be invoked from a
  `.feature` step; that grammar landed in feature 011, above.)

### Fixed

- **Comparator-contributed Gherkin phrases were resolved per call instead of per engine
  build.** The engine re-invoked every contributing comparator's `ContributedPhrases()`
  seam each time a surface asked for the vocabulary. A comparator that does not declare
  its phrases from immutable state — one that memoizes lazily, flips a flag between
  calls, or builds its list from configuration it also writes to — could therefore be
  documented on one vocabulary, validated on a second and executed on a third, with
  nothing in the system noticing. The engine now captures one snapshot during
  `engine.Build`, after the seam registry is sealed, and answers every later request
  from it; each answer is a copy, so neither the contributing comparator nor a caller
  can reach the engine's own set.

  **No public API changed**, and nothing changes for a comparator that already declares
  its phrases from immutable state — which is every comparator in this repository, in
  `examples/`, and in the documented seam. The fix aligns the code to a contract three
  artifacts already published: `mentat.PhraseContributor` ("resolved once per engine
  build"), `core.PhraseContributor` ("consulted ONCE PER ENGINE BUILD … a comparator
  that mutates it afterwards has no effect on the built engine") and feature 012's
  phrase-seam contract. None of the three needed correcting — the code was the odd one
  out.

  The defect was **latent rather than live** through the public API: `Run`, `Validate`
  and `StepReference` each build their own engine and each consulted the seam exactly
  once, so no shipped path observed the drift. It is fixed because the published
  contract says once per build, and because the first surface to share an engine — or
  the first in-process consumer holding one — would have made it live.

- **`the response body json-contains:` panicked on a missing docstring.** It
  dereferenced the docstring directly, so a malformed step crashed the run where its
  eight sibling docstring handlers return a descriptive error naming the step. All nine
  handlers now guard it, and all nine have a test for that guard — two of them had the
  guard but no test, which is the same failure in review as having no guard at all.

### Changed

- **BREAKING — `Reporter.Report` now takes `Results`, not `RunReport`.** `RunReport` no
  longer exists; the run-result types moved to an internal package and are aliased on the
  facade. Migration:
  - An implementation of `Reporter` changes its parameter type to `mentat.Results`. The
    field names it reads are unchanged — `Results` *is* the former report type, with the
    facade's separate (and lossy) struct collapsed into it.
  - `mentat.Results` and `mentat.ScenarioResult` gained fields **and changed field
    order**. Keyed composite literals — the normal form — are unaffected. An *unkeyed*
    literal will either fail to compile or, worse, still compile and mean something
    different; search for unkeyed literals of both types before upgrading.
  - `ScenarioResult.RunIDs` is unchanged for readers, but is now derived from the new
    `Runs` field and excluded from report serialization, so emitted report files are
    byte-identical to before.
  - Reporters are registered per-`Run` on the engine registry rather than in a package
    global. `registry.RegisterReporter` as a package-level function is gone.
- **The `mentat` CLI is now consumer zero of the public API.** `mentat run` composes
  entirely through `mentat.Run` (flags → `Config` + `With*` options → `Run` →
  `Results.ExitCode`) — one composition path, no forked internal wiring. The green happy
  path is byte-identical (SC-004). One consequence: the judge ledger is now priced
  unconditionally (previously only when a report flag was set), so a run configured with
  an unknown/ambiguous judge-model price now fails loudly even without `--junit`/
  `--report-json`/`--report-html`, rather than silently skipping pricing.
- **`mentat steps` — generated step reference.** Prints every registered Gherkin
  step (pattern, summary, example) grouped by concern, plus the shared
  selector/quantifier/ordinal grammar and CEL variables. `--format md` regenerates
  `docs/steps.md` (via `go generate ./...`); a drift test keeps that file
  byte-identical to the registered steps.
- **`mentat validate [paths...]` — static authoring checks.** Runs step-binding,
  CEL, shape-pattern, target, and expectations prechecks over the feature corpus
  without driving a SUT or contacting a store/judge (no network by construction).
  Reports **all** findings and exits 1 on any (or when no feature files are found).
  `--format json` emits `{"findings":[{"file","line","class","message"}]}`.
- **File store — offline replay.** `store: file` + `storePath: <dir>` replays saved
  run fixtures from a directory with no live Tempo and no network. Fixtures are keyed
  by their recorded `runScenario` (the saved run id), so replay runs on the pinned
  path (`mentatctl agent replay <id>`); a `@runs(N>1)` scenario is a hard error and a
  missing id fails loud (naming dir + id).
- **Judge cost ledger and budget (US6).** Judge token usage is captured per call and
  aggregated into a per-scenario `judge{calls,inputTokens,outputTokens,costUsd,model}`
  object and a suite `judgeTotal` in the JSON and HTML reports (present only when judge
  calls occurred — no fabricated zeros). `judge.max_cost_usd` sets an optional
  post-scenario spend ceiling that aborts the suite (naming spent/budget/scenario) once
  crossed; reports still emit.
- **HTTP request bodies.** Two new steps set the request body verbatim:
  `I send the request with body:` (doc-string) and
  `I send the request with body fixture "<path>"` (relative to the feature dir; absolute
  ok) — a missing fixture fails naming the resolved path.
- **Configurable answer extraction (US8).** `targets.<name>.extract: {mode, marker, pattern}`
  where `mode` is `whole` (default — trimmed stdout), `marker` (text after the last
  occurrence of `marker`), or `pattern` (first capture group of `pattern`). A missing
  marker/pattern match fails loud naming it; config validation requires the field per
  mode and a pattern with ≥1 capture group. Marker/pattern extraction requires the
  shell adapter (it reads stdout); a non-shell target (e.g. `http`) carrying such a
  policy is rejected at config load, never silently ignored.
- **`mentatctl agent run` enrichment (US7).** The summary gains additive lines
  `tokens: in <n> out <n>`, `cost: $<x.xxxx>`, `latency: <ms> ms`, and
  `traces: <root trace ids>` (existing lines byte-stable). New flags: `--prompt-file`
  (`-` = stdin; mutually exclusive with `--prompt`), `-o <file>` (write the answer
  only), and `--timeout <dur>` (bound the invocation).

### Changed

- **`--junit` composes with the console instead of replacing it.** Requesting JUnit
  (like `--report-json` / `--report-html`) now emits the file *and* keeps the godog
  `pretty` console output in the same run — the console is never silenced by asking for
  a machine report. JUnit is written from the collector (so it carries the interrupted
  marker), and a JUnit write failure still fails the run.
- **Default judge model is now the fast tier.** An omitted/empty `judge.model` resolves
  to `claude-haiku-4-5` (`config.DefaultJudgeModel`), ~80% cheaper per token than the
  former `claude-opus-4-8` default (Opus 4.8 $5/$25 vs Haiku 4.5 $1/$5 per MTok). Set
  `judge.model` to upgrade accuracy. Loading now rejects `votes > 1` with
  `temperature: 0` (near-identical calls; raise the temperature or set `votes: 1`).
- **Strict config load (breaking).** Unknown or misspelled keys anywhere in
  `mentat.yaml` now fail to load instead of being silently ignored. A dropped typo
  (e.g. `poll.timout` for `poll.timeout`) previously fell back to a default and could
  quietly change verdict semantics; loading is now strict and the error names the
  offending key (`field timout not found in type config.PollSpec`). Absent optional
  keys are unaffected — absence still applies documented defaults.
- **Phantom adapters rejected at startup (breaking).** A target whose `adapter` names
  no registered driver (e.g. `mcp`, `grpc`) now fails at engine build (`engine.Build`)
  listing the registered adapters, instead of loading and then failing mid-suite when
  that target first runs
  (`engine: target "svc": adapter "mcp" has no registered driver (registered: http, shell)`).
- **Fixture/trace strictness (breaking).** Span `status` and `kind` spellings are
  now normalized through a canonical vocabulary at store-decode time. Unknown
  spellings that previously loaded silently now fail loudly with a decode error
  naming the span and the offending value
  (`filestore: span 3 ("checkout"): trace: unknown span status "FOO"`).
- OTLP wire spellings keep working: `STATUS_CODE_UNSET`/`STATUS_CODE_OK`/
  `STATUS_CODE_ERROR` and `SPAN_KIND_INTERNAL`/`SPAN_KIND_SERVER`/
  `SPAN_KIND_CLIENT`/`SPAN_KIND_PRODUCER`/`SPAN_KIND_CONSUMER` normalize to the
  canonical set; omitted `status` → `Unset`, omitted `kind` → unspecified.
- **Fixture `parentIndex` is now required and validated for a forest (breaking).**
  Every span must set `parentIndex` (`-1` = root); an omitted value used to decode
  to `0` and silently attach the span to span 0 — it now fails loudly
  (`filestore: span 2 ("payment"): parentIndex is required (use -1 for root)`).
  Parentage is also walked for reachability, so cyclic/rootless fixtures
  (e.g. `0 → 1 → 0`) are rejected instead of loading as a non-forest.

### Fixed

- Error assertions (`no span has status "ERROR"`, `MaxErrors`, CEL `errors`,
  `span.status=Error` selectors) now count spans that arrive with the live-Tempo
  wire spelling `STATUS_CODE_ERROR`, not only the in-repo fixture spelling — they
  were permanently green on live traces before. Closes audit finding A1
  (`docs/audits/2026-07-01-codebase-audit.md`) and the `002-verdict-integrity`
  spec (`specs/002-verdict-integrity/`).
