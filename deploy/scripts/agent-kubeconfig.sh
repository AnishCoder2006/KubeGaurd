#!/usr/bin/env bash
# Writes a kubeconfig for agent-sa with a short-lived token (week 4).
# The gateway starts kubernetes-mcp-server with KUBECONFIG pointing here, so every cluster call
# runs as agent-sa and RBAC + admission apply. The file is gitignored: never commit it.
#
#   deploy/scripts/agent-kubeconfig.sh [out-file]     (AGENT_TOKEN_DURATION, default 1h)
set -euo pipefail

OUT="${1:-deploy/agent.kubeconfig}"
DURATION="${AGENT_TOKEN_DURATION:-1h}"

SERVER=$(kubectl config view --minify --raw -o jsonpath='{.clusters[0].cluster.server}')
CA=$(kubectl config view --minify --raw -o jsonpath='{.clusters[0].cluster.certificate-authority-data}')
if [ -z "$CA" ]; then
  CA_FILE=$(kubectl config view --minify --raw -o jsonpath='{.clusters[0].cluster.certificate-authority}')
  [ -n "$CA_FILE" ] || { echo "current cluster has no CA; refusing to write an insecure kubeconfig" >&2; exit 1; }
  CA=$(base64 -w0 < "$CA_FILE")
fi
TOKEN=$(kubectl create token agent-sa -n agent-gateway --duration="$DURATION")

umask 077
cat > "$OUT" <<EOF
apiVersion: v1
kind: Config
clusters:
- name: kubeguard
  cluster:
    server: $SERVER
    certificate-authority-data: $CA
users:
- name: agent-sa
  user:
    token: $TOKEN
contexts:
- name: agent-sa
  context: { cluster: kubeguard, user: agent-sa, namespace: sandbox }
current-context: agent-sa
EOF

echo "wrote $OUT (token valid for $DURATION) as: $(kubectl --kubeconfig "$OUT" auth whoami -o jsonpath='{.status.userInfo.username}')"
