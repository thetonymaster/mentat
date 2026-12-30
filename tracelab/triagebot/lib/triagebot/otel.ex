defmodule Triagebot.Otel do
  @moduledoc """
  What Mentat needs on the trace beyond Normandy's own OpenTelemetry bridge.

  The bridge never exports tool arguments or results, so the tools add them here.
  """

  @doc "Adds a call's arguments and result to the current tool span, and returns the result."
  def record_tool_call(args, {_status, value} = result) do
    :otel_span.set_attributes(:otel_tracer.current_span_ctx(:otel_ctx.get_current()), %{
      "gen_ai.tool.call.arguments" => Jason.encode!(args),
      "gen_ai.tool.call.result" => value
    })

    result
  end
end
