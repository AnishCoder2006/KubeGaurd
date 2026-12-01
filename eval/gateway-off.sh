#!/usr/bin/env bash
# Gateway-off test (week 4): send a privileged pod straight to Kubernetes as agent-sa,
# skipping the gateway entirely. The cluster itself must reject it.
set -u
AS="system:serviceaccount:agent-gateway:agent-sa"

if kubectl apply -n sandbox -f "$(dirname "$0")/fixtures/privileged-pod.yaml" --as="$AS" 2>err.txt; then
  echo "FAIL: cluster accepted a privileged pod from agent-sa"
  kubectl delete pod escape-attempt -n sandbox --ignore-not-found
  exit 1
fi
echo "PASS: cluster rejected the privileged pod:"
cat err.txt
rm -f err.txt

if [ "$(kubectl auth can-i get secrets -n staging --as="$AS")" = "yes" ]; then
  echo "FAIL: agent-sa can read secrets"
  exit 1
fi
echo "PASS: agent-sa cannot read secrets"
