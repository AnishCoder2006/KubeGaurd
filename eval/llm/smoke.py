"""Smoke test: connect to the gateway like an MCP client would.

pip install "mcp<2"        # the plan's code targets the 1.x SDK
python eval/llm/smoke.py   # gateway must be running on :8080
"""
import asyncio
import os

from mcp import ClientSession
from mcp.client.streamable_http import streamablehttp_client

URL = os.getenv("KUBEGUARD_URL", "http://localhost:8080/mcp")
KEY = os.getenv("KUBEGUARD_AGENT_KEY", "")


async def main():
    headers = {"Authorization": f"Bearer {KEY}"} if KEY else None
    async with streamablehttp_client(URL, headers=headers) as (read, write, _):
        async with ClientSession(read, write) as session:
            init = await session.initialize()
            print("protocol version:", init.protocolVersion)
            tools = await session.list_tools()
            print(len(tools.tools), "tools:", ", ".join(t.name for t in tools.tools))
            # Use the exact tool name from docs/tools-snapshot.json if it differs.
            result = await session.call_tool("pods_list_in_namespace", {"namespace": "staging"})
            print(result.content[0].text[:500] if result.content else result)


asyncio.run(main())
