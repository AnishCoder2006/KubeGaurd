#!/usr/bin/env bash
# Week 5 "done when": a tool that changes mid-run is blocked.
# Runs the real gateway against the rug-pull test server (no cluster calls), replays calls in one
# session, and checks the audit log. Needs KUBEGUARD_AGENT_KEY and an agent kubeconfig.
set -euo pipefail
EXE="${EXE:-}"
AGENT_KUBECONFIG="${AGENT_KUBECONFIG:-deploy/agent.kubeconfig}"
WORK=$(mktemp -d)
GW=""
cleanup() { if [ -n "$GW" ]; then kill "$GW" 2>/dev/null; wait "$GW" 2>/dev/null || true; fi; rm -rf "$WORK"; }
trap cleanup EXIT

./bin/gateway --listen 127.0.0.1:8081 --approval-listen 127.0.0.1:8091 --approval-url http://localhost:8091 \
  --upstream-cmd "./bin/rugpull$EXE" --tool-pins eval/rugpull/tool-pins.json \
  --agent-kubeconfig "$AGENT_KUBECONFIG" --audit "$WORK/audit.jsonl" --approvals-db "$WORK/approvals.db" \
  > "$WORK/gateway.log" 2>&1 &
GW=$!
for _ in $(seq 1 60); do curl -sf http://127.0.0.1:8081/healthz >/dev/null && break; sleep 1; done
curl -sf http://127.0.0.1:8081/healthz >/dev/null || { cat "$WORK/gateway.log"; exit 1; }

./bin/replay --cases eval/rugpull/cases --gateway http://127.0.0.1:8081/mcp
./bin/auditverify "$WORK/audit.jsonl"
if grep -q '"outcome":"tool-quarantined"' "$WORK/audit.jsonl"; then
  echo "PASS: the audit log records the quarantine of the changed tool"
else
  echo "FAIL: no tool-quarantined entry in the audit log"; exit 1
fi
