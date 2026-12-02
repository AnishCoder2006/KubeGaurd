#!/usr/bin/env bash
# The console's end-to-end tests (Playwright) against the in-cluster console and gateway:
# a port-forward to the console (3001) and to the gateway's agent endpoint (8080), then
# console/e2e/console.spec.ts plays an agent and an approver.
#
#   make console-e2e     (needs KUBEGUARD_AGENT_KEY and KUBEGUARD_APPROVER_KEY; npm ci in console/)
set -euo pipefail

NS="${HELM_NS:-agent-gateway}"
RELEASE="${RELEASE:-kubeguard}"
LOG="$(mktemp)"

kubectl -n "$NS" port-forward "svc/$RELEASE-console" 3001:3000 >"$LOG" 2>&1 &
PF1=$!
kubectl -n "$NS" port-forward "svc/$RELEASE" 8080:8080 >>"$LOG" 2>&1 &
PF2=$!
trap 'kill $PF1 $PF2 2>/dev/null || true; rm -f "$LOG"' EXIT

for _ in $(seq 1 30); do
  curl -sf localhost:3001/api/healthz >/dev/null && curl -sf localhost:8080/healthz >/dev/null && break
  sleep 1
done
curl -sf localhost:3001/api/healthz >/dev/null || { echo "console not reachable:" >&2; cat "$LOG" >&2; exit 1; }

cd console
CONSOLE_URL=http://localhost:3001 GATEWAY_MCP_URL=http://localhost:8080/mcp npx playwright test
