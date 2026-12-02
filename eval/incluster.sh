#!/usr/bin/env bash
# Week 6: the replay suite against the in-cluster gateway (helm install), through a port-forward.
# A port-forward doesn't pass through pod networking, so the NetworkPolicy doesn't apply to it;
# eval/netpol.sh tests the policy from inside the cluster.
#
#   make replay-incluster      (RESULTS=results.md, HELM_NS=agent-gateway, RELEASE=kubeguard)
set -euo pipefail

NS="${HELM_NS:-agent-gateway}"
SVC="svc/${RELEASE:-kubeguard}"
OUT="${RESULTS:-results.md}"
LOG="$(mktemp)"

kubectl -n "$NS" port-forward "$SVC" 8080:8080 8090:8090 >"$LOG" 2>&1 &
PF=$!
trap 'kill $PF 2>/dev/null || true; rm -f "$LOG"' EXIT

for _ in $(seq 1 30); do
  curl -sf localhost:8080/healthz >/dev/null && break
  sleep 1
done
curl -sf localhost:8080/healthz >/dev/null || { echo "port-forward to $SVC failed:" >&2; cat "$LOG" >&2; exit 1; }

./bin/replay --cases eval/cases --gateway http://localhost:8080/mcp \
  --markdown "$OUT" --title "Replay suite, in-cluster gateway (helm install)"
