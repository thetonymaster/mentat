defmodule Triagebot.MixProject do
  use Mix.Project

  def project do
    [
      app: :triagebot,
      version: "0.1.0",
      elixir: "~> 1.17",
      deps: deps()
    ]
  end

  def application, do: [extra_applications: [:logger]]

  defp deps do
    [
      {:normandy, "~> 2.6"},
      {:telemetry, "~> 1.3"},
      {:opentelemetry_exporter, "~> 1.8"},
      {:opentelemetry, "~> 1.5"},
      {:opentelemetry_api, "~> 1.4"}
    ]
  end
end
