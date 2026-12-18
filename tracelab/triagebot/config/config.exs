import Config

# stdout is the answer Mentat evaluates; everything else goes to stderr.
config :logger, :default_handler, config: [type: :standard_error]
config :logger, level: :warning

# Spans are exported as they end, so none is pending when the process exits.
# The name is the one :otel_simple_processor.set_exporter/2 looks up in the tests.
exporter = if config_env() == :test, do: :none, else: {:opentelemetry_exporter, %{}}

config :opentelemetry,
  processors: [{Triagebot.SpanProcessor, %{name: :global, exporter: exporter}}]

config :opentelemetry, resource: %{service: %{name: "triagebot"}}
config :opentelemetry_exporter, otlp_protocol: :http_protobuf
