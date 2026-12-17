# registry

## Overview
A name-keyed registry for the pluggable seams. The composition functions in [`internal/engine`](../engine/EGM.md) create one, register into it, then seal it. `Build` creates the engine's own registry, which holds no stores. `BuildStore` registers stores in a separate registry that it discards. All declarations are in [`registry.go`](registry.go).

## Interface
- `New() *Registry`, `(*Registry).Seal()`
- `StoreFactory`, `JudgeFactory`: build a seam from `config.Config`

| Seam | Register | Look up | List (sorted) |
| --- | --- | --- | --- |
| Driver | `RegisterDriver` | `Driver` | `Drivers` |
| Comparator | `RegisterComparator` | `Comparator` | `Comparators` |
| Aggregate comparator | `RegisterAggregateComparator` | `AggregateComparator` | none |
| Matcher | `RegisterMatcher` | `Matcher` | none |
| Judge (factory) | `RegisterJudge` | `Judge` | `Judges` |
| Store (factory) | `RegisterStore` | `Store` | `Stores` |
| Reporter | `RegisterReporter` | `Reporter` | `Reporters` |

Correlators are not registered; they are passed to `engine.Build`.

## Invariants
- **No package-level state.** Every registry is independent, so registrations in one engine never reach another.
- **Registering after `Seal` panics.** `Seal` is idempotent and cannot be undone.
- **Registration silently overwrites.** Registering an existing name replaces it. Collision checks are the caller's job; `internal/engine` does them for custom drivers, comparators, reporters, judges and stores.
- **Lookups report absence with a bool**, not an error. Callers must check it.
- **Listings are sorted.** Error messages and contributed-phrase order depend on this.

## Side Effects
- Mutates its own maps, guarded by an `RWMutex`. No I/O.

## Verification
- Run: `go test ./internal/registry/...`
