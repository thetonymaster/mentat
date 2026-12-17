# store

## Overview
The built-in `core.TraceStore` implementations: `Tempo` for live traces, `FileStore` for replaying saved fixtures, and `InMemStore` for tests. `Tempo` is in [`tempo.go`](tempo.go); the other two and the fixture parser are in [`filestore.go`](filestore.go).

## Interface
- `NewTempo(endpoint string, hc *http.Client, searchLimit int) *Tempo`
- `NewFileStore(dir string) (*FileStore, error)`
- `NewInMemStore(byRunID map[string]*trace.Trace) *InMemStore`
- `LoadFixture(data []byte) (*trace.Trace, error)`
- Each store has `Query`, `FetchPayload`, `DecodePayload`, `Caps`, and `GetByID`, which is not part of `core.TraceStore`

| | `Tempo` | `FileStore` | `InMemStore` |
| --- | --- | --- | --- |
| Run id not found in `Query` | empty result | error | empty result |
| Queryable tags | any | `test.run.id` only | `test.run.id` only |
| `Caps().StructuralQuery` | true | false | false |

## Invariants
- **`DecodePayload` decodes the bytes it is given.** It never fetches.
- **Status and kind are normalised** through [`internal/trace`](../trace/EGM.md) by `Tempo` and `LoadFixture`; an unknown value is an error.

**Tempo**
- An invalid span timestamp is an error, and so is any HTTP response other than 200.
- A search returning exactly `searchLimit` traces is an error, because the page may be truncated. The limit defaults to 100 when not positive.
- Resource attributes are merged onto each span; span attributes win.
- A span whose parent is not in the same trace payload becomes a root.
- Attribute types other than string, int, double and bool decode to an empty string without an error.
- `Query` puts the tag and value into TraceQL without escaping. Values must already be safe; ids from `correlate.Inject` are, ids typed by a user are not checked.

**Fixtures and `FileStore`**
- Every span needs `parentIndex`, and `-1` is the only root marker. Out-of-range, self-referencing and cyclic parents are errors.
- `LoadFixture` gives each span the synthetic `ID` `fixture-span-<index>` and sets `ParentID` to the parent's `ID`, empty on a root. These ids are unique within a fixture but not across fixtures. Timestamps stay empty.
- `NewFileStore` reads every `*.json` file in the directory (not subdirectories) and fails if any is invalid or has no `runScenario`. Later file changes are not seen.
- Two fixtures with the same `runScenario` fail only when that id is looked up.
- It suits replay of a known id, not live runs, whose freshly generated ids match no fixture.

**InMemStore**
- Spans need unique, non-empty ids. `DecodePayload` reconnects `Roots` to `Spans` by id, so a root whose id another span shares can decode as the wrong span with no error. Traces from `LoadFixture` meet this requirement.

## Side Effects
- `Tempo` sends HTTP GET requests to `/api/search` and `/api/traces/{id}`. The default client has a 30-second timeout.
- `NewFileStore` reads the fixture directory once, at construction.
- `InMemStore` has none. It keeps the caller's map and does not copy it.

## Verification
- Run: `go test ./internal/store/...`
