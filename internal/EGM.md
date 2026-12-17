# internal

## Overview

Every private package behind the public `mentat` facade. There is no Go source directly in this directory. The packages form layers. Outside tests, imports go downward or stay within a layer, never upward.

| Layer | Packages |
| --- | --- |
| Entry logic | `steps`, `ctl` |
| Composition and lifecycle | `engine` |
| Adapters and assertions | `driver`, `store`, `correlate`, `judge`, `comparator`, `expectations`, `report` |
| Wiring and settings | `registry`, `config`, `result` |
| Vocabulary | `core`, `trace`, `genai` |

`cel` and `testio` import no other Mentat package. `cel` is used by `comparator`; `testio` is for tests only.

A run flows through them like this: `steps` matches a Gherkin step, `engine` drives the target through a `driver`, `correlate` finds the trace in a `store`, a `comparator` judges the resulting `core.Evidence`, and `report` records the outcome.

## Subdirectories & Boundaries

Vocabulary:

- core: [EGM.md](./core/EGM.md) - seam interfaces and the data passed between them. Its generated mocks are in [core/mocks](./core/mocks/EGM.md).
- trace: [EGM.md](./trace/EGM.md) - the trace forest and the canonical span status and kind values.
- genai: [EGM.md](./genai/EGM.md) - OpenTelemetry GenAI attribute keys.

Wiring and settings:

- config: [EGM.md](./config/EGM.md) - configuration model, YAML decoding, defaults and validation.
- registry: [EGM.md](./registry/EGM.md) - per-engine, sealable, name-keyed registry of seams.
- result: [EGM.md](./result/EGM.md) - what a finished run produces, and the `Reporter` interface.

Adapters and assertions:

- driver: [EGM.md](./driver/EGM.md) - runs the target as a process or an HTTP request.
- store: [EGM.md](./store/EGM.md) - trace backends: Tempo, fixture files and in-memory.
- correlate: [EGM.md](./correlate/EGM.md) - assigns `test.run.id`, then finds and merges a run's traces.
- judge: [EGM.md](./judge/EGM.md) - the Claude backend for semantic assertions.
- comparator: [EGM.md](./comparator/EGM.md) - the built-in assertions over Evidence.
- cel: [EGM.md](./cel/EGM.md) - CEL compilation and evaluation for the comparators.
- expectations: [EGM.md](./expectations/EGM.md) - named span-shape patterns loaded from YAML.
- report: [EGM.md](./report/EGM.md) - result collection, judge pricing and budget, and report files.

Composition and entry logic:

- engine: [EGM.md](./engine/EGM.md) - composition root and run lifecycle.
- steps: [EGM.md](./steps/EGM.md) - Gherkin steps, contributed phrases and static checks.
- ctl: [EGM.md](./ctl/EGM.md) - the logic behind `mentatctl`.

Test support:

- testio: [EGM.md](./testio/EGM.md) - captures process stdout and stderr in tests.

## Invariants

- `core` imports only `trace` from this module, and `trace` imports only `genai`.
- Outside tests, `comparator` imports no driver, store or correlator. It sees a run only through `core.Evidence`.
- `engine` cannot import `steps`, because `steps` imports `engine`. Validation that needs the step table therefore lives in `steps`.
- Types that `report`, `engine` or `registry` consume cannot be declared in the root package, which imports `report` and `engine`. They go in `result` or lower.

## Side Effects

None at this level. Process, network and file access belong to `driver`, `store`, `judge`, `report`, `expectations`, `steps` and `ctl`; see each contract. `comparator` can also read local files, through a `file://` `$ref` in a JSON Schema.

## Verification

- Run: `go test ./internal/...`
