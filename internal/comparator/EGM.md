# comparator

## Overview

The built-in assertions over a run. Each comparator takes `core.Evidence` (the span forest plus the driver output) and a typed expectation, and returns a `core.Verdict`. Comparators never touch a trace store or driver, so the same ones work for agents and microservices. The package also exports the token, cost and sequence derivations that [report](../report/EGM.md) and [ctl](../ctl/EGM.md) reuse.

## Interface

Comparators:

| Constructor | Registered name | Expectation |
| --- | --- | --- |
| `NewSequence()` | `sequence` | `SequenceExpectation` |
| `NewRetries()` | `retries` | `RetriesExpectation` |
| `NewBudgets(pricing)` | `budgets` | `BudgetExpectation` |
| `NewResult(reg)` | `result` | `ResultExpectation` |
| `NewShape()` | `shape` | `ShapeExpectation`, `ShapePatternExpectation` |
| `NewCEL(pricing)` | `cel` | `CELExpectation` |
| `NewAggregateCEL(pricing)` | `aggregate-cel` (all runs) | `AggregateCELExpectation` |

Result matchers:

- `RegisterBuiltinMatchers(reg)` registers `exact`, `contains`, `regex`, `json-subset`, `status` and `schema`.
- `NewSemantic(j core.Judge, votes int) core.Matcher` builds `semantic`, which the engine registers separately.
- `SpanSource` with `Quant` (`QuantOne`, `QuantFirst`, `QuantLast`, `QuantNth`, `QuantEvery`, `QuantAny`) makes `result` read a span attribute instead of the driver output. `QuantNth` counts from 1.

Span selection: `ParseSelector(s) (Selector, error)`, `Selector`, `Pred`, `Count`. `(Selector).String()` renders the canonical form.

Shared derivations:

- `ToolSequence(t)` returns tool names in start order; `ServiceSequence(t)` returns distinct services in first-seen order.
- `TokensInOut(t)` returns input and output tokens; `CostOrZero(t, pricing)` returns cost, with absent cost as 0.
- `IntPtr(i)` is a pointer helper for `BudgetExpectation`.

## Invariants

- Read `core.Evidence` only. Never import a store or driver.
- A wrong expectation type, a nil trace that is needed, or malformed trace data is an error. A failed assertion is a `Verdict` with `Pass: false` and reasons.
- `Trace` is a forest. Nothing may assume a single root.
- Budgets are inclusive upper limits: a value equal to the limit passes.
- Usage repeated on nested spans counts once (`usage.go`). When a span and the spans below it both carry a token count, the span's value must equal the sum below it, either of everything or of everything outside nested `invoke_agent` spans. Then only the spans below count. Any other value is an error. Input and output are checked separately. A span with nothing below it, siblings and separate roots add up.
- Emitted cost follows the same rule, with a tolerance for float rounding only (`usage_cost.go`). If some calls below have tokens but no emitted cost, the outer emitted cost replaces the calls its own tokens match, compared on the keys it reports. It is an error if they match none, cannot single them out, share no key with a replaced call, or leave out a nested agent that a replaced amount includes. Counted tokens above an emitted cost are an error.
- The rule reads only `gen_ai.*` attributes and parent links. A parent id shared by several spans, or a parent cycle, is an error. It cannot detect extra usage that happens to equal the sum below it.
- Emitted `gen_ai.usage.cost_usd` beats derived cost for a span. Otherwise cost comes from tokens and the pricing table, using the span's model or the trace's only model. Several distinct models with no model on the span, or an unpriced model, is an error. With no pricing table only emitted cost counts.
- A cost assertion with no cost data is an error in `budgets` and CEL. Only `CostOrZero` treats absent cost as 0.
- A token assertion on a trace where no span carries `gen_ai.usage.input_tokens` or `gen_ai.usage.output_tokens` is an error in `budgets`, `cel` and `aggregate-cel`. The guard is in `tokenSum`, which all three use. A value of `0` counts as present, and malformed or mismatched usage keeps its own error.
- `TokensInOut` stays lenient: a trace without usage is 0 in and 0 out, because reports and `mentatctl` must still render that run.
- A tool assertion on a trace where no span carries `gen_ai.operation.name` is an error in `sequence` (tool mode), `retries`, `cel` (`tools`) and `aggregate-cel` (`r.tools`). The guard is `requireGenAIOps`, called before each tool scan; one such span anywhere in the forest satisfies it, so an instrumented run with no tool calls is a real zero. Service mode is not guarded.
- `ToolSequence` stays lenient: a trace without gen_ai operations is an empty list, because reports derive it for non-agent targets too.
- An `execute_tool` span without a tool name, or any span without `service.name` when services are read, is an error. In a selector, a missing attribute is just a non-match.
- With a `SpanSource`, these are errors: no matching span, more than one match for `QuantOne`, a `QuantNth` index out of range, a selected span without the source attribute, and the `status` matcher.
- Selector values for `span.status` and `span.kind` must be canonical spellings from `internal/trace`; others are rejected at parse time.
- Containment and fan-out checks need non-empty, unique span IDs.
- `cel` computes only the variables an expression references. `NeedsTrace` reports whether any of them comes from the trace.
- `CompilePoll` accepts a boolean expression over the output variables, for the poll step, which evaluates it through `Compare`.
- `Capture` returns one value of a response as text, for the chain steps. `CompileCapture` accepts only a selection over an output variable. A string, a boolean or an exact 64-bit integer is returned; null, a list, a map or any other number is an error, and so is a body that is not JSON when the expression reads `body`.
- `aggregate-cel` binds `runId`, `failed` and `failureKind` for every run. It binds `status`, `exitCode`, `bodyText` and `answer` for every run except driver-failed ones.
- `aggregate-cel` binds `tokens`, `cost`, `errors`, `latencyMs`, `tools` and `services` only when the expression selects them as `r.<field>`, and only for runs that did not fail and have a trace. Guard them with `!r.failed`; reading an unbound field is an error.
- An aggregate expression that reads an output field of a driver-failed run is an error that names the failed run, never a zero value. If the expression references neither `failed` nor `failureKind`, it is refused before evaluation. Both checks see `r.<field>` and `r["<field>"]`, but not a computed key. Otherwise CEL evaluates it, so a guard such as `!r.failed && r.status == 200` works.
- Regex and schema matchers compile once per `Compare` call, before any span is checked. Nothing is cached between calls. Matching on the compiled instance is safe in parallel.
- `semantic` needs a strict majority. A blank expected meaning, any judge error or a tie is an error, votes below 1 count as 1, and at most 8 judge calls run at once. Through a `SpanSource`, the verdict does not carry the judge usage.

## Side Effects

- No direct network or process access. The `schema` matcher can read local files, through a `file://` `$ref` in the JSON Schema. `semantic` calls the injected `core.Judge`, which may use the network.
- `cel` and `aggregate-cel` cache compiled programs per instance under a lock, with no eviction.
- `RegisterBuiltinMatchers` writes to the supplied registry.
- `NewCEL` and `NewAggregateCEL` panic if their static CEL environment cannot be built.

## Verification

- Run: `go test ./internal/comparator/...`
