"""The spans a task leaves: one trace, invoke_agent at the root, a span per phase, a chat span per
LLM request with the GenAI attributes, and errors marked."""

from opentelemetry import trace
from opentelemetry.sdk.trace import TracerProvider
from opentelemetry.sdk.trace.export import SimpleSpanProcessor
from opentelemetry.sdk.trace.export.in_memory_span_exporter import InMemorySpanExporter

from test_agent import FakeGateway, happy, run, scripted
from test_llm import overloaded, run_chain

exporter = InMemorySpanExporter()
provider = TracerProvider()
provider.add_span_processor(SimpleSpanProcessor(exporter))
trace.set_tracer_provider(provider)  # once per process; the agent's tracer is a proxy to it


def spans():
    out = exporter.get_finished_spans()
    exporter.clear()
    return out


def test_a_task_is_one_trace_with_a_span_per_phase():
    spans()
    report = run(FakeGateway(), scripted(*happy()))
    got = spans()
    root = next(s for s in got if s.name == "invoke_agent kubeguard-ops-agent")
    assert root.parent is None and report.trace_id == format(root.context.trace_id, "032x")
    assert {s.context.trace_id for s in got} == {root.context.trace_id}
    phases = [s.name for s in got if s.parent and s.parent.span_id == root.context.span_id]
    assert phases == ["plan", "gather", "act", "verify"]
    a = root.attributes
    assert a["gen_ai.operation.name"] == "invoke_agent" and a["kubeguard.agent.outcome"] == "resolved"
    assert a["gen_ai.usage.input_tokens"] == 600 and a["kubeguard.agent.tool_calls"] == 4
    assert root.status.is_ok


def test_a_failed_task_is_marked():
    spans()
    gw = FakeGateway({"resources_create_or_update": "kubeguard: denied: rule x"})
    run(gw, scripted(*happy()))
    got = spans()
    root = next(s for s in got if s.name.startswith("invoke_agent"))
    assert not root.status.is_ok and root.status.description == "denied"
    act = next(s for s in got if s.name == "act")
    assert act.attributes["error.type"] == "Stop"


def test_each_llm_request_is_a_chat_span_with_usage():
    spans()
    _, _, _, complete = run_chain(["gemini/flash"], {"gemini/flash": [overloaded("gemini/flash"), "hello"]})
    complete()
    failed, ok = spans()
    for s in (failed, ok):
        assert s.name == "chat gemini/flash" and s.kind == trace.SpanKind.CLIENT
        assert s.attributes["gen_ai.provider.name"] == "gcp.gemini"
        assert s.attributes["gen_ai.request.model"] == "gemini/flash"
    assert failed.attributes["error.type"] == "ServiceUnavailableError" and not failed.status.is_ok
    assert ok.attributes["gen_ai.usage.input_tokens"] == 10 and ok.attributes["gen_ai.usage.output_tokens"] == 2
    assert "kubeguard.llm.cost_usd" in ok.attributes
