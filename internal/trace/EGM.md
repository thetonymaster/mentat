# trace

## Overview
The in-memory trace model that stores produce and comparators read, plus the canonical status and kind vocabulary. Its only internal dependency is [`internal/genai`](../genai/EGM.md). All declarations are in [`trace.go`](trace.go).

## Interface
- `Trace`: `RunID`, `Roots`, `Spans`, `TraceIDs`
  - `ByOp(op)`: spans whose `gen_ai.operation.name` equals `op`, ordered by start time
  - `Envelope()`: latest end minus earliest start across all spans
- `Span`: `ID`, `ParentID`, `Name`, `Kind`, `Status`, `Start`, `End`, `Attrs`
  - `Attr(k)`, `AttrInt(k)`, `AttrFloat(k)`
- `NormalizeStatus(raw)`, `NormalizeKind(raw)`
- Status constants: `StatusUnset`, `StatusOk`, `StatusError`
- Kind constants: `KindInternal`, `KindServer`, `KindClient`, `KindProducer`, `KindConsumer`, `KindUnspecified`

## Invariants
- **A `Trace` is a forest.** One run can have several roots; never assume `Roots` has length 1.
- **Vocabulary is closed.** Decoders of external data must pass status and kind through the `Normalize*` functions. `InMemStore.DecodePayload` does not; it keeps the values of the trace it was given. Empty input maps to `StatusUnset` or `KindUnspecified`; an unknown spelling is an error.
- **`ByOp` order is stable.** Spans with equal start times keep their order in `Spans`, which matters for fixtures that have no timestamps.
- **`TraceIDs` is excluded from JSON** (`json:"-"`). `InMemStore` serializes a `Trace` as its payload, so serializing this field would change the bytes the stability poll hashes.
- `Attr` returns `""` for both a missing key and an empty value; read `Attrs` directly to tell them apart. `AttrInt` and `AttrFloat` return `false` for both a missing key and an unparsable value, so check the bool.
- `Envelope` returns 0 for a trace with no spans.

## Side Effects
None.

## Verification
- Run: `go test ./internal/trace/...`
