# EGM drift report, 2026-12-17

Compares the 37 new `EGM.md` contracts with the code at `f83bb40`. Only differences are listed, as `[severity]`, the contract line, what the code does, and where. High means a reader would act wrongly. Entries marked **code bug** need a code fix, not just a contract edit.

**Status: resolved on 2026-12-17, uncommitted.** All 77 findings were handled in the contracts, and the four code bugs were fixed in code. The entries below are kept as first reported, so they describe the files before the fixes and their line numbers no longer match.

## EGM.md

- [medium] Line 32 says when `Run` returns an error but omits judge pricing. If `report.Price` fails after the suite has run, `Run` returns empty `Results` and writes no reports (`run.go:437`).
- [low] Line 56 says the seams are wired "through a registry owned by one engine". That holds only for `Build`. `BuildStore` uses a temporary registry (`internal/engine/store.go:17`) and `BuildCorrelator` uses none.
- [low] Line 17 does not say that `Validate` ignores `WithTags` and checks every scenario (`internal/steps/suite.go`).
- [low] Line 69 does not say that `make ci` skips CI's check for uncommitted mock changes (`.github/workflows/ci.yml:58`). Run `go generate ./...`.

## internal/EGM.md

- [low] Line 63 leaves `comparator` out of the packages with file access. A JSON Schema with a `file://` `$ref` can read local files (`internal/comparator/matchers.go:274`). Tested on the schema library alone, not through Mentat.
- [low] Lines 5 and 57 are true only for non-test code. Tests in `registry` and `comparator` import `store`.

## cmd/EGM.md

- [low] Lines 6-7 say a passing coverage gate "says nothing about" the commands. It does show that their tests pass (`.claude/skills/coverage/coverage.sh:22`); only the percentage floor is exempt.

## cmd/mentat/EGM.md

- [high] Lines 66-67 say checks that depend on a config that fails to load are skipped. Only the target check is. Every `matches shape` step is then falsely reported as `unknown-shape`, because the expectations path stays empty and loads as an empty set (`cmd/mentat/validate.go:93-119`). **Code bug, fixed**: the comment there promises the skip.
- [medium] Line 33 says exit 0 means all scenarios passed. `run` also exits 0 when no scenario ran, for example with a mistyped `--tags` (`internal/result/result.go:55`).
- [low] Lines 36 and 78-79 say an interrupted run exits 130 and still writes reports. If judge pricing fails it exits 1 and writes none (`run.go:437`).

## cmd/mentatctl/EGM.md

- [medium] Line 36 says `--timeout 0` "means no limit". It adds no extra limit; the target's `run_timeout` (default 5m) still applies.
- [medium] Line 29 says `--prompt` is passed to the target. An `http` target receives only `--scenario`; a prompt is dropped without an error (`internal/driver/http.go:95`).
- [medium] Side Effects omits interruption. `mentatctl` has no signal handling (`cmd/mentatctl/main.go:196`) and shell targets run in their own process group, so a killed `mentatctl run` leaves the target running. Tested with SIGTERM, not Ctrl-C.

## deploy/EGM.md

- [low] Lines 44-45 give only exit 1. A failed POST to the gateway exits with curl's own code (`deploy/orderflow-smoke.sh:6`).

## e2e/EGM.md

- [medium] Line 55 gives the test command without `-count=1`. The tests build and run the binary as a subprocess, so Go can return a cached pass after a Mentat source change (`e2e/main_test.go:29`). Shown on a small equivalent module, not on this suite.
- [low] Line 40 says bad-scenario tests must check the reason and the exit code. `TestL3_ReportReflectsFailure` checks neither, only `Failed > 0` (`e2e/report_meta_test.go:43`).
- [low] Lines 35-36 do not mention that `diagnosis_test.go` generates its own config and feature file in a temporary directory.

## examples/EGM.md

No drift detected

## examples/kafkaecho/EGM.md

- [low] Lines 41-42 omit that `make example` also runs `golangci-lint` if the module has a `.golangci.yml` (`Makefile:31`). It has none today.
- [low] Line 15 does not say that `Bus` is mutex-guarded, which is needed because the correlator fetches concurrently (`examples/kafkaecho/kafkaecho.go:35`).

## internal/cel/EGM.md

