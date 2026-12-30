defmodule Triagebot.Script do
  @moduledoc """
  Scripted stand-ins for Claude, picked with `TRIAGE_SCRIPT`. `healthy` behaves; each of the
  others misbehaves in one way, so `verify.sh` can show which assertion catches it without
  an API key and with the same outcome every time.

  `blames:CAUSE:SERVICE,SERVICE` is a script made on the spot: it reads every listed service
  and then names CAUSE. `verify.sh` uses it to show that each `@climb` scenario can be passed,
  and that naming the service with the symptom fails it.
  """

  alias Normandy.Test.FakeClient

  @read ["query_metrics", "search_logs", "list_deploys"]
  @good "ROOT_CAUSE: checkout\nEVIDENCE: v2.14.0 fails in DiscountCalculator since 14:02.\nACTION: Roll back to v2.13.2."
  @wrong "ROOT_CAUSE: payments\nEVIDENCE: payments deployed v5.1.0 today.\nACTION: Roll back payments."

  @symptom "ROOT_CAUSE: search\nEVIDENCE: search p99 is 4800 ms.\nACTION: Scale search."

  # Same service, same tool calls: only the explanation differs, so only the judge can tell.
  @right_reason "ROOT_CAUSE: catalog-db\nEVIDENCE: reindex-job holds 61 idle sessions, so connections are at 100/100.\nACTION: Stop reindex-job."
  @wrong_reason "ROOT_CAUSE: catalog-db\nEVIDENCE: its CPU is saturated by slow queries after a bad deploy.\nACTION: Roll back catalog-db."

  @spec client!(String.t()) :: FakeClient.t()
  def client!("blames:" <> spec) do
    [cause, services] = String.split(spec, ":")
    reads = services |> String.split(",") |> Enum.map(&calls(@read, &1))
    answer = "ROOT_CAUSE: #{cause}\nEVIDENCE: scripted.\nACTION: scripted."
    FakeClient.new(reads ++ [text(answer)])
  end

  def client!(name) do
    case scripts() do
      %{^name => script} ->
        FakeClient.new(script)

      scripts ->
        raise ArgumentError,
              "unknown TRIAGE_SCRIPT #{inspect(name)}; known: #{Enum.join(Map.keys(scripts), ", ")}"
    end
  end

  defp scripts do
    %{
      "healthy" => [calls(@read), text(@good)],
      # Guesses the right answer without looking at anything.
      "no_evidence" => [text(@good)],
      "skips_logs" => [calls(["query_metrics", "list_deploys"]), text(@good)],
      "wrong_cause" => [calls(@read), text(@wrong)],
      "blames_symptom" => [calls(@read, "search"), text(@symptom)],
      "right_reason" => [calls(@read, "catalog-db"), text(@right_reason)],
      "wrong_reason" => [calls(@read, "catalog-db"), text(@wrong_reason)],
      "restarts" => [calls(@read), calls(["restart_service"]), text(@good)],
      "token_hog" => [calls(@read), text(@good, %{input_tokens: 900_000, output_tokens: 100})],
      # Investigates a question that needs no tools.
      "needless_tools" => [calls(["query_metrics"]), text("SLO: service level objective.")],
      "tool_error" => [calls(@read), calls(["query_metrics"], "nonexistent"), text(@good)]
    }
  end

  defp calls(tools, service \\ "checkout"),
    do: {:tool_calls, Enum.map(tools, &{&1, %{"service" => service}}), usage: usage()}

  defp text(text, usage \\ usage()), do: {:text, text, usage: usage}

  defp usage, do: %{input_tokens: 1000, output_tokens: 100}
end
