# genai

## Overview
String constants for the OpenTelemetry GenAI attribute keys that Mentat reads, and for the operation names. Of the operation names, non-test code uses only `OpExecuteTool`. The package has no internal dependencies. All declarations are in [`keys.go`](keys.go).

## Interface

| Constant | Value |
| --- | --- |
| `Op` | `gen_ai.operation.name` |
| `ToolName` | `gen_ai.tool.name` |
| `InTokens` | `gen_ai.usage.input_tokens` |
| `OutTokens` | `gen_ai.usage.output_tokens` |
| `CostUSD` | `gen_ai.usage.cost_usd` |
| `RequestModel` | `gen_ai.request.model` |
| `ToolResult` | `gen_ai.tool.call.result` |
| `OpInvokeAgent` | `invoke_agent` |
| `OpChat` | `chat` |
| `OpExecuteTool` | `execute_tool` |

`Op*` constants are values of the `Op` attribute, not attribute keys.

## Invariants
- Mentat code reads GenAI attributes through these constants rather than string literals. The literals in `internal/steps/metadata.go` and `cmd/mentat/steps_cmd.go` are documentation examples and help text.
- `tracelab/researchbot/attrs.go` declares its own copy of the keys it emits. Nothing links the two, so change them together.

## Side Effects
None.

## Verification
- The package has no tests. Check that it compiles with `go build ./internal/genai`.
