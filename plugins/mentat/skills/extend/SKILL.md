---
name: extend
description: >-
  Extend Mentat from your own Go module: a custom comparator, Gherkin phrase, driver,
  trace store or judge. Use when no built-in step can express an assertion, or when the
  system under test, trace backend or judge model is not supported.
---

# Extend Mentat

Extensions live in the user's Go module and register at the `mentat.Run` call through the
public `github.com/thetonymaster/mentat` package. A compiled `mentat` binary cannot see
them, so the suite runs from a Go test.

## 1. Pick the seam

| Need | Seam |
| --- | --- |
| Judge something new about a run | comparator |
| Say that judgement as a sentence | comparator plus phrases |
| Drive something other than a process or HTTP | driver |
| Read traces from something other than Tempo or saved files | store |
| Grade meaning with another model | judge |

First check that `mentat steps` really has no answer: `the run satisfies` takes CEL over
status, body, tokens, cost, latency, tools and services. A step costs nothing to maintain.

## 2. Read the contract for the version in use

The guides ship inside the module, so they match the version the project builds against:

```bash
go list -m -f '{{.Dir}}' github.com/thetonymaster/mentat
```

In that directory read `docs/extending/<seam>.md`, where `<seam>` is `comparator`,
`phrases`, `driver`, `store` or `judge`. For a comparator read `evidence.md` too. A
complete driver and store is in
[`examples/kafkaecho`](https://github.com/thetonymaster/mentat/tree/main/examples/kafkaecho),
which is a separate module and so is not in that directory.

If the project does not require the module yet, add it with
`go get github.com/thetonymaster/mentat@latest`. It is v0 and may break between minor
versions, so keep the version pinned.

## 3. Build it test-first

The rules every seam shares:

- **Fail loudly.** When it cannot do its job, return a wrapped error naming the value. A
  `Verdict{Pass: false}` means the run misbehaved; an error means the check could not run.
- **A comparator reads `Evidence` only**, with no I/O. Handle `ev.Failed` and a nil
  `ev.Trace`, and expect several roots.
- **A driver carries the run id** into the SUT's trace as `test.run.id`.
- **Import only the root package.** Go refuses `mentat/internal/...` from outside.

Unit-test a comparator on hand-built `mentat.Evidence`: one passing case, one failing case
that checks the reason text, a malformed expectation, and a failed run.

## 4. Wire it into the suite

Keep one option list and pass it to both calls, so what is validated is what runs:

```go
opts := []mentat.Option{
	mentat.WithFeatures("features/"),
	mentat.WithComparator("revenue-shape", newRevenueShape),
}
findings, err := mentat.Validate(ctx, cfg, opts...)
// fail the test on err, or on any finding
res, err := mentat.Run(ctx, cfg, opts...)
// fail the test on err, or when res.ExitCode() != 0
```

Done when a feature file that uses the extension passes, the same feature with a wrong
expectation fails for the stated reason, and `go vet ./...` is clean.
