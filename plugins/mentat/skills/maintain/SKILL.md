---
name: maintain
description: >-
  Maintain a Mentat behaviour suite. Use when a Mentat scenario is red or flaky, when a
  trace is not found, or when upgrading the Mentat version.
---

# Maintain a Mentat suite

## A scenario is red

Decide who is wrong before changing anything: the SUT, the scenario, or the plumbing.

1. **Read the failure.** Quote the exact reason to the user. Its kind sets the path:

   | The reason says | Look at |
   | --- | --- |
   | `no trace for run` | Plumbing. Work through the checklist in the message, then rerun with `-vv` to see the environment Mentat injected |
   | the trace is unstable, or a ledger or span count does not close | Completeness. Spans arrive late or are missing: check that the SUT flushes, then the target's `completeness` and `poll.timeout` |
   | no span carries a `gen_ai.*` attribute | Instrumentation was lost or renamed |
   | expected X, got Y | Behaviour. Go to step 2 |

2. **Look at the run**, not the code. The report has the run id:

   ```bash
   mentatctl agent trace <run-id>          # span tree: names, tokens, tool names
   mentatctl agent tools <run-id>          # every tool call, in order
   mentatctl service services <run-id>     # each service once, by first appearance
   mentatctl agent diff <good-id> <bad-id> # tool order of two runs; `service diff` for services
   ```

   Other span attributes, statuses and timings are only in the trace backend: search it
   for the run with `{ .test.run.id = "<run-id>" }`.

3. **Fix the side that is wrong.** If the SUT regressed, fix the SUT and leave the
   scenario alone. If the behaviour changed on purpose, change the expectation and say so.
   Loosening an assertion only to get green removes the test: ask the user first.

4. Done when the scenario passes and still fails when the original defect is put back.

To re-judge a changed scenario without driving the SUT again, replay a stored run:
`mentatctl agent replay --feature <file> <run-id>`. Chain scenarios cannot be replayed.

## A scenario is flaky

Repeat `mentat run` on the unchanged scenario enough times to know its failure rate. This
works for every scenario.

When the failing assertion can be written in CEL over the run records (`mentat steps` lists
their fields; spans are not among them), one run can measure the rate instead: copy the
scenario, tag the copy `@runs(N)`, and use only `the runs satisfy` in it. With N above 1
every single-run step is an error, and HTTP chains refuse to run.

Then compare a good run with a bad one, using what the failing step judges: the answer,
body and status for result and response steps, the trace for the rest.

- **A trace step changes verdict because spans are missing that the SUT did emit:** the
  evidence was incomplete. Fix completeness, not the assertion.
- **The output or the behaviour differs:** the SUT varies. If every variant is
  acceptable, assert the property they share. If only a rate is acceptable, assert the
  rate.

Retrying until green hides both causes.

## Upgrade Mentat

Mentat is v0: minor versions may break. The binaries and the Go module are the same
version, so move them together.

1. Note the current version: `go list -m github.com/thetonymaster/mentat` for the module,
   `go version -m "$(command -v mentat)"` for the binary.
2. Read every
   [changelog](https://github.com/thetonymaster/mentat/blob/main/CHANGELOG.md) section
   between the two versions, and list each breaking change and `Migration:` note that
   touches this project.
3. Upgrade, apply that list, then run `mentat validate` (or the project's
   `mentat.Validate` test) before the full suite: it finds renamed steps and config
   errors in seconds.
4. Done when the suite is as green as before the upgrade. A scenario that turned red may
   be a check that got stricter, so go through "A scenario is red" before editing it.
