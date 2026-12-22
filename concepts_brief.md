# Chained HTTP requests in a Mentat scenario

* **Author:** Antonio Cabrera
* **Date:** 2026-12-21
* **Status:** brainstorm, after the first Goldfish review (six reviewers)

## Overview

Today a Mentat HTTP target sends one request per drive step. The method, URL and
headers come from `mentat.yaml`, and only the body changes from one scenario to
the next. That is enough for eventflow, where every case is "POST /orders with
different values". It is not enough for a real system (outside this repo) whose
normal and edge cases need different paths, verbs, query strings and headers, and
need several calls in a row, such as "create something, read its id, then fetch
it".

The proposal is to let one scenario:

1. send requests with their own method, path, query string, headers and body, on
   top of a base URL taken from the target;
2. capture values from a response (a JSON field, the status, a header) into
   variables that live for the rest of the scenario;
3. use those variables in later requests;
4. repeat a request until its response meets a condition, for endpoints that
   finish their work in the background, with a timeout that fails the scenario.

All calls in one scenario share one `test.run.id`. Trace assertions judge the
merged trace forest of the whole chain, fetched once, after the last call.

## Analysis

### The real change is in the engine, not the HTTP driver

This is the main finding, and every reviewer reached it on their own.
`engine.driveOnce` makes a new run id (`internal/engine/engine.go:397`), sends the
request, and fetches the trace right away (`engine.go:442`) on every drive step.
The step layer then overwrites the evidence of the previous step
(`internal/steps/steps.go:254-259`). Chaining drive steps as they are now gives N
run ids and N trace fetches. With ledger completeness each fetch waits up to the
60 s poll timeout. A call to an untraced endpoint (eventflow's
`GET /orders/{id}`) fails with "no trace for run" once that timeout runs out.

The engine needs a **run session** with three steps: start it once (assign the
run id), send as many calls as needed (the `Driver.Run` interface stays as it is,
so custom drivers keep working), and fetch the trace once. Ledger and settle
waits start when the last call returns.

### Gherkin cannot say "this is the last call"

godog runs steps one at a time and cannot look ahead. The rule that fits is
**fetch the trace lazily**: the first step that reads the trace fetches it and
keeps the result, and any drive step after that is a hard error that names the
line. Steps that only check the response (status, `json-contains`) can run between
calls without fetching anything. This also means a chain of untraced endpoints is
allowed as long as no step reads the trace. The same check can run before the
scenario starts, next to the existing pre-checks.

### Existing scenarios must keep their meaning

Today a scenario with two drive steps runs two separate runs, and the second
silently replaces the first. If every drive step joined a chain by default, some
existing scenarios would start judging a merged forest, and their exact-count
assertions could flip with no error. Chaining must be **opt-in**, used only by the
new request steps. Mixing the old body steps with the new ones in one scenario is
an error. The old steps stay exactly as they are (stdout goldens,
`tracelab/eventflow/features/orders.feature`).

### "The response" needs one rule

`core.Evidence` holds one response. After several calls, response checks judge
**the latest finished call**, and a poll counts as one call whose response is the
attempt that met the condition. A failed status in the middle of a chain is an
error unless that step says which status it expects, so a 500 at call 2 cannot be
hidden by a 200 at call 3. Earlier responses are reachable only through captured
variables. No `Evidence.Calls` list is added, because that would change the
public surface and no comparator needs it.

The HTTP driver drops response headers today (`internal/driver/http.go:83-87`).
Capturing `Location` or a token header means adding headers to `core.Output`,
which is a public surface change (golden test, stability process). It could be
left out of the first version.

### Polling can corrupt the trace being judged

Every request carries the run id in baggage. If the status endpoint is traced, the
number of poll spans depends on timing, which breaks `exactly N spans`, service
order, `no span has status ERROR` (an early 404) and total latency. eventflow does
not show this, because its GET is untraced. The proposed default: poll requests
send **no run-id baggage**, since polling is observation, not behaviour. A poll
meeting its condition also says nothing about whether the trace is complete; the
ledger wait still applies afterwards.

The poll step needs an explicit timeout (`within 30s`), an optional interval with a
lower limit, and a cap on attempts, because it hits a real system. The name `poll`
is already taken in `mentat.yaml` (the Tempo stability poll), so any defaults need
another key. The condition should reuse what Mentat already has, either the
existing matchers or a CEL expression over `status` and `body`, instead of adding
a new language. It should accept "one of" several states, so a poll for `shipped`
on an order that ends `rejected` fails at once instead of waiting out the timeout.
When it times out, the error must list the attempts and the values seen
(`pending ×12, reserved ×3`) and the last response, so "slow" can be told apart
from "stuck in the wrong state".

### Variables need one syntax and loud failures

`<x>` is already Scenario Outline syntax, `${x}` clashes with JSON, YAML
environment expansion and shell, and `$.x` is JSONPath. Pick one token, such as
`{{name}}`, with one escape. Outline placeholders are filled first. In the first
version, variables are substituted only in the request (path, query, header
values, body), never in assertion text.

Each of these is a hard error: a variable used before any step captures it
(checked before the scenario runs); a JSON path with no match or several matches;
`null`; a body that is not JSON; a missing header. Values are escaped for the slot
they go into, so an id containing `/` or `?` cannot change the URL. The JSON path
dialect is a lasting choice: `gjson` is already an indirect dependency
(`go.mod:42`) but its syntax is not standard JSONPath, and CEL is a third option.
Variables live in the step layer; the driver only ever receives a finished
request.

