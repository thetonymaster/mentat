# Chained HTTP requests in a Mentat scenario

*   **Author:** Antonio Cabrera ("Q" in this document)
*   **Status:** Implemented 2026-12-30 (tickets #66 to #73), from revision 2. See
    [Deviations](#deviations).
*   **Date:** 2026-12-21
*   **Review:** [review/consolidated_review_report.md](./review/consolidated_review_report.md).
    Action items are cited as C1–C26.

--------------------------------------------------------------------------------

## Overview

Mentat drives a system under test, fetches its OpenTelemetry trace from Tempo by
the `test.run.id` tag, and judges how the system behaved. For HTTP targets, a
scenario can send exactly one request today. Its method, URL and headers are
fixed per target in `mentat.yaml`, and only the body changes between scenarios.

This design lets one scenario send a sequence of HTTP requests, called a
**chain**:

*   Each request sets its own method, path (with an optional query string),
    headers and body.
*   Values read from one response can be used in later requests.
*   A request can be repeated until its response meets a condition. This is a
    **poll**.

The whole chain is one run with one `test.run.id`. Mentat judges the merged trace
of every traced call in it. Poll attempts are deliberately untraced (§7).

## The Problem

A real system (outside this repository) has normal and edge cases that Mentat
cannot express in a feature file today. Workarounds exist, such as a custom
driver or a Hurl script (Alternatives A and C). Both move the cases out of the
feature file. Three things are missing:

1.  **The request shape cannot vary per scenario.** Cases that differ by verb,
    path, path id, query parameter or header need one target per variant in
    `mentat.yaml`. Values known only at run time, such as an id the system just
    created, cannot be expressed at all.
2.  **A scenario cannot use a value from a previous response.** "Create a
    resource, read its id, then fetch, change or delete it" cannot be written.
    In eventflow, `GET /orders/{id}` exists but cannot be tested, because the id
    exists only in the `POST /orders` response.
3.  **Async results cannot be waited for.** The real system has both synchronous
    chains and asynchronous ones, where a later request must wait until
    background work finishes. A fixed sleep is either flaky or slow. Mentat's
    ledger completeness mode (`specs/016-message-ledger/`) exists so that a time
    window never decides a pass, and a chain should keep that property.

The obvious fix, letting the HTTP driver send more requests, does not work on its
own:

*   Each drive step creates a new run id, sends one request and fetches that
    run's trace before the next step runs (`internal/engine/engine.go:397`,
    `:442`).
*   The step layer then replaces the previous evidence
    (`internal/steps/steps.go:254-259`).

A chain built from repeated drive steps would therefore be N unrelated runs. Each
would wait for its own trace, and a call to an untraced endpoint would fail with
"no trace for run". So the change must cover how the engine runs a scenario, not
only how a request is sent.

## Goals

*   **G1. Request shape per step.** A step on an HTTP target sets method, path
    (with an optional query string), headers and body, on top of a base URL that
    the target defines.
*   **G2. One run per scenario.** Every traced call made by the new steps in a
    scenario carries the same `test.run.id`. The trace is fetched at most once
    per scenario, and that fetch covers every traced call.
*   **G3. Capture and reuse.** A step saves a value from the latest response
    under a name. Later requests in the same scenario can use that name in their
    path, query string, header values or body.
*   **G4. Wait for async work.** A step repeats a request until its response
    meets a condition. The step needs an explicit timeout. Running out of time
    fails the scenario with an error that says what was observed.
*   **G5. Existing behaviour is unchanged.** Every existing step, target and
    feature file behaves as before, and these outputs do not change:
    *   the stdout goldens;
    *   the results of eventflow's `orders.feature` and `verify.sh`.

    The one intended change outside the new feature is an added field on the
    public `HTTP` config type, which is recorded in the public surface golden
    (§1, C1).
*   **G6. Failures are loud and specific.** Each of the following is a hard error
    that names the step and the value involved:
    *   a variable used before a capture defines it;
    *   a capture that hits a missing key, or whose result is null, a list or a
        map;
    *   a non-2xx status that the scenario did not declare;
    *   a poll timeout;
    *   a step that tries to set Mentat's correlation headers;
    *   a drive step after the trace has been fetched.

    Rule violations found before the run carry a line number when reported by
    `mentat validate` (C5).
*   **G7. Proof that Mentat fails on bad behaviour.** Two kinds of proof:
    *   **Hermetic L3 tests** (L3 means meta-tests that drive a bad scenario and
        assert that Mentat fails) show each new guard failing when it should.
        They run in `task ci`.
    *   **Live eventflow chain scenarios** in `verify.sh` pass on the healthy app
        and fail under its deliberate bugs, for causal reasons, not because a
        timeout ran out (C19).

## Non-Goals

*   **Implicit chaining of existing steps.** Only the new steps form a chain. The
    existing drive steps keep one run per step. Mixing them with chain steps in
    one scenario is an error.
*   **Chains under `@runs(N>1)`, replay of a pinned run, or targets in `strict`
    completeness mode.** All three are errors in this version (C11).
*   **Chaining for agent, shell or gRPC targets.** The design must not rule this
    out, but it is not built here.
*   **Auth flows**, such as OAuth, token refresh or a cookie jar. A fixed token
    still works through target headers.
*   **Capturing response headers.** This needs a field on `core.Output`, which is
    a public surface change (Q1, Future Improvements).
*   **Multipart bodies, bodies that are not JSON and contain substituted values,
    TLS settings, and automatic retries** other than the poll step.
*   **Redirect control.** Redirects are followed as they are for today's
    targets (C21).
*   **Changing captured values** (string functions, arithmetic), and **chains
    with branches or loops**.
*   **Variables shared across scenarios.** Each scenario starts with no
    variables.
*   **Telling which call produced which spans.** Trace assertions judge the whole
    merged forest.
*   **Masking secrets in URLs, bodies or captured values** (C14). Secrets must not
    be put there in v1.
*   **A new expression language.** Captures and poll conditions use CEL, which
    Mentat already uses.

## Decisions

*   **D1 (was Q3). Captures use CEL**, through a value mode of the existing cel
    comparator (§6). The reasons: one language, the same variables and the same
    errors as `the run satisfies`. Alternative F records the dialects that were
    rejected.
*   **D2 (was Q4). Poll conditions are CEL boolean expressions**, evaluated
    through the existing cel comparator (§7).
*   **D3 (was Q5). `total latency is under` keeps its meaning** (§9).
*   **D4 (was Q6). The e2e lane does not depend on eventflow** (C2):
    *   L3 tests are hermetic and run in `task ci`;
    *   the live proof stays in `tracelab/eventflow/verify.sh`;
    *   no file is added under `e2e/`.
*   **D5. Chaining is opt-in** (Alternative B). Q decided this on 2026-12-21.
*   **D6. The chain is built in the core, not in a custom driver** (Alternative
    A). Q decided this on 2026-12-21.

## Deviations

What was built differs from the text of this document as follows. The reasons and the
smaller choices are in [research.md](./research.md), under each ticket.

*   **Engine (#67, #68).**
    *   `BeginSession` also takes a context, which `Correlator.Inject` needs.
    *   `http.base_url` with an empty fragment (`http://h#`) is rejected too.
    *   A chain step cannot set `Host`, `Content-Length`, `Transfer-Encoding`, `Trailer`,
        `Connection` or `Upgrade`. The HTTP client drops the first four, and can quote the
        value of the other two in an error.
    *   The engine itself refuses an existing drive step on a `base_url` target.
    *   A password in a target's URL is hidden in errors and in the log. A path that does not
        parse, such as `/a%zz`, is refused before the request.
*   **Setup steps (#68).**
    *   `the next response has status NNN` refuses every status below 100, not only 000.
    *   The existing findings `unbound-step`, `ambiguous-step` and `step-argument`, and the
        report, also hide header values. godog's console output does not: it prints each
        step as written.
    *   Only a header step written as defined shows its name. Any other step text that
        contains both `request` and `header`, or words up to two letters away from them, is
        replaced by
        `<redacted: a step about a request header>`, because a mistyped step can hold the
        value anywhere. This also hides some steps that hold no secret.
*   **Lazy fetch (#69).** `chainCEL` returns a struct that embeds `ChainCEL`, because of
    the `ireturn` linter. `the run satisfies` asks `NeedsTrace` only inside a chain.
*   **Pre-check (#70).**
    *   `legacy-step-on-base-url` covers every existing drive step. In a chain scenario such
        a step is `chain-mixed-steps` only.
    *   `drive-after-trace` needs a request before the assertion.
    *   No finding class covers a path without a leading `/`, a declared status below 100, or
        poll durations out of range: §5 defines none. `mentat validate` passes them, and only
        a run finds them. This also settles the scope of #70.
    *   A chain finding replaces the `no-run` or `unknown-target` finding of the same line.
*   **Saved values (#71, #72).**
    *   `CompileValue` accepts any result type; the selection rule limits it.
    *   A path segment that a placeholder makes `.`, `..` or empty is an error.
    *   In a header value, an error quotes only the `{{` of a malformed placeholder.
*   **Poll (#72).**
    *   The code is in `internal/steps/poll.go`.
    *   No attempt starts at the deadline, so `every 200ms within 1s` makes 5 attempts, not
        ⌊within/every⌋+1 = 6.
    *   The step refuses a condition that does not compile before the first request, also
        when the pre-check did not run.
    *   Guard (g) polls `GET /orders/7`, not `GET /things/7`.
*   **Eventflow (#73).**
    *   The `want` texts of the new `CASES` rows are longer than in item 23:
        `forbidden service "shipping" was called`, and
        `{\"status\": \"rejected\"}" not a subset of got`. A ledger timeout names `shipping`
        too, so the short text could match a failure that is not causal.
    *   Eventflow does not trace `GET /orders/{id}`, so its trace could not show a poll in any
        case. That attempts carry no run id was checked on the requests themselves.

## Open Questions

*   **Q1. Auth in the real system.** Is it a fixed header, which target headers
    already cover, or a token returned by a login call? A returned token means
    capturing response headers, which needs a separate spec.
*   **Q2. Are the real system's status endpoints traced?** Poll attempts carry no
    run id in this design, so their spans never join the forest whatever the
    answer. The answer decides whether that rule only keeps the forest tidy or
    is required to avoid flaky counts. The design does not change either way.

## Critical User Journeys (CUJs)

### CUJ 1: Synchronous chain (create, then read back)

*   **Given**:
    *   an HTTP target with `base_url` set;
    *   a service whose `POST /things` returns `201` with the new resource's id.
*   **When**:
    *   the scenario declares that the next response has status 201;
    *   it sends `POST /things`;
    *   it saves `id` from `body.id`;
    *   it sends `GET /things/{{id}}`.
*   **Then**:
    *   response checks judge the GET's response;
    *   trace assertions judge one forest that contains both calls' spans;
    *   when a call fails, the error names that call only:
        `call #2: GET http://…/things/7 returned 500, expected 2xx`.

### CUJ 2: Asynchronous chain (eventflow order)

*   **Given**: the eventflow stack is running on the healthy app.
*   **When**:
    *   the scenario declares that the next response has status 202;
    *   it sends `POST /orders` with a valid order;
    *   it saves `id` from `body.orderId`;
    *   it polls `GET /orders/{{id}}` every `200ms`, within `20s`, until
        `body.status in ["shipped", "rejected", "cancelled"]`.
*   **Then**:
    *   the latest response's body contains `{"status": "shipped"}`;
    *   trace assertions over the forest pass: one captured charge, one shipment,
        and services in order;
    *   no span from a poll attempt appears in the forest.

### CUJ 3: A declared error status

*   **Given**: the same eventflow stack.
*   **When**: the scenario declares that the next response has status 404, then
    sends `GET /orders/does-not-exist`.
*   **Then**:
    *   the scenario passes;
    *   without the declaration, the same 404 fails the send step at once. The
        error names the call, its URL and its status.

### CUJ 4: Mentat fails on a bad system, for the right reason

*   **Given**: eventflow is running with a deliberate bug.
*   **When and Then**, per bug:
    *   **`ship_unpaid` or `late_ship_unpaid`, declined-card chain.** Under both
        bugs, shipping reacts to the stock reservation instead of the payment
        (`bugs.go:43-47`). So an order whose card was declined is still shipped,
        immediately under `ship_unpaid` and 12 s later under `late_ship_unpaid`.
        The chain:
        *   POSTs with `tok_declined`;
        *   polls until the order reaches a terminal state;
        *   asserts `cancelled`;
        *   asserts that the service `shipping` is never called.

        The last assertion fails. It is a causal check: no change to a timeout
        makes it pass. ~~Under `late_ship_unpaid` it relies on the ledger wait
        bringing the delayed shipment into the forest. This is inferred from
        `correlate.go:307-328`, and `verify.sh` confirms it.~~ The ledger wait does
        bring the shipment in, but `verify.sh` does not show it: with shipping idle,
        the assertion already fails on the span of the message pickup (Deviations,
        #73).
    *   **`oversell`, sold-out chain.** The chain uses the `sold-out` SKU and
        asserts that the final body contains `{"status": "rejected"}`. The order
        ends `shipped`, so that assertion fails.

### CUJ 5: A mistake in the feature file

*   **Given**: a scenario that uses `{{orderid}}` but saved `orderId`, or that
    sends a request after a trace assertion.
*   **When**: `mentat validate` runs, or the suite runs.
*   **Then**:
    *   `mentat validate` reports a finding with file, line and class, for
        example `undefined-var` or `drive-after-trace`;
    *   at run time the scenario fails at scenario-init with the same message,
        before any request is sent.

## Technical Plan (Architecture)

### Where each part lives

| Layer | Package | Change |
|---|---|---|
| Config | `internal/config` | New `http.base_url` key, which cannot be combined with `http.url`. This adds field `[03]` to the public `HTTP` type (§1). |
| Engine | `internal/engine` | A new run **session**: one run id, many calls, one cached trace fetch (§2). |
| Comparator | `internal/comparator` | The cel comparator gains a capture method and a "does this expression read the trace" method, reusing `bindVars` and `traceVars` (§6). |
| CEL | `internal/cel` | `CompileValue`, a compile mode that returns a value instead of requiring a bool (§6). |
| Steps | `internal/steps` | Chain step rows, per-scenario variables, a lazy trace fetch and a chain pre-check that runs before the scenario and in `mentat validate` (§3–§5). |
| Driver | `internal/driver/http.go` | **No change.** It sends whatever `RunSpec.HTTP` holds, and writes no baggage when the run id is empty. |
| Core | `internal/core` | **No change.** `RunSpec`, `HTTPSpec`, `Output` and `Evidence` keep their shape. |

```text
 feature file                          steps (world)                     engine                     driver
 ────────────                          ─────────────                     ──────                     ──────
 Before ─────────────────────────────▶ ChainFindings (whole scenario)
 Given the service target "api" ─────▶ w.target = "api"
 And the next response has status 202 ▶ w.pendingStatus = 202
 When I send POST "/orders" with body ▶ substitute {{vars}} ─▶ BeginSession("api")    (one run id)
                                                            ─▶ sess.Call(req) ───────────────▶ Run(spec)
                                       check status = 202  ◀────────────────────────────────── Output
                                       w.ev = w.evs[0] = {RunID, Output}
 And I save "id" from body.orderId ──▶ vars["id"] = cel capture over w.ev.Output
 When I poll GET "/orders/{{id}}" … ──▶ substitute ─────────▶ sess.Call(req, Untraced) × N ──▶ Run(spec, no baggage)
                                       w.ev.Output = the attempt that met the condition
 Then exactly 1 span matches … ──────▶ ensureTrace ─────────▶ sess.Resolve()  (once, cached) ─▶ Tempo by run id
                                       w.ev.Trace = forest
 And no span has status "ERROR" ─────▶ reuse w.ev
```

### 1. Config: `base_url`

`config.HTTP` gets one new field, `BaseURL string` with tag `yaml:"base_url"`,
appended **last** as field `[03]` so the existing field ordinals stay put.

*   **Public surface.** `mentat.go:233` aliases `config.HTTP`, so the change goes
    through the stability process (`docs/extending/stability.md:21-40`):
    *   regenerate `specs/007-public-extension-api/contracts/public-surface.golden`;
    *   add an `Added` entry in `CHANGELOG.md`.

    **Migration note.** Adding `BaseURL` breaks unkeyed `mentat.HTTP`
    literals: the old three-value form no longer compiles. Keyed literals are
    unaffected. The `CHANGELOG.md` entry says so and tells consumers to convert
    unkeyed literals to keyed fields, as the earlier `Results` entry does.

**Load-time rules.** `url` and `base_url` are trimmed first. The rules are
checked in table order and the first match is the error. The last row runs
in the per-target checks before the http branch (`config.go:311-322`); the
others run in that branch.

| Case | Result |
|---|---|
| adapter `http`, `url` set, `base_url` empty | Today's rules exactly: `method` is required, and the existing messages are unchanged. |
| adapter `http`, `base_url` set, `url` empty | Valid when `method` is empty and `base_url` is an absolute `http` or `https` URL with a host and no query string or fragment. A trailing `/` is removed at load time. |
| adapter `http`, both set | `target %q: http.url and http.base_url are mutually exclusive; set one` |
| adapter `http`, neither set | `target %q: http.url (one endpoint) or http.base_url (chain steps) is required when adapter is http`. This replaces today's `http.url is required when adapter is http`, and the tests that pin the old text change with it. |
| `base_url` set with `method` | `target %q: http.method %q is not used with http.base_url; each chain step names its method` |
| `base_url` is not an absolute http(s) URL, or has a query string or fragment | `target %q: http.base_url %q: expected an absolute http(s) URL with no query or fragment` |
| `base_url` set, adapter not `http` | `target %q: http.base_url is set but adapter is %q` |

`KnownFields(true)` is set (`config.go:209`). An older Mentat binary given a
config with `base_url` therefore fails at load with an unknown-field error. This
goes in the CHANGELOG entry.

**Building the URL.** The request URL is `base_url` followed by the step path,
which must start with `/`.

*   The path may hold a query string after `?`.
*   The path may not contain `://` or `#`. Because of that, and because the
    base is always prepended, the request goes to the configured host.
*   A base path prefix such as `/api/v2` is kept; RFC 3986 resolution would drop
    it.
*   Redirects are followed exactly as they are for today's targets (C21).

### 2. Engine: the run session

A new file, `internal/engine/session.go`, defines this API:

```go
func TargetModes(cfg config.Config) map[string]TargetMode // one entry per configured target
func (e *Engine) TargetModes() map[string]TargetMode     // TargetModes(e.cfg); Engine already holds cfg
type TargetMode struct { Adapter string; HasBaseURL, Strict bool }

func (e *Engine) BeginSession(target string) (*Session, error)
func (s *Session) RunID() string
func (s *Session) URL(path string) (string, error)       // the §1 join and path rules; Call uses it too
func (s *Session) Deadline() (time.Time, bool)            // false when the budget is Unbounded
func (s *Session) Call(ctx context.Context, req Request) (core.Output, error)
func (s *Session) Resolve(ctx context.Context) (*trace.Trace, error)

type Request struct {
    Method   string            // GET, POST, PUT, PATCH or DELETE
    Path     string            // substituted; starts with "/"; may hold "?query"
    Headers  map[string]string // substituted request headers
    Body     string            // substituted
    Untraced bool              // poll attempts: no run id, no baggage
}
var ErrSessionResolved = errors.New("engine: session already resolved")
```

*   **`TargetModes`** reports, per configured target, its adapter, whether
    it has `base_url`, and whether `Completeness.Mode == "strict"`. The
    function is the only place this is derived: the engine captures its
    result at `Build`, and `run.go` and `cmd/mentat/validate.go` call it on
    their config. `Engine.TargetModes()` returns `TargetModes(e.cfg)`; the
    engine already keeps its config (`engine.go:35`), so no field is added.
    The chain pre-check uses it (§5).
*   **`URL`** joins `base_url` and the path and applies the path rules
    below. The steps use it to put the URL in their error messages; `Call`
    uses the same function, so the two never disagree.
*   **`Deadline`** returns the session deadline, so a poll can stop at the
    earlier of its own `within` and the session's budget (§7).
*   **`BeginSession`** refuses with these exact errors:

    | Case | Error |
    |---|---|
    | unknown target | `engine: unknown target %q` |
    | adapter is not `http` | `engine: target %q: chain steps need adapter http, got %q` |
    | no `base_url` | `engine: target %q: chain steps need http.base_url` |
    | `strict` mode, which fails on more than one sentinel (`correlate.go:255-258`) | `engine: target %q: chains cannot run in strict completeness mode` |
    | a pinned run is set | `engine: chains cannot be replayed without recorded outputs` |

    Otherwise it calls `cor.Inject` once on a template `RunSpec`, which gives
    the run id and tags. It stores a **deadline**: now plus the target's run
    budget timeout, or no deadline when the budget is `Unbounded`. It stores no
    context, so nothing needs closing (C10).
*   **`Call`** derives `context.WithDeadline(ctx, deadline)` and builds a fresh
    `RunSpec`:

    | Field | Value |
    |---|---|
    | `HTTP.URL` | joined as in §1 |
    | `HTTP.Method` | `req.Method` |
    | `HTTP.Headers` | a clone of the target headers with every key passed through `http.CanonicalHeaderKey`, then each request header applied under its canonical key, so when both set the same header (in any case) the request value is sent |
    | `Input` | `req.Body` |
    | `Command` | empty, so the driver sends no `X-Scenario` header |
    | `RunID`, `Tags` | copied from the session. When `Untraced` is set, the run id is empty and there are no tags, so `buildBaggage` writes no member (`http.go:107-131`). |
    | `Env`, `KillGrace`, `Extract` | as `driveOnce` sets them |

    *   **Reserved headers.** `Call` refuses a request header named `baggage`,
        `traceparent`, `tracestate` or `X-Scenario` (case-insensitive):
        `engine: request header %q is reserved for correlation`, where `%q`
        is the canonical key (`Baggage` for input `baggage`). The driver
        overwrites `baggage` only when it has a run id and `X-Scenario` only
        when the command carries one (`http.go:56-70`), so without this check
        a user `baggage` header would go out unchanged on an untraced call.
    *   **Target `baggage`.** The same gap exists for a target that configures
        a `baggage` header: the driver leaves it in place on an untraced call.
        `BeginSession` therefore refuses such a target:
        `engine: target %q: header "Baggage" is reserved for correlation in chain scenarios`.
        This rule covers `baggage` only; the other reserved names keep the
        driver's existing behaviour.
    *   **Concurrency slot.** It takes the target's slot only while `drv.Run`
        runs, using `acquireSlot`, the helper shared with `driveOnce` (item 1
        of the plan).
    *   **Path errors.** `engine: path %q must start with "/"`,
        `engine: path %q must not contain "://"` and
        `engine: path %q must not contain "#"`.
    *   **Errors.** A transport error is wrapped and names method and URL. A
        non-2xx response is not an error at this layer; the status rule lives
        in the steps (§4).
    *   **Logging.** It logs `chain.call` at Info through the engine's opt-in
        logger, with the fields `seq` (the session's count of `Call`s),
        `method`, `url`, `status`, `duration` and `untraced`. Header values
        are never logged.
*   **`Resolve`** runs the existing `e.resolve` once, under
    `context.WithDeadline(ctx, deadline)`, with the target's completeness
    contract.
    *   The settle window or ledger wait therefore starts after the last call.
    *   The result, trace or error, is cached and returned again on later calls.
    *   After `Resolve`, `Call` returns `ErrSessionResolved`.
    *   The run budget covers calls, polls and the trace fetch together.

`driveOnce`, `Drive`, `DriveN` and `DriveNInput` keep their behaviour, and the
existing steps keep using them. `mentat.go` exposes no `engine` type, so
`Session` does not join the public surface (checked).

### 3. Steps: new rows

The new rows form a contiguous group, "Chain", in `stepDefs`
(`internal/steps/metadata.go`). Item 7 of the plan gives the literal patterns.

| Step (example) | Effect | Argument |
|---|---|---|
| `I send GET "/orders/{{id}}"` | drive | none |
| `I send POST "/orders" with body:` | drive | docstring |
| `the next request has header "Idempotency-Key" set to "{{key}}"` | setup | none |
| `the next response has status 404` | setup | none |
| `I save "id" from body.orderId` | assert, output-only | none |
| `I poll GET "/orders/{{id}}" every 200ms within 20s until body.status == "shipped"` | drive | none |

*   **Methods:** `GET`, `POST`, `PUT`, `PATCH` and `DELETE`.
*   **Durations:** `time.ParseDuration` syntax, with no spaces.
*   **Free CEL text comes last** in capture and poll steps, so where it ends is
    never ambiguous.
*   **Request setup steps** queue a header or a declared status for the next
    send or poll, and that step consumes them. A pending header applies to every
    attempt of a poll. Setup steps were chosen over one table step because a step
    can carry at most one docstring or table (`internal/steps/stepargs.go:109-122`).
    A setup step that no send or poll consumes is a pre-check error (§5).
*   **`outputOnly bool` on `stepDef`.** Its zero value means "reads the trace",
    which is the safe default (C8). It is true for:
    *   the eight response rows (`metadata.go:250, 257, 264, 271, 278, 285, 292,
        299`): `the result contains`, `the result equals`,
        `the response status is`, `the result matches regex`,
        `the result means` (both forms), `the response body json-contains` and
        `the response body matches schema`;
    *   the capture row.

    The two `the run satisfies` rows decide per expression: output-only exactly
    when the expression references no member of `traceVars`
    (`internal/comparator/cel.go:103-110`). The two `the runs satisfy` rows
    and contributed phrases always read the trace.
*   **Overlap.** The new patterns go through `Intersects`. If the decider refuses
    a pattern, that counts as a failure, not as "disjoint".

### 4. Steps: world state, the lazy trace fetch and the status rule

New `world` fields (a new world is built for each scenario, `steps.go:110`):

| Field | Meaning |
|---|---|
| `sess *engine.Session` | created by the first chain drive step |
| `vars map[string]string` | saved values |
| `calls int` | number of calls made, used as `#k` in errors |
| `pendingHeaders map[string]string` | queued by header setup steps |
| `pendingStatus int` | queued by the status setup step; 0 means none |

**Evidence.** After every chain call (a send, or a poll that ends), the step sets
`w.ev = core.Evidence{RunID: sess.RunID(), Output: latest}` and
`w.evs = []core.Evidence{w.ev}`. So:

*   the existing "no run driven" guard (`steps.go:296-297`) passes;
*   `report.Derive` gets a run id and an output even when the trace is never
    fetched (C9).

**Call numbering and failure evidence:**

*   `w.calls` is incremented before the request is sent, and `#k` in every
    error is its new value.
*   A poll is one call: all its attempts share one `#k`. The engine log
    counts attempts in its own `seq` field.
*   Every failure sets `w.ev` and `w.evs[0]` to `Failed: true`,
    `FailureKind: core.FailureKindDriver` and `FailureMsg` set to the error
    text, then returns the error. `Output` holds the last response when there
    is one.

| Outcome | `w.calls` | `#k` in the error | `Output` on the evidence |
|---|---|---|---|
| `BeginSession` fails | +1 | new value | empty |
| transport error on a send | +1 | new value | empty |
| status rule fails (§4 below) | +1 | new value | that response |
| poll condition true | +1 | — | the attempt that met it |
| poll evaluation error on 2xx, or transport error | +1 | new value | last attempt, if any |
| poll timeout | +1 | new value | last attempt, if any |

**Lazy trace fetch.** One handler path, in `steps.go`:

*   `checkExp(name, exp, sensitive bool)` (`steps.go:295`) becomes
    `checkExp(name, exp, sensitive, needTrace bool)`. Only the call to
    `w.ensureTrace()` depends on `needTrace`, so judge spend, qualifiers and
    the `@runs` and no-run guards (`steps.go:295-317`) still apply to every
    row. Its three callers pass `needTrace = true`: `check` (`:274`),
    `checkSensitive` (`:283`) and `comparatorSatisfiedByDoc` (`:709`).
*   **Output-only rows** call `w.checkOutput(name, exp)`, which is
    `checkExp(name, exp, false, false)`. It never fetches the trace.
*   **`the run satisfies` rows** (`runSatisfies`, `runSatisfiesDoc`,
    `steps.go:617-626`) call `checkExp("cel", exp, false, needs)`, where
    `needs` comes from `NeedsTrace`.
*   **`the runs satisfy` rows** go through `checkRuns` (`steps.go:639-655`),
    which calls `w.ensureTrace()` first when `w.sess != nil`.
*   **All other assertions** keep calling `check` or `checkSensitive`. In a chain
    scenario (`w.sess != nil`) it calls `w.ensureTrace()` first, and
    `ensureTrace` calls `sess.Resolve` once:
    *   success sets `w.ev.Trace` and `w.evs[0].Trace`;
    *   failure sets `Failed: true` and `FailureKind: core.FailureKindResolve` on
        both, as `engine.go:443-449` does.

    Non-chain scenarios take today's path unchanged. A scenario that never reads
    the trace never fetches it, so chains against untraced endpoints are valid
    when only responses are checked.

**Status rule** (C7):

*   A send whose response status is not 2xx fails the step at once, unless a
    status setup step declared that exact status. The error is
    `call #k: GET <url> returned 404, expected 2xx; declare it with "the next response has status 404"`.
*   A declared status must match exactly:
    `call #k: POST <url> returned 200, expected 201`.
*   A poll never applies this rule, because its condition is the check. A status
    setup step before a poll is a pre-check error.

**Other call error texts.** `<url>` always comes from `sess.URL(path)`; when
the path itself is invalid, the `URL` error is the message.

| Failure | Error |
|---|---|
| `BeginSession` fails | `call #k: %s %s: %w`, with method, path and the §2 error |
| invalid path | `call #k: %s %s: %w`, with method, path and the §2 path error |
| transport error | `call #k: %s <url>: %w` |
| `substitute`: unknown name | `call #k: %s part: {{%s}} is not defined` (part is path, header or body) |
| `substitute`: bare `{{` | `call #k: %s part: %q does not start a {{name}} placeholder` |
| `substitute`: CR or LF in a header value | `call #k: header %q: value contains a line break` |
| `ensureTrace` fails | `trace for run %q: %w`, the resolve error unchanged |
| capture fails | `call #k: save %q from %s: %v` |

### 5. Steps: the chain pre-check

Add `ChainFindings(pats StepPatterns, tags []*messages.PickleTag, steps []*messages.PickleStep, src Source, targets map[string]engine.TargetMode, cel ChainCEL) []Finding`
in `internal/steps/chain_check.go`.

*   It is collect-all, like every existing pre-check (`precheck.go:15-27`).
*   `targets` may be nil. Then the rules that need config are skipped, the way
    `TargetFindings` is guarded by `CheckTargets`.
*   Each step is classified by matching its text against the compiled patterns.
    The target name comes from `reTarget` (`precheck.go:73`).

A scenario is a **chain scenario** when it contains at least one Chain-group
step. For chain scenarios, these classes are reported:

| Class | Rule |
|---|---|
| `chain-target` | There is exactly one target step, and it comes before the first chain step. When `targets` is set, that target exists, has adapter `http` and `base_url`, and is not `strict`. |
| `legacy-step-on-base-url` | When `targets` is set: an existing body step on a `base_url` target. This rule also applies to scenarios that are not chain scenarios. |
| `chain-mixed-steps` | An existing drive step in a chain scenario. |
| `chain-runs` | A chain scenario whose `@runs` resolves to N > 1 (via `parseRunsTagRaw`). |
| `drive-after-trace` | A chain send or poll after the first assertion that reads the trace (§3). |
| `trace-without-traced-call` | An assertion that reads the trace with no earlier chain send, for example after polls only. |
| `undefined-var` | A `{{name}}` in a substituted field (a send or poll path, a header value, a send body docstring) before any capture step saves `name`. A poll condition and a capture expression are CEL, not substituted, so they are not scanned. |
| `bad-placeholder` | A `{{` in a substituted field that does not begin a valid `{{name}}` (`name` matches `[A-Za-z_][A-Za-z0-9_]*`). |
| `unused-request-setup` | A setup step that is not followed, with only setup steps in between, by a send or poll. |
| `status-on-poll` | A status setup step whose consumer is a poll. |
| `bad-cel` | A capture or poll expression that fails to compile, or that references a trace variable. |

**Messages.** Every chain finding's message starts with its class, so the
runtime error `scenario-init: <message>` carries it too. `%q` is the step
text unless named otherwise. For a header setup step, the step text in a
message has its value replaced by `"<redacted>"`
(`the next request has header "Authorization" set to "<redacted>"`), so no
finding includes a header value (§8). `undefined-var` and `bad-placeholder`
in a header value name the header and the placeholder, never the value.

| Class | Message template |
|---|---|
| `chain-target` | `chain-target: step %q: <reason>`, where reason is one of `no target step before the first chain step`, `more than one target step`, `target %q is not configured`, `target %q has adapter %q, not http`, `target %q has no http.base_url`, `target %q is in strict completeness mode` |
| `legacy-step-on-base-url` | `legacy-step-on-base-url: step %q: target %q uses http.base_url; use "I send METHOD \"/path\"" instead` |
| `chain-mixed-steps` | `chain-mixed-steps: step %q: an existing drive step cannot share a scenario with chain steps` |
| `chain-runs` | `chain-runs: @runs(%d): chain scenarios run once; remove the tag or set @runs(1)` |
| `drive-after-trace` | `drive-after-trace: step %q: sends a request after step %q read the trace` |
| `trace-without-traced-call` | `trace-without-traced-call: step %q: reads the trace, but no earlier "I send" step made a traced call` |
| `undefined-var` | `undefined-var: step %q: uses {{%s}} before any "I save" step defines it` |
| `bad-placeholder` | `bad-placeholder: step %q: %q does not start a {{name}} placeholder` |
| `unused-request-setup` | `unused-request-setup: step %q: no "I send" or "I poll" step follows it` |
| `status-on-poll` | `status-on-poll: step %q: a poll does not take a declared status; put the expected status in its condition` |
| `bad-cel` | `bad-cel: step %q: %s`, where `%s` is the compile error, `references trace variable %q`, or (captures only) `capture must be a selection such as body.items[0].id` |

**Wiring** (C5):

*   **Inputs.** The arguments come from these sources:

    | Argument | Runtime (`sc.Before`) | Validate (`SuiteCheck.Feature`) |
    |---|---|---|
    | `pats` | `stepPatternsFor(resolved)` (`phrase.go:581`), computed once in `InitializerWithBudget` from the `resolved` phrases it already has (`steps.go:101`) | `s.Patterns` |
    | `targets` | `eng.TargetModes()` | `s.TargetModes`, a new field, set from `engine.TargetModes(cfg)` when `CheckTargets` is |
    | `cel` | `Comparator("cel")` asserted to `ChainCEL`, as `precheck.go:281-293` does | the same, on `s.Engine` |

    If the cel comparator is missing or does not implement `ChainCEL`, the
    call returns a hard error,
    `chain pre-check: cel comparator does not implement ChainCEL`, never a
    skipped check.
*   **Runtime.** The first finding becomes the error
    `scenario-init: <message>`, the same pattern as `precompileScenario`
    (`steps.go:827-832`). At run time, messages name the step text, because no
    line is available (`precheck.go:29-33`).
*   **Validate.** `SuiteCheck.Feature` (`suite.go:111-140`) calls it with a
    `Source` that has lines, so `mentat validate` reports the same findings
    with file and line.

A pinned run has no static rule. `BeginSession` refuses it at run time.

### 6. Variables, substitution and capture

*   **Substitution** runs on a chain step's path, header values and body, and
    nowhere else. Assertion text is never substituted. godog fills Scenario
    Outline placeholders (`<x>`) first, so `{{<field>}}` works on purpose. Every
    `{{` must begin a valid `{{name}}`; there is no escape.
*   **Escaping depends on where the value lands:**

    | Part | Escaping |
    |---|---|
    | path, before `?` | `url.PathEscape`, so a `/` or `?` in a value cannot change the route. A value that is exactly `.` or `..` is an error, because a server that normalizes dot segments would change the route, escaped or not. |
    | path, after `?` | `url.QueryEscape` |
    | header value | a value containing CR or LF is an error |
    | body, inside a JSON string | JSON-string escaping (`"`, `\` and control characters), with no quotes added. The author writes the quotes: `"id":"{{id}}"`. |
    | body, outside a JSON string | the value must be a single JSON scalar literal: a number (JSON number grammar), `true`, `false` or `null`. Anything else is an error, so a value such as `0,true` cannot change the document's structure. `"qty":{{n}}` works when `n` holds `3`. |

    Whether a placeholder sits inside a JSON string is decided by scanning the
    body template once, tracking unescaped `"` characters. The scan needs no
    JSON parse, so it also works on a template that is only valid JSON after
    substitution.

    An in-string placeholder preceded by an odd number of backslashes is an
    error: `call #k: body: {{%s}} follows an unpaired backslash`. Otherwise
    `"\{{id}}"` with `id` = `n` would send `"\n"`, a newline. An even number
    (`"\\{{id}}"`) is a literal backslash and is allowed.
*   **Capture: `I save "<name>" from <CEL>`.** The step evaluates the expression
    over the latest call's output through a new method on the cel comparator in
    `internal/comparator/cel.go`, next to `bindVars`, so variable binding has one
    source:
    *   **Variables:** the output variables `status`, `exitCode`, `body`,
        `bodyText` and `answer`. Referencing any `traceVars` member is a
        `bad-cel` finding.
    *   **Compile:** `internal/cel.CompileValue` accepts a `dyn` or scalar
        result type. `body` is `DynType` (`cel.go:46`), so `body.orderId`
        compiles.
    *   **Selection only:** a capture expression must be a selection over one
        output variable: identifiers, field selects (`body.a`), and index
        operations with a literal key (`body.items[0]`, `body["order-id"]`).
        Any other operator, function call, conversion (`int(...)`,
        `double(...)`) or literal value is a `bad-cel` finding:
        `capture must be a selection such as body.items[0].id`. A capture
        therefore cannot route a value through a double and convert it
        back, so the final type check below is sufficient.
    *   **Body decoding:** a capture binds `body` through a new
        `parseBodyExact`, not `parseBody`. `parseBody` stays as it is, because
        it is shared with `the run satisfies` (`cel.go:181-189`).
        `parseBodyExact` decodes with `json.Decoder.UseNumber` and converts
        each number from its original text:
        *   a number whose exact value is an integer that fits in int64 (checked
            with `big.Rat.SetString` and `IsInt`) becomes an int64, so `42.0`,
            `1e2` and `9007199254740993` keep their exact value;
        *   any other number becomes a float64, as today.

        The precision check therefore runs on the original text, before any
        conversion to double.
    *   **Evaluation:** the result must be a string, int, uint or bool, and is
        stored as a string (`strconv.FormatInt` for an int). A double result is
        an error. Because captures are selections, a double can only come from
        a non-integer JSON number, which may already have lost precision, so
        no rounded value is ever saved.
    *   **Errors.** Each of these is an error in the capture format of §4
        (`call #k: save %q from %s: %v`):
        *   a null, list or map result;
        *   a missing key;
        *   a body that is not JSON, when the expression reads `body`.
    *   Saving the same name twice overwrites it.

### 7. Poll

`I poll GET "/orders/{{id}}" every 200ms within 20s until body.status in ["shipped", "rejected", "cancelled"]`

*   **Durations.** `every` must be at least `100ms`, and `within` must be greater
    than `every`. Otherwise the step fails at once, naming both values. There is
    no default and no `mentat.yaml` key, which avoids confusion with the existing
    top-level `poll:` block that controls Tempo polling.
*   **Rejected durations.** `call #k: poll %s %s: every %s must be at least
    100ms and less than within %s`.
*   **Timing.** The first attempt is sent at once, and later attempts follow
    `every` apart. That gives at most ⌊within/every⌋+1 attempts.
    *   The loop's deadline is the earlier of `start + within`, measured with
        the handler's clock (`w.now`), and `sess.Deadline()`.
    *   Each attempt runs under a real `context.WithDeadline` set to that
        deadline, so the fake clock in tests never blocks a request.
    *   A deadline error from `Call` during a poll produces the timeout
        message below, not the transport-error row.
*   **Untraced attempts.** Each attempt is `Call` with `Untraced: true`, so poll
    attempts never add spans to the forest.
*   **Condition.** Each attempt evaluates through
    `eng.Compare(ctx, target, "cel", core.Evidence{Output: attempt}, comparator.CELExpectation{Expr: cond}, false)`.
    The pre-check rejects trace variables, so the expression can only read the
    attempt's output.

    | Outcome of an attempt | Result |
    |---|---|
    | the condition is true | stop; this attempt becomes the latest output |
    | the condition is false, at any status | try again |
    | the condition fails to evaluate, on a non-2xx response | count it as false (for example, a 404 before the order exists) |
    | the condition fails to evaluate, on a 2xx response | fail at once, so a typo such as `body.stauts` surfaces immediately |
    | a transport error | fail at once |
*   **Timeout error.** One fixed format, which `verify.sh` and the L3 test match:

    `call #k: poll GET <url>: timed out after <elapsed> (<n> attempts); statuses seen: 200 ×12, 404 ×3; last response: <status> <body>`

    *   `<url>` comes from `sess.URL(path)`.
    *   `<elapsed>` is `time.Duration.Round(time.Millisecond).String()`.
    *   Statuses are listed in ascending code order.
    *   `<body>` is the first 512 bytes of the last body, passed through
        `strconv.Quote`. With no response at all, the clause reads
        `last response: none`.

### 8. Errors and secrets

*   **Runtime errors** come in two formats: call errors (`call #k: METHOD url …`,
    §4) and poll timeouts (§7). Pre-check errors use the `Finding` form (§5). No
    error lists earlier calls; the opt-in `chain.call` log has them (C15).
*   **No error and no log line ever includes request header values** (C14). A
    test asserts this for a header set through a setup step.
*   **URLs, bodies and saved values appear unmasked** in errors and logs. In v1,
    secrets must not go in a path, query string or body. The Risks table records
    this.

### 9. Latency over a chain

`total latency is under` keeps its meaning: the envelope of the merged forest
(`internal/comparator/budgets.go:67-71`).

*   **Included:** in a chain this runs from the first traced call's root span to
    the last span of any traced work, including background work that continues
    while the client polls.
*   **Excluded:** poll attempts add no spans.

The step's summary in `stepDefs` documents this. No new step is added.

## Risks and Mitigations

| # | Risk | Mitigation |
|---|---|---|
| R1 | How the real system authenticates (Q1) and whether it is traced (Q2) are unknown. A captured token would need response headers. | Response-header capture is a Non-Goal with its own future spec. Fixed tokens work through target headers. Q2 does not change the design (§7). |
| R2 | Scope creep toward a general REST test tool (auth flows, cookies, retries, transforms). | The Non-Goals list each of these. Each addition needs its own spec. |
| R3 | The `I save "<name>" from <CEL>` syntax is hard to change once feature files depend on it. | It reuses CEL and its variable names, which feature files already use in `the run satisfies`. |
| R4 | The live eventflow proof runs outside CI. | Every guard has a hermetic L3 test in `task ci` (plan item 20). `verify.sh` is the release-time live check, as it already is for `orders.feature`. |
| R5 | URLs, bodies and saved values are not masked. | Rules in §8, documented in the step summaries. Header values never appear. |

## Alternatives Considered

### Alternative A: A custom driver that runs the whole chain in one `Run`

A consumer registers a driver with `mentat.WithDriver`, and the scenario calls
it with `I run scenario "create-then-poll"`. The driver makes every HTTP call
inside one `Run`, using the baggage built from `spec.Tags["test.run.id"]`.

*   **Pros**:
    *   no core change;
    *   one run id and one trace fetch, with no extra work;
    *   it can be used against the real system today.
*   **Cons**:
    *   each chain is written in Go, not in the feature file;
    *   values, statuses and conditions are hidden from the scenario text and
        from Mentat's errors;
    *   a body docstring cannot reach a non-`http` adapter
        (`requireBodyAdapter`, `steps.go:239-244`).
*   **Reason for Rejection**: Q decided on 2026-12-21 to build the chain in the
    core (D6). People who write Gherkin should be able to cover normal and edge
    cases without writing a Go driver for each one.

### Alternative B: Implicit chaining of every drive step

Every drive step in a scenario, existing and new, joins one run. For agent
targets this would include multi-turn conversations.

*   **Pros**:
    *   no new mode;
    *   multi-turn agent runs would get one merged forest, which fits
        invariant 2.
*   **Cons**:
    *   it silently changes the meaning of any consumer scenario that has two or
        more drive steps, because exact counts would then be judged over a
        merged forest;
    *   it needs `@runs`, replay and run-id sharing defined for every adapter;
    *   it turns "HTTP chains" into "multi-call runs for every driver".
*   **Reason for Rejection**: it breaks G5. Every `.feature` file in the repo was
    checked, and none has more than one drive step per scenario, but consumers'
    files are not visible. Q chose opt-in (D5).

### Alternative C: Run Hurl (or curl and jq) through a shell target

The shell adapter runs a Hurl file that holds the chain, with its captures and
asserts.

*   **Pros**:
    *   Hurl already has captures, asserts, retries and a mature request syntax,
        so Mentat would have less to maintain.
*   **Cons**:
    *   the run id has to reach Hurl as baggage, and Hurl's handling of that is
        not verified;
    *   each case is split between a `.hurl` file and a `.feature` file;
    *   there are two assertion vocabularies, with different failure messages;
    *   poll requests would carry the run id unless each `.hurl` file avoids
        it.
*   **Reason for Rejection**: the cases would leave the feature file. It remains
    a workaround consumers can use, and it needs no Mentat change.

### Alternative D: Treat the existing `http.url` as a base URL

Join step paths onto `url` instead of adding `base_url`.

*   **Pros**:
    *   no new config key and no public surface change.
*   **Cons**:
    *   existing `url` values are full endpoints, such as eventflow's
        `http://localhost:8090/orders`, so joining would produce
        `/orders/orders/{id}`;
    *   whether `url` is a base or an endpoint would depend on which steps a
        scenario uses;
    *   no golden covers what a YAML key means (`stability.md`, boundary 2
        covers only tags), so this change of meaning would go unnoticed.
*   **Reason for Rejection**: it changes what an existing key means, with no
    error.

### Alternative E: Poll requests that carry the run id, tagged

Poll requests send `test.run.id` baggage plus an extra `test.call.kind=poll`,
and selectors exclude them.

*   **Pros**:
    *   poll requests would appear in the trace.
*   **Cons**:
    *   the number of poll spans depends on timing, so every count, order, error
        and latency assertion would need an exclusion;
    *   the exclusion works only if the system copies baggage onto its spans,
        which is unknown for the real system (Q2).
*   **Reason for Rejection**: it makes trace checks depend on timing by default.
    The visibility it would add is already in the opt-in `chain.call` log.

### Alternative F: gjson or RFC 9535 JSONPath for capture, and response matchers for poll conditions

Capture with a path dialect (`items.0.id` or `$.items[0].id`), and write poll
conditions with the existing `equals` and `contains` matchers.

*   **Pros**:
    *   path dialects are familiar, and gjson is already an indirect dependency
        (`go.mod:42`);
    *   the matchers are already documented step vocabulary.
*   **Cons**:
    *   this adds a second expression language next to CEL, with its own errors;
    *   gjson's syntax is not standard, and RFC 9535 needs a new dependency;
    *   the matchers cannot express "one of several terminal states" in a single
        condition.
*   **Reason for Rejection**: CEL already binds the response as `status` and
    `body`, gives the same errors as `the run satisfies`, and expresses
    `body.status in [...]`. A value-returning compile mode costs less than a new
    dialect.

### Alternative G: An explicit "end of chain" step instead of a lazy fetch

`Then the chain is complete` fetches the trace, and a trace assertion before it
is an error.

*   **Pros**:
    *   the point where the trace is fetched is visible in the feature file.
*   **Cons**:
    *   every chain scenario needs one more step;
    *   forgetting the step is an error.
*   **Reason for Rejection**: the lazy fetch plus the `drive-after-trace` rule
    gives the same guarantee with less to write.

### Alternative H: A list of all responses on `Evidence`

Add `Evidence.Calls []Output`, so comparators can judge any call.

*   **Pros**:
    *   assertions could target earlier calls by number.
*   **Cons**:
    *   `core.Evidence` is public surface, so the change would be hard to
        reverse;
    *   no comparator needs it, and saved variables already reach earlier
        responses.
*   **Reason for Rejection**: it adds public surface that nothing needs.

### Alternative I: One table step for the whole request

`I send the request:` followed by a table of method, path, header and body rows.

*   **Pros**:
    *   one step per call.
*   **Cons**:
    *   a step carries at most one docstring or table (`stepargs.go:109-122`), so
        a multi-line JSON body cannot sit next to the table;
    *   a body inside a table cell is hard to read.
*   **Reason for Rejection**: header setup steps plus a docstring body fit what
    godog allows.

The token `{{name}}` was chosen because `<x>` is Scenario Outline syntax, and
`${x}` clashes with JSON payloads and shell fixtures (`concepts_brief.md`).

## Non-Functional Requirements

*   **Security and privacy**:
    *   request header values never appear in errors or logs;
    *   URLs, bodies and saved values are unmasked (§8, R5);
    *   no saved value is written to the report in v1.
*   **Load on the system under test**:
    *   a poll sends at most ⌊within/every⌋+1 requests, and the `every` ≥ 100ms
        floor caps it at 10 requests per second per scenario;
    *   calls take the target's `max_concurrency` slot one at a time, as today.
*   **Tempo cost**:
    *   a chain fetches its trace at most once, the same as one of today's runs;
    *   a chain that never reads the trace makes no Tempo query.
*   **Rollout and rollback**:
    *   the feature is opt-in, through `base_url` and the new steps;
    *   removing them restores today's behaviour, and no stored format changes;
    *   an older binary given `base_url` fails at load with an unknown-field
        error.

## Additional Resources

*   [concepts_brief.md](../../concepts_brief.md): the brainstorm and its
    six-lens review.
*   [review/](./review/): the five stage reports and the consolidated review of
    revision 1.
*   [CLAUDE.md](../../CLAUDE.md): architecture invariants and testing rules.
*   [docs/extending/stability.md](../../docs/extending/stability.md): the public
    surface and the three steps every surface change needs.
*   [specs/016-message-ledger/](../016-message-ledger/): the ledger completeness
    contract that eventflow uses.

## Future Improvements

*   **Response headers in `core.Output`.** This would allow capturing `Location`
    or a token header (Q1). It is a public surface change.
*   **A per-call log in the report** (`result.ScenarioResult.Calls`), with an HTML
    timeline. It is a public surface change.
*   **Chains under `@runs(N>1)`.** This needs one session and one set of
    variables per sample.
*   **Chain replay**, by storing per-call outputs with the pinned run.
*   **Chains for agent and shell targets**, as multi-turn sessions under one run
    id.
*   **"Did you mean" hints** in `undefined-var` findings.
*   **Masking of saved values and query strings**, once Q1 is answered.

--------------------------------------------------------------------------------

## Detailed Implementation Plan

The plan has 26 numbered **items**. An item can touch more than one file.
"§N" means section N of the Technical Plan above.

Work runs in four slices. Every slice ends with:

*   `task ci` green;
*   `go test -tags e2e ./e2e/` green with the harness up, whenever the slice adds
    or changes step rows or changes Mentat's stdout. See the "Proving a guard"
    section of `CLAUDE.md`.

The go-test-writer agent writes behaviour changes test-first, with
table-driven tests and gomock for `core` interfaces. The item 1 refactor is done by
the go-coder agent.

**Rules that apply to every slice:**

*   **Mutation proof.** Each guard in the item 20 table, and each guard that a
    unit test protects (reserved headers, path rules, the status rule), gets
    these steps in the slice that adds its production code. The L3 guards get
    them again in slice 4 against their L3 test.
    1.  Apply the mutation the table describes.
    2.  Confirm the mutation landed (`git diff` shows it).
    3.  Confirm `go build ./...` succeeds, so a build failure is not mistaken
        for a red test.
    4.  Run the named test and watch it fail.
    5.  Revert the mutation and watch the test pass.
*   **VERIFY log.** Log each run as
    `VERIFY: Ran <test> — Result: FAIL|PASS` in
    `specs/017-http-chains/research.md`, under a heading for the slice.

### Slice 1: config, public surface and engine session

#### 1. `internal/engine/engine.go` (Modify), done first

*   **Type / Scope**: a refactor that keeps behaviour.
*   **Proposed Changes**:
    *   Move the slot-acquire code of `driveOnce` (`engine.go:407-431`) into an
        unexported helper:
        `acquireSlot(parent, run context.Context, target, phase string, budget config.RunBudget) (release func(), err error)`.
        *   It waits for the target's semaphore until `run` is done.
        *   It also does the re-check after acquiring (`engine.go:424-431`): if
            `run` is already done, it releases the slot and returns the error.
        *   Its error is `budgetTimeout(parent, run, target, phase, budget)`
            (`engine.go:461`). When that returns nil, the error is
            `engine: <phase> %q: %w` with `run.Err()`. On error it holds no
            slot.
        *   The caller calls `release()` immediately after `drv.Run` returns,
            as `engine.go:434` does today.
    *   `driveOnce` keeps its own `context.WithTimeout` (`engine.go:400-405`)
        and calls `acquireSlot(ctx, runCtx, target, "drive", budget)`.
        `Session.Call` passes phase `"call"`.
    *   Run `go test ./internal/engine/` before and after; it must pass both
        times.

#### 2. `internal/config/config.go` (Modify)

*   **Type / Scope**: config schema and validation.
*   **Proposed Changes**:
    *   Append `BaseURL string \`yaml:"base_url"\`` as the last field of `HTTP`.
    *   Implement the load-time table in §1, with those exact error strings and
        in that order. The `base_url`-on-a-non-http-adapter rule goes in the
        per-target checks before the http branch (`config.go:311-322`).
    *   Trim trailing slashes with `strings.TrimRight(u, "/")`, so
        `http://h/` becomes `http://h`.
    *   The URL check uses `url.Parse`: scheme `http` or `https`, non-empty
        `Host`, empty `RawQuery` with `ForceQuery` false, and empty
        `Fragment`.

#### 3. `internal/config/config_test.go`, `internal/config/resolve_test.go` (Modify)

*   **Type / Scope**: unit tests.
*   **Proposed Changes**:
    *   **New table-driven rows**, one per line of the §1 table:
        *   `base_url` only;
        *   `base_url` with a trailing `/` (it is trimmed);
        *   both keys;
        *   neither key;
        *   `base_url` with `method`;
        *   `base_url` without a scheme;
        *   `base_url` with `?q=1`;
        *   `base_url` with `#f`;
        *   `base_url` on adapter `shell`.
    *   **Precedence row:** `base_url` without a scheme plus `method` gives the
        `method` error, the earlier row in the table.
    *   **Updated messages:** the "neither" text changes at
        `config_test.go:941`, `config_test.go:966` and `resolve_test.go:626`.
    *   **Unchanged:** the `http.method is required` messages for `url` targets
        (`config_test.go:953`, `:979`).

#### 4. `specs/007-public-extension-api/contracts/public-surface.golden` (Modify, regenerated)

*   **Type / Scope**: the public surface record.
*   **Proposed Changes**:
    *   Regenerate with
        `MENTAT_UPDATE_GOLDEN=1 go test -run TestPublicSurfaceGolden .`
        (`surface_test.go:8`).
    *   The only allowed diff is the added line
        `field (HTTP)[03] BaseURL string`. Any other diff fails this item: fix
        the code, not the golden.

#### 5. `CHANGELOG.md` (Modify)

*   **Type / Scope**: release notes.
*   **Proposed Changes**:
    *   **Entry.** Add an `Added` entry under `[Unreleased]`: "HTTP chains
        (017): `http.base_url` and chain steps."
    *   **Content.** Name the new `HTTP.BaseURL` field, and say that an older
        binary rejects configs that use `base_url`.
    *   **Migration note.** Unkeyed `mentat.HTTP` literals no longer compile;
        convert them to keyed fields. Keyed literals are unaffected (§1).
    *   **Follow-up.** Item 26 adds the step list to this entry.

#### 6. `internal/engine/session.go` and `internal/engine/session_test.go` (Create)

*   **Type / Scope**: the engine run session and its unit tests.
*   **Proposed Changes**:
    *   **Code.** Implement §2, which covers:
        *   `TargetModes(cfg)` and `Engine.TargetModes()`, which returns
            `TargetModes(e.cfg)`, so neither `Engine` nor `build.go` changes;
        *   `BeginSession`, `Session.RunID`, `Session.URL`,
            `Session.Deadline`, `Session.Call` and `Session.Resolve`;
        *   `Request` and `ErrSessionResolved`.

        Use the exact error strings in §2.
    *   **Test seam.** Use the real http driver against an `httptest.Server`.
        gomock `Correlator` and `TraceStore` come from `internal/core/mocks`.
        *   The server records each request's method, path, headers and
            `baggage` header, and the tests assert on those records.
        *   gomock `Inject` uses `DoAndReturn` to set `spec.RunID` and
            `spec.Tags["test.run.id"]`, as the real `Inject` does
            (`correlate.go:84-98`).
        *   Use `t.Parallel()` where no state is shared.
    *   **Tests:**
        *   `Inject` is called exactly once across three `Call`s, and all
            three requests carry the same `test.run.id` baggage;
        *   an `Untraced` call carries no `baggage` header;
        *   `BeginSession` on a target whose headers set `baggage` (any case)
            returns the §2 target-baggage error, and the server receives no
            request;
        *   `Resolve` is called once; a second `Resolve` returns the cached
            result; and a `Call` after `Resolve` returns `ErrSessionResolved`;
        *   a resolve error is cached and returned again;
        *   header precedence: target `X-A: t` with request `X-A: r` sends
            `r`, and target `content-type` with request `Content-Type` sends
            the request value;
        *   reserved headers: `baggage`, `Traceparent`, `tracestate` and
            `x-scenario` are each rejected, with the canonical key in the
            error. The mixed capitalization shows that matching ignores case;
        *   URL join, table-driven: bases `http://h:1` and `http://h:1/api/v2`,
            with paths `/a`, `/a?x=1`, `a`, `/a#f` and `//evil.com://x`. The
            last three give the §2 path errors. `URL` and the URL that `Call`
            sends are the same for every row;
        *   `Deadline` returns `ok == false` for an `Unbounded` budget, and
            the start time plus the timeout otherwise;
        *   `BeginSession`, one row per §2 error: unknown target, a shell
            adapter, no `base_url`, `strict` mode, and a pinned run;
        *   a 50ms budget against a handler that sleeps 100ms gives an error
            that wraps `context.DeadlineExceeded`;
        *   `TargetModes`: one target of each kind gives the expected
            `Adapter`, `HasBaseURL` and `Strict` values, and an unknown name is
            absent from the map.

### Slice 2: chain sends, setup steps, lazy fetch and pre-check

#### 7. `internal/steps/metadata.go` (Modify)

*   **Type / Scope**: the built-in step table.
*   **Proposed Changes**:
    *   **`stepDef` field:** add `outputOnly bool`. Set it on the eight rows
        listed in §3.
    *   **Chain group:** add a contiguous "Chain" group with these four rows:

        | Pattern | Handler | Effect |
        |---|---|---|
        | `` `^I send (GET\|POST\|PUT\|PATCH\|DELETE) "([^"]+)"$` `` | `sendRequest(method, path string)` | drive |
        | `` `^I send (GET\|POST\|PUT\|PATCH\|DELETE) "([^"]+)" with body:$` `` | `sendRequestDoc(method, path string, doc *godog.DocString)` | drive |
        | `` `^the next request has header "([^"]+)" set to "([^"]*)"$` `` | `queueHeader(name, value string)` | setup |
        | `` `^the next response has status (\d{3})$` `` | `queueStatus(code int)` | setup |

    *   **Position:** the Chain group goes directly before the Extend row
        (`metadata.go:427`), which fixes its place in `docs/steps.md`.
    *   **Row text:** each row's summary states its rule. The send summary
        says "fails on a non-2xx status unless declared".
    *   **Examples**, exactly (no `{{`, because the effect probe drives each
        example as written, item 11):

        | Row | Example |
        |---|---|
        | send | `When I send GET "/things/7"` |
        | send with body | `When I send POST "/things" with body:\n  \"\"\"\n  {"name": "a"}\n  \"\"\"` |
        | header | `And the next request has header "Idempotency-Key" set to "k-1"` |
        | status | `And the next response has status 201` |
    *   **Latency summary:** the summary of the `total latency is under` row
        gains the chain sentence from §9.

#### 8. `internal/steps/chain.go` (Create)

*   **Type / Scope**: chain handlers and helpers.
*   **Proposed Changes**:
    *   **Handlers:** the four handlers from item 7.
    *   **`substitute(part, text string, vars map[string]string) (string, error)`:**
        it applies §6. `part` is one of `path`, `header` or `body`; for
        `path`, escaping switches at the first `?`.
        *   An unknown name is an error. This runtime check backs up
            `undefined-var` in case the pre-check is bypassed.
    *   **`beginCall() (k int, status int, headers map[string]string, err error)`:**
        1.  Increment `w.calls`; `k` is the new value.
        2.  Begin the session on first use.
        3.  Take and clear `pendingStatus` and `pendingHeaders`.
    *   **`finishCall(k int, method, path string, out core.Output, err error) error`:**
        sets `w.ev` and `w.evs` per the §4 call-numbering table and returns
        the error in its §4 format.
    *   **Send:** `beginCall`, substitute, `sess.Call`, the §4 status rule,
        then `finishCall`. The poll (item 18) calls `beginCall` once, loops
        over attempts, then calls `finishCall` once.
    *   **`queueHeader`:** stores the name under `http.CanonicalHeaderKey`, so
        `X-A` then `x-a` keeps only the last value.
    *   **`ensureTrace()`:** as in §4.
    *   **Error formats:** exactly as in §4.

#### 9. `internal/steps/steps.go` (Modify)

*   **Type / Scope**: world, hooks and the assertion path.
*   **Proposed Changes**:
    *   **World:** add the fields from §4.
    *   **`checkExp`:** the new signature is
        `checkExp(name, exp, sensitive, needTrace bool)`. `check` passes
        `(…, false, true)`, `checkSensitive` and `comparatorSatisfiedByDoc`
        pass `(…, true, true)`. Add `checkOutput(name, exp)` as
        `checkExp(name, exp, false, false)`.
    *   **Output-only handlers:** route the eight output-only rows through
        `checkOutput`.
    *   **`checkRuns`:** call `w.ensureTrace()` first when `w.sess != nil`.
    *   **`the run satisfies` handlers:** `runSatisfies` and `runSatisfiesDoc`
        stop calling `w.check`; they ask `NeedsTrace` (item 15) and call
        `checkExp("cel", exp, false, needs)`.
    *   **`InitializerWithBudget`:** compute
        `stepPatternsFor(resolved)` once, next to `newStepArguments(resolved)` (`steps.go:101-107`).
    *   **`sc.Before`:** call `ChainFindings` after `precompileScenario`, with
        the inputs in the §5 table. The first finding becomes
        `scenario-init: <message>`.

#### 10. `internal/steps/chain_check.go` (Create)

*   **Type / Scope**: the chain pre-check.
*   **Proposed Changes**:
    *   **`ChainFindings`:** the signature in §5, taking
        `map[string]engine.TargetMode`. There is no separate type in `steps`;
        `steps` already imports `engine` (`precheck.go:12`).
    *   **`ChainCEL`:** the narrow interface. In slice 2 its only method is
        `NeedsTrace(expr) (bool, error)`; item 18 adds the others.
    *   **Getting `ChainCEL`:** a helper `chainCEL(eng PrecheckEngine)
        (ChainCEL, error)` does the `Comparator("cel")` assertion. It returns
        the §5 hard error on failure.
    *   **Slice 2 classes:** every §5 class except `bad-cel`, with the §5
        message templates. In slice 2, `undefined-var` and `bad-placeholder`
        check only send paths, header values and send body docstrings. Item 18 adds `bad-cel` and
        extends `undefined-var` to poll paths and capture order, still skipping
        poll conditions, and adds a test that `body.m == "{{ready}}"` in a poll
        condition is not a finding.
    *   **Failure scope:** `cel` is a built-in that cannot be replaced
        (`build.go:266`), so a `chainCEL` failure is an invariant breach. At
        run time it fails every scenario; `mentat validate` reports it once as
        a `chain-precheck` finding and skips `ChainFindings` for the run.

#### 11. `internal/steps/norun_test.go` (Modify)

*   **Type / Scope**: the effect probe, `TestStepEffectsMatchWhatHandlersDo`
    (`norun_test.go:246-292`).
*   **Proposed Changes**:
    *   **Probe server:** it answers `200 {"status":"shipped"}`, so a poll ends
        on its first attempt.
    *   **Probe target:** add a target `api` whose `base_url` is the server URL.
        Chain-group rows start with `w.target = "api"`; other rows keep
        `"web"`.
    *   **Arguments:** for Chain-group rows, the probe takes the handler's
        arguments from the row's own `example`: it drops the first word (the
        Gherkin keyword), keeps only the first line, and matches the rest
        against the row's pattern. Integers are parsed with `strconv.Atoi`,
        and the docstring is `{}`.
    *   **Observed effect:**
        *   drive when `len(w.evs) > 0` or `w.calls > 0`;
        *   setup when `w.target` is no longer the starting value, or when
            `pendingHeaders` or `pendingStatus` is set;
        *   otherwise assert.
    *   **Group check:** `norun_test.go:287` checks only `group == "Drive"`.
        Add a second condition: a row whose pattern starts with `^I send ` or
        `^I poll ` must not be `effectAssert`. The capture row is in the Chain
        group and is an assert by design, so the check is by pattern, not by
        group.

#### 12. `internal/steps/stepargs_test.go`, `internal/steps/stepargs.go`, `internal/steps/metadata_test.go` (Modify)

*   **Type / Scope**: existing guards that count rows or check overlap.
*   **Proposed Changes**:
    *   **`stepargs_test.go:117` counts:**
        *   today: `{"docstring": 9, "data table": 2, "": 29}`;
        *   after slice 2: `{"docstring": 10, "data table": 2, "": 32}`;
        *   after slice 3: `{"docstring": 10, "data table": 2, "": 34}`.
    *   **`stepargs.go:131`:** update the comment that says "the totals stay
        29".
    *   **`metadata_test.go`:** the overlap gates (`:324`, `:471`) must pass
        for the new rows. If `Intersects` reports an overlap or refuses a
        pattern, change the new pattern, not the decider.
    *   **Routing test:** add a table test over every row with
        `effect == effectAssert`, except the capture row (item 18) and the two
        `the run satisfies` rows.
        *   **Priming:** each row runs in a world that has made one successful
            send to an `httptest` server, with a gomock `Correlator` whose
            `Resolve` returns `happyTrace()`.
        *   **Arguments:** taken from the row's example, as in item 11.
        *   **Oracle:** the row makes zero `Resolve` calls if and only if
            `outputOnly` is set.
        *   **The two `the run satisfies` rows** get fixed expressions:
            `status == 200` makes zero `Resolve` calls, and `tokens < 10`
            makes one.

#### 13. `internal/steps/chain_test.go`, `internal/steps/chain_check_test.go` (Create)

*   **Type / Scope**: unit tests.
*   **Setup:** an `httptest` SUT, the gomock `Correlator` and `TraceStore`
    (with `Inject` set up through `DoAndReturn` as in item 6), and
    `engine.Build`, as in `norun_test.go:249-262`.
*   **Proposed Changes**:
    *   **`substitute`:** table-driven per part:
        *   `a/b?c` in a path value before `?` → `a%2Fb%3Fc`;
        *   `.` and `..` as a path value → error, and no request is sent;
        *   `3` and `true` outside a JSON string in a body → inserted as is;
            `0,true` and `abc` there → error;
        *   `a b&c` after `?` → `a+b%26c`;
        *   CR or LF in a header value → the §4 line-break error;
        *   `"` and `\` inside a JSON string in a body → `\"` and `\\`;
        *   `"\{{id}}"` in a body → the unpaired-backslash error;
            `"\\{{id}}"` with `id` = `n` → `"\\n"`;
        *   a bare `{{` → the §4 placeholder error;
        *   an unknown name → the §4 "is not defined" error.
    *   **Status rule:**
        *   a 404 with no declaration fails with the §4 message;
        *   a declared 404 passes;
        *   a declared 201 that receives 200 fails.
    *   **Numbering and evidence:** one row per line of the §4 call-numbering
        table, checking `#k`, `w.calls` and the evidence fields.
    *   **Lazy fetch:**
        *   output-only assertions make zero `Resolve` calls;
        *   two trace assertions make exactly one;
        *   `the runs satisfy` in a chain makes one.
    *   **Header values:** a header value set through a setup step never
        appears in any error text, including the `unused-request-setup`,
        `chain-target`, `undefined-var` and `bad-placeholder` findings for
        that step.
    *   **`ChainFindings`:** one case per slice 2 class, run with a `Source`
        that has lines (asserting `Line`) and with `Source{}`. Also a case
        where the cel comparator does not implement `ChainCEL`.

#### 14. `internal/steps/suite.go`, `run.go`, `cmd/mentat/validate.go`, `cmd/mentat/validate_test.go` (Modify)

*   **Type / Scope**: validator wiring.
*   **Proposed Changes**:
    *   **`suite.go`:** add `TargetModes map[string]engine.TargetMode` to
        `SuiteCheck`. `Feature` (`suite.go:111-140`) calls `ChainFindings` for
        each pickle:
        *   it passes `s.TargetModes` when `CheckTargets` is set, and nil
            otherwise;
        *   it passes `chainCEL(s.Engine)`. If that fails, it adds one finding
            of class `chain-precheck`.
    *   **`run.go:531` (repo root, package `mentat`):** set
        `TargetModes: eng.TargetModes()`; `eng` is already built there.
    *   **`cmd/mentat/validate.go`:** `cfg` is in scope only inside the config
        if/else chain (`validate.go:111-131`). Declare
        `var modes map[string]engine.TargetMode` before the chain at `:108`,
        set `modes = engine.TargetModes(cfg)` in the last `else` branch next to
        the `known` loop (`:118-120`), and pass `TargetModes: modes` at
        `:167`. It stays nil when the config fails to load.
    *   **`validate_test.go`:**
        *   add a chain scenario that uses `{{nope}}` to `defectsFeature`
            (`:47-58`);
        *   add a target `api` with `base_url` to the seeded config (`:95`);
        *   add `undefined-var` to the class list (`:133`);
        *   add its line to `wantLines` (`:145-154`).

        Deleting the `ChainFindings` call in `Feature` must then make
        `TestValidateCollectsAllFindings` fail.

#### 15. `internal/comparator/cel.go` and its tests (Modify)

*   **Type / Scope**: CEL support that slice 2 needs.
*   **Proposed Changes**:
    *   Add `NeedsTrace(expr) (bool, error)`. It compiles the expression
        through the existing bool cache and reports whether any reference is
        in `traceVars`.
    *   Tests, as a table:
        *   `status == 200` → false;
        *   `tokens < 10` → true;
        *   `answer == "x"` → false;
        *   a syntax error → an error.

#### 16. `docs/steps.md` (Modify, generated) and the stdout goldens (Modify only if a golden test fails)

*   **Type / Scope**: generated docs and goldens.
*   **Proposed Changes**:
    *   **`docs/steps.md`:** from the repo root, run
        `go generate ./cmd/mentat/`, which uses the directive at
        `cmd/mentat/steps_cmd.go:3`. Never edit the file by hand.
    *   **Goldens:** run `TestGoldenHermeticStdout`
        (`mentat_golden_test.go:70`) and `TestGoldenStdoutSilentByDefault`
        (`e2e/golden_test.go:64`, e2e tag).
        *   Update `testdata/golden-hermetic.txt` or
            `cmd/mentat/testdata/golden-green.txt` only if every changed line
            comes from a new Chain row. `MENTAT_UPDATE_GOLDEN=1` regenerates
            the hermetic golden (`mentat_golden_test.go:28`);
            `golden-green.txt` has no update switch (`e2e/golden_test.go:64-77`)
            and is regenerated by hand from the e2e run's output.
        *   A change in how an existing scenario renders breaks G5: fix the
            code, not the golden.

### Slice 3: capture and poll

#### 17. `internal/cel/cel.go`, `internal/comparator/cel.go` and their tests (Modify)

*   **Type / Scope**: the CEL value mode.
*   **Proposed Changes**:
    *   **`internal/cel/cel.go`:**
        *   add a type `ValueProgram` with
            `Eval(vars map[string]any) (any, error)` and
            `References() []string`;
        *   add `CompileValue(expr) (*ValueProgram, error)`. It shares the
            environment with `Compile` and accepts a `dyn` or scalar output
            type;
        *   `Program` stays bool-only. `internal/cel` still imports nothing
            from `core` or `trace` (`cel.go:27-29`).
    *   **`internal/comparator/cel.go`:**
        *   **Cache:** add a second cache,
            `values map[string]*cel.ValueProgram`, guarded like `programs`.
            A capture and a `the run satisfies` step with the same text never
            share an entry.
        *   **`CompileCapture(expr) error`:** compiles with `CompileValue` and
            rejects any `traceVars` reference and any expression that is not
            a selection (§6), by walking the checked AST: only identifier,
            select and `_[_]` with a literal second argument are allowed.
        *   **`CompilePoll(expr) error`:** compiles as `the run satisfies`
            does, and rejects `traceVars` references.
        *   **`Capture(expr string, out core.Output) (string, error)`:** binds
            through `bindVars`, with `body` from `parseBodyExact`, and applies
            §6's type rules.
    *   **Tests:**
        *   `body.orderId` as `"abc"` → `"abc"`; as `42.0` → `"42"`;
        *   body fixtures:
            *   `{"n": 9007199254740993}` → `"9007199254740993"`;
            *   `{"n": 1e2}` → `"100"`;
            *   `{"n": 9223372036854775808}` → error;
            *   `{"n": 1.0000000000000001}` → error;
            *   `{"n": 1.5}` → error;
            *   `int(double(body.n))` on `{"n": 9007199254740993}` →
                rejected at compile as not a selection;
            *   `body.n * 2.0` → rejected at compile as not a selection;
            *   `body.items[0].id` and `body["order-id"]` → accepted;
        *   null, list and map results → errors;
        *   a missing key → error;
        *   a body that is not JSON → error;
        *   `tokens` in a capture → rejected as a trace variable;
        *   the literal `[1, 2]` → rejected at compile as not a selection;
        *   `body.list` holding `[1, 2]` → rejected at evaluation as a list.

#### 18. `internal/steps/metadata.go`, `internal/steps/chain.go`, `internal/steps/chain_check.go`, `internal/steps/steps.go` (Modify)

*   **Type / Scope**: the capture and poll rows.
*   **Proposed Changes**:
    *   **Rows:** add them inside the Chain group:

        | Pattern | Handler | Effect |
        |---|---|---|
        | `` `^I save "([A-Za-z_][A-Za-z0-9_]*)" from (.+)$` `` | `capture(name, expr string)` | assert, `outputOnly` |
        | `` `^I poll (GET\|POST\|PUT\|PATCH\|DELETE) "([^"]+)" every (\S+) within (\S+) until (.+)$` `` | `poll(method, path, every, within, cond string)` | drive |

        Durations arrive as strings and are parsed in the handler, so the
        effect probe needs no `time.Duration` support. Examples, exactly:
        `And I save "id" from body.id` and
        `When I poll GET "/things/7" every 100ms within 1s until body.status == "shipped"`.
    *   **Poll handler:** implements §7, including the timeout format.
        *   It calls `beginCall` once (one `#k`), loops over the attempts with
            `Untraced: true` and the taken headers, then calls `finishCall`
            once. It never applies the status rule.
        *   Each failure follows the §4 call-numbering table.
    *   **Clock:**
        *   add `w.now func() time.Time` and
            `w.sleep func(ctx context.Context, d time.Duration) error`;
        *   add an unexported `initOption` type and option
            `withClock(now, sleep)`. The body of `InitializerWithBudget`
            (`steps.go:97`) moves into an unexported
            `initializer(eng, col, budget, abort, opts ...initOption)`. The
            exported function calls it with no options, so its signature does
            not change;
        *   `runOneScenario` (`norun_test.go:50`, which today calls
            `InitializerWithCollector`) gains `opts ...initOption` and calls
            `initializer` with them;
        *   when the fields are nil, the poll handler uses `time.Now` and a
            sleep that returns `ctx.Err()` as soon as `ctx` is done.
    *   **`ChainCEL`:** add `CompileCapture(expr) error`,
        `CompilePoll(expr) error` and
        `Capture(expr string, out core.Output) (string, error)`. The capture
        handler calls `Capture` through it.
    *   **`chain_check.go`:**
        *   extend `undefined-var` to poll paths and capture order;
        *   add `bad-cel` for capture and poll expressions.
    *   **Effect probe (item 11):** add the poll row to the group check.
    *   **Mutation proofs:** run the steps at the top of this plan for each
        slice 3 guard:
        *   the poll timeout;
        *   the `every` lower limit;
        *   untraced poll attempts;
        *   rejecting null, list and map captures;
        *   rejecting trace variables in captures;
        *   `bad-cel`.
    *   **Docs and goldens:** repeat item 16.

#### 19. `internal/steps/chain_test.go` (Modify)

*   **Type / Scope**: unit tests.
*   **Proposed Changes**:
    *   **Capture:**
        *   a value is stored and substituted into a later path;
        *   a null result fails;
        *   saving the same name twice overwrites it.
    *   **Poll**, using the fake clock:
        *   the condition is met on the third attempt;
        *   a 404, then a 200 that meets the condition → passes;
        *   an evaluation error on a 2xx response fails at once;
        *   a transport error fails at once;
        *   a timeout yields the exact §7 message with its status counts;
        *   `every 50ms` is rejected;
        *   `within` not greater than `every` is rejected;
        *   attempts reach the `httptest` server with no `baggage` header;
        *   a pending header is sent on every attempt.
    *   **`ChainFindings`:** add cases for the slice 3 parts of `undefined-var`
        and `bad-cel`.

### Slice 4: L3 proof, eventflow and docs

#### 20. `internal/steps/chain_meta_test.go` (Create)

*   **Type / Scope**: hermetic L3 meta-tests, run in `task ci`.
*   **Harness:**
    *   **Driver:** each test drives a scenario through `engine.Build` plus
        `runOneScenario` (`norun_test.go:50-73`). `mentat.Run` cannot be used:
        the root package imports `internal/steps`, so the import would be a
        cycle.
    *   **Correlator:** the real
        `correlate.New(seqID, correlate.PollConfig{Interval: time.Millisecond, StableFor: 1, Timeout: time.Second})`.
        `seqID` returns `r1`, `r2` and so on.
    *   **Config:** the exact literal, passed through `mustResolve`
        (`resolve_helper_test.go:11`):

        ```go
        config.Config{OTLPEndpoint: "x", Targets: map[string]config.Target{"api": {
            Adapter: "http", HTTP: config.HTTP{BaseURL: srv.URL}, MaxConcurrency: 1,
            Completeness: config.Completeness{SettleRaw: "0s"},
        }}}
        ```

        `SettleRaw: "0s"` matters: with no completeness block an http target
        settles for 5s (`config.go:194-197`), longer than the correlator's 1s
        timeout, and guard (a) would fail before any mutation.
    *   **Store:** a `recordingStore` behind the generated `MockTraceStore`, which
        delegates all four `core.TraceStore` methods (`core.go:297-311`): `Query`, `FetchPayload`,
        `DecodePayload` and `Caps`.
        *   It holds `map[string]*trace.Trace` under a mutex. Each method takes
            the lock, builds `store.NewInMemStore(m)` over the map, and
            delegates to it while still holding the lock, so the canonical payload encoding
            and the Roots re-aliasing (`filestore.go:115-165`) are reused, not
            copied.
        *   The `httptest` handler reads `test.run.id` from each request's
            `baggage` header and appends one root span, named after the
            request (for example `POST /things`), to that run's trace.
        *   The mock accepts any number of calls, because these tests check spans.
    *   **Request log:** the handler also counts requests that carry
        `test.run.id`.
    *   **Guard (g) server:** `GET /things/7` keeps a counter and answers
        `{"status":"pending"}` on the first two requests and
        `{"status":"shipped"}` from the third on.
    *   **Clock:** guard (d) passes a fake clock as
        `runOneScenario(t, eng, feature, withClock(now, sleep))` (item 18).
    | Guard | Scenario | Expected result (unmutated) | Mutation that must make the test fail |
    |---|---|---|---|
    | (a) one run id per chain | two traced `POST /things`, then `exactly 2 spans match "span.name=POST /things"` | passes | `Session.Call` calls `cor.Inject` on every call; the check then fails with `found 1` |
    | (b) undeclared status | a send to a path the SUT answers with 404, with no declaration | fails with the §4 "expected 2xx" message | remove the status rule in the send handler |
    | (c) undefined variable | `I send GET "/x/{{nope}}"` with no capture | fails at scenario-init with `undefined-var`, and the SUT counts 0 requests | remove the `undefined-var` rule |
    | (d) poll timeout | a poll whose condition never holds, using the fake clock | fails with the §7 "timed out after" message | the poll returns success at the deadline |
    | (e) reserved header | `the next request has header "baggage" set to "x"`, then a send | fails with `request header "Baggage" is reserved` | remove the reserved-header check |
    | (f) drive after trace | a send after `no span has status "ERROR"` | fails at scenario-init with `drive-after-trace` | remove the `drive-after-trace` rule |
    | (g) untraced poll | a POST, then a poll that meets its condition on the third attempt | passes; exactly 1 request carries `test.run.id` | drop `Untraced: true` in the poll handler; the count becomes 4 |

#### 21. `tracelab/eventflow/mentat.yaml` (Modify)

*   **Type / Scope**: lab config.
*   **Proposed Changes**:
    *   Add a target `eventflow-api` with `adapter: http` and
        `base_url: "http://localhost:8090"`.
    *   Copy `max_concurrency: 8`, `completeness: { mode: ledger }` and the
        `Content-Type` header from the existing `eventflow` target.
    *   Leave the `eventflow` target unchanged.

#### 22. `tracelab/eventflow/features/chain.feature` (Create)

*   **Type / Scope**: the live behaviour spec.
*   **Ordering rule:** in `@chain_declined`, the causal check
    (`the service "shipping" is never called`) comes before the status check.
    Under `ship_unpaid`, payment and shipping race (`orders.feature:17-18`).
    The race decides which status the poll sees, but never whether `shipping`
    ran.
*   **Exact text:**

```gherkin
Feature: Chained requests against the order flow

  @chain_shipped
  Scenario: a paid order can be read back as shipped
    Given the service target "eventflow-api"
    And the next response has status 202
    When I send POST "/orders" with body:
      """
      {"sku": "widget", "quantity": 1, "card": "tok_ok"}
      """
    And I save "id" from body.orderId
    And I poll GET "/orders/{{id}}" every 200ms within 20s until body.status in ["shipped", "rejected", "cancelled"]
    Then the response body json-contains:
      """
      {"status": "shipped"}
      """
    And exactly 1 span matches "span.name=card.charge, charge.outcome=captured"
    And exactly 1 span matches "span.name=shipment.create"
    And the services are called in order:
      | api          |
      | inventory    |
      | payment      |
      | shipping     |
      | notification |

  @chain_declined
  Scenario: a declined order is never shipped and ends cancelled
    Given the service target "eventflow-api"
    And the next response has status 202
    When I send POST "/orders" with body:
      """
      {"sku": "widget", "quantity": 1, "card": "tok_declined"}
      """
    And I save "id" from body.orderId
    And I poll GET "/orders/{{id}}" every 200ms within 20s until body.status in ["shipped", "rejected", "cancelled"]
    Then the service "shipping" is never called
    And the response body json-contains:
      """
      {"status": "cancelled"}
      """

  @chain_rejected
  Scenario: a sold-out order ends rejected
    Given the service target "eventflow-api"
    And the next response has status 202
    When I send POST "/orders" with body:
      """
      {"sku": "sold-out", "quantity": 1, "card": "tok_ok"}
      """
    And I save "id" from body.orderId
    And I poll GET "/orders/{{id}}" every 200ms within 20s until body.status in ["shipped", "rejected", "cancelled"]
    Then the response body json-contains:
      """
      {"status": "rejected"}
      """

  @chain_missing
  Scenario: an unknown order is a declared 404
    Given the service target "eventflow-api"
    And the next response has status 404
    When I send GET "/orders/does-not-exist"
    Then the response status is 404
```

#### 23. `tracelab/eventflow/verify.sh` (Modify)

*   **Type / Scope**: the lab's defect matrix.
*   **Proposed Changes**:
    *   **`sed` and `grep`:**
        *   extend the `sed` at `verify.sh:19-20` with
            `-e "s#\"http://localhost:8090\"#\"http://localhost:${api_port}\"#"`;
        *   extend the guard `grep` at `verify.sh:21` with
            `&& grep -q "\"http://localhost:${api_port}\"" "$cfg"`.
    *   **`suite()`:**
        *   it becomes `suite FEATURE [mentat flags]`. Its body starts with
            `local feature="$1"; shift`, and line 41 becomes, exactly:
            `"$tmp/mentat" run -concurrency 8 -report-json "$tmp/report.json" "$@" "$feature" >"$tmp/run.log" 2>&1 || true`;
        *   the call sites at lines 56, 65, 86 and 93 pass
            `features/orders.feature`.
    *   **Healthy check:** after the existing one, add a second check labelled
        `healthy chain.feature`. It requires `features/chain.feature` to pass
        in full.
    *   **`CASES`:**
        *   add a fifth column, `feature`: the loop at `verify.sh:63` becomes
            `while IFS='|' read -r bug tag want alone feature; do`, and runs
            `suite "${feature:-features/orders.feature}" …`;
        *   the existing rows leave it empty;
        *   new rows:

            ```text
            ship_unpaid|@chain_declined|shipping||features/chain.feature
            late_ship_unpaid|@chain_declined|shipping|alone|features/chain.feature
            oversell|@chain_rejected|rejected||features/chain.feature
            ```

        *   **Why each `want` matches:**
            *   `shipping` comes from `the service "shipping" is never called`,
                which runs first in `@chain_declined` (item 22), so it is the
                first failure regardless of the race outcome;
            *   `rejected` comes from the json-subset message, which quotes the
                wanted body (`internal/comparator/matchers.go:147`).
    *   **Recording:** record, in `research.md`, the failure reason that
        `verify.sh` prints for each new `CASES` row on its first run.

#### 24. `docs/extending/driver.md` (Modify)

*   **Type / Scope**: extension docs.
*   **Proposed Changes**: add a paragraph stating:
    *   chain steps drive the driver registered for the `http` adapter, once
        per call;
    *   an empty `RunSpec.RunID` means the call must carry no correlation.

#### 25. `specs/017-http-chains/spec.md` (Modify), `specs/017-http-chains/research.md` (Create)

*   **Type / Scope**: the design record.
*   **Proposed Changes**:
    *   **`spec.md`:** set the status to Implemented when slice 4 lands, and
        record any deviation inline.
    *   **`research.md`:**
        *   the VERIFY log;
        *   the `Intersects` results for the new patterns;
        *   the first `verify.sh` reasons;
        *   confirmation that the ledger wait brings the delayed
            `late_ship_unpaid` shipment into the forest.

#### 26. `docs/feature-history.md`, `CLAUDE.md`, `CHANGELOG.md` (Modify)

*   **Type / Scope**: retrospective and standing rules.
*   **Proposed Changes**:
    *   **`docs/feature-history.md`:** a 017 entry covering:
        *   what was measured;
        *   results that differed from the plan;
        *   the rules learned.
    *   **`CLAUDE.md`:** under "Standing rules from shipped features", add a
        **Chains** block with four rules:
        *   a session has one run id;
        *   poll attempts are untraced;
        *   `outputOnly` defaults to false, meaning the row reads the trace;
        *   chain steps never share a scenario with the existing drive steps.
    *   **`CHANGELOG.md`:** extend the entry from item 5 with the step list.

### Verification Plan

*   **Build**: `go build ./...` and `go vet -tags e2e ./e2e/`.
*   **Unit and L3 tests**: `go test ./...`. Mutation proofs follow the rule at
    the top of this plan.
*   **Lint**: `gofmt -l .` prints nothing, and `golangci-lint run` reports zero
    findings.
*   **Coverage**: at least 80% per package for `internal/config`,
    `internal/engine`, `internal/steps`, `internal/comparator` and
    `internal/cel`, checked with the `/coverage` skill.
*   **E2E**: `task harness-up`, then `go test -tags e2e ./e2e/`. There is no new
    e2e file; this run guards the goldens and the existing scenarios.
*   **Live**: `tracelab/eventflow/verify.sh` prints no `WRONG` line.
*   **G5 baseline**:
    1.  Before slice 1, run `verify.sh` on `main` and save its output.
    2.  After slice 4, compare per line for `orders.feature`: the same
        `ok`/`WRONG` status and label, and a reason that still contains that
        row's `want` text. Reasons carry measured values (latencies, counts),
        so they are not compared byte for byte.
    3.  The only new lines allowed are the `healthy chain.feature` check and
        the three new `CASES` rows.
