# Mentat — repo guide for Claude Code

Read this once at the start of any task in this repo. It anchors the conventions
the `go-*` subagents enforce. The global `~/.claude/CLAUDE.md` (epistemics, batch
size, failure protocol) still applies and takes precedence where they overlap.

## What this is

**Mentat** is a trace-based behaviour test framework: write Gherkin specs, drive a
system-under-test (AI/LLM agents or microservices), fetch its OpenTelemetry trace
from Tempo, and run **comparators** that assert how it behaved and what it produced.

- Module: `github.com/thetonymaster/mentat`
- Design: `docs/superpowers/specs/2026-06-16-trace-behaviour-test-framework-design.md`
  and `…-2026-06-17-mentat-test-harness-design.md`
- Plans: `docs/superpowers/plans/2026-06-17-{tracelab-harness,mentat-framework-core,mentat-integration-cli}-v1.md`
- Architecture diagram: `docs/architecture/mentat-architecture.html`

## Architecture invariants (do not violate)

1. **Comparators consume `Evidence` only** (`Trace` forest + driver `Output`). They
   never touch a `TraceStore` or `Driver`. This is what keeps them portable across
   agents and microservices.
2. **`Trace` is a forest** — a run may span ≥1 root trace (multi-turn / sub-agent).
   Never assume a single root. Correlation resolves by `test.run.id` and merges.
3. **Every seam is an interface, wired at one composition root** (`engine.Build`)
   via per-seam registries. Manual DI — **no `wire`/`fx`**. The engine depends on
   interfaces, never concrete `Tempo`/`shell`/`Claude`.
4. **No silent fallbacks.** A function that cannot do its job returns an `error`
   (wrapped with `%w`), never a zero-value success or a guessed result. Trace
   not-found, ambiguous match, missing required attribute → hard, descriptive error.
   Crashes are data.
5. **Correlation is tag-first.** Inject `test.run.id` per run (resource attribute via
   `OTEL_RESOURCE_ATTRIBUTES` for spawned agents; baggage for http/grpc); resolve by
   querying that tag.

## Go conventions

- **Format & vet:** `gofmt -l .` clean and `go vet ./...` clean before any commit.
  Run `golangci-lint run` if a `.golangci.yml` exists.
- **Errors:** wrap with `fmt.Errorf("doing X: %w", err)`; messages name the concrete
  thing that failed and the value involved (`"port: expected int, got %q"`), not
  `"invalid input"`.
- **Interfaces small, defined by the consumer.** Keep files focused (one clear
  responsibility); split when a file grows unwieldy.
- **No `panic` in library code** except true, caller-unreachable invariants.

## Testing rules (enforced by go-test-writer and gated by go-reviewer)

- **TDD** for all features/bugfixes: red → green → refactor, one failing test at a
  time. (go-test-writer owns this; go-coder refuses feature work.)
- **Table-driven tests** are the default shape:
  ```go
  tests := []struct {
      name string
      // inputs
      // want / wantErr
  }{ ... }
  for _, tt := range tests {
      t.Run(tt.name, func(t *testing.T) { ... })
  }
  ```
  (No `tt := tt` capture — unnecessary since Go 1.22; this module is on 1.25.)
- **`t.Parallel()` — soft default, not a gate.** Prefer `t.Parallel()` in new
  table-driven tests (at the top, and inside each `t.Run`) **when the test shares no
  mutable state**. It surfaces ordering / shared-state / data-race bugs, which matter
  for a trace-correlation framework. For unit tests it is *not* a CI-speed measure
  (execution is seconds; CI cost is compilation) and *not* required. **Exception:**
  `//go:build e2e` tests are I/O-bound (each blocks on Tempo trace-ingestion), so
  there `t.Parallel()` *is* a real ~7× wall-clock win — see the Hermetic bullet.
  **Skip it** for tests using `t.Setenv` / `t.Chdir` — those *panic* under `t.Parallel()`.
