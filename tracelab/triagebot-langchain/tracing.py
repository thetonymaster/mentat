"""LangChain's own OpenTelemetry spans, sent to the collector in the shape Mentat reads.

LangChain puts a tool's input and output in gen_ai.prompt and gen_ai.completion, and the cached
tokens in a JSON attribute. The OpenTelemetry conventions, Normandy and the scenarios use other
names, so the exporter adds those; it changes nothing else.
"""

import json
import os

# Read when langsmith and anthropic are imported, so import this module first.
os.environ |= {
    "LANGSMITH_TRACING": "true",
    "LANGSMITH_OTEL_ENABLED": "true",
    "LANGSMITH_OTEL_ONLY": "true",
    # Nothing may leave for LangSmith; with this address an attempt would fail.
    "LANGSMITH_ENDPOINT": "http://127.0.0.1:9",
    # The Anthropic client makes a chat span of its own, in a separate trace. Every token
    # would count twice.
    "ANTHROPIC_OPEN_TELEMETRY": "false",
}

from langchain_core.tracers.langchain import wait_for_all_tracers
from opentelemetry import trace
from opentelemetry.exporter.otlp.proto.http.trace_exporter import OTLPSpanExporter
from opentelemetry.sdk.trace import ReadableSpan, TracerProvider
from opentelemetry.sdk.trace.export import BatchSpanProcessor, SpanExporter


def tool_result(completion):
    output = json.loads(completion).get("output")
    return output["content"] if isinstance(output, dict) and "content" in output else completion


def added(attributes):
    match attributes.get("gen_ai.operation.name"):
        case "execute_tool":
            new = {"gen_ai.tool.call.arguments": attributes["gen_ai.prompt"]}
            if "gen_ai.completion" in attributes:
                new["gen_ai.tool.call.result"] = tool_result(attributes["gen_ai.completion"])
            return new
        case "chat" if "langsmith.metadata.usage_metadata" in attributes:
            details = json.loads(attributes["langsmith.metadata.usage_metadata"]).get("input_token_details", {})
            return {
                "gen_ai.usage.cache_read.input_tokens": details.get("cache_read", 0),
                "gen_ai.usage.cache_write.input_tokens": sum(v for k, v in details.items() if k != "cache_read"),
            }
    return {}


class Renamed(SpanExporter):
    def __init__(self, inner):
        self.inner = inner

    def export(self, spans):
        return self.inner.export([
            ReadableSpan(
                name=s.name, context=s.context, parent=s.parent, resource=s.resource,
                attributes={**s.attributes, **added(s.attributes)}, events=s.events, links=s.links,
                kind=s.kind, status=s.status, start_time=s.start_time, end_time=s.end_time,
                instrumentation_scope=s.instrumentation_scope,
            ) for s in spans
        ])

    def shutdown(self):
        self.inner.shutdown()

    def force_flush(self, timeout_millis=30_000):
        return self.inner.force_flush(timeout_millis)


provider = TracerProvider()
provider.add_span_processor(BatchSpanProcessor(Renamed(OTLPSpanExporter())))
trace.set_tracer_provider(provider)


def flush():
    wait_for_all_tracers()
    provider.shutdown()
