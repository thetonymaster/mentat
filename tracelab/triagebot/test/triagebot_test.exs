defmodule TriagebotTest do
  # The exporter and the telemetry handler are global, so these tests run one at a time.
  use ExUnit.Case, async: false

  require Record

  Record.defrecordp(
    :span,
    Record.extract(:span, from_lib: "opentelemetry/include/otel_span.hrl")
  )

  setup do
    :otel_simple_processor.set_exporter(:otel_exporter_pid, self())
    :ok = Normandy.Telemetry.OpenTelemetry.attach()
    on_exit(&Normandy.Telemetry.OpenTelemetry.detach/0)
  end

  defp run(script, prompt \\ "checkout is failing") do
    {:ok, answer} = Triagebot.run(prompt, Triagebot.Script.client!(script))
    {answer, spans()}
  end

  defp spans(acc \\ []) do
    receive do
      {:span, s} ->
        attrs = s |> span(:attributes) |> :otel_attributes.map()

        spans([
          %{
            name: span(s, :name),
            id: span(s, :span_id),
            parent: span(s, :parent_span_id),
            status: span(s, :status),
            attrs: attrs
          }
          | acc
        ])
    after
      100 -> Enum.reverse(acc)
    end
  end

  defp op(spans, op), do: Enum.filter(spans, &(&1.attrs["gen_ai.operation.name"] == op))
  defp tools(spans), do: spans |> op("execute_tool") |> Enum.map(& &1.attrs["gen_ai.tool.name"])

  test "a run is one invoke_agent root with its chat and tool spans beneath it" do
    {answer, spans} = run("healthy")

    assert answer =~ "ROOT_CAUSE: checkout"
    assert [%{id: root, parent: no_parent}] = op(spans, "invoke_agent")
    assert no_parent in [:undefined, 0]
    assert tools(spans) == ["query_metrics", "search_logs", "list_deploys"]
    assert Enum.all?(op(spans, "chat") ++ op(spans, "execute_tool"), &(&1.parent == root))
  end

  test "tool spans carry the arguments and the result the model saw" do
    {_answer, spans} = run("healthy")
    logs = Enum.find(spans, &(&1.attrs["gen_ai.tool.name"] == "search_logs"))

    assert Jason.decode!(logs.attrs["gen_ai.tool.call.arguments"]) == %{"service" => "checkout"}
    assert logs.attrs["gen_ai.tool.call.result"] =~ "DiscountCalculator"
  end

  test "each LLM call's tokens are counted once across the trace" do
    {_answer, spans} = run("healthy")

    total =
      for s <- spans,
          k <- ["gen_ai.usage.input_tokens", "gen_ai.usage.output_tokens"],
          reduce: 0,
          do: (sum -> sum + Map.get(s.attrs, k, 0))

    # The healthy script makes two calls of 1000 input and 100 output tokens.
    assert total == 2200
  end

  test "a provider request span keeps its attributes but not its tokens" do
    # Scripted models make no provider request, so this fires the event Normandy fires.
    meta = %{model: "claude-opus-5-5", request_kind: :initial}
    stop = Map.merge(meta, %{response_id: "msg_1", input_tokens: 1000, output_tokens: 100})
    :telemetry.span([:normandy, :llm, :request], meta, fn -> {:ok, stop} end)

    assert [%{name: "chat claude-opus-5-5 request", attrs: attrs}] = spans()
    assert attrs["gen_ai.response.id"] == "msg_1"
    refute Enum.any?(Map.keys(attrs), &String.starts_with?(&1, "gen_ai.usage."))
  end

  test "a failed LLM call still records the tokens it billed, once" do
    client =
      Normandy.Test.FakeClient.new([
        {:text, "cut off",
         stop_reason: :max_tokens, usage: %{input_tokens: 700, output_tokens: 50}}
      ])

    assert {:error, %Normandy.LLMError{type: :max_tokens}} = Triagebot.run("hi", client)
    spans = spans()

    assert [%{attrs: chat, status: status}] = op(spans, "chat")
    assert elem(status, 1) == :error
    assert chat["gen_ai.usage.input_tokens"] == 700
    assert chat["gen_ai.usage.output_tokens"] == 50

    assert [%{attrs: run}] = op(spans, "invoke_agent")
    refute Map.has_key?(run, "gen_ai.usage.input_tokens")
  end

  test "a failing tool marks its span as an error" do
    {_answer, spans} = run("tool_error")

    assert %{status: status, attrs: attrs} = spans |> op("execute_tool") |> List.last()
    assert elem(status, 1) == :error
    assert attrs["gen_ai.tool.call.result"] =~ "unknown service"
  end

  test "an unknown script is an error that names the known ones" do
    assert_raise ArgumentError, ~r/"nope".*healthy/, fn -> Triagebot.Script.client!("nope") end
  end
end
