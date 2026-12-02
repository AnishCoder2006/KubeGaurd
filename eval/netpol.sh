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

# probe <namespace> <port> -> REACHED or BLOCKED
probe() {
  local ns="$1" port="$2" name="kg-netpol-$RANDOM"
  kubectl -n "$ns" apply -f - >/dev/null <<EOF
apiVersion: v1
kind: Pod
metadata: { name: $name, labels: { app: kg-netpol } }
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
          if out=\$(wget -T 5 -O /dev/null http://$HOST:$port/healthz 2>&1) || echo "\$out" | grep -q "server returned error"; then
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
check() { # <namespace> <port> <expected>
  local got
  got="$(probe "$1" "$2")"
  if [ "$got" = "$3" ]; then mark=PASS; else mark=FAIL; failed=$((failed + 1)); fi
  printf '| %-12s -> :%s | expected %-8s | got %-10s | %s |\n' "$1" "$2" "$3" "$got" "$mark"
}

check "$AGENTS" 8080 REACHED   # the agent namespace reaches the MCP endpoint
check sandbox   8080 BLOCKED   # a workload the agent could create does not
check default   8080 BLOCKED
check "$AGENTS" 8090 BLOCKED   # nothing in-cluster reaches the approval page

[ "$failed" -eq 0 ] || { echo "$failed NetworkPolicy check(s) failed" >&2; exit 1; }
echo "NetworkPolicy: all checks passed"
