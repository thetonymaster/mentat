# core

## Overview
The shared contract vocabulary: the seam interfaces (driver, store, correlator, comparators, matcher, judge) and the plain data passed between them. It imports only [`internal/trace`](../trace/EGM.md) from this module, so every other layer can depend on it. All declarations are in [`core.go`](core.go).

## Interface

**Seams**
- `Driver`: `Run(ctx, RunSpec) (RunResult, error)`
- `TraceStore`: `FetchPayload`, `DecodePayload`, `Query`, `Caps`
- `Correlator`: `Inject`, `Resolve` (live), `ResolveComplete` (saved runs)
- `Comparator`: `Name`, `Compare` over one `Evidence`
- `AggregateComparator`: `Name`, `Aggregate` over `[]Evidence`
- `Matcher`: `Name`, `Match`; one strategy inside the result comparator
- `Judge`: `Judge(ctx, JudgeRequest) (JudgeVerdict, error)`

**Optional comparator seams**, found by type assertion and never registered
- `ExpectationParser`: docstring text to `Expectation`
- `PhraseContributor`: the `ContributedPhrase` values that invoke the comparator. Each `Pattern` must start with `^` and end with an unescaped `$`; `Group`, `Summary` and `Example` must not be blank.
- `CaptureParser`: a phrase's regex captures to `Expectation`. Phrases need it, except those with a docstring and no captures, which need `ExpectationParser`.

[steps](../steps/EGM.md) enforces these rules. It also refuses a parser that returns a nil `Expectation` with no error.

**Data**
- Run input and output: `RunSpec`, `HTTPSpec`, `RunResult`, `Output`
- Evidence and verdicts: `Evidence`, `Expectation` (alias of `any`), `Verdict`, `AggregateDetail`
- Failure kinds: `FailureKindDriver`, `FailureKindResolve`
- Store and resolution: `TraceQuery`, `TraceRef`, `StoreCaps`, `ResolveRequest`, `CompletenessContract`
- Cost and judging: `Pricing`, `ModelRate`, `JudgeUsage`, `JudgeRequest`, `JudgeVerdict`
- Answer extraction: `ExtractPolicy`, `ExtractAnswer`, `ExtractWhole`, `ExtractMarker`, `ExtractPattern`

**Subdirectories**
- [mocks](mocks/EGM.md): generated gomock mocks for the interfaces above

## Invariants
- **Comparators see `Evidence` only.** Neither `Comparator` nor `AggregateComparator` receives a `TraceStore`, `Driver` or `CompletenessContract`. `Judge` receives strings only, not `Evidence`.
- **Failed evidence carries no `Trace`.** When `Evidence.Failed` is true, check it before reading `Trace`. A `resolve` failure keeps the real driver `Output`; a `driver` failure has a zero `Output`.
- **Payload split.** `DecodePayload` must decode the bytes it is given and must not fetch. A store that cannot produce a payload returns an error, never `(nil, nil)`.
- **Live code must not call `ResolveComplete`.** It skips all stability and completeness checks and is for saved runs only.
- **Extraction never guesses.** `ExtractAnswer` returns an error for a missing marker, an unmatched pattern or an unknown mode. Only whole mode (also the empty mode) cannot fail. Marker mode uses the last occurrence; pattern mode returns the first capture group untrimmed.
- **`ContributedPhrase` holds only value types.** The engine copies it shallowly, so a reference-typed field would let callers alias engine state. `TestPhraseSnapshotStructsHoldOnlyValueTypes` in `internal/engine` guards this.
- **Judge usage is never fabricated.** `Verdict.Judge` is nil when no judge call was made. `JudgeUsage.CostUsd` stays 0 until it is priced in the report layer.
- `RunResult.PrimaryTraceID` is reserved: nothing in the module sets or reads it.
- Changing an interface here requires regenerating the mocks with `go generate ./internal/core`.

## Side Effects
None.

## Verification
- Run: `go test ./internal/core/...`