- [high] Line 23 omits a restriction on macro arguments. When the whole expression is one macro compared with a value, its argument cannot contain another CEL macro. `rate(r, r.tools.exists(x, x == "a")) >= 0.5` and `count(r, has(r.cost)) == 0` fail to compile, also with `all` and `filter`; adding `&& true` makes the `count` example compile (`internal/cel/aggregate_detail.go:142`). `"a" in r.tools` works. **Code bug, fixed**: the comment there calls this failure unreachable.
- [low] Line 29 does not cover `count` and `rate` over an empty sample. `count` is 0; `rate` is NaN, so comparing it with `>=` is an error.

## internal/comparator/EGM.md

- [medium] Line 46 says reading output fields of a driver-failed run is an error. The check is on the expression text, so `!r.failed && r.status == 200` also fails if any run is driver-failed (`aggregate_cel.go:81-93`). **Code bug, fixed**: the error message recommends that guard. `r["status"]` avoids the check.
- [medium] Line 46 omits that `tokens`, `cost`, `errors`, `latencyMs`, `tools` and `services` are not set for failed runs or runs without a trace (`aggregate_cel.go:139`). Guard them with `!r.failed`.
- [medium] Lines 25 and 43 omit the `SpanSource` errors: no matching span, not exactly one match for `QuantOne`, `QuantNth` out of range (it starts at 1), a missing source attribute, or the `status` matcher (`result_span.go:42-105`).
- [low] Line 46 says CEL computes only referenced variables. `aggregate-cel` always binds `runId`, `failed`, `failureKind` and, when there is real output, the output fields.
- [low] Line 47 says matchers compile once per expectation. They compile once per `Compare` call, with nothing kept between calls (`result.go:51`).
- [low] Line 48 omits that a blank expected meaning is an error, and that judge usage is lost when `semantic` runs through a `SpanSource` (`result_span.go:131-159`). Built-in steps cannot reach the second case.

## internal/config/EGM.md

- [medium] Line 4 claims "every" validation rule, but these rejections are not listed: an empty model name or bad rate in `pricing`, negative `max_concurrency`, negative or non-finite `judge.temperature` and `judge.max_cost_usd`, and unknown `completeness.mode` or `extract.mode`. The `judge.max_cost_usd` spending limit is not mentioned at all.
- [low] Line 4 is also too broad, because poll durations and adapter existence are checked in `internal/engine`.
- [low] Line 26 says `engine.BuildCorrelator` validates the poll settings. It rejects only unparsable durations; negative values are accepted everywhere (`internal/engine/correlator.go:25-52`).
- [low] Line 33 omits that a negative `Budget` or `Settle` set in code is rejected, as is `Unbounded` together with a `Timeout` (`config.go:457`, `:571`, `:581`, `:608`).
- [low] Line 31 says unknown keys are errors at every level. Only the first YAML document is read, so later ones are ignored (`config.go:210`).

## internal/core/EGM.md

- [low] Lines 17-20 omit rules that implementers of the optional seams need: phrase patterns must be anchored and documented, captures need a `CaptureParser`, and a parser returning a nil expectation with no error is refused (`core.go:157-225`).

## internal/core/mocks/EGM.md

No drift detected

## internal/correlate/EGM.md

- [medium] Line 22 says partial traces are never returned. Only strict mode checks completeness. Settle mode and `ResolveComplete` cannot detect spans that arrive later (`correlate.go:285-301`, `:354`).
- [medium] Line 22 implies `Timeout` limits `Resolve`. It is checked between rounds and does not interrupt a store call: a 50 ms timeout with a 600 ms query took 600 ms (`correlate.go:251`, `:304`).

## internal/ctl/EGM.md

- [high] Line 15 omits that `FormatForest` needs unique, non-empty span ids. Fixture traces have none, so `mentatctl agent trace happy` with `store: file` prints without end (`format.go:76-96`). **Code bug, fixed**.
- [medium] Lines 16 and 30 omit that `WriteFixture` fails on a trace loaded from a fixture if it has child spans, because it finds parents by id (`save.go:46-61`).
- [low] The `Format*` functions print `(no trace)` for a nil trace; only `RenderSummary`'s opposite requirement is documented.

## internal/driver/EGM.md

- [medium] Lines 17 and 24 omit that `OTEL_RESOURCE_ATTRIBUTES` set in `RunSpec.Env` is replaced, not merged, when there are tags or an ambient value (`shell.go:37-52`).
- [medium] Lines 5 and 17 say `http` sends the correlation tags. It uses only `Tags["test.run.id"]` and ignores the rest (`http.go:64`).
- [low] Line 29 says `http` sends no `traceparent`. It adds none itself, but sends one set in the configured headers (`http.go:56`).

