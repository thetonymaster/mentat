defmodule Triagebot do
  @moduledoc "Runs one prompt through `Triagebot.Agent`."

  alias Normandy.LLM.ClaudioAdapter

  @spec run(String.t(), struct()) :: {:ok, String.t()} | {:error, Exception.t()}
  def run(prompt, client) do
    agent = Triagebot.Agent.new(client: client)

    case Triagebot.Agent.run(agent, prompt) do
      {:ok, _agent, response} -> {:ok, response.chat_message}
      {:error, error} -> {:error, error}
    end
  end

  @doc """
  The model behind the agent: Claude, or the script named by `TRIAGE_SCRIPT`.
  """
  @spec client!() :: struct()
  def client! do
    case System.get_env("TRIAGE_SCRIPT", "") do
      "" -> claude!()
      name -> Triagebot.Script.client!(name)
    end
  end

  defp claude! do
    key =
      Enum.find_value(["ANTHROPIC_API_KEY", "API_KEY"], fn name ->
        case System.get_env(name, "") do
          "" -> nil
          key -> key
        end
      end) || raise "no API key: set ANTHROPIC_API_KEY or API_KEY"

    # :default fallbacks retry a safety-classifier refusal on another model.
    %ClaudioAdapter{
      api_key: key,
      options: %{effort: :medium, fallbacks: :default, timeout: 60_000}
    }
  end
end
