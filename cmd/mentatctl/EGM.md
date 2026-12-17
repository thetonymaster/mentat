# mentatctl

## Overview

The `mentatctl` CLI: drives one target interactively, or inspects, replays and
compares runs already in the trace store. This package handles arguments and
dispatch; the behaviour is in `internal/ctl`.

## Interface

`mentatctl <agent|service> <verb> [flags] [args]`

| Verb | Domain | Arguments | Own flags |
| --- | --- | --- | --- |
| `run` | both | none | `--target`, `--scenario`, `--prompt`, `--prompt-file`, `-o`, `--json`, `--quiet`, `--save`, `--timeout` |
| `trace` | both | run id, or `--last` | `--last` |
| `tools` | `agent` | run id, or `--last` | `--last` |
| `services` | `service` | run id, or `--last` | `--last` |
| `replay` | both | run id, or `--last` | `--feature` (required), `--last` |
| `diff` | both | two run ids | none |

Every verb also accepts `--config` (default `mentat.yaml`), `-v` and `-vv`. The
domain changes only which of `tools` and `services` is allowed, and whether `diff`
compares tool or service sequences.

`run` flags:

- `--target`: target name from the config.
- `--scenario`, `--prompt`: passed to the target. `--scenario` wins if both are set.
  An `http` target receives only `--scenario`; a prompt is dropped without an error.
- `--prompt-file`: read the prompt from a file, or stdin for `-`; whitespace is
  trimmed. Cannot be combined with `--prompt`.
- `--quiet` prints only the answer; `--json` prints JSON. `--quiet` wins if both are
  set. The default is a text summary.
- `-o`: also write the answer to this file.
- `--save`: write the run's trace as a fixture at this path.
- `--timeout`: limit the run, for example `30s`. The target's `run_timeout`
  (default 5m) still applies. Default `0` adds no further limit; negative values are
  rejected.

| Exit | When |
| --- | --- |
| 0 | success, or `-h` after a valid verb; `diff` also exits 0 when the runs differ |
| 1 | any dispatch error: unknown verb, wrong domain for a verb, unsupported flag, config or store failure, failed run or replay |
| 2 | missing or unknown domain, missing verb, undefined flag, or invalid flag value such as `--timeout 30` without a unit |

## Invariants

- Put flags before positional arguments. Parsing stops at the first positional, so
  later flags are ignored without an error: `trace <id> --config x` still reads
  `mentat.yaml`.
- A flag that is parsed but not supported by the verb is an error. `verbFlags` must
  list every flag a verb reads.
- Verb, domain and flag checks run before the config is read or the store is built.
- `trace`, `tools`, `services`, `replay` and `diff` never drive a target.
- `replay` evaluates the stored trace only. The target's original output is not
  available, so assertions on the answer or status see empty values. A `@runs(N)`
  scenario with N above 1 is an error.
- `--last` refers to the last run that `mentatctl` drove successfully; `mentat run`
  does not update it.

## Side Effects

- `run` drives the target and writes its run id to `$HOME/.mentat/last`.
- `run` writes the `-o` and `--save` files when requested. `--save` creates missing
  parent directories.
- There is no signal handling. If `mentatctl run` is killed, a `shell` target keeps
  running, because it has its own process group.
- All verbs read the configured trace store. `replay` may also call the configured
  judge if the feature uses one.

## Verification

- Run from the repository root: `go test ./cmd/mentatctl/...`
