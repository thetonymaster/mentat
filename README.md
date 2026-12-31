# Mentat

A trace-based **behaviour test framework**: write Gherkin specs, drive a
system-under-test (AI/LLM agents or microservices), fetch its OpenTelemetry trace
from Tempo, and run **comparators** that assert *how it behaved* and *what it produced*.

## Quickstart

```bash
# 1. bring up the local Tempo + OTel Collector
task harness-up

# 2. run the behaviour specs against the researchbot agent SUT
go run ./cmd/mentat run features/research_agent.feature

# 3. inspect a run manually
go run ./cmd/mentatctl agent run --target research-agent --scenario happy
go run ./cmd/mentatctl agent tools --last

task harness-down
```

> The quickstart names a single feature file rather than the whole `features/`
> directory because `features/meta/` is the **deliberately-failing** meta-test corpus
> (bad answers, wrong tool order, blown budgets, hung SUTs) that exists to prove
> Mentat goes red on bad behaviour — running it is expected to fail.

### Pointing a spawned SUT at your collector (`otlpEndpoint`)

`otlpEndpoint` is the top-level `mentat.yaml` key that tells a **spawned** SUT where to
export its spans. When it is set, Mentat puts `OTEL_EXPORTER_OTLP_ENDPOINT` into the run
spec's environment and the shell driver appends it to the SUT process env. When it is
absent Mentat injects **nothing**, so the SUT's own ambient endpoint survives rather than
being overridden with an empty value (`internal/engine/engine.go:351-358`).

```yaml
tempo: { endpoint: "http://localhost:3200" }   # where Mentat READS traces (Tempo query)
otlpEndpoint: "http://localhost:4318"          # where the SUT WRITES spans (OTLP ingest)
```

