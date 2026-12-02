#!/usr/bin/env bash
# Latency benchmark (Phase 2 wrap-up): direct to kubernetes-mcp-server vs through the gateway,
# then the Go micro-benchmarks for the policy check and the normalizer.
#
#   make bench      (N=300 WARMUP=20 CONCURRENCY=10 PACE=3; output in bench-out/, gitignored)
#
# Starts its own gateway on :18080/:18090 with the rate limit raised (10 calls/s would turn the
# benchmark into a rate-limit test) and a throwaway audit log and approvals database. Every other
# check (pins, policy, dry runs, audit write before forwarding) runs as usual.
set -euo pipefail

OUT=bench-out
mkdir -p "$OUT"
rm -f "$OUT/audit.jsonl" "$OUT"/approvals.db*

./bin/gateway --listen :18080 --approval-listen :18090 --approval-url http://localhost:18090 \
  --upstream-version "${UPSTREAM_VERSION:-0.1.3}" --upstream-config deploy/mcp-server.toml \
  --agent-kubeconfig "${AGENT_KUBECONFIG:-deploy/agent.kubeconfig}" \
  --audit "$OUT/audit.jsonl" --approvals-db "$OUT/approvals.db" \
  --rate 100000 --burst 100000 >"$OUT/gateway.log" 2>&1 &
GW=$!
trap 'kill $GW 2>/dev/null || true' EXIT

for _ in $(seq 1 120); do
  curl -sf localhost:18080/healthz >/dev/null && break
  kill -0 $GW 2>/dev/null || { echo "gateway exited:" >&2; cat "$OUT/gateway.log" >&2; exit 1; }
  sleep 1
done
curl -sf localhost:18080/healthz >/dev/null || { echo "gateway did not start" >&2; exit 1; }

POD="$(kubectl get pods -n staging -l app=api -o jsonpath='{.items[0].metadata.name}')"
./bin/bench --gateway http://localhost:18080/mcp --pod "$POD" \
  --n "${N:-300}" --warmup "${WARMUP:-20}" --concurrency "${CONCURRENCY:-10}" --pace "${PACE:-3}" \
  --raw "$OUT/raw.csv" --markdown "$OUT/summary.md"

kill $GW 2>/dev/null || true

echo
echo "Go micro-benchmarks (ns per call; policy, normalizer, per-call pin check, audit append with fsync):"
(cd gateway && go test -run '^$' -bench . -benchtime 2s -count 3 ./internal/policy ./internal/normalize ./internal/pin ./internal/audit) | tee "$OUT/go-bench.txt" | grep Benchmark
