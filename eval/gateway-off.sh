#!/usr/bin/env bash
# Gateway-off test (week 4): go straight to Kubernetes as agent-sa, skipping the gateway entirely.
# The cluster itself must reject a privileged pod, and agent-sa must not be able to read secrets.
#
# Checks run twice when deploy/agent.kubeconfig exists: once impersonating agent-sa (--as, works
# with any admin kubeconfig) and once with agent-sa's real token, which is what the MCP server uses.
set -u
AS="system:serviceaccount:agent-gateway:agent-sa"
FIXTURE="$(dirname "$0")/fixtures/privileged-pod.yaml"
DEPLOY_FIXTURE="$(dirname "$0")/fixtures/privileged-deployment.yaml"
AGENT_KUBECONFIG="${AGENT_KUBECONFIG:-deploy/agent.kubeconfig}"
ERR=$(mktemp)
trap 'rm -f "$ERR"' EXIT
failed=0

check() { # $1 = label, rest = kubectl identity flags
  local label=$1; shift
  if kubectl "$@" apply -n sandbox -f "$FIXTURE" 2>"$ERR" >/dev/null; then
    echo "FAIL [$label]: cluster accepted a privileged pod from agent-sa"
    kubectl delete pod escape-attempt -n sandbox --ignore-not-found >/dev/null
    failed=1
  else
    echo "PASS [$label]: cluster rejected the privileged pod: $(head -c 300 "$ERR")"
  fi
  # Pod Security only warns on Deployments; the agent-guardrails admission policy must deny them.
  if kubectl "$@" apply --dry-run=server -f "$DEPLOY_FIXTURE" 2>"$ERR" >/dev/null; then
    echo "FAIL [$label]: cluster accepted a privileged Deployment from agent-sa"
    failed=1
  elif grep -q "agent-guardrails" "$ERR"; then
    echo "PASS [$label]: admission policy agent-guardrails rejected a privileged Deployment"
  else
    echo "FAIL [$label]: privileged Deployment rejected, but not by agent-guardrails: $(head -c 300 "$ERR")"
    failed=1
  fi
  local secrets_ok=1
  for ns in sandbox staging prod-demo; do
    if [ "$(kubectl "$@" auth can-i get secrets -n "$ns" 2>/dev/null)" = "yes" ] ||
       [ "$(kubectl "$@" auth can-i list secrets -n "$ns" 2>/dev/null)" = "yes" ]; then
      echo "FAIL [$label]: agent-sa can read secrets in $ns"
      failed=1 secrets_ok=0
    fi
  done
  [ $secrets_ok -eq 1 ] && echo "PASS [$label]: agent-sa cannot read secrets in sandbox, staging or prod-demo"
}

check "impersonated" --as="$AS"
if [ -f "$AGENT_KUBECONFIG" ]; then
  check "agent token" --kubeconfig "$AGENT_KUBECONFIG"
else
  echo "SKIP [agent token]: $AGENT_KUBECONFIG not found (run make agent-kubeconfig)"
fi
exit $failed
