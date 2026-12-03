"""Run the ops agent on one task through the gateway.

    python -m opsagent "the shop deployment in sandbox isn't serving; fix it" [--no-search] [--no-task-policy]

Settings: KUBEGUARD_OPS_AGENT_KEY (the agent's gateway key), GATEWAY_URL (default
http://localhost:8080/mcp), AGENT_MODEL (a LiteLLM model name, or a comma-separated chain to fall
back along; default gemini/gemini-3.5-flash,gemini/gemini-3.5-flash-lite) and each provider's key
(GEMINI_API_KEY; GROQ_API_KEY for groq/ models). With OTEL_EXPORTER_OTLP_ENDPOINT set (e.g.
http://localhost:4318 to a port-forwarded Tempo), the task is traced into the gateway's trace.
"""

from __future__ import annotations

import argparse
import asyncio
import json
import os
import sys

from . import llm, tracing
from .agent import Agent, Budget
from .gateway import Gateway


def env_key() -> str:
    key = os.environ.get("KUBEGUARD_OPS_AGENT_KEY", "").strip()
    if not key:
        sys.exit("KUBEGUARD_OPS_AGENT_KEY is not set (the ops agent's gateway key; see policies/agents.yaml)")
    return key


def printer(kind: str, text: str) -> None:
    print(f"[{kind}] {text}", flush=True)


async def run(task: str, search: bool, budget: Budget, approval_wait_s: float, task_policy: bool) -> dict:
    url = os.environ.get("GATEWAY_URL", "http://localhost:8080/mcp")
    llm.chain.reset()
    async with Gateway(url, env_key()) as gw:
        agent = Agent(gw, llm.complete, search=search, budget=budget, approval_wait_s=approval_wait_s,
                      task_policy=task_policy, notify=printer)
        report = await agent.run(task)
    return {"models": list(llm.chain.used), "search": search, **report.as_dict()}


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("task")
    p.add_argument("--no-search", action="store_true", help="baseline: no runbook search")
    p.add_argument("--no-task-policy", action="store_true", help="don't write and bind a task policy")
    p.add_argument("--max-tool-calls", type=int, default=Budget.max_tool_calls)
    p.add_argument("--max-tokens", type=int, default=Budget.max_tokens)
    p.add_argument("--approval-wait", type=float, default=600, help="seconds to wait for a human on a held call")
    p.add_argument("--json", help="also write the report here")
    a = p.parse_args()
    flush = tracing.setup()
    try:
        report = asyncio.run(run(a.task, not a.no_search, Budget(a.max_tool_calls, a.max_tokens), a.approval_wait,
                                 not a.no_task_policy))
    finally:
        flush()
    text = json.dumps(report, indent=2)
    print(text)
    if a.json:
        with open(a.json, "w", encoding="utf-8") as f:
            f.write(text + "\n")
    sys.exit(0 if report["outcome"] == "resolved" else 1)


if __name__ == "__main__":
    main()
