defmodule Triagebot.Otel do
  @moduledoc """
  Turns Normandy's `:telemetry` events into the OpenTelemetry GenAI spans Mentat reads.

  Normandy has no OpenTelemetry dependency and never emits tool arguments or results, so
  the tools add those with `record_tool_call/2`.

  Tokens go on the `chat` span only. Normandy also reports them on the run (as totals) and
  on each provider request, and Mentat sums the attribute over every span in the trace.
  """

  @spans [[:normandy, :agent, :run], [:normandy, :agent, :llm_call], [:normandy, :tool, :execute]]
  @handler "triagebot-otel"

  def attach do
    events = for span <- @spans, phase <- [:start, :stop, :exception], do: span ++ [phase]
    :ok = :telemetry.attach_many(@handler, events, &__MODULE__.handle/4, nil)
  end

  def detach, do: :telemetry.detach(@handler)

  @doc "Adds a call's arguments and result to the current tool span, and returns the result."
  def record_tool_call(args, {_status, value} = result) do
    :otel_span.set_attributes(current_span(), %{
      "gen_ai.tool.call.arguments": Jason.encode!(args),
      "gen_ai.tool.call.result": value
    })

    result
  end

  @doc false
  # Start and stop of one span fire in the same process, so the open span is kept there.
  def handle([:normandy | event], _measurements, meta, _config) do
    case Enum.split(event, -1) do
      {span, [:start]} -> open(span, meta)
      {span, [:stop]} -> close(span, meta)
      {span, [:exception]} -> close_failed(span, meta)
    end
  end

  defp open(span, meta) do
    {name, attributes} = describe(span, meta)
    parent = :otel_ctx.get_current()

    ctx =
      :otel_tracer.start_span(
        parent,
        :opentelemetry.get_application_tracer(__MODULE__),
        name,
        %{attributes: attributes}
      )

    token = :otel_ctx.attach(:otel_tracer.set_current_span(parent, ctx))
    Process.put({__MODULE__, meta.telemetry_span_context}, token)
  end

  defp close(span, meta) do
    :otel_span.set_attributes(current_span(), stop_attributes(span, meta))

    if meta[:status] == :error,
      do: set_error(to_string(meta[:error_type]))

    finish(meta)
  end

  # A failed LLM call still bills tokens; its error carries the counts.
  defp close_failed(span, meta) do
    with %Normandy.LLMError{usage_counts: %{} = counts} <- meta.reason,
         do: :otel_span.set_attributes(current_span(), stop_attributes(span, counts))

    set_error(inspect(meta.reason, limit: 5, printable_limit: 200))
    finish(meta)
  end

  defp finish(meta) do
    :otel_span.end_span(current_span())
    :otel_ctx.detach(Process.delete({__MODULE__, meta.telemetry_span_context}))
  end

  defp current_span, do: :otel_tracer.current_span_ctx(:otel_ctx.get_current())

  defp set_error(message),
    do: :otel_span.set_status(current_span(), :opentelemetry.status(:error, message))

  defp describe([:agent, :run], meta) do
    {"invoke_agent #{meta.agent_name}",
     %{"gen_ai.operation.name": "invoke_agent", "gen_ai.agent.name": meta.agent_name}}
  end

  defp describe([:agent, :llm_call], meta) do
    {"chat #{meta.model}",
     %{"gen_ai.operation.name": "chat", "gen_ai.request.model": to_string(meta.model)}}
  end

  defp describe([:tool, :execute], meta) do
    {"execute_tool #{meta.tool_name}",
     %{"gen_ai.operation.name": "execute_tool", "gen_ai.tool.name": to_string(meta.tool_name)}}
  end

  defp stop_attributes([:agent, :llm_call], meta) do
    for {key, source} <- [
          "gen_ai.usage.input_tokens": :input_tokens,
          "gen_ai.usage.output_tokens": :output_tokens
        ],
        is_integer(meta[source]),
        into: %{},
        do: {key, meta[source]}
  end

  defp stop_attributes(_span, _meta), do: %{}
end
