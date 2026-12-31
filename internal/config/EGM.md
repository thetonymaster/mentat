# config

## Overview
Defines the configuration model, decodes it from YAML, and applies defaults and validation rules. [`internal/engine`](../engine/EGM.md) parses the poll durations and checks that adapters exist. This package imports only [`internal/core`](../core/EGM.md) from this module. The model and its rules are in [`config.go`](config.go); [`resolved.go`](resolved.go) holds the resolved form.

## Interface
- `Load(data []byte) (Config, error)`: strict YAML decode, then the same rules as `Resolve`
- `Resolve(cfg Config) (Resolved, error)`: defaults, normalisation and validation
- `Resolved`: a config `Resolve` accepted, and the only form `engine` takes. `Config()` returns a copy of the settings, or an error for a zero `Resolved`
- `Clone(c Config) Config`: a copy that shares no map or slice
- `Config` and its parts: `Endpoint`, `PollSpec`, `Target`, `HTTP`, `Completeness`, `ExtractConfig`, `JudgeConfig`, `Pricing`, `ModelRate`, `RunBudget`
- `(ExtractConfig).Policy()`: converts to `core.ExtractPolicy`
- `DefaultRunTimeout`, `DefaultKillGrace`, `DefaultJudgeModel`

### Defaults applied by `Resolve`

| Setting | Default |
| --- | --- |
| `store` | `tempo` |
| `expectations` | `expectations` |
| `poll.searchLimit` (when zero or negative) | 100 |
| `run_timeout` / `kill_grace` | 5m / 10s |
| `max_concurrency` | shell 1, http 8, any other adapter 1 |
| `completeness.mode` | `settle` |
| `completeness.settle` | shell 2s, http 5s, any other adapter 0 |
| `judge.backend` / `judge.model` / `judge.votes` | `claude` / `DefaultJudgeModel` / 1 |

`poll.interval`, `poll.timeout` and `poll.stableFor` are neither defaulted nor validated here. `engine.BuildCorrelator` applies their defaults and rejects durations that do not parse. Negative values are accepted.

## Invariants
- **The engine accepts only a `Resolved`**, and only `Resolve` can make a usable one. The result of `Load` goes through `Resolve` again, which leaves it unchanged.
- **A `Resolved` never changes.** It shares no map or slice with the argument of `Resolve` or with any `Config` read from it. `Clone` must copy every map and slice reachable from `Config`; `TestCloneSharesNothingMutable` fails when a new one is missed.
- **`Resolve` is idempotent** and keeps non-zero values that were set explicitly. Two exceptions: a negative `poll.searchLimit` becomes 100, and `http.url`, `http.method` and `http.base_url` are normalised: all are trimmed, and `base_url` loses its trailing `/`.
- **Unknown YAML keys are errors** at every level of the first YAML document. Later documents in the same input are ignored. An empty document is valid and yields the defaults.
- **Raw and resolved twins must agree.** The pairs are `RunTimeout` with `Budget`, `KillGrace` with `Budget.KillGrace`, and `SettleRaw` with `Settle`. Setting both to conflicting values is an error.
- **Runs are bounded unless explicitly opted out**, with `run_timeout: unbounded` or `Budget.Unbounded` in code. A `run_timeout` or `kill_grace` string that is zero or negative is rejected. In code, a negative `Budget.Timeout`, `Budget.KillGrace` or `Settle` is rejected, and so is `Budget.Unbounded` together with a `Budget.Timeout`. A zero settle window is allowed, but in code it must be written as `SettleRaw: "0s"`, because a zero `Settle` takes the default.
- **`kill_grace` has no per-target YAML key.** In code, a target's `Budget.KillGrace` overrides the suite value.
- **`marker` and `pattern` extraction require the `shell` adapter.** A pattern must compile and have at least one capture group. `Policy()` carries a compiled pattern only after `Resolve`.
- **`judge.votes` must be odd**, and more than one vote requires a temperature above 0.
- **`judge.max_cost_usd` is a stop threshold for a suite's judge spend, not a hard cap.** Zero means no limit. The root package's `Run` adds up spend as each scenario finishes. Once the total passes the limit, it stops new judge calls and returns an error, so the final total can exceed the limit.
- **Numbers are range-checked.** `max_concurrency` must not be negative. `judge.temperature`, `judge.max_cost_usd` and the `pricing` rates must be finite and not negative. A `pricing` model name must not be blank.
- **Modes are closed sets.** `completeness.mode` is `settle`, `strict` or `ledger`; `extract.mode` is `whole`, `marker` or `pattern`. Any other non-empty value is an error.
- **Ledger mode takes no settle window.** A `settle` value, or a non-zero `Settle` in code, alongside `mode: ledger` is an error, and no kind-default is applied.
- **Adapter names are not validated here.** `engine.Build` checks them against the registered drivers.
- `store: file` requires a non-blank `storePath`; the `http` adapter requires either `http.url` with `http.method`, or `http.base_url` alone. `base_url` must be an absolute `http` or `https` URL with no query or fragment, and is an error on any other adapter.

## Side Effects
- None. `Resolve` does not write to its argument, and `Load` takes bytes; callers read the file.

## Verification
- Run: `go test ./internal/config/...`
