"""Traces for the agent (week 9), in the same trace as the gateway's.

A task is one trace: an invoke_agent span, a span per phase, a chat span per LLM request (the
OpenTelemetry GenAI conventions: model, provider, input and output tokens, plus the list-price
cost), and the MCP SDK's own client span per gateway request. That client span puts its
traceparent in the request's _meta, and the gateway continues the trace from there, so Tempo shows
the agent's reasoning and the gateway's decisions as one tree.

Off (the API's no-op tracer) unless OTEL_EXPORTER_OTLP_ENDPOINT or
OTEL_EXPORTER_OTLP_TRACES_ENDPOINT is set; the exporter reads the other OTEL_* settings itself.
"""

from __future__ import annotations

import os
from collections.abc import Callable, Iterator
from contextlib import contextmanager

from opentelemetry import trace
from opentelemetry.trace import Span, SpanKind

AGENT = "kubeguard-ops-agent"
tracer = trace.get_tracer("opsagent")

# LiteLLM's provider prefix -> gen_ai.provider.name (well-known values where one exists).
PROVIDERS = {"gemini": "gcp.gemini", "vertex_ai": "gcp.vertex_ai", "groq": "groq", "openai": "openai",
             "anthropic": "anthropic", "mistral": "mistral_ai", "bedrock": "aws.bedrock"}


def setup() -> Callable[[], None]:
    """Install an OTLP/HTTP exporter if one is configured. Returns the function that flushes and
    stops it (call it before exiting, or the last spans are lost)."""
    if not (os.environ.get("OTEL_EXPORTER_OTLP_ENDPOINT") or os.environ.get("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT")):
        return lambda: None
    from opentelemetry.exporter.otlp.proto.http.trace_exporter import OTLPSpanExporter
    from opentelemetry.sdk.resources import Resource
    from opentelemetry.sdk.trace import TracerProvider
    from opentelemetry.sdk.trace.export import BatchSpanProcessor

    provider = TracerProvider(resource=Resource.create({"service.name": os.environ.get("OTEL_SERVICE_NAME", AGENT)}))
    provider.add_span_processor(BatchSpanProcessor(OTLPSpanExporter()))
    trace.set_tracer_provider(provider)
    return provider.shutdown


@contextmanager
def span(name: str, kind: SpanKind = SpanKind.INTERNAL, **attributes) -> Iterator[Span]:
    """A span that also sets error.type when an exception leaves it (the SDK records the
    exception and the error status itself)."""
    with tracer.start_as_current_span(name, kind=kind, attributes=attributes) as s:
        try:
            yield s
        except BaseException as e:
            s.set_attribute("error.type", type(e).__qualname__)
            raise


def chat(model: str, max_tokens: int):
    """The span for one LLM request (gen_ai.operation.name = chat). The request's temperature (0)
    is not recorded: LiteLLM drops it for models that refuse it (Gemini 3)."""
    provider = model.split("/", 1)[0] if "/" in model else "openai"
    return span(f"chat {model}", SpanKind.CLIENT, **{
        "gen_ai.operation.name": "chat",
        "gen_ai.provider.name": PROVIDERS.get(provider, provider),
        "gen_ai.request.model": model,
        "gen_ai.request.max_tokens": max_tokens,
    })


def agent(search: bool, task_policy: bool):
    """The span for one task (gen_ai.operation.name = invoke_agent)."""
    return span(f"invoke_agent {AGENT}", **{
        "gen_ai.operation.name": "invoke_agent",
        "gen_ai.agent.name": AGENT,
        "kubeguard.agent.runbook_search": search,
        "kubeguard.agent.task_policy": task_policy,
    })
