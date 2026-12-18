defmodule Triagebot.SpanProcessor do
  @moduledoc """
  Exports each span as it ends, with token usage on the `chat` span only.

  Normandy's bridge puts the same tokens on the run, on each `chat` and on each provider
  request behind it. Mentat sums the attribute over every span, so it would count them
  three times. Everything else is OpenTelemetry's simple processor.
  """

  @behaviour :otel_span_processor

  require Record

  Record.defrecordp(
    :span,
    Record.extract(:span, from_lib: "opentelemetry/include/otel_span.hrl")
  )

  defdelegate start_link(config), to: :otel_simple_processor

  @impl true
  defdelegate on_start(ctx, span, config), to: :otel_simple_processor

  @impl true
  def on_end(span, config), do: span |> count_once() |> :otel_simple_processor.on_end(config)

  @impl true
  defdelegate force_flush(config), to: :otel_simple_processor

  defp count_once(span(attributes: attributes) = span) do
    all = :otel_attributes.map(attributes)

    if llm_call?(all) do
      span
    else
      kept =
        Map.reject(all, fn {key, _} -> String.starts_with?(to_string(key), "gen_ai.usage.") end)

      span(span, attributes: :otel_attributes.new(kept, 128, :infinity))
    end
  end

  # Only the provider-request spans, which are also named "chat", have a request kind.
  defp llm_call?(attributes) do
    attributes["gen_ai.operation.name"] == "chat" and
      not is_map_key(attributes, "normandy.request_kind")
  end
end
