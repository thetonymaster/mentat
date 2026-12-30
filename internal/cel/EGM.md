# cel

## Overview

Compiles and evaluates Mentat's CEL expressions. There are two environments: a single-run one (`Engine`) with a fixed variable schema, and a cross-run one (`AggregateEngine`) over a `runs` list. The package knows only variable names and CEL types. It imports no other Mentat package; `internal/comparator` binds values from Evidence.

## Interface

Single run:

- `NewEngine() (*Engine, error)`, `(*Engine).Compile(expr) (*Program, error)`
- `(*Engine).CompileValue(expr) (*ValueProgram, error)`: the result may have any type. `IsSelection` reports whether the expression only picks a value out of one variable; `Eval` returns nil for null.
- `(*Program).References() []string` returns the schema variables the expression uses, sorted (a copy). A macro variable of the same name, as in `body.xs.exists(cost, cost > 1.0)`, does not count.
- `(*Program).Eval(vars map[string]any) (bool, error)`
- `VarStatus`, `VarExitCode`, `VarBody`, `VarBodyText`, `VarAnswer`, `VarTokens`, `VarCost`, `VarLatencyMs`, `VarErrors`, `VarTools`, `VarServices`: variable names shared with the comparator.

Cross-run:

- `VarRuns` (`"runs"`), `NewAggregateEngine() (*AggregateEngine, error)`, `(*AggregateEngine).Compile(expr) (*AggregateProgram, error)`
- `(*AggregateProgram).Fields() map[string]bool` returns the record field names the expression selects (a copy).
- `(*AggregateProgram).References() map[string]bool` returns those names plus constant string keys used as an index, such as `r["status"]` (a copy). Computed keys are not included.
- `(*AggregateProgram).Eval(vars) (bool, error)`
- `(*AggregateProgram).Detail(vars) (Detail, bool, error)` returns computed versus expected values for a canonical comparison.
- `IsMissingField(err, field) bool` reports whether an evaluation error came from reading a record field that is not bound.
- `Detail`: `Macro`, `Op`, `Computed`, `Expected`, `PerRun`.
- Macros available in aggregate expressions: `count`, `rate`, `sum`, `mean`, `min`, `max`, `stddev`, `p50`, `p95`, `p99`. Each takes an iteration variable and a projection or predicate, for example `rate(r, !r.failed) >= 0.9`. The projection or predicate may contain CEL macros such as `exists`, `all`, `has`, `filter` and `map`.

## Invariants

- An expression whose result type is not exactly `bool` fails at `Compile`, but not at `CompileValue`. In the aggregate environment `runs` elements are dynamic, so field names and types inside a record are not checked until evaluation.
- `schema` is the only list of single-run variables. The CEL declarations and the set behind `References` both derive from it; add a variable there, then bind it in the comparator.
- `sum`, `mean`, `min`, `max`, `stddev` and the percentiles return an error over an empty sample, not zero. `count` over an empty sample is 0. `rate` is NaN: an ordering comparison such as `>=` is an error, and `==` is false.
- Percentiles are nearest-rank with no interpolation. `stddev` is the population standard deviation.
- `Detail` returns `ok == false` with no error when the expression is not canonical. Canonical means one known macro call compared with an operand that does not reference `runs`, in either order; `Op` is normalized so the computed value is on the left.
- `Detail.PerRun` holds 1.0 or 0.0 per run for `count` and `rate`, and the projected value for the other macros.

## Side Effects

- None.

## Verification

- Run: `go test ./internal/cel/...`
