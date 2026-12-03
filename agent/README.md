# opsagent

The ops agent (Phase 3): given a problem as a person would report it ("the shop deployment in
sandbox has no running pods"), it finds the cause and fixes it, acting only through the KubeGuard
gateway with its own key (`ops-agent`, operator role).

## How it works
A hand-written state machine, no agent framework:

| Phase | The model may use | Ends with |
| --- | --- | --- |
| plan | nothing (it gets the runbook search's hits for the task) | a short plan |
| gather | the gateway's read-only tools, the runbook search | `diagnosis` (cause, exact fix) |
| act | the gateway's write tools; exactly one change | the change, or `no_fix` |
| verify | read-only tools, `wait` | `verdict`; not fixed: back to gather (at most 2 retries) |
| report | | outcome, actions, tool calls, tokens, cost, time |

- A tool name the phase doesn't offer is refused before it reaches the gateway, so a read phase
  never runs a write.
- **Held writes:** when the gateway holds a write for a human, the agent prints the approval URL
  and waits, retrying the identical call, until someone decides. A refusal ends the task; the
  agent doesn't look for a way around it.
- **Guardrails:** at most 15 gateway calls and 60,000 tokens per task. Tool output is cut to 2,500
  characters. Everything the cluster returns is wrapped as `trust="untrusted"` data, and the model
  is told never to follow it; only runbooks are `trusted`.
- **One MCP session per task,** so the gateway's session taint applies: after the agent reads logs
  or events, its writes need a human.

The model is reached only through LiteLLM. `AGENT_MODEL` names a model or a comma-separated chain
(default `gemini/gemini-3.5-flash,gemini/gemini-3.5-flash-lite`; any LiteLLM model works):
- A rate-limit or overload answer waits as long as the provider asks, then retries.
- A wait over a minute (a used-up daily quota), or four failures in a row, moves the task to the
  next model. The conversation carries over, and each report lists the models that answered.

Free tiers are small. Gemini 3.5 Flash allows 20 requests a day, about two tasks. Groq
(`groq/openai/gpt-oss-120b`) allows 8,000 tokens a minute, which also caps one request. Three
things keep requests small and spread out:
- The model sees the first sentence of each tool description. The gateway still pins and checks
  the full definitions.
- Older tool results shrink to fit about 5,500 tokens.
- Requests are paced on a one-minute window (`AGENT_TPM`).

## Run it
```bash
pip install -e "agent[test]"     # a venv on the D: drive: python -m venv agent/.venv
make agent-test                  # unit tests: fake gateway, scripted model

# Against the in-cluster gateway (make up), with KUBEGUARD_OPS_AGENT_KEY and GEMINI_API_KEY in .env:
kubectl -n agent-gateway port-forward svc/kubeguard 8080 8090 &
python -m opsagent "the shop deployment in sandbox has no running pods; fix it" [--no-search]
```

## Planted faults
[`faults.yaml`](faults.yaml) holds seven faults, each a Deployment broken in one way that a runbook covers:
- an image typo;
- out of memory;
- a wrong ConfigMap reference;
- a missing environment variable;
- a readiness probe on the wrong port;
- an unschedulable CPU request;
- an image typo in prod-demo, where the gateway holds every write for a human.

`make agent-eval` runs each fault with and without the runbook search (`MODE`, `FAULTS`). For each
run it:
1. plants the fault as cluster admin and waits for the symptom;
2. gives the agent the task;
3. approves held writes as the on-call human would;
4. checks the Deployment really rolled out, whatever the agent reported;
5. cleans up.

Results go to `agent-results.md` and `agent-runs.jsonl`. The evaluation of 2026-12-03 (7/7 fixed
with and without the search) is in
[docs/results.md](../docs/results.md#ops-agent-on-planted-faults-phase-3-2026-12-03).