## internal/engine/EGM.md

- [medium] Line 35 says `DriveN` records resolve failures as failed evidence. On a pinned engine it returns an error instead. `n < 1` is also an error (`engine.go:467-485`).
- [medium] Line 11 lists `BuildCorrelator` without the poll defaults, which no contract states: 200ms interval, 30s timeout, 3 stable rounds (`correlator.go:16`).
- [low] Line 42 omits that a blank or missing expectations directory is not an error, so a mistyped path passes `Build`.
- [low] Lines 21-23 omit the built-in matchers: `exact`, `contains`, `regex`, `json-subset`, `status`, `schema` and `semantic`.
- [low] Line 27 omits that `Build` rejects negative or even judge votes, and that nil factories and nil results are errors (`build.go:98-106`).

## internal/expectations/EGM.md

- [low] Lines 13 and 27 say each clause has exactly one key and that misplaced modifiers are errors. Empty or null keys and modifiers count as absent, so they load silently (`clause.go:66-82`).

## internal/genai/EGM.md

- [low] Line 24 names only `internal/steps/metadata.go` as holding literals. The help text in `cmd/mentat/steps_cmd.go:157` and `:245` does too.
- [low] Line 4 says Mentat reads these operation names. Outside tests it reads only `OpExecuteTool`.

## internal/judge/EGM.md

- [medium] Line 25 says only `ANTHROPIC_API_KEY` is read. The SDK also reads `ANTHROPIC_BASE_URL`, `ANTHROPIC_AUTH_TOKEN`, `ANTHROPIC_PROFILE` and others, and it does so when `NewClaude` runs, so a key changed later is not used (`claude.go:44`).
- [low] Line 17 says an unparseable response is an error. Missing fields are not detected: `{}` is read as `match: false` with no error (`claude.go:116-135`).

## internal/registry/EGM.md

- [low] Lines 4 and 17 describe one registry per engine that includes stores. `BuildStore` uses a separate, temporary registry, so an engine's own registry holds no stores (`internal/engine/store.go:23`).

## internal/report/EGM.md

- [medium] Line 26 says a `Budget` trips only when spend exceeds the limit. It also trips when usage cannot be priced, and with no pricing table it never trips because every cost is 0 (`ledger.go:97-104`).
- [low] Line 33 omits that reports are written with mode 0600, even when replacing a file with wider permissions (`emit.go:71`).
- [low] Line 20 omits that JUnit output leaves out derivation notes and all costs (`junit.go:57`).

## internal/result/EGM.md

- [low] Line 9 omits `ScenarioResult.Aggregate`, the structured result for `@runs` scenarios, and the name, feature file and tags (`result.go:68-84`).

## internal/steps/EGM.md

- [medium] Line 50 says any step a late span could falsify must be marked sensitive. `the run satisfies` (pinned by `qualifier_test.go:128`) and `the run matches shape` are not, whatever they assert (`steps.go:612`, `:800`).
- [medium] Line 24 omits `SuiteCheck`'s fields. `CheckTargets`, `CheckShapes` and `Arguments` silently skip their checks when left at zero (`suite.go:29-85`).
- [low] Line 66 says one result is recorded per scenario. A scenario with no steps is not recorded, because godog runs no hooks for it.
- [low] Line 53 covers only exceeding the judge limit. Usage that cannot be priced also aborts, and scenarios already in flight are cancelled too (`steps.go:177`).
- [low] Line 48 gives one reason for rejecting step arguments. A missing argument and one of the wrong kind are also rejected, and those would fail loudly anyway (`stepargs.go:361-403`).
- [low] Line 49 omits that single-run steps in an `@runs(N)` scenario are rejected only after the N runs have been driven (`steps.go:290`).
- [low] Line 58 omits that an explicitly named file without the `.feature` suffix is ignored, as long as another feature file is found (`suite.go:147`).
- [low] The other finding classes are not listed: `pattern-overlap`, `step-argument`, `unknown-target`, `bad-cel`, `unknown-shape`, `bad-runs-tag`, `no-features`, `path`, `read` and `parse`.
- [low] Line 25 says `EngineStepChecks` findings are overlaps. They can also be `pattern-undecidable`, with one summary finding once the shared search budget runs out (`disjoint.go:709-782`).
- [low] Lines 41 and 59 omit that the anchor check looks only at the pattern's outer structure: `^a$|^b$` passes and `^(?:a$|b$)` is refused (`phrase.go:459`, `disjoint.go:196`).
- [low] Lines 71-72 omit that after editing `stepDefs` you must run `go generate ./...` to refresh `docs/steps.md`, then `go test ./...`.
- [low] Not mentioned: a nil expectation with no error is refused (`steps.go:698`), and contributed groups are documented under an `Extension: ` prefix (`phrase.go:523`).