- **Mocks: uber gomock** (`go.uber.org/mock/gomock` + `mockgen`). Generate mocks for
  the `core` interfaces (`Driver`, `TraceStore`, `Correlator`, `Comparator`,
  `Matcher`, `Judge`) rather than hand-rolling fakes:
  - Install: `go install go.uber.org/mock/mockgen@v0.6.0`
  - Declare next to the interfaces (e.g. in `internal/core/core.go`):
    `//go:generate mockgen -source=core.go -destination=mocks/mock_core.go -package=mocks`
    (mockgen paths are relative to the file's package dir)
  - Regenerate with `go generate ./...`; commit generated mocks.
  - Use `gomock.NewController(t)`, set `.EXPECT()` expectations, assert via the
    controller's automatic `t.Cleanup` finish.
  - Trivial value stubs (a struct returning a fixed trace) are acceptable only when
    no call-count/argument verification is needed; prefer gomock when behavior matters.
- **Coverage floor: 80%** per package. Check with the `coverage` skill
  (`.claude/skills/coverage`) or:
  `scripts/verify.sh ./<pkg>`, which also runs the other gates.
  A PR that drops a package below 80% is blocked.
- **BDD layer:** behaviour specs use `godog`; step defs live in `internal/steps`.
  The L3 meta-test (drive bad scenarios, assert Mentat fails) is mandatory — a test
  framework must prove it goes red on bad behaviour.
- **Hermetic by default:** unit tests use the in-memory (`store.NewInMemStore`) or `file` store + gomock; no
  network. Live-Tempo tests are `//go:build e2e` and need `task harness-up`. New e2e
  scenarios exec the prebuilt `mentatBin` (built once in `e2e/main_test.go`'s
  `TestMain`), **not** `go run ./cmd/mentat`, and call `t.Parallel()` (top + each
  `t.Run`) so the suite overlaps the per-scenario trace-ingestion waits.

## Git

- Conventional Commits (`feat:`, `fix:`, `test:`, `docs:`, `refactor:`, `chore:`).
- `git add .` is forbidden — add files individually.
- **No AI attribution** in commits or PRs (no "Generated with…", no `Co-Authored-By`).

## Routing (which subagent for what)

| Task | Agent |
| --- | --- |
| New feature / bugfix (behaviour change) | **go-test-writer** (TDD) |
| Scaffolding, config, `deploy/`, dep bumps, mocks regen, behavior-preserving refactor | **go-coder** |
| Pre-commit audit or mid-task scan | **go-reviewer** (`gate` / `pair`) |
| Explore + brief before planning | **go-context-builder** |

### Parallel agents

Split parallel work by **package**, never by story: TDD leaves a package red between steps.

- **Same package, or one changes an API the other uses:** run them one after the other, or
  give each its own worktree (`isolation: "worktree"`; it starts without your uncommitted
  changes).
- **Different packages:** they can share a tree. Name each agent's packages in its prompt.
- **One owner at a time:** the root package, `internal/core` with its mocks, `go.mod`,
  `internal/steps/metadata.go` with `docs/steps.md`, golden files, and `deploy/`.
- **Agents verify with `scripts/verify.sh ./<pkg>...`**, not `./...` gates. `VERIFY: BLOCKED`
  means a package outside theirs does not build: report it, never fix it.
- **Agents run no git command that writes**, and keep temporary files in their own `mktemp -d`.
- **The orchestrator** runs `task ci` and the `go-reviewer` gate after all writers finish.
- **The harness is shared by all worktrees.** `task harness-up` joins a running stack. Only
  the user runs `task harness-down`.

## Skills

- `/traces` — query the local Tempo (the `deploy/` stack) by `test.run.id`, render
  `gen_ai.*` span forests and tool-call sequences. See `.claude/skills/traces`.
- `/coverage` — run `go test` with coverage and enforce the 80% floor.

## Agent skills

### Issue tracker

Tickets live in GitHub Issues; specs stay in `specs/`. See `docs/agents/issue-tracker.md`.

### Triage labels

The five default triage labels. See `docs/agents/triage-labels.md`.

### Domain docs

Single-context; design decisions are in `specs/` and `docs/feature-history.md`. See `docs/agents/domain.md`.

## Standing rules from shipped features

Features 001–014, 016 and 017 are shipped; 015 (CLI/`mentatctl` UX) is next on the roadmap.
Retrospectives, with the measurements behind these rules, are in
`docs/feature-history.md`: read the entry for an area before changing it, and add new
retrospectives there.

**Facade**

- **Only terminal types may be facade-declared.** Root imports `internal/report`,
  `internal/engine` and `internal/registry`, so any type those packages *consume*
  must live beneath them and be aliased on the facade, never declared there. This
  is why the result types (`Results`, `ScenarioResult`, `RunRecord`, `Reporter`)
  live in the leaf package `internal/result`. See `specs/010-.../spec.md` D5.
- **The reachable set includes seam signatures.** `TestFacadeNameabilitySweep`
  (`surface_test.go`) walks parameter and result types of every published seam, not
  just fields reachable from `Config`/`Results`. `docs/extending/stability.md`
  boundary 4 is closed; boundaries 1–3 remain accepted gaps.

**Steps and contributed phrases**

- **`stepDefs` (`internal/steps/metadata.go`) is the only source of built-in steps.** The
  drift test requires every registered pattern to be a `stepDefs` row or a member of the
  supplied contributed set. Keep it a partition; don't relax it to a superset.
- **`registerSteps` takes its phrases as a parameter**, not from `w.eng`. The drift test
  passes a zero `world`, and nil-guarding `eng` would let that test pass over an empty set.
- **Phrase validation lives in `internal/steps`** because `internal/engine` cannot import it
  and collision with a built-in is a statement about `stepDefs`.
- **Phrases are captured once per `engine.Build`.** Keep every field of
  `core.ContributedPhrase` and `engine.PhraseBinding` a value type, and keep `slices.Clone`
  for reads; a reference field turns both copies into aliases while other tests stay green.
- **`mentat steps` and `docs/steps.md` cover built-ins only.** For contributed phrases use
  `mentat.Validate` from the consumer's test binary.
- **Pattern overlap is decided by `Intersects` (`internal/steps/disjoint.go`).** Read
  `specs/013-builtin-pattern-disjointness/research.md` R1–R8 and `contracts/decider.md`
  before changing it. Its cost is bounded per pair, per analysis and in output; keep all three.

**Chains** (`specs/017-http-chains/spec.md`)

- **A session has one run id.** `engine.BeginSession` issues it once, every send carries it,
  and the trace is fetched at most once, after the last request.
- **Poll attempts are untraced.** Their number depends on timing, so they carry no run id and
  no baggage.
- **`outputOnly` on a `stepDef` defaults to false, meaning the row reads the trace.** Set it
  only on a row that judges the response alone.
- **Chain steps never share a scenario with the existing drive steps.** Those start a run of
  their own, and only the latest run would be judged.

**godog v0.15.1** (measured; re-measure on a version bump)

- Keep `Strict: true` on `mentat.Run` and `ctl.ReplayFeature`. Without it an ambiguous
  step silently resolves to the first registered pattern, and an undefined step leaves the
  suite status at 0.
- godog silently drops a docstring or table the handler does not declare. `StepArguments`
  (`internal/steps/stepargs.go`) rejects these, deriving what each step accepts from its
  handler signature; don't add a hand-kept list.
- Register steps with `Step`, never `Given`/`When`/`Then`: the static ambiguity check ignores
  keywords and would reject valid files.
- Handlers cannot take `[]string` or variadics, and surplus captures are dropped, so
  contributed phrases go through the `reflect.MakeFunc` bridge in `phrase.go`.

**Proving a guard**

- Rehearse each new guard with a mutation: confirm the edit landed, confirm the mutated tree
  builds, then watch that guard go red. A build failure and a real red look the same in
  `go test`'s package line.
- `task ci` compiles the e2e lane but does not run it. After changing step registration or
  stdout, also run `go test -tags e2e ./e2e/` with the harness up.

`specs/` holds the design record of each shipped feature (requirements, decisions, research,
contracts). Read it as history, not as current instructions.
