# mocks

## Overview
Generated uber gomock mocks for the interfaces declared in [`core.go`](../core.go). Used only by tests. `mock_core.go` is MockGen output: never edit it by hand.

## Interface
One mock type, one `...MockRecorder` type and one constructor taking a `*gomock.Controller` for each interface in `core`:

- `MockComparator` / `NewMockComparator`
- `MockAggregateComparator` / `NewMockAggregateComparator`
- `MockExpectationParser` / `NewMockExpectationParser`
- `MockPhraseContributor` / `NewMockPhraseContributor`
- `MockCaptureParser` / `NewMockCaptureParser`
- `MockDriver` / `NewMockDriver`
- `MockTraceStore` / `NewMockTraceStore`
- `MockCorrelator` / `NewMockCorrelator`
- `MockMatcher` / `NewMockMatcher`
- `MockJudge` / `NewMockJudge`

There is no `MockReporter`: `Reporter` is declared in [`internal/result`](../../result/EGM.md), which has no `go:generate mockgen` directive.

## Invariants
- The file must match `core.go`. After any interface change there, run `go generate ./internal/core` (requires `mockgen` on `PATH`) and commit the result.
- The optional comparator seams (`ExpectationParser`, `PhraseContributor`, `CaptureParser`) are separate mocks. `MockComparator` does not implement them, so a test needing a comparator with an optional seam must combine types or write a stub.

## Side Effects
None.

## Verification
- The package has no tests. Check that it compiles with `go build ./internal/core/mocks`.