## internal/store/EGM.md

- [low] The Tempo section omits that an invalid timestamp or any response other than 200 is an error (`tempo.go:152-159`, `:235`).

## internal/testio/EGM.md

No drift detected

## internal/trace/EGM.md

- [low] Line 18 says decoders must normalise status and kind. `InMemStore.DecodePayload` does not (`internal/store/filestore.go:140`).

## tracelab/EGM.md

- [low] Line 14 names only `make captures` as rewriting fixtures. `make labs` and `make harness-up` run it too (`Makefile:41`, `:53`).

## tracelab/orderflow/EGM.md

- [low] Line 38 omits span kind from the list of what fixtures leave out (`capture.go:31`).

## tracelab/orderflow/cmd/EGM.md

No drift detected

## tracelab/orderflow/cmd/capture/EGM.md

No drift detected

## tracelab/orderflow/cmd/orderflow/EGM.md

- [low] Line 10 omits that an unreachable collector does not stop the service; export errors are only logged.

## tracelab/researchbot/EGM.md

- [medium] Line 35 says not to expect output if emission fails. Failed span exports are only logged, so the answer is still printed.
- [low] Line 30 says adding a YAML file adds a scenario and a fixture. The fixture needs `make captures`, and the count of 5 in `scenarios_test.go:30` must be updated.
- [low] Lines 36 and 41 omit that fixtures leave out resource attributes, including `service.name`, and span kind (`capture.go:99`).

## tracelab/researchbot/cmd/EGM.md

No drift detected

## tracelab/researchbot/cmd/capture/EGM.md

No drift detected

## tracelab/researchbot/cmd/researchbot/EGM.md

- [medium] Lines 9 and 13 omit that an unreachable collector still exits 0 with the answer printed, so exit 0 does not prove the spans were delivered.

---

# EGM drift report, 2026-12-17 (eventflow)

Compares the new `tracelab/eventflow/EGM.md` and the updated `tracelab/EGM.md` with the uncommitted `tracelab/eventflow/` code. A fresh-context reviewer compared them; each finding was then checked against the code. Severity as above.

**Status: resolved on 2026-12-17, uncommitted.** All four findings were fixed in `tracelab/eventflow/EGM.md`; no code changed. The entries below are kept as first reported.

## tracelab/eventflow/EGM.md

- [medium] The invariant "span names, attributes and kinds are the test contract" does not list them, so a maintainer cannot tell what a rename breaks. The feature file and `verify.sh` depend on `publish`/`process`/`retry`/`dead_letter <event>` (with `messaging.redelivered`, `messaging.attempt`, `event.type`, `order.id`), `stock.reserve` (`stock.outcome`), `stock.release`, `card.charge` (`charge.outcome`), `charge.duplicate_ignored`, `shipment.create`, `customer.notify` (`notify.template`), `order.status_changed` (`order.status`) and the baggage keys `test.run.id`, `test.scenario` (`bus.go:115,177-236`, `inventory.go:41-67`, `payment.go:41,75-85`, `fulfilment.go:22-45`, `api.go:99-100`, `telemetry.go:17`).
- [low] `POST /orders` is described as "202 with `orderId`". The body also has `"status": "pending"`, which `@happy` asserts (`api.go:65`, `features/orders.feature:15`). A body that is not JSON also gets 400 (`api.go:50-52`).
- [low] The verification steps run `mentat run` right after `docker compose up --wait`. Tempo and the collector have no healthcheck (`compose.yaml:31-40`), so `--wait` does not cover them, and a failed Tempo query ends resolution with an error (`internal/correlate/correlate.go:183`). `verify.sh` polls `localhost:3210/ready` first (`verify.sh:43`); the manual steps do not.
- [low] `./verify.sh` is listed without its requirements: docker, go, jq and curl (`verify.sh:6`).

## tracelab/EGM.md

No drift detected
