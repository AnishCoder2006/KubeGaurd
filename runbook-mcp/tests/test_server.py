"""The MCP tools as an agent sees them, over a stand-in index (no Postgres, no models)."""

import asyncio

from runbook_mcp.index import Hit
from runbook_mcp.server import SNIPPET_CHARS, build


class FakeIndex:
    def __init__(self):
        self.asked_k = None

    def search(self, query, k):
        self.asked_k = k
        return [Hit(1, "oomkilled", "Fix", 0.91, "Runbook: OOMKilled - section: Fix\n" + "word " * 300)]

    def runbook(self, runbook_id):
        return ("OOMKilled", "# OOMKilled\n...") if runbook_id == "oomkilled" else None

    def runbook_ids(self):
        return ["crashloopbackoff", "oomkilled"]


def call(server, tool, args):
    result = asyncio.run(server.call_tool(tool, args))
    assert not result.is_error and result.structured_content is None
    return result.content[0].text


def test_tool_definitions():
    tools = {t.name: t for t in asyncio.run(build(FakeIndex()).list_tools())}
    assert set(tools) == {"search_runbooks", "get_runbook"}
    for t in tools.values():
        assert "\n" not in t.description and "  " not in t.description
        assert t.annotations.read_only_hint and t.annotations.idempotent_hint
        assert not t.annotations.open_world_hint
        assert t.output_schema is None  # plain text only


def test_search_clamps_k_and_cuts_snippets():
    index = FakeIndex()
    server = build(index)
    text = call(server, "search_runbooks", {"query": "exit code 137", "k": 50})
    assert index.asked_k == 10
    assert text.startswith("1. runbook oomkilled, section 'Fix' (score 0.91)")
    assert text.endswith(" ...") and len(text) < SNIPPET_CHARS + 100


def test_get_runbook():
    server = build(FakeIndex())
    assert call(server, "get_runbook", {"runbook_id": " oomkilled "}).startswith("# OOMKilled")
    assert call(server, "get_runbook", {"runbook_id": "nope"}) == (
        "No runbook with ID 'nope'. Known IDs: crashloopbackoff, oomkilled."
    )