These are two different ports on two different services, and mixing them up is easy.
Leaving `otlpEndpoint` unset while the SUT has no ambient endpoint of its own is the
usual cause of `correlate: no trace for run ... (0 spans seen)` — see
[Trace-not-found diagnosis](#trace-not-found-diagnosis). An already-running `http`
SUT is not spawned by Mentat, so it receives no environment from it and must be
pointed at the collector by its own configuration.

## How it works

`Gherkin (.feature) → godog → engine → drive SUT → resolve trace (Tempo) →
comparators (sequence / budgets / result) on the Evidence forest → JUnit`.

A run is tagged with `test.run.id` and may span several traces; correlation resolves
by that tag and merges them. Comparators consume only `Evidence` (trace forest +
captured output), which keeps them portable across agents and microservices.

## Authoring specs (`mentat steps`, `mentat validate`)

```bash
go run ./cmd/mentat steps                 # every registered step, grouped, + grammar (text)
go run ./cmd/mentat steps --format md     # the same, as Markdown (the committed docs/steps.md)
go run ./cmd/mentat validate              # static-check the feature corpus (no SUT/store/judge)
go run ./cmd/mentat validate --format json
```

- **Step reference.** `mentat steps` prints every Gherkin step (pattern, summary,
  example) plus the shared selector/quantifier/ordinal grammar and CEL variables.
  Its Markdown form is generated into [`docs/steps.md`](docs/steps.md) via
  `go generate ./...` and a drift test keeps that file byte-identical — the reference
  can never fall out of sync with the registered steps.
- **Validate.** `mentat validate [paths...]` runs the authoring prechecks statically —
  step binding, CEL precompilation, shape patterns, targets, expectations, assertions
  that no `When` step precedes — over the feature corpus without driving a SUT or
  contacting a store/judge (no network by construction). It also reports a config that
  `mentat run` would refuse at startup: an adapter, store or judge backend that is not
  registered, or a malformed `poll.interval` / `poll.timeout`. The binary knows only the
  built-in ones, so if you register your own with `WithDriver`, `WithStore` or
  `WithJudge`, call `mentat.Validate` from your own code instead. It does not read a
  `file` store's directory, so `run` can still refuse a missing one. It reports
  **all** findings and exits 1 on any (or when no feature files are found), 0 when
  clean. `--format json` emits
  `{"findings":[{"file","line","class","message"}]}`.

## Semantic result matcher (`the result means`)

Alongside the deterministic result matchers (`the result contains` / `equals` /
`matches regex`), the **`semantic`** matcher grades the run's answer by *meaning*
through an LLM judge — paraphrase-tolerant, so a correct answer phrased differently
still passes. It is available inline and as a docstring:

```gherkin
Then the result means "RAG augments an LLM with retrieved external documents"
And  the result means:
  """
  multi-line expected meaning
  """
```

The judge grades the run's final answer (`Evidence.Output`). A failing assertion
reports the judge's human-readable reason. An empty expected meaning fails fast at
scenario start; a judge-backend failure (auth, transport, malformed response, vote
tie) is a hard error — never a guessed PASS/FAIL.

### `judge:` configuration (`mentat.yaml`)

All fields are optional; omit the whole block to use the defaults. A project that
never writes `the result means` never needs it.

```yaml
judge:
  backend: claude            # default "claude"
  model: claude-haiku-4-5    # default "claude-haiku-4-5" (fast tier); e.g. claude-sonnet-4-6, claude-opus-4-8 (highest accuracy)
  votes: 1                   # default 1; best-of-N majority, odd N (even N > 1 is rejected)
  temperature: 0             # optional; applied only on models that accept it (Sonnet 4.6 / Haiku 4.5)
  max_cost_usd: 0            # optional; 0 = unlimited. Positive = suite aborts once completed judge spend crosses it
```

| Field | Default | Notes |
| --- | --- | --- |
| `backend` | `claude` | resolved from the judge registry; an unknown name is a hard error at engine build |
| `model` | `claude-haiku-4-5` | fast tier (`config.DefaultJudgeModel`), ~80% cheaper per token than the former Opus default; upgrade accuracy with one line. Passed to the backend; an invalid model surfaces as a judge-call error |
| `votes` | `1` | must be `>= 1` and **odd** (even `votes > 1` is rejected — majority is undefined on a tie). `votes > 1` with `temperature: 0` is a **load error** — near-identical calls; raise the temperature or drop to `votes: 1` |
| `temperature` | `0` | takes effect only on models that accept it (Sonnet 4.6 / Haiku 4.5). Opus-tier rejects a temperature parameter, so determinism there comes from structured output + the vote |
| `max_cost_usd` | `0` (unlimited) | optional judge-spend ceiling in USD. After each scenario, completed judge cost is summed; once it crosses the ceiling the suite aborts naming spent/budget/scenario (reports still emit). Negative is rejected at load |

> **Data egress (opt-in, no redaction in v1).** `ANTHROPIC_API_KEY` is supplied via
> the environment, never in `mentat.yaml` — the secret stays out of config. Selecting
> `the result means` with `backend: claude` **sends the run's result content to the
> Anthropic API**: the step plus the backend are the consent surface. There is no
> content redaction in v1, so the agent's output — which may contain sensitive data —
> leaves the machine for a third-party API.

### Run lifecycle (`run_timeout` / `kill_grace`)

By default every SUT run is bounded (unless `run_timeout` is set to `unbounded`) and
its whole process tree is reaped, so a hung SUT fails the scenario instead of hanging
the suite, and no orphan outlives the run.

```yaml
run_timeout: 5m        # suite default per SUT run; "unbounded" opts out explicitly
kill_grace: 10s        # grace between the polite SIGTERM and the forceful SIGKILL
targets:
  research-agent:
    adapter: shell
    command: ["go", "run", "./tracelab/researchbot/cmd/researchbot"]
    run_timeout: 10m   # optional per-target override
```

| Field | Default | Notes |
| --- | --- | --- |
| `run_timeout` | `5m` | Go duration or the literal `unbounded`. Bounds one SUT run; expiry fails the scenario naming the target, phase (`drive`/`resolve`), and elapsed budget. A typo (any other non-duration string) is a hard error at config load. |
| `targets.<name>.run_timeout` | inherits suite | per-target override of the above |
| `kill_grace` | `10s` | suite-wide; must be `> 0`. On run end/timeout/cancel the SUT's process group gets SIGTERM, then SIGKILL after this grace. For a finite `run_timeout`, worst-case wall time per run is `run_timeout + kill_grace`; an `unbounded` run has no finite upper bound. |

**Interrupting a run.** SIGINT/SIGTERM cancels in-flight work, reaps the SUT tree,
still writes every configured report (`--report-json` / `--report-html` / `--junit`)
containing the completed scenarios plus an explicit interrupted marker (JSON
`"interrupted": true`, an HTML banner, a JUnit suite `<property>`), and exits `130`.
A second signal force-quits. Reports are written atomically (temp file + rename), so
an interrupt never leaves a truncated report. (POSIX only; Windows is out of scope.)

## Offline replay (file store)

The `file` store replays saved run fixtures from a directory instead of querying a
live Tempo, so a suite can be re-evaluated with **no infrastructure and no network**:

```yaml
store: file
storePath: fixtures/   # directory of saved-run fixtures (from `mentatctl agent run --save`)
```

Each fixture is keyed by its recorded `runScenario` field — the run id captured when
it was saved. Because resolution is by that exact id, offline replay runs on the
**pinned path** (`mentatctl agent replay --feature <f> --config <file-store-config> <saved-run-id>`),
which resolves the saved id from the store without driving anything. The live
`mentat run` path injects a *fresh* run id per run that matches no saved fixture, so
it deliberately fails loud (not-found naming the dir + id) rather than serving the
wrong trace. A `@runs(N>1)` scenario is a hard error — the store holds one recorded
sample per id. Offline replay is proven hermetically by
`internal/steps/filestore_replay_test.go`: a saved fixture drives a suite green with
no Docker, its trace resolved entirely from the local file store.

## Verbosity & diagnostics

Both `mentat` and `mentatctl` are **silent by default** — stdout stays reserved for
report/godog output, so piping or golden-diffing a run stays byte-stable. Two flags
turn on narration, and **all narration goes to stderr**:

| Flag | Level | Shows |
| --- | --- | --- |
| (none) | silent | nothing on stderr; happy-path output unchanged |
| `-v` | Info | drive/resolve lifecycle: `drive.start`, `resolve.start`, `resolve.done` (one line per stage) |
| `-vv` | Debug | everything `-v` shows, plus the injected SUT env (`drive.env` — Mentat-set keys only, including the merged `OTEL_RESOURCE_ATTRIBUTES`) and per-poll rounds (`resolve.poll`: round, spans seen, stable streak) |

```bash
go run ./cmd/mentat run -vv features/     # local debugging: injected env + poll rounds
go run ./cmd/mentatctl agent run -v --target research-agent --scenario happy
```

`mentatctl` registers `-v`/`-vv` **per verb**, not globally, so the flag goes after
the `<domain> <verb>` pair — a leading `-v` is rejected with the usage line.

`-vv` never logs inherited environment beyond the keys Mentat itself sets, so ambient
secrets in the runner's environment do not leak into narration.

### Trace-not-found diagnosis

Correlation failures are **self-diagnosing without any verbosity flag**. When a run's
trace never appears within the poll timeout, the error names the store endpoint it
queried, the exact TraceQL query it issued, and a three-item triage checklist:

```text
correlate: no trace for run "…" within 30s (0 spans seen)
	store: http://localhost:3200
	query: { .test.run.id = "…" }
	checklist: (1) is the collector/Tempo up? (deploy: task harness-up)
	           (2) does the SUT export OTLP to the endpoint above?
	           (3) were OTEL_RESOURCE_ATTRIBUTES applied? (run with -vv to see injected env)
```

An *unstable* trace (spans present but still growing at the deadline) reports the same
`store:`/`query:` lines but omits the checklist — the trace exists, so it is a
stability problem, not a "where is it" one.

## SUT completeness contract

Mentat's absence and aggregate assertions — `the tool X is never called`, exact
counts, budget sums, error-span counts — are only as sound as the claim that the
resolved Evidence forest is **complete**. The completeness contract, declared per
driver adapter, is what keeps that claim honest. The normative source is
[`specs/008-trace-completeness/contracts/completeness-contract.md`](specs/008-trace-completeness/contracts/completeness-contract.md).

**Flush-on-exit obligation (spawned SUTs).** A spawned SUT MUST flush and shut down
its tracer provider before the process exits — the standard OTel SDK `Shutdown`. A
SUT that exits without flushing may lose spans exported after the settle window
closes, and those late spans are silently absent from the forest, so an absence
assertion can pass green against a partial trace. When exactness matters, use strict
mode (below) rather than trusting the settle window.

### Per-adapter guarantee

| Adapter | Barrier before a verdict is judged | Guarantee |
| --- | --- | --- |
| spawned (`shell`) | process exit (drive-return) + settle window (default `2s`) + feature-002 stability gate | complete forest, *provided* the SUT flushes on exit and spawns no surviving children |
| request-scoped (`http`) | response received (drive-return) + settle window (default `5s`) + stability gate | **bounded, not exact** — spans exported after the window are missed; completeness-sensitive verdicts carry the ingestion-window qualifier |
| any target, `completeness: { mode: strict }` | exactly one in-trace sentinel; resolved forest count == declared count | exact completeness or a hard error — never a verdict over partial evidence |
| any target, `completeness: { mode: ledger }` | every message the broker routed for the run has been processed + stability gate | every routed message processed, or a hard error; no time window decides a pass |

Configure the window (and mode) per target in `mentat.yaml`; an omitted block means
settle mode with the adapter's kind-default window:

```yaml
targets:
  orderflow:
    adapter: http
    completeness:
      mode: settle     # "settle" (default), "strict" or "ledger"
      settle: 8s       # Go duration; overrides the adapter default; 0 is the weakest config
```

### Strict mode: the span-count sentinel

In strict mode the SUT declares its own total span count in-trace and resolution
hard-fails on any mismatch:

- Attribute key: `test.span.count` (the namespace shared with `test.run.id`).
- Value: the total number of spans of the whole run — **all roots** of the merged
  forest, **including the sentinel-bearing span itself** (self-inclusive).
- **Exactly one** sentinel-bearing span per run; it may arrive in any batch.

A short, exceeded, missing, or duplicated count is a distinct, descriptive
resolution error naming the declared and observed values — never a comparator
verdict over partial evidence.

### Ledger mode: event-driven systems

A request-scoped target that hands work to a message broker answers before the work
happens, so no settle window is safe: a consumer can act after it closes, and an
absence assertion then passes over a partial trace. Ledger mode judges the run only
when every message the broker routed for it has been processed. Each run is closed
by its own `test.run.id`, so it works with parallel scenarios. The normative contract
is [`specs/016-message-ledger/contracts/ledger-contract.md`](specs/016-message-ledger/contracts/ledger-contract.md).

- The system under test puts `messaging.message.id` on its publish spans, and emits a
  `receive` span when a consumer takes a message and a `process` span (its child)
  when the work is done, each with `messaging.message.id` and
  `messaging.destination.name`; the `process` span also carries
  `test.ledger.outcome`, `done` or `requeued`, so a delivery put back on the queue
  keeps its item open.
- A **broker witness** adds one `route` span per publish whose
  `test.ledger.consumers` lists the destinations that owe work for it. The reference
  witness, for RabbitMQ, is in [`tracelab/eventflow`](tracelab/eventflow/EGM.md).
- The run concludes when every publish is routed, every listed destination has a
  `process` span for the message with outcome `done`, every `receive` has its `process`, every `process` has its `receive` parent, every consumed message is
  covered by a route listing its destination, and the stability
  gate holds. A messaging span that breaks the span contract (a missing attribute, a
  span holding two roles, a repeated publish id; see the contract) is an immediate
  error; an open ledger at the poll timeout is an error naming what is still owed.

```yaml
targets:
  eventflow:
    adapter: http
    completeness: { mode: ledger }   # no settle value: setting one is a load error
```

Set the poll timeout above the slowest legitimate flow, backlogs included: it is the
point where an open ledger becomes an error, never a pass.

### The ingestion-window qualifier

Request-scoped, non-strict runs cannot prove exactness, so their
completeness-sensitive verdicts (absence, exact-count, budget, aggregate) carry a
qualifier in every report format that shows verdict reasons — **on pass and on fail
alike**:

```text
trace-completeness: bounded by ingestion window (settle 5s); spans exported later are not observed
```

The duration reflects the target's effective settle value. Strict-mode verdicts
never carry the qualifier, even on request-scoped targets. Ledger-mode targets carry
their own on the same verdicts (completeness-sensitive, live runs), on every adapter:

```text
trace-completeness: message ledger closed (every routed message processed); spans outside the ledger are bounded by the stability gate only
```

### Grandchild-process limitation (until feature 003)

The process-exit barrier covers the **direct child** process today. A spawned SUT
that itself spawns children — wrapper scripts, sub-agents — which keep exporting
after the parent exits is not fully covered: full process-group semantics arrive
with feature 003 (run lifecycle). Until then the settle window is the only
mitigation for grandchild spans — widen it per target, or use strict mode when
exactness is required.

## Extending Mentat

Mentat's seams — driver, store, comparator, judge — are public interfaces on the
`github.com/thetonymaster/mentat` facade, so you can drive or grade anything
*without forking*: register a custom adapter at the `mentat.Run` call. Custom
**drivers**, **stores**, and **judges** then work in `mentat.yaml` and feature files
exactly like a built-in. A custom **comparator** is callable from a feature file two
ways: by name through one generic step, or through a Gherkin sentence the comparator
declares itself — `Then the revenue floor is 4 USD`. Both produce identical verdicts.
The guides under [`docs/extending`](docs/extending) walk each seam:

- [Writing a custom Driver](docs/extending/driver.md)
- [Writing a custom TraceStore](docs/extending/store.md)
- [Writing a custom Comparator](docs/extending/comparator.md)
- [Contributing Gherkin phrases from a comparator](docs/extending/phrases.md) — the comparator's own domain language
- [Writing a custom Judge](docs/extending/judge.md)
- [The Evidence a comparator inspects](docs/extending/evidence.md) — the shared vocabulary
- [Stability policy (pre-1.0)](docs/extending/stability.md) — how the public surface changes

[`examples/kafkaecho`](examples/kafkaecho) is a standalone module (its own `go.mod`)
that imports only the facade and drives a feature green — the CI-enforced proof the
surface suffices.

## Claude Code skills

This repository is also a Claude Code marketplace. Its plugin has skills to write, extend
and maintain Mentat scenarios in your own project:

```text
/plugin marketplace add thetonymaster/mentat
/plugin install mentat@mentat
```

See [`plugins/mentat`](plugins/mentat/README.md).

## Layout

- `cmd/mentat` — the behaviour-test runner (embeds godog)
- `cmd/mentatctl` — manual driver: `agent run/trace/tools/replay/diff`
- `internal/` — `engine`, `driver`, `correlate`, `store`, `comparator`, `steps`, `ctl`
- `tracelab/` — deterministic SUTs (`researchbot`); `deploy/` — Tempo + Collector
- `docs/superpowers/specs` — design; `docs/superpowers/plans` — implementation plans;
  `docs/architecture/mentat-architecture.html` — interactive diagram;
  [`docs/experiments`](docs/experiments) — measured experiments with Mentat

## Development

`CLAUDE.md` is the contributor guide: uber gomock, table-driven tests, 80% coverage
floor, no silent fallbacks, interfaces + manual DI. `task ci` runs the full gate.
Subagents (`go-test-writer`, `go-coder`, `go-reviewer`) and skills (`/traces`,
`/coverage`) live under `.claude/`.

Tasks run with [Task](https://taskfile.dev) (`brew install go-task`); `task --list` shows
them all. To publish a version, see [Releasing Mentat](docs/releasing.md).

## License

[MIT](LICENSE)