### Config and backward compatibility

`http.url` is a full endpoint today (`http://localhost:8090/orders`), and the
driver sends it as is. Treating it as a base URL would break joins (for example
`/orders/orders/{id}`), and the golden test would not notice because YAML meaning
is not covered by it. Add a separate `http.base_url`, which cannot be set together
with `url`, and makes `method` optional. Targets with `url` keep their exact
current behaviour and work only with the old steps. `tracelab/eventflow/verify.sh`
rewrites that exact URL string and has to change with it.

Header precedence: target headers first, then request headers, then Mentat's
correlation headers. A step that tries to set `baggage` or `X-Scenario` is an error
instead of being silently replaced.

### Features that do not combine with chains in the first version

- **`@runs(N>1)`**: each repeat would need its own chain and its own variables.
  Sharing one variable map would feed one sample's id into another sample's
  request. First version: a chain step under `@runs(N>1)` is an error before the
  scenario runs.
- **Replaying a saved run**: a pinned run has no responses to capture from.
  First version: a chain step under replay is a named error.
- **Budgets**: one chain deadline covers every call. Each poll timeout must fit
  inside it, and a poll timeout gets its own failure kind, so it is not reported
  as a generic "run timeout".

### Debugging a failed chain

Every chain error names the call (`call #2, line 14: GET /orders/abc123`) and the
variables in scope, with secrets masked. A per-call log (method, final URL,
status, duration, shortened bodies) goes into the report. `total latency is
under` changes meaning over a chain, because it now includes the client's own
waiting and poll sleeps; the step text has to say which latency it measures.
`Authorization`, `Cookie`, captured tokens and tokens in query strings are masked
in logs and error messages by default.

### Scope risk (contrarian view)

This adds a small REST test tool, like Hurl or Karate, inside a trace framework.
Each predictable follow-up (OAuth, cookies, multipart, redirects, capture
transforms) is something Mentat would maintain for good. A path with **no core
change** exists: a custom driver registered with `mentat.WithDriver` (or a shell
target running Hurl or curl) runs the whole chain inside one `Run`, which already
gives one run id and one trace fetch. It needs one small change:
`requireBodyAdapter` accepts only the `http` adapter (`steps.go:239-244`). Trying
this against the real system first would answer the open questions below before
the core design is fixed.

## Goals vs. Non-Goals

* **In-Scope Goals:**
  * Per-request method, path, query and headers on a `base_url` target.
  * One run id per scenario, with one trace fetch the first time a step reads the
    trace.
  * Capturing a value from the response status and JSON body into a variable, and
    using it in later requests.
  * Repeating a request until a condition holds, with an explicit timeout and a
    clear timeout error.
  * An eventflow chain scenario (POST, then poll the GET until the order is
    `shipped`, then assert on the trace), with tests showing Mentat fails under
    the `late_ship_unpaid` and `oversell` bugs. (`slow_notify` was proposed
    first, but it only delays the notification, after the status is already
    `shipped`.)
* **Out-of-Scope Non-Goals:**
  * Auth flows, cookie jar, multipart, retries, redirects, TLS settings.
  * Capture transforms, nested or conditional chains, a new expression language.
  * Variables shared across scenarios.
  * Chains under `@runs(N>1)` and replay of chained runs (both are errors for now).
  * Chaining for shell and gRPC targets (keep it possible, don't build it).
  * Telling which call produced which part of the trace (the whole forest is
    judged).

## Key Decisions & Staging for Next Steps

**Proposed decisions (to confirm in `/egm-draft`):**

1. Chaining is opt-in, through new steps only. Mixing old and new steps is an
   error.
2. The trace is fetched once, lazily; a drive step after that is an error.
3. New `http.base_url`, which cannot be combined with `url`.
4. Variable token `{{name}}`. Still open: gjson, standard JSONPath or CEL for
   paths.
5. Poll requests carry no run-id baggage. The poll timeout is required.

**Questions for Q:**

1. How does the real system authenticate: a fixed header, or a token captured from
   a login call? This decides whether header capture is in the first slice.
2. Are its status or polling endpoints traced? This decides how serious the
   polling problem is.
3. Is judging the whole forest, with no per-call attribution, acceptable?
4. Is "chains are an error under `@runs(N>1)` and replay" acceptable for the first
   version?
5. ~~Try the custom-driver route against the real system before the core work?~~
   Decided 2026-12-21: no. Go straight to the core design. Slice 0 drops out, and
   questions 1 and 2 stay open as assumptions for the draft to resolve.

**Suggested slices, each one usable on its own:**

0. (Optional) Custom-driver trial, a guard against two drive steps in one
   scenario, and opening `requireBodyAdapter` to other adapters.
1. Per-request method, path, query and headers with one call per scenario, plus
   `base_url`, the new step rows, docs and goldens.
2. The engine run session: one id, many calls, one lazy fetch, plus the `@runs`
   and replay guards. Includes a test that passes on the first call's trace but
   fails on the merged one.
3. Capture and substitution.
4. Poll-until.
5. The eventflow chain e2e test and a retrospective in `docs/feature-history.md`.
