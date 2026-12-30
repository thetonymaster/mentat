# steps

## Overview

Binds Gherkin to the engine. It owns the built-in step table, registers steps with godog for each scenario, binds phrases contributed by custom comparators, and provides the static checks behind `mentat validate` and `mentat.Validate`. Assertions run in [comparator](../comparator/EGM.md) through the engine; outcomes go to [report](../report/EGM.md).

Source map: `metadata.go` step table and registration; `steps.go` handlers and scenario hooks; `chain.go` HTTP chain handlers; `poll.go` the poll step; `substitute.go` saved values in a request; `chain_check.go` chain mistakes found before a run; `phrase.go` contributed phrases; `stepargs.go` docstring and table checks; `precheck.go` findings; `suite.go` feature-file walking; `disjoint.go` pattern overlap.

## Interface

Running scenarios (each returns a godog scenario initializer or an error):

- `Initializer(eng)` discards results.
- `InitializerWithCollector(eng, col)` records them.
- `InitializerWithBudget(eng, col, budget, abort)` also applies a judge spending limit.

Step reference:

- `StepDocs() []StepDoc` lists built-in steps; `EngineStepDocs(eng) ([]StepDoc, error)` adds that engine's contributed phrases, with `Extension: ` in front of their group names.
- `StepDoc`: `Group`, `Pattern`, `Summary`, `Example`.

Static checks:

- `SuiteCheck` with `Paths(paths) []Finding` and `Feature(path) []Finding` checks feature files. Its fields are `Engine`, `Patterns`, `Targets`, `CheckTargets`, `CheckShapes` and `Arguments`. Leaving `CheckTargets`, `CheckShapes` or `Arguments` at zero skips that check without a finding.
- `EngineStepChecks(eng) (StepPatterns, StepArguments, []Finding, error)` returns everything engine-specific a validator needs. The findings are `pattern-overlap` and `pattern-undecidable`.
- `BuiltinStepPatterns()`, `BuiltinStepArguments()` are the equivalents without an engine; `CompileStepPatterns(patterns)` compiles others.
- `StepBindingFindings`, `NoRunFindings`, `TargetFindings`, `CELFindings`, `ShapePatternFindings`, `RunsTagFindings` and `(StepArguments).Findings` are the individual checks.
- `Finding` (`File`, `Line`, `Class`, `Message`), `Source`, `DedupeSortFindings(fs)`, and `PrecheckEngine`, the engine subset the CEL and shape checks need.

Pattern overlap:

- `Intersects(a, b string) (Intersection, error)` decides whether one string can match both patterns. `Intersection` has `Intersects` and `Witness`.
- `LabelledPattern`, `PatternSource`, `SourceBuiltin`, `SourceContributed`.

## Invariants

Registration:

- `stepDefs` is the single source for built-in steps, used for both registration and documentation. Rows in a group must be contiguous, and every documentation field must be filled in.
- Built-in steps register before contributed phrases.
- Each row's `effect` says whether the step drives the target, only configures the scenario, or asserts (the default). A test runs every handler and compares. Contributed phrases are always assertions.
- Contributed phrases are validated when the initializer is built, before any scenario. Each must compile, be anchored, fill in its documentation fields, not duplicate another pattern, and have a comparator that can parse it.
- The anchor check looks at the pattern's outer structure: `^` and `$` must enclose the whole pattern or each top-level alternative. `^a$|^b$` passes and `^(?:a$|b$)` is refused.
- A contributed pattern ending in `:$` takes a docstring. Contributed phrases cannot take data tables.
- Per-engine data is passed as a parameter or held on the engine, never in package variables.

Scenario execution:

- CEL expressions, shape names, the `@runs` tag and step arguments are checked before the first step, so these defects fail before the system under test runs.
- A step's docstring or table must match what its definition takes. A surplus argument is an error because godog would silently drop it. A missing argument or one of the wrong kind is also an error, though the step would fail without this check. When several steps match, this check defers to `ambiguous-step`.
- An assertion step fails if no earlier step in the scenario has driven the target. This check comes before the `@runs` one below.
- Single-run assertion steps are rejected when `@runs(N)` has N above 1. The rejection happens when the step executes, after the N runs have been driven. A single run that fails also fails its `When` step.
- Steps dedicated to absence, upper bounds, exact counts or aggregates must use `checkSensitive` or pass `sensitive = true`, because a late span could falsify a pass. Custom comparators and contributed phrases always do. `the run satisfies` and `the run matches shape` are not marked sensitive, whatever they assert.
- Use the captured scenario context, never a new background context.
- The sends of a scenario are one HTTP chain: one `engine.Session`, begun by the first send. Each response replaces the evidence, without a trace. The first assertion that needs the trace fetches it through `ensureTrace`, once, and a send after that fails. Rows marked `outputOnly` go through `checkOutput` and never fetch it; `the run satisfies` asks the cel comparator whether its expression reads the trace.
- A send fails on a non-2xx response, on an unknown or malformed `{{name}}`, under `@runs(N)` with N above 1, and after an existing drive step. Once a chain has begun, a target step and an existing drive step fail. Errors number the call: `call #2: GET <url> returned 404, expected 2xx`.
- `I save` keeps a value of the latest response in the scenario's `world`. `substitute` puts it into the path, the header values and the body of a later request, escaped for the place it lands in. It never scans a value again, and nothing else, a poll condition included, is scanned at all. Errors never contain a header value.
- `I poll` is one call of the chain with several untraced requests. It ends at the first response that meets its condition, and never applies the status rule. It takes the time from `now` and `sleep` of the `world`, but every attempt also has a real deadline. Its time ends after `within`, or earlier with the session's run budget; a scenario that is cancelled gives another error. Scripts match the timeout message, so its format is fixed.
- `ChainFindings` finds chain mistakes from the feature text and the configured targets. `SuiteCheck` reports them all; a run fails the scenario on the first one, before its first step. The handlers still refuse the same mistakes, with their own messages. What a step does comes from its `stepDefs` row, and a contributed phrase counts as reading the trace.
- Request-body steps are rejected for configured targets whose adapter is not `http`.
- With a judge limit set, exceeding it or recording usage that cannot be priced calls `abort`. In `mentat.Run` that cancels scenarios in flight as well as later ones. The verdict of the scenario that tripped it is unchanged.
- A comparator that parses an expectation to nil without an error fails the step.

Static checks:

- A step matching no pattern is `unbound-step`; one matching several is `ambiguous-step`. The runner must use godog's `Strict` to agree on ambiguity.
- `no-run` reports the first assertion in a scenario that no drive step precedes, matching the runner. Background steps count. It is not reported when an earlier step is unbound or ambiguous, since that step may be the intended `When` and already has a finding.
- No feature files, an unreadable path and a parse failure are findings, not a clean result. A named file without the `.feature` suffix is skipped, with no finding as long as another feature file is found.
- The other classes are `step-argument`, `unknown-target`, `bad-cel`, `unknown-shape`, `bad-runs-tag`, `no-features`, `path`, `read`, `parse`, `pattern-overlap` and `pattern-undecidable`.
- `Intersects` verifies every positive answer against both patterns. It returns an error for patterns whose outer structure is not anchored as above, word boundaries, multi-line anchors, or a search over its state limit. An error never means "no overlap".
- Overlap findings cover only pairs with a contributed pattern. Built-in pairs are checked by a test. Pairs or patterns that could not be decided are reported as `pattern-undecidable`. All pairs share one search budget; when it runs out, one summary finding covers the pairs left unchecked.

## Side Effects

- Steps drive the system under test and may call the judge, both through the engine.
- Reads request-body fixtures, resolved from the feature file's directory when relative. Static checks read feature files and walk directories.
- Appends one result to the collector for each scenario that has steps (godog runs no hooks for an empty one), adds to the budget, and may call `abort`.
- Keeps no mutable package-level state.

## Verification

- Run: `go test ./internal/steps/...`
- After editing `stepDefs`, run `go generate ./...` to refresh `docs/steps.md`, then `go test ./...`.
- The end-to-end output goldens are behind the `e2e` build tag, so also run `go test -tags e2e ./e2e/...` after changing registration. It needs the local Tempo stack (`task harness-up`).
