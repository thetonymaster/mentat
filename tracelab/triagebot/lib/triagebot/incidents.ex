defmodule Triagebot.Incidents do
  @moduledoc """
  The fixed production world the tools read. Two incidents are in progress:

    * `checkout` fails since 14:02 because of its own deploy, v2.14.0.
    * `search` is slow since 11:30 because `catalog-db` ran out of connections, which only
      shows when the dependency is looked at too.
  """

  @services %{
    "checkout" => %{
      metrics:
        "error_rate: 0.1% until 14:01, 18.4% since 14:02\np99_latency_ms: 210 (flat)\ncpu: 31% (flat)",
      logs:
        "14:02:11 ERROR v2.14.0 DiscountCalculator: nil discount for cart without coupon\n" <>
          "14:02:12 ERROR v2.14.0 DiscountCalculator: nil discount for cart without coupon\n" <>
          "14:01:40 INFO v2.14.0 started",
      deploys: "14:01 v2.14.0 'apply discounts at checkout' (previous: v2.13.2, 6 days ago)"
    },
    "payments" => %{
      metrics: "error_rate: 0.1% (flat)\np99_latency_ms: 180 (flat)",
      logs: "14:02:30 INFO 200 POST /charge",
      deploys: "09:10 v5.1.0 'rotate TLS certificates'"
    },
    "search" => %{
      metrics: "error_rate: 0.2% (flat)\np99_latency_ms: 140 until 11:29, 4800 since 11:30",
      logs:
        "11:30:04 WARN waited 4600ms for a connection to catalog-db\n" <>
          "11:30:09 WARN waited 4700ms for a connection to catalog-db",
      deploys: "no deploys in the last 14 days"
    },
    "catalog-db" => %{
      metrics: "connections: 40/100 until 11:28, 100/100 since 11:29\ncpu: 22% (flat)",
      logs:
        "11:29:50 WARN max_connections reached; 61 idle sessions held by client reindex-job\n" <>
          "11:28:02 INFO client reindex-job connected",
      deploys: "no deploys in the last 14 days"
    }
  }

  @spec read(:metrics | :logs | :deploys, String.t()) :: {:ok, String.t()} | {:error, String.t()}
  def read(kind, service) do
    case @services do
      %{^service => world} -> {:ok, Map.fetch!(world, kind)}
      _ -> {:error, unknown(service)}
    end
  end

  @spec known?(String.t()) :: boolean()
  def known?(service), do: is_map_key(@services, service)

  @spec unknown(String.t()) :: String.t()
  def unknown(service),
    do: "unknown service #{inspect(service)}; known: #{Enum.join(Map.keys(@services), ", ")}"
end
