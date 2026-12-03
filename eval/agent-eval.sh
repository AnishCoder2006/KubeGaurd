#!/usr/bin/env bash
# Phase 3, week 7: the ops agent against planted faults, through the in-cluster gateway.
# Port-forwards the gateway's agent endpoint (8080) and approval page (8090), then runs
# agent/opsagent/faults.py: plant a fault, let the agent fix it, approve held writes as the on-call
# human, check the rollout, clean up. With and without the runbook search.
#
#   make agent-eval [FAULTS="image-typo oom"] [MODE=both|search|baseline] [TASK_POLICY=on|off]
#   (needs KUBEGUARD_OPS_AGENT_KEY, KUBEGUARD_APPROVER_KEY and the model's key, e.g. GEMINI_API_KEY)
set -euo pipefail

NS="${HELM_NS:-agent-gateway}"
SVC="svc/${RELEASE:-kubeguard}"
LOG="$(mktemp)"

kubectl -n "$NS" port-forward "$SVC" 8080:8080 8090:8090 >"$LOG" 2>&1 &
PF=$!
trap 'kill $PF 2>/dev/null || true; rm -f "$LOG"' EXIT
for _ in $(seq 1 30); do curl -sf localhost:8080/healthz >/dev/null && break; sleep 1; done
curl -sf localhost:8080/healthz >/dev/null || { echo "port-forward to $SVC failed:" >&2; cat "$LOG" >&2; exit 1; }

args=(--mode "${MODE:-both}" --out "${OUT:-agent-results.md}" --jsonl "${JSONL:-agent-runs.jsonl}")
for f in ${FAULTS:-}; do args+=(--fault "$f"); done
# TASK_POLICY=off: run under the base policy alone (week 9 compares the two).
[ "${TASK_POLICY:-on}" = off ] && args+=(--no-task-policy)
# AGENT_PYTHON: an interpreter with agent/ installed (pip install -e agent), e.g. agent/.venv's.
PYTHONIOENCODING=utf-8 "${AGENT_PYTHON:-python}" -m opsagent.faults "${args[@]}"
