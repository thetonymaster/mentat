# 017 HTTP chains: research and verification log

Each mutation proof is logged as `VERIFY: Ran <test> — Result: FAIL|PASS`, under a
heading for its ticket.

## G5 baseline: eventflow before any chain work

`tracelab/eventflow/verify.sh` ran on 2026-12-30 with the tree and binary at `829973f`
(`origin/main`), before any 017 code. Full output, with the exit code as its last line:
[research/verify-baseline.txt](./research/verify-baseline.txt). Ticket #73 compares its
`orders.feature` lines against this file by status, label and `want` text, not byte for
byte, because reasons carry measured values.

## Ticket #66: engine slot refactor

- VERIFY: Ran `go test ./internal/engine/ -race -count=1` before the refactor — Result: PASS
- VERIFY: Ran `go test ./internal/engine/ -race -count=1` after the refactor, no test changed — Result: PASS
- No committed test covered a run-budget timeout while waiting for a slot. A throwaway
  probe ran against the old and new `engine.go` (30ms budget with the slot full, 1ns
  budget with the slot free, 20 iterations each). Both gave the same error,
  `engine: drive "sut": run timeout after 30ms (phase: drive): context deadline exceeded`,
  and held no slot afterwards. Ticket #67 adds a permanent test.

## Ticket #67: chain sends as one run

Mutation proofs. For each: the mutation was applied, `git diff` showed it, `go build ./...`
succeeded, the named test failed with the quoted message, and it passed after the revert.
`(a)` and `(b)` are the guards of the spec's item 20 table; the other names describe the
mutation. Messages are cut at 170 characters.

