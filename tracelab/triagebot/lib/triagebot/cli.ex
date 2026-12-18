defmodule Triagebot.CLI do
  @moduledoc """
  `triagebot --prompt TEXT`: prints the agent's answer on stdout and nothing else.
  Exit status 1 means the run failed, 2 means the command line is wrong.
  """

  def main(argv) do
    case OptionParser.parse(argv, strict: [prompt: :string]) do
      {[prompt: prompt], [], []} -> triage(prompt)
      _ -> fail(2, "usage: triagebot --prompt TEXT (got #{inspect(argv)})")
    end
  end

  defp triage(prompt) do
    :ok = Normandy.Telemetry.OpenTelemetry.attach()

    case Triagebot.run(prompt, Triagebot.client!()) do
      {:ok, answer} -> IO.puts(answer)
      {:error, error} -> fail(1, "run failed: " <> Exception.message(error))
    end
  end

  defp fail(status, message) do
    IO.puts(:stderr, "triagebot: " <> message)
    System.halt(status)
  end
end
