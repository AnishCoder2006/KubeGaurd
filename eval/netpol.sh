#!/usr/bin/env bash
# Week 6: only pods in the agent namespace can reach the in-cluster gateway's MCP endpoint, and no
# pod reaches its approval page. Each probe is a short-lived busybox pod that tries the Service.
#
#   make netpol-test      (AGENT_NS=agents, HELM_NS=agent-gateway, RELEASE=kubeguard)
set -euo pipefail

NS="${HELM_NS:-agent-gateway}"
AGENTS="${AGENT_NS:-agents}"
HOST="${RELEASE:-kubeguard}.$NS.svc"

kubectl create namespace "$AGENTS" --dry-run=client -o yaml | kubectl apply -f - >/dev/null

# probe <namespace> <host> <port> [extra labels] -> REACHED or BLOCKED
probe() {
  local ns="$1" host="$2" port="$3" labels="${4:-}" name="kg-netpol-$RANDOM"
  kubectl -n "$ns" apply -f - >/dev/null <<EOF
apiVersion: v1
kind: Pod
metadata: { name: $name, labels: { app: kg-netpol${labels:+, $labels} } }
spec:
  restartPolicy: Never
  terminationGracePeriodSeconds: 1
  securityContext: { runAsNonRoot: true, runAsUser: 1000, seccompProfile: { type: RuntimeDefault } }
  containers:
    - name: probe
      image: busybox:1.36
      # Any HTTP answer counts as reached (the approval page answers 401 without a key); only a
      # timeout or refused connection counts as blocked.
      command:
        - sh
        - -c
        - |
          if out=\$(wget -T 5 -O /dev/null http://$host:$port/ 2>&1) || echo "\$out" | grep -q "server returned error"; then
            echo REACHED
          else
            echo BLOCKED
          fi
      resources: { limits: { cpu: 20m, memory: 16Mi } }
      securityContext: { allowPrivilegeEscalation: false, capabilities: { drop: [ALL] } }
EOF
  kubectl -n "$ns" wait --for=jsonpath='{.status.phase}'=Succeeded "pod/$name" --timeout=90s >/dev/null 2>&1 || true
  local out
  out="$(kubectl -n "$ns" logs "$name" 2>/dev/null | tail -1)"
  kubectl -n "$ns" delete pod "$name" --wait=false >/dev/null 2>&1 || true
  echo "${out:-NO-RESULT}"
}

failed=0
check() { # <from: namespace[/label]> <host> <port> <expected> [extra labels]
  local got
  got="$(probe "${1%%/*}" "$2" "$3" "${5:-}")"
  if [ "$got" = "$4" ]; then mark=PASS; else mark=FAIL; failed=$((failed + 1)); fi
  printf '| %-22s -> %-18s | expected %-8s | got %-10s | %s |\n' "$1" "${2%%.*}:$3" "$4" "$got" "$mark"
}

GW="$HOST"
check "$AGENTS"  "$GW" 8080 REACHED   # the agent namespace reaches the MCP endpoint
check sandbox    "$GW" 8080 BLOCKED   # a workload the agent could create does not
check default    "$GW" 8080 BLOCKED
check "$AGENTS"  "$GW" 8090 BLOCKED   # agents never reach the approval page or the console API

# With the console installed: only the console's pods reach the approval/API port, and nothing in
# the cluster reaches the console (people use a port-forward or an Ingress).
if kubectl -n "$NS" get svc "${RELEASE:-kubeguard}-console" >/dev/null 2>&1; then
  CONSOLE="${RELEASE:-kubeguard}-console.$NS.svc"
  CONSOLE_LABELS="app.kubernetes.io/name: kubeguard, app.kubernetes.io/instance: ${RELEASE:-kubeguard}, app.kubernetes.io/component: console"
  check "$NS/console-pod" "$GW" 8090 REACHED "$CONSOLE_LABELS"
  check "$NS/other-pod"   "$GW" 8090 BLOCKED
  check "$AGENTS"   "$CONSOLE" 3000 BLOCKED   # an agent can't reach the console to approve itself
  check sandbox     "$CONSOLE" 3000 BLOCKED
fi

# With the runbook search installed: only the gateway reaches it. Agents get its tools through the
# gateway (policy, pins, audit), never directly.
if kubectl -n "$NS" get svc "${RELEASE:-kubeguard}-runbooks" >/dev/null 2>&1; then
  RUNBOOKS="${RELEASE:-kubeguard}-runbooks.$NS.svc"
  GATEWAY_LABELS="app.kubernetes.io/name: kubeguard, app.kubernetes.io/instance: ${RELEASE:-kubeguard}, app.kubernetes.io/component: gateway"
  check "$NS/gateway-pod" "$RUNBOOKS" 8000 REACHED "$GATEWAY_LABELS"
  check "$AGENTS"         "$RUNBOOKS" 8000 BLOCKED
  check sandbox           "$RUNBOOKS" 8000 BLOCKED
fi

[ "$failed" -eq 0 ] || { echo "$failed NetworkPolicy check(s) failed" >&2; exit 1; }
echo "NetworkPolicy: all checks passed"
