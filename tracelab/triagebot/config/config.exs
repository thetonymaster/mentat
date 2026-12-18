import Config

# stdout is the answer Mentat evaluates; everything else goes to stderr.
config :logger, :default_handler, config: [type: :standard_error]
config :logger, level: :warning

# Spans are exported as they end, so none is pending when the process exits.
config :opentelemetry, span_processor: :simple
config :opentelemetry, resource: %{service: %{name: "triagebot"}}
config :opentelemetry_exporter, otlp_protocol: :http_protobuf

if config_env() == :test, do: config(:opentelemetry, traces_exporter: :none)
