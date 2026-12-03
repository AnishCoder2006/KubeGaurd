"""The agent's only way into the cluster: one MCP session with the KubeGuard gateway.

One session per task, on purpose: the gateway taints a session that has read untrusted text (pod
logs, events) and holds its writes for a human. Opening a fresh session to dodge that would defeat
the control, so the agent never does.
"""

from __future__ import annotations

import asyncio
from contextlib import AsyncExitStack
from dataclasses import dataclass

import httpx2 as httpx
from mcp import ClientSession
from mcp.client.streamable_http import streamable_http_client
from mcp.shared.exceptions import MCPError

DENIED = "kubeguard: denied"
APPROVAL = "kubeguard: approval required: "
# Tools whose results are the team's own reviewed text. Everything the cluster returns (names,
# annotations, logs, events) can carry text planted by whoever controls a workload.
TRUSTED_TOOLS = frozenset({"search_runbooks", "get_runbook"})
# The gateway's own tool for binding a task policy to this session (week 9); the agent calls it
# itself, before the task, and never offers it to the model.
TASK_POLICY_TOOL = "set_task_policy"


@dataclass(frozen=True)
class Tool:
    name: str
    description: str
    schema: dict
    read_only: bool

    def spec(self) -> dict:
        """The tool as an OpenAI-style function, which LiteLLM passes to any provider. Descriptions
        are cut to their first sentence: the full definitions (pinned and checked by the gateway)
        cost about 3,000 tokens a request, which a free tier's 8,000 tokens a minute can't carry.
        The model's view of a tool changes; what the gateway checks doesn't."""
        schema = dict(self.schema)
        if props := schema.get("properties"):
            schema["properties"] = {k: {**v, "description": brief(v["description"], 120)} if "description" in v else v
                                    for k, v in props.items()}
        return {"type": "function", "function": {"name": self.name, "description": brief(self.description, 240),
                                                 "parameters": schema}}


def brief(text: str, limit: int) -> str:
    """The first sentence, at most limit characters."""
    first = " ".join(text.split()).split(". ", 1)[0].rstrip(".") + "."
    return first if len(first) <= limit else first[: limit - 3].rsplit(" ", 1)[0] + "..."


@dataclass(frozen=True)
class Result:
    text: str
    error: bool

    @property
    def denied(self) -> bool:
        return self.text.startswith(DENIED)

    @property
    def stale(self) -> bool:
        """Approved, but the target changed before the retry: not a human's refusal; asking again
        opens a new approval for the object as it is now."""
        return self.denied and "retry to request a new approval" in self.text

    @property
    def approval_url(self) -> str | None:
        if not self.text.startswith(APPROVAL):
            return None
        return self.text.removeprefix(APPROVAL).split(" ", 1)[0]


class Gateway:
    """An MCP client session with the gateway, authenticated with the agent's key."""

    def __init__(self, url: str, key: str):
        self._url, self._key = url, key
        self._stack = AsyncExitStack()
        self.session: ClientSession | None = None
        self.tools: dict[str, Tool] = {}

    async def __aenter__(self) -> Gateway:
        http = await self._stack.enter_async_context(
            httpx.AsyncClient(headers={"Authorization": f"Bearer {self._key}"}, timeout=httpx.Timeout(60, read=120))
        )
        read, write, *_ = await self._stack.enter_async_context(streamable_http_client(self._url, http_client=http))
        self.session = await self._stack.enter_async_context(ClientSession(read, write))
        await self.session.initialize()
        listed = await self.session.list_tools()
        for t in listed.tools:
            ann = t.annotations
            self.tools[t.name] = Tool(t.name, t.description or "", t.input_schema,
                                      bool(ann and ann.read_only_hint))
        return self

    async def __aexit__(self, *exc) -> None:
        await self._stack.aclose()

    async def call(self, name: str, args: dict) -> Result:
        try:
            res = await self.session.call_tool(name, args)
        except MCPError as e:
            # The gateway's JSON-RPC error: the tool server failed or timed out (the call is in the
            # audit log as upstream-error). A failed tool call, not a reason to end the task.
            return Result(f"error: {e.message}", True)
        text = "\n".join(c.text for c in res.content if getattr(c, "type", "") == "text")
        return Result(text, bool(res.is_error))

    async def call_until_decided(self, name: str, args: dict, wait_s: float, every_s: float = 15) -> Result:
        """For a held call: retry the identical call until a human decides or wait_s runs out.
        The gateway answers a retry of a pending call with the same approval URL; once approved,
        the identical retry runs (once)."""
        loop = asyncio.get_running_loop()
        deadline = loop.time() + wait_s
        while True:
            res = await self.call(name, args)
            if res.approval_url is None or loop.time() + every_s > deadline:
                return res
            await asyncio.sleep(every_s)
