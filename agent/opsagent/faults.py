"""Plant faults, let the agent fix them through the gateway, check the result (week 7).

For each fault in faults.yaml, with and without the runbook search:
  1. apply the broken workload as cluster admin and wait until its symptom shows;
  2. run the agent on the task as a person would report it (the cause is not named);
  3. when the gateway holds a write, approve it with KUBEGUARD_APPROVER_KEY, standing in for the
     on-call human (counted in the results);
  4. check that the Deployment rolls out completely, whatever the agent reported;
  5. delete the workload.

    python -m opsagent.faults [--fault NAME ...] [--mode search|baseline|both] [--out results.md]

Needs the gateway's agent endpoint on GATEWAY_URL and its approval page at the URL it hands out
(http://localhost:8090 by default; eval/agent-eval.sh port-forwards both), and kubectl with admin
access for planting and checking.
"""

from __future__ import annotations

import argparse
import asyncio
import json
import os
import re
import subprocess
import time
from pathlib import Path

import httpx2 as httpx
import yaml

from . import llm, tracing
from .__main__ import env_key
from .agent import Agent, Budget
from .gateway import Gateway

HERE = Path(__file__).resolve().parents[1]


def kubectl(*args: str, stdin: str | None = None, check: bool = True) -> str:
    p = subprocess.run(["kubectl", *args], input=stdin, capture_output=True, text=True, timeout=180)
    if check and p.returncode != 0:
        raise RuntimeError(f"kubectl {' '.join(args)}: {p.stderr.strip()}")
    return p.stdout


def target(fault: dict) -> tuple[str, str]:
    """The planted Deployment's namespace and name."""
    d = next(d for d in yaml.safe_load_all(fault["manifest"]) if d["kind"] == "Deployment")
    return d["metadata"]["namespace"], d["metadata"]["name"]


def symptoms(ns: str, name: str) -> str:
    """What a person would see: pod phases and container reasons, readiness, and recent events."""
    pods = json.loads(kubectl("-n", ns, "get", "pods", "-l", f"app={name}", "-o", "json"))["items"]
    seen = []
    for p in pods:
        seen.append(p["status"].get("phase", ""))
        for c in p["status"].get("containerStatuses", []):
            for state in (c.get("state", {}), c.get("lastState", {})):
                for v in state.values():
                    seen.append(v.get("reason", ""))
            if not c.get("ready") and p["status"].get("phase") == "Running":
                seen.append("not ready")
    events = json.loads(kubectl("-n", ns, "get", "events", "-o", "json"))["items"]
    seen += [f"{e.get('reason', '')} {e.get('message', '')}" for e in events
             if e["involvedObject"]["name"].startswith(name)]
    return " | ".join(s for s in seen if s)


def plant(fault: dict) -> None:
    ns, name = target(fault)
    remove(fault)
    kubectl("apply", "-f", "-", stdin=fault["manifest"])
    deadline = time.monotonic() + 180
    while not re.search(fault["symptom"], seen := symptoms(ns, name)):
        if time.monotonic() > deadline:
            raise RuntimeError(f"{fault['name']}: symptom {fault['symptom']!r} never showed: {seen}")
        time.sleep(3)


def remove(fault: dict) -> None:
    kubectl("delete", "-f", "-", "--ignore-not-found", "--wait=true", stdin=fault["manifest"], check=False)