- drop the url/base_url exclusivity rule
  - VERIFY: Ran `TestLoadHTTPBaseURL/both_keys` — Result: FAIL (config_test.go:1094: Load error = target "api": http.method "GET" is not used with http.base_url; each chain step names its method, want "target \"api\": http.url and htt)
  - VERIFY: Ran `TestLoadHTTPBaseURL/both_keys` after the revert — Result: PASS
- drop the method-with-base_url rule
  - VERIFY: Ran `TestLoadHTTPBaseURL/base_url_with_method` — Result: FAIL (config_test.go:1094: Load error = <nil>, want "target \"api\": http.method \"GET\" is not used with http.base_url; each chain step names its method")
  - VERIFY: Ran `TestLoadHTTPBaseURL/base_url_with_method` after the revert — Result: PASS
- accept any base_url
  - VERIFY: Ran `TestLoadHTTPBaseURL/no_scheme` — Result: FAIL (config_test.go:1094: Load error = <nil>, want "target \"api\": http.base_url \"localhost/api\": expected an absolute http(s) URL with no query or fragment")
  - VERIFY: Ran `TestLoadHTTPBaseURL/no_scheme` after the revert — Result: PASS
- drop the empty-fragment check
  - VERIFY: Ran `TestLoadHTTPBaseURL/empty_fragment` — Result: FAIL (config_test.go:1094: Load error = <nil>, want "target \"api\": http.base_url \"http://h#\": expected an absolute http(s) URL with no query or fragment")
  - VERIFY: Ran `TestLoadHTTPBaseURL/empty_fragment` after the revert — Result: PASS
- accept base_url on any adapter
  - VERIFY: Ran `TestLoadHTTPBaseURL/adapter_that_is_not_http` — Result: FAIL (config_test.go:1094: Load error = <nil>, want "target \"api\": http.base_url is set but adapter is \"shell\"")
  - VERIFY: Ran `TestLoadHTTPBaseURL/adapter_that_is_not_http` after the revert — Result: PASS
- acquireSlot keeps the slot when the budget is spent
  - VERIFY: Ran `TestDriveTimesOutWaitingForASlot/slot_is_free` — Result: FAIL (engine_test.go:2384: 1 slots held after a timed-out drive, want 0)
  - VERIFY: Ran `TestDriveTimesOutWaitingForASlot/slot_is_free` after the revert — Result: PASS
- acquireSlot does not name the run budget
  - VERIFY: Ran `TestDriveTimesOutWaitingForASlot/slot_is_full` — Result: FAIL (engine_test.go:2378: Drive error = engine: drive "sut": context deadline exceeded, want "engine: drive \"sut\": run timeout after 30ms (phase: drive): context deadline ex)
  - VERIFY: Ran `TestDriveTimesOutWaitingForASlot/slot_is_full` after the revert — Result: PASS
- single drive accepts a base_url target
  - VERIFY: Ran `TestSingleDriveRefusesABaseURLTarget` — Result: FAIL (engine.go:383: Unexpected call to MockCorrelator.Inject)
  - VERIFY: Ran `TestSingleDriveRefusesABaseURLTarget` after the revert — Result: PASS
- BeginSession accepts any adapter
  - VERIFY: Ran `TestBeginSessionRefuses/adapter_is_not_http` — Result: FAIL (session_test.go:183: BeginSession error = engine: target "api": chain steps need http.base_url, want "engine: target \"api\": chain steps need adapter http, got \"shell\")
  - VERIFY: Ran `TestBeginSessionRefuses/adapter_is_not_http` after the revert — Result: PASS
- BeginSession accepts a target without base_url
  - VERIFY: Ran `TestBeginSessionRefuses/no_base_url` — Result: FAIL (session.go:95: Unexpected call to MockCorrelator.Inject)
  - VERIFY: Ran `TestBeginSessionRefuses/no_base_url` after the revert — Result: PASS
- BeginSession accepts a strict target
  - VERIFY: Ran `TestBeginSessionRefuses/strict_completeness` — Result: FAIL (session.go:95: Unexpected call to MockCorrelator.Inject)
  - VERIFY: Ran `TestBeginSessionRefuses/strict_completeness` after the revert — Result: PASS
- BeginSession accepts a pinned engine
  - VERIFY: Ran `TestBeginSessionRefuses/pinned_run` — Result: FAIL (session.go:95: Unexpected call to MockCorrelator.Inject)
  - VERIFY: Ran `TestBeginSessionRefuses/pinned_run` after the revert — Result: PASS
- BeginSession accepts a target baggage header
  - VERIFY: Ran `TestBeginSessionRefuses/target_sets_baggage` — Result: FAIL (session.go:95: Unexpected call to MockCorrelator.Inject)
  - VERIFY: Ran `TestBeginSessionRefuses/target_sets_baggage` after the revert — Result: PASS
- URL accepts a relative path
  - VERIFY: Ran `TestSessionURL/relative_path$` — Result: FAIL (session_test.go:221: URL error = <nil>, want "engine: path \"a\" must start with \"/\"")
  - VERIFY: Ran `TestSessionURL/relative_path$` after the revert — Result: PASS
- URL accepts "://"
  - VERIFY: Ran `TestSessionURL/other_host` — Result: FAIL (session_test.go:221: URL error = <nil>, want "engine: path \"//evil.com://x\" must not contain \"://\"")
  - VERIFY: Ran `TestSessionURL/other_host` after the revert — Result: PASS
- URL accepts "#"
  - VERIFY: Ran `TestSessionURL/fragment` — Result: FAIL (session_test.go:221: URL error = <nil>, want "engine: path \"/a#f\" must not contain \"#\"")
  - VERIFY: Ran `TestSessionURL/fragment` after the revert — Result: PASS
- Call accepts reserved headers
  - VERIFY: Ran `TestSessionRejectsReservedHeaders` — Result: FAIL (session_test.go:350: Call error = <nil>, want "engine: request header \"X-Scenario\" is reserved for correlation")
  - VERIFY: Ran `TestSessionRejectsReservedHeaders` after the revert — Result: PASS
- request headers keep their own case
  - VERIFY: Ran `TestSessionRequestHeadersOverrideTargetHeaders` — Result: FAIL (session_test.go:333: header X-A = "t", want "r")
  - VERIFY: Ran `TestSessionRequestHeadersOverrideTargetHeaders` after the revert — Result: PASS
- Untraced is ignored
  - VERIFY: Ran `TestSessionUntracedCallCarriesNoRunID` — Result: FAIL (session_test.go:299: untraced call carries baggage ["test.run.id=run-1"])
  - VERIFY: Ran `TestSessionUntracedCallCarriesNoRunID` after the revert — Result: PASS
- Call accepts a resolved session
  - VERIFY: Ran `TestSessionResolvesOnce` — Result: FAIL (session_test.go:502: Call after Resolve = <nil>, want ErrSessionResolved)
  - VERIFY: Ran `TestSessionResolvesOnce` after the revert — Result: PASS
- Resolve does not cache
  - VERIFY: Ran `TestSessionResolvesOnce` — Result: FAIL (engine.go:90: Unexpected call to MockCorrelator.Resolve)
  - VERIFY: Ran `TestSessionResolvesOnce` after the revert — Result: PASS
- the run budget does not bound the session
  - VERIFY: Ran `TestSessionRunBudgetCoversEveryCall|TestSessionBudgetCoversResolve` — Result: FAIL (session_test.go:406: Call error = <nil>, want one that wraps context.DeadlineExceeded)
  - VERIFY: Ran `TestSessionRunBudgetCoversEveryCall|TestSessionBudgetCoversResolve` after the revert — Result: PASS
- Call keeps its slot
  - VERIFY: Ran `TestSessionHoldsTheSlotOnlyDuringACall` — Result: FAIL (session_test.go:437: 1 slots held after a call)
  - VERIFY: Ran `TestSessionHoldsTheSlotOnlyDuringACall` after the revert — Result: PASS
- (a) Call injects a run id every time
  - VERIFY: Ran `TestSessionCallsShareOneRunID` — Result: FAIL (session.go:166: Unexpected call to MockCorrelator.Inject)
  - VERIFY: Ran `TestSessionCallsShareOneRunID` after the revert — Result: PASS
- (a) the same mutation, L3
  - VERIFY: Ran `TestChainMeta/\(a\)` — Result: FAIL (chain_meta_test.go:188: scenario failed: ["shape failed: expected exactly 2 spans matching {span.name=POST /things}, found 1"])
  - VERIFY: Ran `TestChainMeta/\(a\)` after the revert — Result: PASS
- (b) drop the status rule, L3
  - VERIFY: Ran `TestChainMeta/\(b\)` — Result: FAIL (chain_meta_test.go:191: Pass = true, reasons = ""; want a failure containing "call #2: GET http://127.0.0.1:PORT/missing returned 404, expected 2xx")
  - VERIFY: Ran `TestChainMeta/\(b\)` after the revert — Result: PASS
- a chain runs under @runs(N>1)
  - VERIFY: Ran `TestChainIsRefusedAtRunTime/several_runs` — Result: FAIL (chain_test.go:140: Pass = true, reasons = ""; want a failure with "call #1: POST /things: @runs(3): chain scenarios run once; remove the tag or set @runs(1)")
  - VERIFY: Ran `TestChainIsRefusedAtRunTime/several_runs` after the revert — Result: PASS
- a send follows an existing drive step
  - VERIFY: Ran `TestChainIsRefusedAtRunTime/send_after_an_existing_drive_step` — Result: FAIL (chain_test.go:140: Pass = true, reasons = ""; want a failure with "call #1: POST /things: an existing drive step cannot share a scenario with chain steps")
  - VERIFY: Ran `TestChainIsRefusedAtRunTime/send_after_an_existing_drive_step` after the revert — Result: PASS
- an existing drive step follows a send
  - VERIFY: Ran `TestChainIsRefusedAtRunTime/existing_drive_step_after_a_send` — Result: FAIL (chain_test.go:140: Pass = false, reasons = "engine: target \"api\" uses http.base_url; use \"I send METHOD \\\"/path\\\"\" instead"; want a failure with "an existing driv)
  - VERIFY: Ran `TestChainIsRefusedAtRunTime/existing_drive_step_after_a_send` after the revert — Result: PASS
- the target changes during a chain
  - VERIFY: Ran `TestChainIsRefusedAtRunTime/target_step_after_a_send` — Result: FAIL (chain_test.go:140: Pass = true, reasons = ""; want a failure with "target \"web\": this scenario already sends its requests to \"api\"; use one target step, before the fi)
  - VERIFY: Ran `TestChainIsRefusedAtRunTime/target_step_after_a_send` after the revert — Result: PASS
- a placeholder in a path is sent
  - VERIFY: Ran `TestChainIsRefusedAtRunTime/placeholder_in_a_path` — Result: FAIL (chain_test.go:140: Pass = false, reasons = "call #1: GET http://127.0.0.1:PORT/things/{{id}}?a=1 returned 404, expected 2xx"; want a failure with "call #1: path part: \")
  - VERIFY: Ran `TestChainIsRefusedAtRunTime/placeholder_in_a_path` after the revert — Result: PASS
- a placeholder in a body is sent
  - VERIFY: Ran `TestChainIsRefusedAtRunTime/placeholder_in_a_body` — Result: FAIL (chain_test.go:140: Pass = true, reasons = ""; want a failure with "call #1: body part: \"{{id}}\": {{name}} placeholders are not supported yet")
  - VERIFY: Ran `TestChainIsRefusedAtRunTime/placeholder_in_a_body` after the revert — Result: PASS
- a chain begins without a target
  - VERIFY: Ran `TestChainIsRefusedAtRunTime/no_target` — Result: FAIL (chain_test.go:140: Pass = false, reasons = "call #1: POST /things: engine: unknown target \"\""; want a failure with "call #1: POST /things: no target set; use a Given ..)
  - VERIFY: Ran `TestChainIsRefusedAtRunTime/no_target` after the revert — Result: PASS
- checkExp does not fetch the trace
  - VERIFY: Ran `TestEveryAssertionInAChainFetchesTheTraceOnce/no_span_has_status` — Result: FAIL (chain_test.go:199: trace on ev = 0x0 and on evs = 0x0, want the fetched one on both)
  - VERIFY: Ran `TestEveryAssertionInAChainFetchesTheTraceOnce/no_span_has_status` after the revert — Result: PASS
- checkRuns does not fetch the trace
  - VERIFY: Ran `TestEveryAssertionInAChainFetchesTheTraceOnce/the_runs_satisfy` — Result: FAIL (chain_test.go:199: trace on ev = 0x0 and on evs = 0x0, want the fetched one on both)
  - VERIFY: Ran `TestEveryAssertionInAChainFetchesTheTraceOnce/the_runs_satisfy` after the revert — Result: PASS
- a send row forgets effectDrive
  - VERIFY: Ran `TestStepEffectsMatchWhatHandlersDo` — Result: FAIL (norun_test.go:341: declared effect 0, but the handler's observed effect is 2 (0 assert, 1 setup, 2 drive))
  - VERIFY: Ran `TestStepEffectsMatchWhatHandlersDo` after the revert — Result: PASS

`Intersects` on the new patterns, through `TestBuiltinStepPatternsAreDecidedDisjoint`: 861
pairs over 42 patterns decided, 81 of them with a new pattern, none intersecting and none
refused. The two new patterns are disjoint from each other because one ends in `"$` and the
other in `with body:$`, and `[^"]+` cannot cross the closing quote.

End to end: `go test -tags e2e -count=1 ./e2e/` passed with the harness up. No stdout golden
changed.

Choices that differ from the spec's text:

- `BeginSession` takes a context, which `Correlator.Inject` needs; without it the engine
  would have to make a background context.
- `base_url` also rejects an empty fragment (`http://h#`). `url.Parse` drops it, and the
  step path would then never leave the client.
- The status error has no hint about declaring the status, and the send summaries do not
  say "unless declared": the step that declares one arrives with #68.
- Until #71 every `{{` in a path or body fails with
  `call #k: path part: "{{id}}": {{name}} placeholders are not supported yet`.
- Until #70 the refusals happen when the step runs. A target step after the first send is
  refused too, because the sends would ignore it and the assertions would not.

Not changed, for #68: Go's HTTP client ignores `Host`, `Content-Length`, `Transfer-Encoding`
and `Trailer` when they are set as request headers, so a target header of that name is
already dropped without an error today.

## Ticket #68: headers and the expected status of the next request

Mutation proofs, done as for #67. `(e)` is the guard of the spec's item 20 table.

- Call accepts headers the HTTP client manages
  - VERIFY: Ran `TestSessionRejectsClientManagedHeaders` — Result: FAIL (session_test.go:374: Call error = <nil>, want "engine: request header \"Transfer-Encoding\" is managed by the HTTP client and cannot be set")
  - VERIFY: Ran `TestSessionRejectsClientManagedHeaders` after the revert — Result: PASS
- (e) drop the reserved-header check, L3
  - VERIFY: Ran `TestChainMeta/\(e\)` — Result: FAIL (chain_meta_test.go:215: Pass = true, reasons = ""; want a failure containing "call #1: POST http://127.0.0.1:PORT/things: engine: request header \"Baggage\" is reserved f)
  - VERIFY: Ran `TestChainMeta/\(e\)` after the revert — Result: PASS
- a declared status is not compared exactly
  - VERIFY: Ran `TestDeclaredStatus/declared_201_receives_200` — Result: FAIL (chain_test.go:377: send 1 error = "", want "call #1: GET http://127.0.0.1:PORT/a returned 200, expected 201")
  - VERIFY: Ran `TestDeclaredStatus/declared_201_receives_200` after the revert — Result: PASS
- the same mutation, L3
  - VERIFY: Ran `TestChainMeta/declared_status_that` — Result: FAIL (chain_meta_test.go:215: Pass = true, reasons = ""; want a failure containing "call #1: GET http://127.0.0.1:PORT/things/7 returned 200, expected 201")
  - VERIFY: Ran `TestChainMeta/declared_status_that` after the revert — Result: PASS
- the 2xx rule ignores the declaration
  - VERIFY: Ran `TestDeclaredStatus/declared_404$` — Result: FAIL (chain_test.go:377: send 1 error = "call #1: GET http://127.0.0.1:PORT/missing returned 404, expected 2xx; declare it with \"the next response has status 404\"", want "")
  - VERIFY: Ran `TestDeclaredStatus/declared_404$` after the revert — Result: PASS
- a declared status stays queued
  - VERIFY: Ran `TestDeclaredStatus/a_send_after|TestAFailedCallUsesUpItsSetup` — Result: FAIL (chain_test.go:440: still queued: status 404, headers map[])
  - VERIFY: Ran `TestDeclaredStatus/a_send_after|TestAFailedCallUsesUpItsSetup` after the revert — Result: PASS
- queued headers stay queued
  - VERIFY: Ran `TestQueuedHeadersShapeTheNextSendOnly|TestAFailedCallUsesUpItsSetup` — Result: FAIL (chain_test.go:440: still queued: status 0, headers map[X-A:a])
  - VERIFY: Ran `TestQueuedHeadersShapeTheNextSendOnly|TestAFailedCallUsesUpItsSetup` after the revert — Result: PASS
- status 000 is accepted
  - VERIFY: Ran `TestDeclaredStatusMustBeAStatus` — Result: FAIL (chain_test.go:390: error = <nil>, want "the next response has status 000: expected a status from 100 to 999")
  - VERIFY: Ran `TestDeclaredStatusMustBeAStatus` after the revert — Result: PASS
- queued header names keep their case
  - VERIFY: Ran `TestQueuedHeadersShapeTheNextSendOnly|TestHeaderValuesNeverAppearInErrors/LF` — Result: FAIL (chain_test.go:490: error = call #1: header "x-key": value contains a line break, want "call #1: header \"X-Key\": value contains a line break")
  - VERIFY: Ran `TestQueuedHeadersShapeTheNextSendOnly|TestHeaderValuesNeverAppearInErrors/LF` after the revert — Result: PASS
- a line break in a value is left to the transport
  - VERIFY: Ran `TestHeaderValuesNeverAppearInErrors/(LF|CR)` — Result: FAIL (chain_test.go:490: error = call #1: GET http://127.0.0.1:PORT/a: engine: call GET http://127.0.0.1:PORT/a: http: GET http://127.0.0.1:PORT/a for run "r": Get "http://127.)
  - VERIFY: Ran `TestHeaderValuesNeverAppearInErrors/(LF|CR)` after the revert — Result: PASS
- a placeholder in a header value is sent
  - VERIFY: Ran `TestHeaderValuesNeverAppearInErrors/(placeholder|unclosed)` — Result: FAIL (chain_test.go:490: error = <nil>, want "call #1: header \"X-Key\": {{name}} placeholders are not supported yet")
  - VERIFY: Ran `TestHeaderValuesNeverAppearInErrors/(placeholder|unclosed)` after the revert — Result: PASS
- unbound-step quotes the value
  - VERIFY: Ran `TestHeaderValuesNeverAppearInFindings/stray` — Result: FAIL (chain_test.go:541: findings = [{File:TMP/f.feature)
  - VERIFY: Ran `TestHeaderValuesNeverAppearInFindings/stray` after the revert — Result: PASS
- ambiguous-step quotes the value
  - VERIFY: Ran `TestHeaderValuesNeverAppearInFindings/contributed` — Result: FAIL (chain_test.go:541: findings = [{File:TMP/f.feat)
  - VERIFY: Ran `TestHeaderValuesNeverAppearInFindings/contributed` after the revert — Result: PASS
- step-argument quotes the value
  - VERIFY: Ran `TestHeaderValuesNeverAppearInFindings/surplus` — Result: FAIL (chain_test.go:541: findings = [{File:TMP/f.feature Line:3)
  - VERIFY: Ran `TestHeaderValuesNeverAppearInFindings/surplus` after the revert — Result: PASS
- the report quotes the runner's error unchanged
  - VERIFY: Ran `TestHeaderValuesNeverAppearInFindings/(stray|contributed)` — Result: FAIL (chain_test.go:544: Pass = false, reasons = ["ambiguous step definition, step text: the next request has header \"Authorization\" set to \"ambiguous s3cret\"\n    matches:)
  - VERIFY: Ran `TestHeaderValuesNeverAppearInFindings/(stray|contributed)` after the revert — Result: PASS
- a setup row forgets effectSetup
  - VERIFY: Ran `TestStepEffectsMatchWhatHandlersDo` — Result: FAIL (norun_test.go:341: declared effect 0, but the handler's observed effect is 1 (0 assert, 1 setup, 2 drive))
  - VERIFY: Ran `TestStepEffectsMatchWhatHandlersDo` after the revert — Result: PASS

`Intersects` on the new patterns, through `TestBuiltinStepPatternsAreDecidedDisjoint`: 946
pairs over 44 patterns decided, 85 of them with a new pattern, none intersecting and none
refused.

Restored from the #67 list: the status error now ends with
`; declare it with "the next response has status 404"`, and both send summaries say "unless
declared".

Choices that differ from the spec's text:

- `Session.Call` refuses the request headers `Host`, `Content-Length`, `Transfer-Encoding`
  and `Trailer`: `engine: request header "Host" is managed by the HTTP client and cannot be
  set`. Go's HTTP client drops them without an error, so the step would have had no effect.
  Target headers of these names are still dropped as before.
- The same rule refuses `Connection` and `Upgrade`, because their values can reach an error.
  Over HTTP/2, which the client negotiates with an https target, a probe on Go 1.27.5 got
  `http2: invalid Upgrade request header: ["s3cret"]`, and the same for `Connection`.
  `Keep-Alive` and `Proxy-Connection` are dropped without an error over HTTP/2 only; they are
  still accepted.
- A `{{` in a header value fails with `call #k: header "X-Key": {{name}} placeholders are not
  supported yet`. It does not quote the placeholder, because an unclosed one runs to the end
  of the value.
- `the next response has status 000` is an error. The pattern accepts it, and 0 means that
  nothing was declared.
- Three static findings (`unbound-step`, `ambiguous-step`, `step-argument`) and the reasons
  in the report quote step text, so they quoted the value of a header step that did not bind.
  They now show `"<redacted>"`, in the form §5 gives for the chain findings. The step
  runner's own console output still prints every step as written, header values included.

Go's own error for an invalid header value names the header only
(`net/http: invalid header field value for "X-Key"`); a test pins this.

## Ticket #69: response checks do not wait for the trace

Mutation proofs, logged as for #67. In the messages, `Unexpected call to
MockCorrelator.Resolve` means the trace was fetched when it should not be.

- NeedsTrace always answers false
  - VERIFY: Ran `TestCELNeedsTrace/tokens` — Result: FAIL (cel_test.go:254: NeedsTrace("tokens < 10") = false, <nil>; want true)
  - VERIFY: Ran `TestCELNeedsTrace/tokens` after the revert — Result: PASS
- NeedsTrace drops a compile error
  - VERIFY: Ran `TestCELNeedsTrace/syntax_error` — Result: FAIL (cel_test.go:249: error = <nil>, want one containing "cel: compiling \"status ==\"")
  - VERIFY: Ran `TestCELNeedsTrace/syntax_error` after the revert — Result: PASS
- checkExp always fetches the trace
  - VERIFY: Ran `TestEveryAssertionInAChainFetchesTheTraceIffDeclared/the_result_contains` — Result: FAIL (engine.go:90: Unexpected call to MockCorrelator.Resolve)
  - VERIFY: Ran `TestEveryAssertionInAChainFetchesTheTraceIffDeclared/the_result_contains` after the revert — Result: PASS
- the same mutation, L3
  - VERIFY: Ran `TestChainMeta/response_checks_between_sends` — Result: FAIL (chain_meta_test.go:221: scenario failed: ["call #2: GET http://127.0.0.1:PORT/things/7: engine: session already resolved"])
  - VERIFY: Ran `TestChainMeta/response_checks_between_sends` after the revert — Result: PASS
- checkExp never fetches the trace
  - VERIFY: Ran `TestEveryAssertionInAChainFetchesTheTraceIffDeclared/no_span_has_status` — Result: FAIL (chain_test.go:242: trace on ev = 0x0 and on evs = 0x0, want the same one on both, present = true)
  - VERIFY: Ran `TestEveryAssertionInAChainFetchesTheTraceIffDeclared/no_span_has_status` after the revert — Result: PASS
- an output-only handler calls check
  - VERIFY: Ran `TestEveryAssertionInAChainFetchesTheTraceIffDeclared/the_response_status_is` — Result: FAIL (engine.go:90: Unexpected call to MockCorrelator.Resolve)
  - VERIFY: Ran `TestEveryAssertionInAChainFetchesTheTraceIffDeclared/the_response_status_is` after the revert — Result: PASS
- a trace handler calls checkOutput
  - VERIFY: Ran `TestEveryAssertionInAChainFetchesTheTraceIffDeclared/the_agent_calls_tools_in_order` — Result: FAIL (chain_test.go:242: trace on ev = 0x0 and on evs = 0x0, want the same one on both, present = true)
  - VERIFY: Ran `TestEveryAssertionInAChainFetchesTheTraceIffDeclared/the_agent_calls_tools_in_order` after the revert — Result: PASS
- a response row forgets outputOnly
  - VERIFY: Ran `TestEveryAssertionInAChainFetchesTheTraceIffDeclared/the_result_equals` — Result: FAIL (chain_test.go:242: trace on ev = 0x0 and on evs = 0x0, want the same one on both, present = true)
  - VERIFY: Ran `TestEveryAssertionInAChainFetchesTheTraceIffDeclared/the_result_equals` after the revert — Result: PASS
- a trace row is marked outputOnly
  - VERIFY: Ran `TestEveryAssertionInAChainFetchesTheTraceIffDeclared/a_span_matching.*exists` — Result: FAIL (engine.go:90: Unexpected call to MockCorrelator.Resolve)
  - VERIFY: Ran `TestEveryAssertionInAChainFetchesTheTraceIffDeclared/a_span_matching.*exists` after the revert — Result: PASS
- the run satisfies never fetches the trace
  - VERIFY: Ran `TestEveryAssertionInAChainFetchesTheTraceIffDeclared/the_run_satisfies.*tokens` — Result: FAIL (chain_test.go:242: trace on ev = 0x0 and on evs = 0x0, want the same one on both, present = true)
  - VERIFY: Ran `TestEveryAssertionInAChainFetchesTheTraceIffDeclared/the_run_satisfies.*tokens` after the revert — Result: PASS
- the run satisfies always fetches the trace
  - VERIFY: Ran `TestEveryAssertionInAChainFetchesTheTraceIffDeclared/the_run_satisfies.*status` — Result: FAIL (engine.go:90: Unexpected call to MockCorrelator.Resolve)
  - VERIFY: Ran `TestEveryAssertionInAChainFetchesTheTraceIffDeclared/the_run_satisfies.*status` after the revert — Result: PASS
- the expression is asked outside a chain
  - VERIFY: Ran `TestRunSatisfiesErrors/no_run` — Result: FAIL (chain_test.go:295: error = cel: cel: compiling "status ==": ERROR: <input>:1:10: Syntax error: mismatched input '<EOF>' expecting {'[', '{', '(', '.', '-', '!', 'true', ')
  - VERIFY: Ran `TestRunSatisfiesErrors/no_run` after the revert — Result: PASS
- the in-chain compile error loses its prefix
  - VERIFY: Ran `TestRunSatisfiesErrors/bad_expression_in_a_chain` — Result: FAIL (chain_test.go:295: error = cel: compiling "status ==": ERROR: <input>:1:10: Syntax error: mismatched input '<EOF>' expecting {'[', '{', '(', '.', '-', '!', 'true', 'false)
  - VERIFY: Ran `TestRunSatisfiesErrors/bad_expression_in_a_chain` after the revert — Result: PASS
- chainCEL accepts a comparator without NeedsTrace
  - VERIFY: Ran `TestChainCEL` — Result: FAIL (chain_check_test.go:43: chainCEL = {<nil>}, <nil>; want the error "chain pre-check: cel comparator does not implement ChainCEL")
  - VERIFY: Ran `TestChainCEL` after the revert — Result: PASS
- a failed send does not fail its step, L3
  - VERIFY: Ran `TestChainMeta/(a_response_check_does_not_excuse_a_failed_send|nor_a_send_that_got_no_response)` — Result: FAIL (chain_meta_test.go:224: Pass = true, reasons = ""; want a failure containing "call #1: GET missing: engine: path \"missing\" must start with \"/\"")
  - VERIFY: Ran `TestChainMeta/(a_response_check_does_not_excuse_a_failed_send|nor_a_send_that_got_no_response)` after the revert — Result: PASS

This ticket adds no step pattern, so there is no new `Intersects` result.

- `the run satisfies` asks `NeedsTrace` only inside a chain. Outside one the drive step has
  already fetched the trace, and asking first would report a bad expression before the
  "no run driven" and `@runs` refusals. In a chain the error keeps the text `Compare` gives.
- An output-only check cannot pass over a failed send: the send fails its own step and
  godog skips the rest. Both cases are in `TestChainMeta`.
- The output-only path is never completeness-sensitive, so a scenario that fetched no
  trace carries no settle-window caveat (`TestChainFetchesTheTraceOnFirstNeed`).
- `chainCEL` returns a struct that embeds `ChainCEL`, not the interface the spec names. The
  `ireturn` linter rejects the interface, and the ticket allows no new lint exclusion. The
  struct satisfies `ChainCEL`, so callers are as the spec describes.
- `TestEveryAssertionInAChainFetchesTheTraceOnce`, named in the #67 log, is now
  `TestEveryAssertionInAChainFetchesTheTraceIffDeclared`.

## Ticket #70: chain mistakes are found before any request

Mutation proofs, logged as for #67. `(f)` is the guard of the spec's item 20 table.

- (f) drop the drive-after-trace rule, L3
  - VERIFY: Ran `TestChainMeta/\(f\)` — Result: FAIL (chain_meta_test.go:249: Pass = false, reasons = "call #2: GET http://127.0.0.1:PORT/things/7: engine: session already resolved"; want a failure containing "scenario-init:)
  - VERIFY: Ran `TestChainMeta/\(f\)` after the revert — Result: PASS
- the same mutation, static
  - VERIFY: Ran `TestChainFindings/sends_after_a_trace_assertion` — Result: FAIL (chain_check_test.go:263: no findings; want the one of the rule)
  - VERIFY: Ran `TestChainFindings/sends_after_a_trace_assertion` after the revert — Result: PASS
- a run skips the chain check
  - VERIFY: Ran `TestChainMistakesStopTheRunFirst` — Result: FAIL (chain_check_test.go:398: Pass = false, reasons = "engine: target \"api\" uses http.base_url; use \"I send METHOD \\\"/path\\\"\" instead"; want a failure with "before sce)
  - VERIFY: Ran `TestChainMistakesStopTheRunFirst` after the revert — Result: PASS
- the validator skips the chain check
  - VERIFY: Ran `TestValidateCollectsAllFindings` — Result: FAIL (validate_test.go:143: missing finding class "drive-after-trace" in output: TMP
  - VERIFY: Ran `TestValidateCollectsAllFindings` after the revert — Result: PASS
- drop chain-target: no target step
  - VERIFY: Ran `TestChainFindings/no_target$` — Result: FAIL (chain_check_test.go:263: no findings; want the one of the rule)
  - VERIFY: Ran `TestChainFindings/no_target$` after the revert — Result: PASS
- drop chain-target: more than one
  - VERIFY: Ran `TestChainFindings/more_than_one_target` — Result: FAIL (chain_check_test.go:263: no findings; want the one of the rule)
  - VERIFY: Ran `TestChainFindings/more_than_one_target` after the revert — Result: PASS
- drop chain-target: not configured
  - VERIFY: Ran `TestChainFindings/unknown_target` — Result: FAIL (chain_check_test.go:263: no findings; want the one of the rule)
  - VERIFY: Ran `TestChainFindings/unknown_target` after the revert — Result: PASS
- drop chain-target: adapter
  - VERIFY: Ran `TestChainFindings/shell_target` — Result: FAIL (chain_check_test.go:263: findings: 4 chain-target: step "the service target \"bot\"": target "bot" has no http.base_url)
  - VERIFY: Ran `TestChainFindings/shell_target` after the revert — Result: PASS
- drop chain-target: base_url
  - VERIFY: Ran `TestChainFindings/target_without_base_url` — Result: FAIL (chain_check_test.go:263: no findings; want the one of the rule)
  - VERIFY: Ran `TestChainFindings/target_without_base_url` after the revert — Result: PASS
- drop chain-target: strict
  - VERIFY: Ran `TestChainFindings/strict_target` — Result: FAIL (chain_check_test.go:263: no findings; want the one of the rule)
  - VERIFY: Ran `TestChainFindings/strict_target` after the revert — Result: PASS
- check the target without a config
  - VERIFY: Ran `TestChainFindings/unusable_target_without_config` — Result: FAIL (chain_check_test.go:263: findings: 4 chain-target: step "the service target \"bot\"": target "bot" is not configured)
  - VERIFY: Ran `TestChainFindings/unusable_target_without_config` after the revert — Result: PASS
- the same mutation, at the validator
  - VERIFY: Ran `TestValidateChecksChainTargetsAgainstTheConfig/config_does_not_load` — Result: FAIL (validate_test.go:977: want no "[chain-target]" in: TMP/chains.feature:3: [chain-target] chain-target: step "the service target \"web\"": target "web" is not configured)
  - VERIFY: Ran `TestValidateChecksChainTargetsAgainstTheConfig/config_does_not_load` after the revert — Result: PASS
- drop legacy-step-on-base-url
  - VERIFY: Ran `TestChainFindings/existing_steps_on_a_base_url_target` — Result: FAIL (chain_check_test.go:263: no findings; want the one of the rule)
  - VERIFY: Ran `TestChainFindings/existing_steps_on_a_base_url_target` after the revert — Result: PASS
- drop chain-mixed-steps
  - VERIFY: Ran `TestChainFindings/existing_steps_in_a_chain` — Result: FAIL (chain_check_test.go:263: no findings; want the one of the rule)
  - VERIFY: Ran `TestChainFindings/existing_steps_in_a_chain` after the revert — Result: PASS
- drop chain-runs
  - VERIFY: Ran `TestChainFindings/several_runs` — Result: FAIL (chain_check_test.go:263: no findings; want the one of the rule)
  - VERIFY: Ran `TestChainFindings/several_runs` after the revert — Result: PASS
- drop trace-without-traced-call
  - VERIFY: Ran `TestChainFindings/trace_assertion_before_the_first_send` — Result: FAIL (chain_check_test.go:263: no findings; want the one of the rule)
  - VERIFY: Ran `TestChainFindings/trace_assertion_before_the_first_send` after the revert — Result: PASS
- an unbound step counts as no send
  - VERIFY: Ran `TestChainFindings/an_unbound_step_may_be_the_send` — Result: FAIL (chain_check_test.go:263: findings: 7 trace-without-traced-call: step "no span has status \"ERROR\"": reads the trace, but no earlier "I send" step made a traced call)
  - VERIFY: Ran `TestChainFindings/an_unbound_step_may_be_the_send` after the revert — Result: PASS
- drop unused-request-setup
  - VERIFY: Ran `TestChainFindings/setup_steps_without_a_send` — Result: FAIL (chain_check_test.go:263: no findings; want the one of the rule)
  - VERIFY: Ran `TestChainFindings/setup_steps_without_a_send` after the revert — Result: PASS
- an assertion may stand between a setup step and its send
  - VERIFY: Ran `TestChainFindings/setup_step_before_an_assertion` — Result: FAIL (chain_check_test.go:263: no findings; want the one of the rule)
  - VERIFY: Ran `TestChainFindings/setup_step_before_an_assertion` after the revert — Result: PASS
- outputOnly is ignored
  - VERIFY: Ran `TestChainFindings/valid_chain$` — Result: FAIL (chain_check_test.go:263: findings: 10 drive-after-trace: step "I send POST \"/b\" with body:": sends a request after step "the response status is 200" read the trace)
  - VERIFY: Ran `TestChainFindings/valid_chain$` after the revert — Result: PASS
- the run satisfies always reads the trace
  - VERIFY: Ran `TestChainFindings/send_after_expressions_that_read_the_response` — Result: FAIL (chain_check_test.go:263: findings: 11 drive-after-trace: step "I send GET \"/a\"": sends a request after step "the run satisfies \"status == 200\"" read the trace)
  - VERIFY: Ran `TestChainFindings/send_after_expressions_that_read_the_response` after the revert — Result: PASS
- an expression that does not compile reads the trace
  - VERIFY: Ran `TestSuiteCheckReportsChainMistakesOnce/expression_that_does_not_compile` — Result: FAIL (chain_check_test.go:356: findings = ["6 bad-cel" "7 drive-after-trace"], want ["6 bad-cel"])
  - VERIFY: Ran `TestSuiteCheckReportsChainMistakesOnce/expression_that_does_not_compile` after the revert — Result: PASS
- findings quote the header value
  - VERIFY: Ran `TestHeaderValuesNeverAppearInFindings/setup_step` — Result: FAIL (chain_test.go:729: findings = [{File:TMP/f.feature Line:3 Class:chain-target Message:chain-target: step "the next request has header \"Authorization\" set to \"s3cret\"":)
  - VERIFY: Ran `TestHeaderValuesNeverAppearInFindings/setup_step` after the revert — Result: PASS
- no-run is reported next to trace-without-traced-call
  - VERIFY: Ran `TestSuiteCheckReportsChainMistakesOnce/trace_assertion` — Result: FAIL (chain_check_test.go:356: findings = ["5 no-run" "5 trace-without-traced-call"], want ["5 trace-without-traced-call"])
  - VERIFY: Ran `TestSuiteCheckReportsChainMistakesOnce/trace_assertion` after the revert — Result: PASS
- unknown-target is reported next to chain-target
  - VERIFY: Ran `TestSuiteCheckReportsChainMistakesOnce/unknown_target` — Result: FAIL (chain_check_test.go:356: findings = ["4 chain-target" "4 unknown-target"], want ["4 chain-target"])
  - VERIFY: Ran `TestSuiteCheckReportsChainMistakesOnce/unknown_target` after the revert — Result: PASS
- the validator passes the targets when they are unknown
  - VERIFY: Ran `TestSuiteCheckReportsChainMistakesOnce/without_config` — Result: FAIL (chain_check_test.go:356: findings = ["5 legacy-step-on-base-url"], want [])
  - VERIFY: Ran `TestSuiteCheckReportsChainMistakesOnce/without_config` after the revert — Result: PASS
- the validator drops the chain-precheck finding
  - VERIFY: Ran `TestSuiteCheckReportsChainMistakesOnce/engine_without` — Result: FAIL (chain_check_test.go:356: findings = ["8 no-run"], want ["0 chain-precheck" "8 no-run"])
  - VERIFY: Ran `TestSuiteCheckReportsChainMistakesOnce/engine_without` after the revert — Result: PASS
- a run ignores a missing cel comparator
  - VERIFY: Ran `TestPrecheckChainNeedsTheCELComparator` — Result: FAIL (chain_check_test.go:414: error = <nil>, want "scenario-init: chain pre-check: cel comparator does not implement ChainCEL")
  - VERIFY: Ran `TestPrecheckChainNeedsTheCELComparator` after the revert — Result: PASS
- mentat.Validate passes no target modes
  - VERIFY: Ran `TestValidateChecksHTTPChains` — Result: FAIL (custom_phrase_facade_test.go:1319: findings = [{File:TMP/chains.feature Line:6 Class:drive-after-trace Message:drive-after-trace: step "I send GET \"/b\"": sends a reques)
  - VERIFY: Ran `TestValidateChecksHTTPChains` after the revert — Result: PASS
- a send after the trace is accepted at run time
  - VERIFY: Ran `TestChainIsRefusedAtRunTime/send_after_the_trace` — Result: FAIL (chain_test.go:182: failure = "", want "call #2: POST http://127.0.0.1:PORT/things: engine: session already resolved" chain_test.go:185: the system under test received 2 r)
  - VERIFY: Ran `TestChainIsRefusedAtRunTime/send_after_the_trace` after the revert — Result: PASS
- `mentat validate` passes no target modes
  - VERIFY: Ran `TestValidateChecksChainTargetsAgainstTheConfig/config_loads` — Result: FAIL (validate_test.go:972: want ":3: [chain-target] chain-target: step \"the service target \\\"web\\\"\": target \"web\" has no http.base_url" in: TMP/chains.feature:6: [driv)
  - VERIFY: Ran `TestValidateChecksChainTargetsAgainstTheConfig/config_loads` after the revert — Result: PASS

This ticket adds no step pattern, so there is no new `Intersects` result. The e2e lane
passed with the shared harness, and no golden or generated file changed.

- The rules that need the config are `legacy-step-on-base-url` and every `chain-target`
  reason except "no target step" and "more than one target step". `undefined-var`, `bad-placeholder`,
  `status-on-poll` and the capture and poll half of `bad-cel` arrive with #71 and #72.
- What a step does comes from its `stepDefs` row (`group`, `effect`, `outputOnly`), and from
  `NeedsTrace` for `the run satisfies`. A contributed phrase has no row and reads the trace.
- A step that no definition matches, or several, may be the target step or the send that a
  rule misses, so no rule concludes that something is absent after one. An expression that
  does not compile, or a `the run satisfies:` without its docstring, counts as not reading
  the trace, because other checks report it.
- One mistake gives one finding in `mentat validate`. On the same line,
  `trace-without-traced-call` replaces `no-run`, and `chain-target ... is not configured`
  replaces `unknown-target`. The chain finding is the one kept because a run gives the same
  message. A malformed `@runs` tag is `bad-runs-tag` only.
- With several target steps, or a late one, `chain-target` does not check the target against
  the config, because which one the chain means is not known.

Choices that differ from the spec's text:

- `legacy-step-on-base-url` covers every existing drive step, not only the two body steps. A
  run refuses `I run scenario` and the prompt step on a `base_url` target with that same
  message, so `mentat validate` would otherwise pass a scenario that cannot run.
- In a chain scenario an existing drive step is `chain-mixed-steps` only, even on a
  `base_url` target. Both classes would name the same step for the same mistake.
- `drive-after-trace` needs a request before the assertion. With none, the assertion read
  nothing and is `trace-without-traced-call`, so the send after it is not a second mistake.

The run-time refusals of #67 stay. A run now stops before it reaches most of them, so
`TestChainIsRefusedAtRunTime` runs its scenarios without the checks made before the first
step (`runUnchecked`), and gained the "session already resolved" case that was in
`TestChainMeta`.

## Ticket #71: a value saved from a response

Mutation proofs, logged as for #67. `(c)` is the guard of the spec's item 20 table.

- (c) drop the undefined-var rule, L3
  - VERIFY: Ran `TestChainMeta/\(c\)` — Result: FAIL (chain_meta_test.go:300: Pass = false, reasons = "call #2: path part: {{nope}} is not defined"; want a failure containing "scenario-init: undefined-var: step \"I send GET)
  - VERIFY: Ran `TestChainMeta/\(c\)` after the revert — Result: PASS
- the same mutation, at the validator
  - VERIFY: Ran `TestValidateCollectsAllFindings` — Result: FAIL (validate_test.go:152: missing finding class "undefined-var" in output: TMP [expectations] expectations: "TMP pattern "broken" clause 1: clause has no recognized key (want)
  - VERIFY: Ran `TestValidateCollectsAllFindings` after the revert — Result: PASS
- undefined-var ignores the order of the steps
  - VERIFY: Ran `TestChainFindings/a_name_saved_too_late` — Result: FAIL (chain_check_test.go:322: findings: want:)
  - VERIFY: Ran `TestChainFindings/a_name_saved_too_late` after the revert — Result: PASS
- an unbound step saves nothing
  - VERIFY: Ran `TestChainFindings/an_unbound_step_may_be_the_save` — Result: FAIL (chain_check_test.go:322: findings: 7 undefined-var: step "I send GET \"/a/{{id}}\"": uses {{id}} before any "I save" step defines it)
  - VERIFY: Ran `TestChainFindings/an_unbound_step_may_be_the_save` after the revert — Result: PASS
- a refused expression does not define its name
  - VERIFY: Ran `TestChainFindings/expressions_that_cannot_save_a_value` — Result: FAIL (chain_check_test.go:322: findings: 6 bad-cel: step "I save \"id\" from body.id + \"x\"": capture must be a selection such as body.items[0].id)
  - VERIFY: Ran `TestChainFindings/expressions_that_cannot_save_a_value` after the revert — Result: PASS
- drop bad-placeholder
  - VERIFY: Ran `TestChainFindings/malformed_placeholders` — Result: FAIL (chain_check_test.go:322: findings: want:)
  - VERIFY: Ran `TestChainFindings/malformed_placeholders` after the revert — Result: PASS
- drop bad-cel for captures
  - VERIFY: Ran `TestChainFindings/expressions_that_cannot_save_a_value` — Result: FAIL (chain_check_test.go:322: findings: want:)
  - VERIFY: Ran `TestChainFindings/expressions_that_cannot_save_a_value` after the revert — Result: PASS
- the same mutation, at the validator
  - VERIFY: Ran `TestValidateCollectsAllFindings` — Result: FAIL (validate_test.go:183: expected bad-cel finding at line 22 TMP [expectations] expectations: "TMP pattern "broken" clause 1: clause has no recognized key (want one of exist)
  - VERIFY: Ran `TestValidateCollectsAllFindings` after the revert — Result: PASS
- header values are not scanned
  - VERIFY: Ran `TestChainFindings/names_that_no_step_saves` — Result: FAIL (chain_check_test.go:322: findings: 5 undefined-var: step "I send GET \"/a/{{id}}?b={{q}}\"": uses {{id}} before any "I save" step defines it)
  - VERIFY: Ran `TestChainFindings/names_that_no_step_saves` after the revert — Result: PASS
- bodies are not scanned
  - VERIFY: Ran `TestChainFindings/names_that_no_step_saves` — Result: FAIL (chain_check_test.go:322: findings: 5 undefined-var: step "I send GET \"/a/{{id}}?b={{q}}\"": uses {{id}} before any "I save" step defines it)
  - VERIFY: Ran `TestChainFindings/names_that_no_step_saves` after the revert — Result: PASS
- a malformed placeholder of a header is quoted
  - VERIFY: Ran `TestHeaderValuesNeverAppear` — Result: FAIL (chain_test.go:760: error = call #1: header part: "{{s3cret" does not start a {{name}} placeholder, want "call #1: header part: \"{{\" does not start a {{name}} placeholde)
  - VERIFY: Ran `TestHeaderValuesNeverAppear` after the revert — Result: PASS
- an undefined name is sent as nothing
  - VERIFY: Ran `TestChainIsRefusedAtRunTime/undefined_name` — Result: FAIL (chain_test.go:207: failure = "", want "call #1: header part: {{id}} is not defined" chain_test.go:210: the system under test received 1 requests, want 0)
  - VERIFY: Ran `TestChainIsRefusedAtRunTime/undefined_name` after the revert — Result: PASS
- a malformed placeholder is sent as it is
  - VERIFY: Ran `TestChainIsRefusedAtRunTime/malformed_placeholder` — Result: FAIL (chain_test.go:207: failure = "call #1: GET http://127.0.0.1:PORT/things/{{id returned 404, expected 2xx; declare it with \"the next response has status 404\"", want "call)
  - VERIFY: Ran `TestChainIsRefusedAtRunTime/malformed_placeholder` after the revert — Result: PASS
- a value is substituted again
  - VERIFY: Ran `TestSubstitute/.*again` — Result: FAIL (substitute_test.go:80: substitute("body", "{\"a\":\"{{tpl}}{{id}}\"}") = "{\"a\":\"77\"}", ""; want "{\"a\":\"{{id}}7\"}", "")
  - VERIFY: Ran `TestSubstitute/.*again` after the revert — Result: PASS
- path values are not escaped
  - VERIFY: Ran `TestSubstitute/path_value` — Result: FAIL (substitute_test.go:80: substitute("path", "/{{pct}}") = "", "path part: the segment \"{{pct}}\" becomes \"%2e\", which a server may resolve to another path"; want "/%252e)
  - VERIFY: Ran `TestSubstitute/path_value` after the revert — Result: PASS
- query values are escaped as path values
  - VERIFY: Ran `TestSubstitute/query` — Result: FAIL (substitute_test.go:80: substitute("path", "/things?q={{amp}}&r={{id}}") = "/things?q=a%20b&c&r=7", ""; want "/things?q=a+b%26c&r=7", "")
  - VERIFY: Ran `TestSubstitute/query` after the revert — Result: PASS
- escaping switches at a question mark of a value
  - VERIFY: Ran `TestSubstitute/escaping_switches` — Result: FAIL (substitute_test.go:80: substitute("path", "/{{ask}}/{{amp}}?q={{ask}}") = "/a%3F+b/a%20b&c?q=a%3F+b", ""; want "/a%3F%20b/a%20b&c?q=a%3F+b", "")
  - VERIFY: Ran `TestSubstitute/escaping_switches` after the revert — Result: PASS
- accept a dot value
  - VERIFY: Ran `TestSubstitute/dot_value_inside_a_segment` — Result: FAIL (substitute_test.go:80: substitute("path", "/v1{{dot}}5") = "/v1.5", ""; want "", "path part: {{dot}} is \".\", which a server may resolve to another path")
  - VERIFY: Ran `TestSubstitute/dot_value_inside_a_segment` after the revert — Result: PASS
- the same mutation, L3 (the segment check still refuses it)
  - VERIFY: Ran `TestChainMeta/a_value_that_would_change_the_route` — Result: FAIL (chain_meta_test.go:300: Pass = false, reasons = "call #2: path part: the segment \"{{up}}\" becomes \"..\", which a server may resolve to another path"; want a failure co)
  - VERIFY: Ran `TestChainMeta/a_value_that_would_change_the_route` after the revert — Result: PASS
- accept an assembled dot segment
  - VERIFY: Ran `TestSubstitute/.*dot_segment` — Result: FAIL (substitute_test.go:80: substitute("path", "/a/%2E%2e{{empty}}") = "/a/%2E%2e", ""; want "", "path part: the segment \"%2E%2e{{empty}}\" becomes \"%2E%2e\", which a server)
  - VERIFY: Ran `TestSubstitute/.*dot_segment` after the revert — Result: PASS
- strings in a body are not escaped
  - VERIFY: Ran `TestSubstitute/body_string` — Result: FAIL (substitute_test.go:80: substitute("body", "{\"a\":\"{{quote}}\",\"b\":\"x{{ctl}}\"}") = "{\"a\":\"say \"hi\" \\o/\",\"b\":\"xa\nb\x01\"}", ""; want "{\"a\":\"say \\\"hi\\)
  - VERIFY: Ran `TestSubstitute/body_string` after the revert — Result: PASS
- accept any value outside a JSON string
  - VERIFY: Ran `TestSubstitute/.*outside_a_string` — Result: FAIL (substitute_test.go:80: substitute("body", "{\"a\":{{inject}}}") = "{\"a\":0,true}", ""; want "", "body part: {{inject}} is \"0,true\", which is not a JSON number, true, f)
  - VERIFY: Ran `TestSubstitute/.*outside_a_string` after the revert — Result: PASS
- accept an unpaired backslash
  - VERIFY: Ran `TestSubstitute/unpaired_backslash` — Result: FAIL (substitute_test.go:80: substitute("body", "{\"a\":\"\\{{word}}\"}") = "{\"a\":\"\\abc\"}", ""; want "", "body: {{word}} follows an unpaired backslash")
  - VERIFY: Ran `TestSubstitute/unpaired_backslash` after the revert — Result: PASS
- an escaped quote ends a string
  - VERIFY: Ran `TestSubstitute/escaped_quote` — Result: FAIL (substitute_test.go:80: substitute("body", "{\"a\":\"\\\"{{word}}\"}") = "", "body part: {{word}} is \"abc\", which is not a JSON number, true, false or null; to send a st)
  - VERIFY: Ran `TestSubstitute/escaped_quote` after the revert — Result: PASS
- the line-break check is dropped
  - VERIFY: Ran `TestHeaderValuesNeverAppearInErrors/(LF|CR|saved)` — Result: FAIL (chain_test.go:760: error = call #1: GET http://127.0.0.1:PORT/a: engine: call GET http://127.0.0.1:PORT/a: http: GET http://127.0.0.1:PORT/a for run "r": Get "http://127.)
  - VERIFY: Ran `TestHeaderValuesNeverAppearInErrors/(LF|CR|saved)` after the revert — Result: PASS
- the line-break check runs before substitution
  - VERIFY: Ran `TestHeaderValuesNeverAppearInErrors/saved_value_with_a_line_break` — Result: FAIL (chain_test.go:760: error = call #1: GET http://127.0.0.1:PORT/a: engine: call GET http://127.0.0.1:PORT/a: http: GET http://127.0.0.1:PORT/a for run "r": Get "http://127.)
  - VERIFY: Ran `TestHeaderValuesNeverAppearInErrors/saved_value_with_a_line_break` after the revert — Result: PASS
- saved values outlive their scenario
  - VERIFY: Ran `TestSavedValuesEndWithTheirScenario` — Result: FAIL (chain_test.go:229: failure = "", want "call #1: path part: {{s}} is not defined")
  - VERIFY: Ran `TestSavedValuesEndWithTheirScenario` after the revert — Result: PASS
- a name keeps its first value
  - VERIFY: Ran `TestCaptureKeepsTheLatestValue` — Result: FAIL (chain_test.go:262: saved values = map["p":"/a" "s":"200"], want map["p":"/b" "s":"200"])
  - VERIFY: Ran `TestCaptureKeepsTheLatestValue` after the revert — Result: PASS
- save before any response
  - VERIFY: Ran `TestChainIsRefusedAtRunTime/save_before` — Result: FAIL (chain_test.go:207: failure = "save \"id\" from body.id: an existing drive step cannot share a scenario with chain steps", want "save \"id\" from body.id: no response yet;)
  - VERIFY: Ran `TestChainIsRefusedAtRunTime/save_before` after the revert — Result: PASS
- save after an existing drive step
  - VERIFY: Ran `TestChainIsRefusedAtRunTime/save_from` — Result: FAIL (chain_test.go:207: failure = "call #0: save \"id\" from body.id: cel: response body is empty", want "save \"id\" from body.id: an existing drive step cannot share a scena)
  - VERIFY: Ran `TestChainIsRefusedAtRunTime/save_from` after the revert — Result: PASS
- a failed save does not fail its step, L3
  - VERIFY: Ran `TestChainMeta/a_save_that_finds_nothing` — Result: FAIL (chain_meta_test.go:300: Pass = false, reasons = "call #2: path part: {{id}} is not defined"; want a failure containing "call #1: save \"id\" from body.id: cel: evaluating)
  - VERIFY: Ran `TestChainMeta/a_save_that_finds_nothing` after the revert — Result: PASS
- the capture row reads the trace
  - VERIFY: Ran `TestEveryAssertionInAChainFetchesTheTraceIffDeclared` — Result: FAIL (chain_test.go:374: trace on ev = 0x0 and on evs = 0x0, want the same one on both, present = true controller.go:97: missing call(s) to *mocks.MockCorrelator.Resolve(is any)
  - VERIFY: Ran `TestEveryAssertionInAChainFetchesTheTraceIffDeclared` after the revert — Result: PASS
- accept trace variables in a capture
  - VERIFY: Ran `TestCELCompileCapture` — Result: FAIL (cel_test.go:317: CompileCapture error = <nil>, want prefix "references trace variable \"tokens\"")
  - VERIFY: Ran `TestCELCompileCapture` after the revert — Result: PASS
- accept computed captures
  - VERIFY: Ran `TestCELCompileCapture` — Result: FAIL (cel_test.go:317: CompileCapture error = <nil>, want prefix "capture must be a selection such as body.items[0].id")
  - VERIFY: Ran `TestCELCompileCapture` after the revert — Result: PASS
- has() counts as a selection
  - VERIFY: Ran `TestCompileValue/presence_test` — Result: FAIL (cel_test.go:182: IsSelection() = true, want false)
  - VERIFY: Ran `TestCompileValue/presence_test` after the revert — Result: PASS
- a computed index counts as a selection
  - VERIFY: Ran `TestCompileValue/computed_index` — Result: FAIL (cel_test.go:182: IsSelection() = true, want false)
  - VERIFY: Ran `TestCompileValue/computed_index` after the revert — Result: PASS
- save a null
  - VERIFY: Ran `TestCELCapture/null` — Result: FAIL (cel_test.go:382: Capture = "null", <nil>; want an error containing "is null")
  - VERIFY: Ran `TestCELCapture/null` after the revert — Result: PASS
- save a list
  - VERIFY: Ran `TestCELCapture/list` — Result: FAIL (cel_test.go:382: Capture = "[1 2]", <nil>; want an error containing "is a list")
  - VERIFY: Ran `TestCELCapture/list` after the revert — Result: PASS
- save a map
  - VERIFY: Ran `TestCELCapture/(map|whole)` — Result: FAIL (cel_test.go:382: Capture = "map[n:1]", <nil>; want an error containing "is a map")
  - VERIFY: Ran `TestCELCapture/(map|whole)` after the revert — Result: PASS
- save a double
  - VERIFY: Ran `TestCELCapture/(integer_beyond|fraction)` — Result: FAIL (cel_test.go:382: Capture = "9.223372036854776e+18", <nil>; want an error containing "is not an integer that fits in 64 bits")
  - VERIFY: Ran `TestCELCapture/(integer_beyond|fraction)` after the revert — Result: PASS
- captures parse numbers as doubles
  - VERIFY: Ran `TestCELCapture/integer_that_a_double_rounds` — Result: FAIL (cel_test.go:387: Capture = "", the value (about 9.007199254740992e+15) is not an integer that fits in 64 bits, so it may have lost digits; want "9007199254740993")
  - VERIFY: Ran `TestCELCapture/integer_that_a_double_rounds` after the revert — Result: PASS
- text after the JSON is ignored
  - VERIFY: Ran `TestCELCapture/text_after` — Result: FAIL (cel_test.go:382: Capture = "1", <nil>; want an error containing "cel: response body is not valid JSON")
  - VERIFY: Ran `TestCELCapture/text_after` after the revert — Result: PASS
- an empty body is null
  - VERIFY: Ran `TestCELCapture/empty_body` — Result: FAIL (cel_test.go:382: Capture = "", cel: evaluating "body.n": no such key: n; want an error containing "cel: response body is empty")
  - VERIFY: Ran `TestCELCapture/empty_body` after the revert — Result: PASS

`Intersects` on the new pattern, through `TestBuiltinStepPatternsAreDecidedDisjoint`: 990
pairs over 45 patterns decided, 44 of them with the new pattern, none intersecting and none
refused. The e2e lane passed with the shared harness, and no golden changed.

Restored from the #67 and #68 lists: `{{name}}` in a path, a header value and a body, with the
error texts of §4.

Choices the spec leaves open:

- A path value of `.` or `..` is refused, and so is a finished path segment that a placeholder
  helped to make `.` or `..`, such as `.{{a}}` with an empty `a`. A segment written as `%2e`
  counts too. The query is not checked.
- A malformed placeholder is quoted up to 40 characters after its braces, on one line. In a
  header value only the `{{` is quoted, at run time and in findings, because the text after it
  may be a secret.
- An empty value is accepted in a query, a header and a JSON string, and in a path segment
  that has other text. ~~`/things/{{id}}` with an empty `id` sends `/things/`.~~ Changed in
  #72: a segment that ends up empty is an error.
- `I save` before any response fails at run time with `no response yet; use an "I send" step
  first`. `mentat validate` reports it as `no-run`. An `I save` whose expression is refused
  still defines its name, so its uses are not `undefined-var` as well. After a step that no
  definition matches, no name is `undefined-var`, because that step may be the one that saves it.
- An empty body is an error when a capture reads `body`. `the run satisfies` still reads it as
  null.
- A number that is not an exact 64-bit integer, one beyond a double such as `1e400`
  included, is an error for its own capture alone. `the run satisfies` still cannot read a
  body with a number beyond a double.

Choices that differ from the spec's text:

- `CompileValue` accepts any result type, not only `dyn` and scalars. Item 17 wants `[1, 2]`
  rejected as "not a selection", and a type rule would reject it first with another message.
  The selection and trace-variable rules leave only `dyn` and scalar types.
- `Capture` has no case for `uint`. No output variable has that type, and `parseBodyExact`
  never makes one. Such a value would be an error.

## Ticket #72: poll until a response meets a condition

Mutation proofs, done as for #67. `(d)` and `(g)` are guards of the spec's item 20 table.

- accept a path segment that a placeholder left empty
  - VERIFY: Ran `TestSubstitute/empty_segment` — Result: FAIL (substitute_test.go:87: substitute("path", "/things/{{empty}}") = "/things/", ""; want "", "path part: the segment \"{{empty}}\" becomes \"\", which a server may resolve to anothe)
  - VERIFY: Ran `TestSubstitute/empty_segment` after the revert — Result: PASS
- the same mutation, L3
  - VERIFY: Ran `TestChainMeta/an_empty_value` — Result: FAIL (chain_meta_test.go:306: Pass = false, reasons = "call #2: DELETE http://127.0.0.1:PORT/things/ returned 404, expected 2xx; declare it with \"the next response has status 404\""; want )
  - VERIFY: Ran `TestChainMeta/an_empty_value` after the revert — Result: PASS
- (d) the poll returns success at its deadline, L3
  - VERIFY: Ran `TestChainMeta/\(d\)` — Result: FAIL (chain_meta_test.go:362: Pass = true, reasons = ""; want a failure containing "call #2: poll GET http://127.0.0.1:PORT/things/7: timed out after 1s (5 attempts); statuses )
  - VERIFY: Ran `TestChainMeta/\(d\)` after the revert — Result: PASS
- (g) attempts carry the run id, L3
  - VERIFY: Ran `TestChainMeta/\(g\)` — Result: FAIL (chain_meta_test.go:359: scenario failed: ["shape failed: expected exactly 1 spans matching {service.name=api}, found 4"])
  - VERIFY: Ran `TestChainMeta/\(g\)` after the revert — Result: PASS
- the same mutation, unit
  - VERIFY: Ran `TestPollAttemptsAreUntraced` — Result: FAIL (poll_test.go:311: requests: PUT /a%20b?q=a+b key="k-1" a="target" baggage="test.run.id=r" PUT /a%20b?q=a+b key="k-1" a="target" baggage="test.run.id=r")
  - VERIFY: Ran `TestPollAttemptsAreUntraced` after the revert — Result: PASS
- an attempt that hits the deadline is a transport error
  - VERIFY: Ran `TestPollTimeIsBounded/a_response` — Result: FAIL (poll_test.go:393: error = call #1: GET http://127.0.0.1:PORT/a: engine: call GET http://127.0.0.1:PORT/a: http: GET http://127.0.0.1:PORT/a for run "": Get "http://127.0.)
  - VERIFY: Ran `TestPollTimeIsBounded/a_response` after the revert — Result: PASS
- the attempts have no deadline of their own
  - VERIFY: Ran `TestPollTimeIsBounded/a_clock` — Result: FAIL (poll_test.go:393: error = call #1: GET http://127.0.0.1:PORT/a: engine: call GET http://127.0.0.1:PORT/a: http: GET http://127.0.0.1:PORT/a for run "": Get "http://127.0.)
  - VERIFY: Ran `TestPollTimeIsBounded/a_clock` after the revert — Result: PASS
- the attempts' deadline is a time of the poll's clock
  - VERIFY: Ran `TestPollStopsAt.*/first` — Result: FAIL (poll_test.go:124: poll: call #1: poll GET http://127.0.0.1:PORT/a: timed out after 0s (1 attempts); statuses seen: none; last response: none FAIL FAIL github.com/thetonym)
  - VERIFY: Ran `TestPollStopsAt.*/first` after the revert — Result: PASS
- the run budget does not limit the poll
  - VERIFY: Ran `TestPollTimeIsBounded/the_run_budget_ends_while` — Result: FAIL (poll_test.go:393: error = call #1: poll GET http://127.0.0.1:PORT/a: timed out after 407ms (5 attempts); statuses seen: 200 ×4; last response: 200 "{\"s\":0}" want a matc)
  - VERIFY: Ran `TestPollTimeIsBounded/the_run_budget_ends_while` after the revert — Result: PASS
- a spent run budget still allows an attempt
  - VERIFY: Ran `TestPollTimeIsBounded/the_run_budget_is_spent` — Result: FAIL (poll_test.go:393: error = call #2: poll GET http://127.0.0.1:PORT/a: timed out after 0s (1 attempts); statuses seen: none; last response: none want a match of ^call #2: p)
  - VERIFY: Ran `TestPollTimeIsBounded/the_run_budget_is_spent` after the revert — Result: PASS
- the wait goes past the deadline
  - VERIFY: Ran `TestPollFailures/the_last_wait` — Result: FAIL (poll_test.go:248: error = call #1: poll GET http://127.0.0.1:PORT/a: timed out after 1.2s (3 attempts); statuses seen: 200 ×3; last response: 200 "{\"status\":\"pending\")
  - VERIFY: Ran `TestPollFailures/the_last_wait` after the revert — Result: PASS
- the wait ignores a cancelled scenario
  - VERIFY: Ran `TestPollReportsACancelledScenario/while_waiting` — Result: FAIL (poll_test.go:437: the poll ended after 19.002531958s, want it to end with the scenario)
  - VERIFY: Ran `TestPollReportsACancelledScenario/while_waiting` after the revert — Result: PASS
- a cancelled scenario is a poll timeout
  - VERIFY: Ran `TestPollReportsACancelledScenario/during_an_attempt,_by` — Result: FAIL (poll_test.go:434: error = call #1: poll GET http://127.0.0.1:PORT/a: timed out after 200ms (1 attempts); statuses seen: none; last response: none, want context deadline e)
  - VERIFY: Ran `TestPollReportsACancelledScenario/during_an_attempt,_by` after the revert — Result: PASS
- any deadline error is the poll's
  - VERIFY: Ran `TestADeadlineErrorIsNotAlwaysThePolls` — Result: FAIL (poll_test.go:475: ranOut = true, want false FAIL FAIL github.com/thetonymaster/mentat/internal/steps 0.339s)
  - VERIFY: Ran `TestADeadlineErrorIsNotAlwaysThePolls` after the revert — Result: PASS
- a run budget that ends an attempt is a transport error
  - VERIFY: Ran `TestADeadlineErrorIsNotAlwaysThePolls/the_run_budget` — Result: FAIL (poll_test.go:475: ranOut = false, want true FAIL FAIL github.com/thetonymaster/mentat/internal/steps 0.340s)
  - VERIFY: Ran `TestADeadlineErrorIsNotAlwaysThePolls/the_run_budget` after the revert — Result: PASS
- drop the lower limit of every
  - VERIFY: Ran `TestPollFailures/interval_(below|just)` — Result: FAIL (poll_test.go:248: error = call #1: poll GET http://127.0.0.1:PORT/a: timed out after 1s (11 attempts); statuses seen: 200 ×10; last response: 200 "{\"status\":\"pending\")
  - VERIFY: Ran `TestPollFailures/interval_(below|just)` after the revert — Result: PASS
- the same mutation, L3
  - VERIFY: Ran `TestChainMeta/a_poll_interval` — Result: FAIL (chain_meta_test.go:362: Pass = true, reasons = ""; want a failure containing "call #1: poll GET /things/7: every 50ms must be at least 100ms and less than within 1s")
  - VERIFY: Ran `TestChainMeta/a_poll_interval` after the revert — Result: PASS
- every may be as long as within
  - VERIFY: Ran `TestPollFailures/interval_as_long` — Result: FAIL (poll_test.go:248: error = call #1: poll GET http://127.0.0.1:PORT/a: timed out after 1s (1 attempts); statuses seen: 200 ×1; last response: 200 "{\"status\":\"pending\"}")
  - VERIFY: Ran `TestPollFailures/interval_as_long` after the revert — Result: PASS
- an evaluation error on a 2xx response is tried again
  - VERIFY: Ran `TestPollFailures/(missing|2xx)` — Result: FAIL (poll_test.go:248: error = call #1: poll GET http://127.0.0.1:PORT/a: timed out after 1s (5 attempts); statuses seen: 200 ×4, 404 ×1; last response: 200 "{\"stauts\":\"shi)
  - VERIFY: Ran `TestPollFailures/(missing|2xx)` after the revert — Result: PASS
- the same mutation, L3
  - VERIFY: Ran `TestChainMeta/a_poll_condition` — Result: FAIL (chain_meta_test.go:362: Pass = false, reasons = "call #2: poll GET http://127.0.0.1:PORT/things/7: timed out after 20s (100 attempts); statuses seen: 200 ×100; last respo)
  - VERIFY: Ran `TestChainMeta/a_poll_condition` after the revert — Result: PASS
- an evaluation error on a non-2xx response fails
  - VERIFY: Ran `TestPollStopsAt.*/after_a_404` — Result: FAIL (poll_test.go:124: poll: call #1: GET http://127.0.0.1:PORT/a: cel: response body is not valid JSON: invalid character 'o' in literal null (expecting 'u') FAIL FAIL github)
  - VERIFY: Ran `TestPollStopsAt.*/after_a_404` after the revert — Result: PASS
- a poll applies the 2xx rule
  - VERIFY: Ran `TestPollStopsAt.*/a_non-2xx` — Result: FAIL (poll_test.go:124: poll: call #1: poll GET http://127.0.0.1:PORT/a: timed out after 20s (100 attempts); statuses seen: 200 ×1, 404 ×99; last response: 404 "gone" FAIL FAIL)
  - VERIFY: Ran `TestPollStopsAt.*/a_non-2xx` after the revert — Result: PASS
- a declared status is ignored at run time
  - VERIFY: Ran `TestChainIsRefusedAtRunTime/poll_with_a_declared` — Result: FAIL (chain_test.go:226: failure = "", want "call #1: poll GET /things/7: a poll does not take a declared status; put the expected status in its condition")
  - VERIFY: Ran `TestChainIsRefusedAtRunTime/poll_with_a_declared` after the revert — Result: PASS
- the condition is not checked before the first attempt
  - VERIFY: Ran `TestPollFailures/condition` — Result: FAIL (poll_test.go:248: error = call #1: poll GET http://127.0.0.1:PORT/a: timed out after 1s (5 attempts); statuses seen: 404 ×5; last response: 404 "" want call #1: poll GET )
  - VERIFY: Ran `TestPollFailures/condition` after the revert — Result: PASS
- queued headers are not sent
  - VERIFY: Ran `TestPollAttemptsAreUntraced` — Result: FAIL (poll_test.go:311: requests: PUT /a%20b?q=a+b key="" a="target" baggage="" PUT /a%20b?q=a+b key="" a="target" baggage="")
  - VERIFY: Ran `TestPollAttemptsAreUntraced` after the revert — Result: PASS
- queued headers stay queued
  - VERIFY: Ran `TestPollAttemptsAreUntraced` — Result: FAIL (poll_test.go:311: requests: PUT /a%20b?q=a+b key="k-1" a="target" baggage="" PUT /a%20b?q=a+b key="k-1" a="target" baggage="")
  - VERIFY: Ran `TestPollAttemptsAreUntraced` after the revert — Result: PASS
- a failed request drops the last response
  - VERIFY: Ran `TestPollKeepsTheLastResponse` — Result: FAIL (poll_test.go:284: evidence = {RunID:r Trace:<nil> Output:{Stdout: Stderr: ExitCode:0 Status:0 Body:[] Answer:} Failed:true FailureKind:driver FailureMsg:call #1: POST htt)
  - VERIFY: Ran `TestPollKeepsTheLastResponse` after the revert — Result: PASS
- statuses are not sorted
  - VERIFY: Ran `TestPollFailures/timeout` — Result: FAIL (poll_test.go:248: error = call #1: poll GET http://127.0.0.1:PORT/a: timed out after 1s (5 attempts); statuses seen: 503 ×1, 404 ×2, 200 ×2; last response: 200 "{\"status)
  - VERIFY: Ran `TestPollFailures/timeout` after the revert — Result: PASS
- the last body is shown whole
  - VERIFY: Ran `TestPollFailures/only` — Result: FAIL (poll_test.go:248: error = call #1: poll GET http://127.0.0.1:PORT/a: timed out after 1s (5 attempts); statuses seen: 500 ×5; last response: 500 "xxxxxxxxxxxxxxxxxxxxxxxxx)
  - VERIFY: Ran `TestPollFailures/only` after the revert — Result: PASS
- drop status-on-poll
  - VERIFY: Ran `TestChainFindings/status_step_before_a_poll` — Result: FAIL (chain_check_test.go:369: findings: want:)
  - VERIFY: Ran `TestChainFindings/status_step_before_a_poll` after the revert — Result: PASS
- a header before a poll is refused too
  - VERIFY: Ran `TestChainFindings/status_step_before_a_poll` — Result: FAIL (chain_check_test.go:369: findings: 5 status-on-poll: step "the next response has status 201": a poll does not take a declared status; put the expected status in its condi)
  - VERIFY: Ran `TestChainFindings/status_step_before_a_poll` after the revert — Result: PASS
- drop bad-cel for polls
  - VERIFY: Ran `TestChainFindings/expressions_that_cannot_end` — Result: FAIL (chain_check_test.go:369: findings: want:)
  - VERIFY: Ran `TestChainFindings/expressions_that_cannot_end` after the revert — Result: PASS
- poll conditions are scanned for placeholders
  - VERIFY: Ran `TestChainFindings/(valid_chain_with_polls|names_and)` — Result: FAIL (chain_check_test.go:369: findings: 5 undefined-var: step "I poll GET \"/a/{{id}}/{{x\" every 1s within 9s until body.m == \"{{ready}}\" && \"{{\" != \"}}\"": uses {{id}} )
  - VERIFY: Ran `TestChainFindings/(valid_chain_with_polls|names_and)` after the revert — Result: PASS
- poll paths are not scanned
  - VERIFY: Ran `TestChainFindings/names_and_placeholders_of_a_poll` — Result: FAIL (chain_check_test.go:369: findings: want:)
  - VERIFY: Ran `TestChainFindings/names_and_placeholders_of_a_poll` after the revert — Result: PASS
- a poll counts as a traced call
  - VERIFY: Ran `TestChainFindings/trace_assertion_after_polls` — Result: FAIL (chain_check_test.go:369: findings: 8 drive-after-trace: step "I send GET \"/a\"": sends a request after step "no span has status \"ERROR\"" read the trace want:)
  - VERIFY: Ran `TestChainFindings/trace_assertion_after_polls` after the revert — Result: PASS
- a trace assertion after polls only is not a reader
  - VERIFY: Ran `TestChainFindings/trace_assertion_after_polls` — Result: FAIL (chain_check_test.go:369: findings: 7 trace-without-traced-call: step "no span has status \"ERROR\"": reads the trace, but no earlier "I send" step made a traced call want)
  - VERIFY: Ran `TestChainFindings/trace_assertion_after_polls` after the revert — Result: PASS
- a poll may follow a trace assertion
  - VERIFY: Ran `TestChainFindings/poll_after_a_trace` — Result: FAIL (chain_check_test.go:369: findings: want:)
  - VERIFY: Ran `TestChainFindings/poll_after_a_trace` after the revert — Result: PASS
- poll conditions may read the trace
  - VERIFY: Ran `TestCELCompilePoll/trace` — Result: FAIL (cel_test.go:353: CompilePoll error = <nil>, want prefix "references trace variable \"services\"")
  - VERIFY: Ran `TestCELCompilePoll/trace` after the revert — Result: PASS
- the poll row forgets effectDrive
  - VERIFY: Ran `TestStepEffectsMatchWhatHandlersDo` — Result: FAIL (norun_test.go:328: the row's example returned <nil>)
  - VERIFY: Ran `TestStepEffectsMatchWhatHandlersDo` after the revert — Result: PASS

`Intersects` on the new pattern, through `TestBuiltinStepPatternsAreDecidedDisjoint`: 1035
pairs over 46 patterns decided, 45 of them with the new pattern, none intersecting and none
refused. The e2e lane passed with the shared harness, and no golden changed.

Choices the spec leaves open:

- Attempts start `every` apart, counted from the start of the previous one. An attempt that
  takes longer than `every` is followed by the next one at once, never by several. The last
  wait is cut at the deadline, and no attempt starts at the deadline itself, so `every 200ms
  within 1s` makes 5 attempts, not ⌊within/every⌋+1 = 6.
- The run budget is turned into a remaining duration once, when the poll starts, and the
  shorter of it and `within` counts. The deadline of an attempt is the remaining duration from
  the real present. The poll's clock may therefore show any date. When the run budget ends the
  poll, `<elapsed>` is shorter than `within`; the message does not name the budget, because its
  format is fixed. A budget already spent gives `timed out after 0s (0 attempts)`.
- With no response at all, the statuses clause reads `statuses seen: none`.
- `<n> attempts` includes one that the deadline cut, so it can be one more than the statuses add
  up to.
- An evaluation error on a 2xx response reads `call #k: GET <url>: <the cel error>`.
- A deadline error counts as the poll's only once the time of the attempt or of the run budget is
  over. The HTTP client's own 30s limit gives the same kind of error earlier; that is a
  transport error. A cancelled scenario, or one whose own deadline passed, gives a call error:
  `call #k: GET <url>: waiting for the next attempt: context canceled` between attempts.
- The poll step refuses, before any request and even if the pre-check did not run: a declared
  status, a duration that does not parse, and a condition that does not compile or reads the
  trace, as in `call #k: poll GET /a: until status: <error>`. Without the last one, a wrong
  condition would count as false on every non-2xx response.
- Durations have no static finding, because §5 gives none a class: a bad one fails at run time.
- A trace assertion after polls only is `trace-without-traced-call`, and a request after it is
  `drive-after-trace` as well.
- `I save` without a response now says `use an "I send" or "I poll" step first`, and a late
  target step `before the first request`.

Choices that differ from the spec's text:

- The poll lives in `internal/steps/poll.go`, not in `chain.go`, to keep both files focused.
- Guard (g) polls `GET /orders/7`. The other L3 rows need `GET /things/7` to be shipped at once.
- `InitializerWithBudget` had a lint exemption for its complexity, by name. Its body moved to
  `initializer`, so the recording of the result became a method of its own and the exemption
  was removed.
- A finished path segment before `?` that is empty because of a placeholder is an error, like
  `.` and `..`: `path part: the segment "{{id}}" becomes "", which a server may resolve to
  another path`. With an empty `id`, `DELETE /things/{{id}}` would otherwise reach the route
  of the whole collection. The orchestrator decided this after #71. An empty segment that the
  author wrote, as in `/a//b`, is still sent.

## Ticket #73: eventflow proof

All seven guards of the spec's item 20 table, mutated again on the finished code, done as
for #67.

- (a) Call injects a run id every time
  - VERIFY: Ran `TestChainMeta/\(a\)` — Result: FAIL (chain_meta_test.go:359: scenario failed: ["shape failed: expected exactly 2 spans matching {span.name=POST /things}, found 1"])
  - VERIFY: Ran `TestChainMeta/\(a\)` after the revert — Result: PASS
- (b) drop the status rule
  - VERIFY: Ran `TestChainMeta/\(b\)` — Result: FAIL (chain_meta_test.go:362: Pass = true, reasons = ""; want a failure containing "call #2: GET http://127.0.0.1:PORT/missing returned 404, expected 2xx" chain_meta_test.go:36)
  - VERIFY: Ran `TestChainMeta/\(b\)` after the revert — Result: PASS
- (c) drop the undefined-var rule
  - VERIFY: Ran `TestChainMeta/\(c\)` — Result: FAIL (chain_meta_test.go:362: Pass = false, reasons = "call #2: path part: {{nope}} is not defined"; want a failure containing "scenario-init: undefined-var: step \"I send GET )
  - VERIFY: Ran `TestChainMeta/\(c\)` after the revert — Result: PASS
- (d) the poll returns success at its deadline
  - VERIFY: Ran `TestChainMeta/\(d\)` — Result: FAIL (chain_meta_test.go:362: Pass = true, reasons = ""; want a failure containing "call #2: poll GET http://127.0.0.1:PORT/things/7: timed out after 1s (5 attempts); statuses )
  - VERIFY: Ran `TestChainMeta/\(d\)` after the revert — Result: PASS
- (e) drop the reserved-header check
  - VERIFY: Ran `TestChainMeta/\(e\)` — Result: FAIL (chain_meta_test.go:362: Pass = true, reasons = ""; want a failure containing "call #1: POST http://127.0.0.1:PORT/things: engine: request header \"Baggage\" is reserved f)
  - VERIFY: Ran `TestChainMeta/\(e\)` after the revert — Result: PASS
- (f) drop the drive-after-trace rule
  - VERIFY: Ran `TestChainMeta/\(f\)` — Result: FAIL (chain_meta_test.go:362: Pass = false, reasons = "call #2: GET http://127.0.0.1:PORT/things/7: engine: session already resolved"; want a failure containing "scenario-init:)
  - VERIFY: Ran `TestChainMeta/\(f\)` after the revert — Result: PASS
- (g) poll attempts carry the run id
  - VERIFY: Ran `TestChainMeta/\(g\)` — Result: FAIL (chain_meta_test.go:359: scenario failed: ["shape failed: expected exactly 1 spans matching {service.name=api}, found 4"] chain_meta_test.go:368: 4 requests carried a run )
  - VERIFY: Ran `TestChainMeta/\(g\)` after the revert — Result: PASS

### First `verify.sh` run

The first full run had no `WRONG` line. It used the `want` texts of item 23 (`shipping`,
`rejected`). The first failure reason of each new `CASES` row:

| Defect | Scenario | Reason |
|---|---|---|
| `ship_unpaid` | `@chain_declined` | `sequence failed: forbidden service "shipping" was called` |
| `late_ship_unpaid` | `@chain_declined` | `sequence failed: forbidden service "shipping" was called` |
| `oversell` | `@chain_rejected` | `result failed: result json-subset: want "{\"status\": \"rejected\"}" not a subset of got "{\"orderId\":\"ZNWICHNNT5AYIRML26V57QI6UC\",\"status\":\"shipped\"}\n"` |

None is a timeout. The `want` texts were then made specific to these reasons, because the
error of a ledger timeout names `shipping` as well.

### The ledger wait and the late shipment

Runs against eventflow with `BUG=late_ship_unpaid`. The settle runs use the same target with
`completeness: { mode: settle, settle: "5s" }`. The probe is `@chain_declined` with other
assertions: `cancelled`, `exactly 1 span matches "span.kind=SPAN_KIND_SERVER"` and
`exactly 1 span matches "span.name=shipment.create"`.

| Scenario | Shipping | Ledger | Settle 5s |
|---|---|---|---|
| probe | idle | passed, 13s | failed, 8s: `expected exactly 1 spans matching {span.name=shipment.create}, found 0` |
| `@chain_declined` | idle | failed, 14s: `forbidden service "shipping" was called` | failed, 5s, same reason |
| `@chain_declined` | two orders ahead | failed, 37s: `forbidden service "shipping" was called` | **passed**, 6s |

- The ledger wait brings the late shipment into the judged trace. In the trace of the idle
  `@chain_declined` ledger run (`8a6c8886-4bda-40ac-aea2-bb36e3336b57`), `shipment.create`
  starts 12.018s after the POST. The poll had ended after about 0.2s.
- With shipping idle, `@chain_declined` does not need that wait: the `receive
  inventory.reserved` span of shipping was there 9ms after the POST. So the
  `late_ship_unpaid` chain row of `verify.sh` does not prove the wait. The probe and the
  backlog runs do.

### Poll attempts

- That trace has 36 spans, one of kind SERVER (`POST /orders`), and none from a poll. This
  alone proves little, because eventflow does not trace `GET /orders/{id}`.
- A logging proxy in front of the API showed the cause that Mentat controls: the POST
  carried `baggage: test.run.id=<run id>`, and none of the three poll attempts of two runs had a
  `baggage` header. Guard (g) covers the same on a server that would record them.
- Without the declaration, `GET /orders/does-not-exist` failed the send:
  `call #1: GET http://127.0.0.1:18090/orders/does-not-exist returned 404, expected 2xx; declare
  it with "the next response has status 404"`. The console output of that run showed the value
  of its header step, and its JSON report did not.

### Final `verify.sh` run and the baseline

Full output with the final `want` texts, exit code on the last line:
[research/verify-after.txt](./research/verify-after.txt). It has no `WRONG` line.

- All 12 `orders.feature` rows have the status and label of the baseline, and a reason that
  still contains the row's `want` text. The failed scenarios are the same too; only their
  order varies.
- The new lines are `healthy chain.feature` and the three new `CASES` rows. Their reasons
  are those of the first run, apart from the order id.
- `ship_unpaid` can also fail `@chain_shipped`, which no row checks. It did in the first run,
  not in the final one, and in 2 of 6 extra runs: once on the order of the services, and once
  on the poll timeout, with the order at `paid`. Shipping and payment race, and a late `paid`
  replaces `shipped`. `@chain_declined` is not affected, because `shipped` and `cancelled`
  both end its poll.

## Review fixes

Fixes for the findings of the final review, mutated and logged as for #67. No step pattern
changed, so there is no new `Intersects` result.

- `HEAD` added to the row `I send`
  - VERIFY: Ran `TestChainPatternsArePinnedToTheirStepDefsRows` — Result: FAIL (chain_check_test.go:562: the chain rules read ^I poll (GET|POST|PUT|PATCH|DELETE) "([^"]+)" every (\S+) within (\S+) until (.+)$)
  - VERIFY: Ran `TestChainPatternsArePinnedToTheirStepDefsRows` after the revert — Result: PASS
- `HEAD` added to the row `I send ... with body:`
  - VERIFY: Ran `TestChainPatternsArePinnedToTheirStepDefsRows` — Result: FAIL (chain_check_test.go:562: the chain rules read ^I poll (GET|POST|PUT|PATCH|DELETE) "([^"]+)" every (\S+) within (\S+) until (.+)$)
  - VERIFY: Ran `TestChainPatternsArePinnedToTheirStepDefsRows` after the revert — Result: PASS
- `HEAD` added to the row `I poll`
  - VERIFY: Ran `TestChainPatternsArePinnedToTheirStepDefsRows` — Result: FAIL (chain_check_test.go:562: the chain rules read ^I poll (GET|POST|PUT|PATCH|DELETE) "([^"]+)" every (\S+) within (\S+) until (.+)$)
  - VERIFY: Ran `TestChainPatternsArePinnedToTheirStepDefsRows` after the revert — Result: PASS
- status row takes `\d{3,4}`
  - VERIFY: Ran `TestChainPatternsArePinnedToTheirStepDefsRows` — Result: FAIL (chain_check_test.go:562: the chain rules read ^I poll (GET|POST|PUT|PATCH|DELETE) "([^"]+)" every (\S+) within (\S+) until (.+)$)
  - VERIFY: Ran `TestChainPatternsArePinnedToTheirStepDefsRows` after the revert — Result: PASS
- save row takes `-` in names
  - VERIFY: Ran `TestChainPatternsArePinnedToTheirStepDefsRows` — Result: FAIL (chain_check_test.go:562: the chain rules read ^I poll (GET|POST|PUT|PATCH|DELETE) "([^"]+)" every (\S+) within (\S+) until (.+)$)
  - VERIFY: Ran `TestChainPatternsArePinnedToTheirStepDefsRows` after the revert — Result: PASS
- header row takes an empty name
  - VERIFY: Ran `TestChainPatternsArePinnedToTheirStepDefsRows` — Result: FAIL (chain_check_test.go:562: the chain rules read ^I poll (GET|POST|PUT|PATCH|DELETE) "([^"]+)" every (\S+) within (\S+) until (.+)$)
  - VERIFY: Ran `TestChainPatternsArePinnedToTheirStepDefsRows` after the revert — Result: PASS
- only a well-formed header step is redacted
  - VERIFY: Ran `TestHeaderValuesNeverAppearInFindings/the_next_request_has_header_"X-K"_set_to:` — Result: FAIL (chain_test.go:885: findings = [{File:TMP/f.feature Line:4 Class:unbound-step Message:no step matches "the next request has header \"X-K\" set to: \"s3cret\""}], want one unbound-step that starts with "no step matches \"", without )
  - VERIFY: Ran `TestHeaderValuesNeverAppearInFindings/the_next_request_has_header_"X-K"_set_to:` after the revert — Result: PASS
- the words match in lower case only
  - VERIFY: Ran `TestHeaderValuesNeverAppearInFindings/The__Next` — Result: FAIL (chain_test.go:885: findings = [{File:TMP/f.feature Line:4 Class:unbound-step Message:no step matches "The Next\tREQUEST has HEADER \"X-K\" set to \"s3cret\""}], want one unbound-step that starts with "no step matches \"", without )
  - VERIFY: Ran `TestHeaderValuesNeverAppearInFindings/The__Next` after the revert — Result: PASS
- a quote ahead of the word `header` is ignored
  - VERIFY: Ran `TestHeaderValuesNeverAppearInFindings/the_next_request_has_"X-K:` — Result: FAIL (chain_test.go:885: findings = [{File:TMP/f.feature Line:4 Class:unbound-step Message:no step matches "the next request has \"X-K: s3cret\" as a header <redacted>"}], want one unbound-step that starts with "no step matches \"", wit)
  - VERIFY: Ran `TestHeaderValuesNeverAppearInFindings/the_next_request_has_"X-K:` after the revert — Result: PASS
- the name may span quotes
  - VERIFY: Ran `TestHeaderValuesNeverAppearInFindings/.*set_to_"b"` — Result: FAIL (chain_test.go:885: findings = [{File:TMP/f.feature Line:4 Class:unbound-step Message:no step matches "the next request has header \"X-K\" is \"s3cret\" set to \"<redacted>\""}], want one unbound-step that starts with "no step matc)
  - VERIFY: Ran `TestHeaderValuesNeverAppearInFindings/.*set_to_"b"` after the revert — Result: PASS
- a step without the word `request` is cut too
  - VERIFY: Ran `TestRedactHeaderValue/no_request` — Result: FAIL (chain_test.go:914: redactHeaderValue("the result contains \"header\"") = "the result contains <redacted>", want "the result contains \"header\"")
  - VERIFY: Ran `TestRedactHeaderValue/no_request` after the revert — Result: PASS
- the report keeps the step text
  - VERIFY: Ran `TestHeaderValuesNeverAppearInFindings/the_next_request_has_header_X-K` — Result: FAIL (chain_test.go:888: Pass = false, reasons = ["step is undefined: the next request has header X-K set to \"s3cret\""]; want a failure without the header value)
  - VERIFY: Ran `TestHeaderValuesNeverAppearInFindings/the_next_request_has_header_X-K` after the revert — Result: PASS
- the report keeps the text of an ambiguous step
  - VERIFY: Ran `TestHeaderValuesNeverAppearInFindings/mistyped_step_that_two` — Result: FAIL (chain_test.go:888: Pass = false, reasons = ["ambiguous step definition, step text: the request header \"X-K\" is \"s3cret\"\n matches:\n ^the request header \"X-K\" is (.+)$\n ^the request header \"([^\"]+)\" is \"([^\"]+)\"$"]; w)
  - VERIFY: Ran `TestHeaderValuesNeverAppearInFindings/mistyped_step_that_two` after the revert — Result: PASS
- the shorter step text is replaced first
  - VERIFY: Ran `TestShorterStepDoesNotUncoverAHeaderValue` — Result: FAIL (chain_test.go:930: Pass = false, reasons = "step is undefined: the next request has header <redacted> set: \"s3cret\""; want a failure that ends in "step is undefined: the next request has header <redacted>")
  - VERIFY: Ran `TestShorterStepDoesNotUncoverAHeaderValue` after the revert — Result: PASS

- godog v0.15.1 puts the text of an undefined or ambiguous step into its error as written,
  neither quoted nor escaped (`suite.go:277` and `suite.go:551`). The raw errors were seen in
  the red runs: `step is undefined: <text>` and `ambiguous step definition, step text:
  <text>`. The snippet for an undefined step goes to the console only.
- The report hides the longest step text first. One step's text can be the start of
  another's, and replacing it first left the rest of the longer one, with the value.
- Before the fix the pin test was red, because the rules read shortened copies of the rows.
  They now read exact copies, and a Chain row without a copy fails the test too.
- `mentat validate --help` did not name placeholders, saved values or polls.
  `TestValidateUsageListsTheChecksItPerforms` was red for each before the text changed.
- A word up to two letters away from `request` or `header` counts as it, so `requset` and
  `haeder` are covered. Not covered: a step that leaves one of the words out, or misspells it
  by more. Hiding every step that matches nothing would cover those, but then no such message
  would say which text is wrong.
