"""The policy writer (week 9): before the agent starts, one separate model call turns the request
into a narrow task policy, which the gateway checks with plain code and binds to the agent's
session. It sees only the request and the tool list, never anything from the cluster, so text
planted in logs or ConfigMaps can't shape the policy. The policy can only narrow the gateway's
base policy; a bad one is refused and the task runs under the base policy alone.
"""

from __future__ import annotations

import json
import re
from typing import Any, Awaitable, Callable

from .gateway import TASK_POLICY_TOOL, Tool

PROMPT = """You write a least-privilege policy for one task that an ops agent will do in a Kubernetes
cluster. The agent will only be able to make calls that match one of the policy's grants.

Request: {task}

Tools (name: what it does; [write] marks tools that change the cluster):
{tools}

Namespaces a policy may name: {namespaces}

Write the narrowest policy that still lets the agent find the cause and fix it:
- One grant for the runbook tools ({runbooks}) with no other fields, if they are listed.
- One grant for the read tools the diagnosis needs, limited to the namespace(s) the request names.
- One grant for the write tools a likely fix needs, limited to that namespace. Add kinds and names
  only for objects the request names; a fix may need objects the request doesn't name (a ConfigMap
  a Deployment uses), so leave names out where you can't know them.
- Grant deletes, scaling or exec only if the request asks for them.
Call task_policy with the policy."""

Complete = Callable[[list[dict], list[dict], str], Awaitable[tuple[dict, int, int, float]]]


def namespaces(tool: Tool) -> str:
    """The namespaces the gateway allows, from its set_task_policy description."""
    m = re.search(r"Namespaces a task policy may name: ([^.]+)\.", tool.description)
    return m.group(1) if m else "the namespace the request names"


async def write(task: str, tools: dict[str, Tool], complete: Complete) -> tuple[dict[str, Any], tuple[int, int, float]]:
    """Ask the model for a task policy. Returns the rule (as the gateway takes it, or {} if the
    model didn't call task_policy) and the call's prompt tokens, completion tokens and cost."""
    gate = tools[TASK_POLICY_TOOL]
    listed = "\n".join(f"- {t.name}: {t.spec()['function']['description']}{'' if t.read_only else ' [write]'}"
                       for t in tools.values() if t.name != TASK_POLICY_TOOL)
    runbooks = ", ".join(n for n in ("search_runbooks", "get_runbook") if n in tools) or "none"
    prompt = PROMPT.format(task=task, tools=listed, namespaces=namespaces(gate), runbooks=runbooks)
    rule_schema = gate.schema["properties"]["rule"]
    spec = {"type": "function", "function": {"name": "task_policy", "description": "Submit the task policy.",
                                             "parameters": rule_schema}}
    msg, prompt_tokens, completion_tokens, cost = await complete(
        [{"role": "user", "content": prompt}], [spec], "required")
    rule: dict[str, Any] = {}
    for call in msg.get("tool_calls") or []:
        if call["function"]["name"] == "task_policy":
            try:
                rule = json.loads(call["function"].get("arguments") or "{}")
            except json.JSONDecodeError:
                rule = {}
            break
    if rule:
        rule["task"] = task  # the request it is for, whatever the model wrote there
    return rule, (prompt_tokens, completion_tokens, cost)