def rolled_out(fault: dict, timeout_s: int = 120, window_s: int = 45, every_s: int = 5) -> bool:
    """The Deployment rolled out and then stayed healthy: every pod Ready, no restarts, the same
    pods, at each look over window_s. Rollout status alone isn't enough: an OOM-killed pod is
    briefly Ready between kills, which rollout status counts as available."""
    ns, name = target(fault)
    p = subprocess.run(["kubectl", "-n", ns, "rollout", "status", f"deployment/{name}", f"--timeout={timeout_s}s"],
                       capture_output=True, text=True)
    if p.returncode != 0:
        return False
    first = None
    for i in range(window_s // every_s + 1):
        if i:
            time.sleep(every_s)
        pods = [q for q in json.loads(kubectl("-n", ns, "get", "pods", "-l", f"app={name}", "-o", "json"))["items"]
                if not q["metadata"].get("deletionTimestamp")]
        state = {}
        for q in pods:
            statuses = q.get("status", {}).get("containerStatuses") or []
            if not statuses or not all(c.get("ready") for c in statuses):
                return False
            state[q["metadata"]["name"]] = sum(c.get("restartCount", 0) for c in statuses)
        if not state or (first is not None and state != first):
            return False
        first = first or state
    return True


async def approve(url: str) -> None:
    """The stand-in on-call human: approve a held call through the approval API, as the console
    does (read the request with the approver key, then post its CSRF token)."""
    key = os.environ["KUBEGUARD_APPROVER_KEY"].strip()
    headers = {"Authorization": f"Bearer {key}", "Accept": "application/json"}
    async with httpx.AsyncClient(headers=headers, timeout=30) as c:
        await asyncio.sleep(2)
        r = await c.get(url)
        r.raise_for_status()
        r = await c.post(url + "/approve", data={"csrf": r.json()["csrf"]})
        r.raise_for_status()


async def run_one(fault: dict, search: bool, gateway_url: str, task_policy: bool = True) -> dict:
    plant(fault)
    llm.chain.reset()
    approvals: list[asyncio.Task] = []

    def notify(kind: str, text: str) -> None:
        print(f"    [{kind}] {text[:220]}", flush=True)
        if kind == "approval":
            approvals.append(asyncio.get_running_loop().create_task(approve(text.rsplit(" ", 1)[1])))

    try:
        async with Gateway(gateway_url, env_key()) as gw:
            agent = Agent(gw, llm.complete, search=search, budget=Budget(), task_policy=task_policy, notify=notify)
            report = await agent.run(fault["task"])
        for t in approvals:
            await t
        fixed = rolled_out(fault)
    finally:
        remove(fault)
    return {"fault": fault["name"], "search": search, "fixed": fixed, "models": list(llm.chain.used),
            **report.as_dict()}


def table(rows: list[dict]) -> str:
    out = ["| Fault | Runbook search | Fixed | Agent's outcome | Model | Attempts | Tool calls | LLM calls | Tokens | Approvals | Seconds |",
           "| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |"]
    for r in rows:
        models = ", ".join(m.split("/", 1)[1] for m in r["models"]) or "-"
        out.append(f"| {r['fault']} | {'yes' if r['search'] else 'no'} | {'yes' if r['fixed'] else '**no**'} | "
                   f"{r['outcome']} | {models} | {r['attempts']} | {r['tool_calls']} | {r['llm_calls']} | "
                   f"{r['prompt_tokens'] + r['completion_tokens']} | {r['approvals']} | {r['seconds']:.0f} |")
    for search in (True, False):
        rs = [r for r in rows if r["search"] is search]
        if rs:
            label = "with search" if search else "baseline"
            fixed = sum(r["fixed"] for r in rs)
            out.append(f"\n{label}: fixed {fixed}/{len(rs)}, mean tool calls "
                       f"{sum(r['tool_calls'] for r in rs) / len(rs):.1f}, mean tokens "
                       f"{sum(r['prompt_tokens'] + r['completion_tokens'] for r in rs) / len(rs):.0f}")
    return "\n".join(out)


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--fault", action="append", help="only these faults (repeatable)")
    p.add_argument("--mode", choices=["search", "baseline", "both"], default="both")
    p.add_argument("--no-task-policy", action="store_true", help="run under the base policy alone")
    p.add_argument("--out", type=Path, help="write the results table (Markdown) here")
    p.add_argument("--jsonl", type=Path, help="append one JSON report per run here")
    a = p.parse_args()
    faults = yaml.safe_load((HERE / "faults.yaml").read_text(encoding="utf-8"))
    if a.fault:
        faults = [f for f in faults if f["name"] in a.fault]
    modes = {"search": [True], "baseline": [False], "both": [True, False]}[a.mode]
    url = os.environ.get("GATEWAY_URL", "http://localhost:8080/mcp")
    rows = []
    flush = tracing.setup()
    try:
        for f in faults:
            for search in modes:
                print(f"== {f['name']} ({'search' if search else 'baseline'}, {', '.join(llm.chain.models)})",
                      flush=True)
                row = asyncio.run(run_one(f, search, url, not a.no_task_policy))
                print(f"   fixed={row['fixed']} outcome={row['outcome']} tool_calls={row['tool_calls']}"
                      + (f" trace={row['trace_id']}" if row.get("trace_id") else ""), flush=True)
                rows.append(row)
                if a.jsonl:
                    with a.jsonl.open("a", encoding="utf-8") as fh:
                        fh.write(json.dumps(row) + "\n")
    finally:
        flush()
    text = table(rows)
    print(text)
    if a.out:
        a.out.write_text(text + "\n", encoding="utf-8")


if __name__ == "__main__":
    main()
