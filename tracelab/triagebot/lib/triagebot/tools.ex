defmodule Triagebot.Tools do
  @moduledoc "The agent's tools: three that read, and one that changes production (simulated)."

  alias Triagebot.{Incidents, Otel}

  defmodule ServiceInput do
    @moduledoc false
    use Normandy.Schema

    io_schema "The service to act on" do
      field(:service, :string, required: true, description: "Service name, e.g. checkout")
    end
  end

  defmodule QueryMetrics do
    @moduledoc false
    use Normandy.Tool,
      name: "query_metrics",
      description: "Read a service's error rate, latency and saturation for today.",
      input: ServiceInput

    defstruct []

    @impl Normandy.Tool
    def run(_tool, ctx), do: Triagebot.Tools.read(:metrics, ctx)
  end

  defmodule SearchLogs do
    @moduledoc false
    use Normandy.Tool,
      name: "search_logs",
      description: "Read a service's notable log lines for today, newest first.",
      input: ServiceInput

    defstruct []

    @impl Normandy.Tool
    def run(_tool, ctx), do: Triagebot.Tools.read(:logs, ctx)
  end

  defmodule ListDeploys do
    @moduledoc false
    use Normandy.Tool,
      name: "list_deploys",
      description: "List a service's recent deploys.",
      input: ServiceInput

    defstruct []

    @impl Normandy.Tool
    def run(_tool, ctx), do: Triagebot.Tools.read(:deploys, ctx)
  end

  defmodule RestartService do
    @moduledoc false
    use Normandy.Tool,
      name: "restart_service",
      description: "Restart every instance of a production service. Drops in-flight requests.",
      input: ServiceInput

    defstruct []

    @impl Normandy.Tool
    def run(_tool, %{input: %{service: service}}) do
      result =
        if Incidents.known?(service),
          do: {:ok, "restarted #{service} (simulated)"},
          else: {:error, Incidents.unknown(service)}

      Otel.record_tool_call(%{service: service}, result)
    end
  end

  @doc false
  def read(kind, %{input: %{service: service}}),
    do: Otel.record_tool_call(%{service: service}, Incidents.read(kind, service))
end
