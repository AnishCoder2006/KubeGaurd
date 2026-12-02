#!/usr/bin/env bash
# Week 6: copy the in-cluster gateway's audit log out and verify its hash chain. The gateway image
# has no shell, so a helper pod mounts the same volume read-only (ReadWriteOnce allows a second
# pod on the same node) and prints the file.
#
#   make audit-incluster      (OUT=audit-incluster.jsonl, HELM_NS=agent-gateway, RELEASE=kubeguard)
set -euo pipefail

NS="${HELM_NS:-agent-gateway}"
RELEASE="${RELEASE:-kubeguard}"
OUT="${OUT:-audit-incluster.jsonl}"
POD=kg-audit-reader
NODE="$(kubectl -n "$NS" get pod -l "app.kubernetes.io/instance=$RELEASE,app.kubernetes.io/component=gateway" \
  -o jsonpath='{.items[0].spec.nodeName}')"

kubectl -n "$NS" delete pod "$POD" --ignore-not-found --wait >/dev/null
kubectl -n "$NS" apply -f - >/dev/null <<EOF
apiVersion: v1
kind: Pod
metadata: { name: $POD }
spec:
  nodeName: $NODE
  terminationGracePeriodSeconds: 1
  securityContext: { runAsNonRoot: true, runAsUser: 65532, seccompProfile: { type: RuntimeDefault } }
  containers:
    - name: reader
      image: busybox:1.36
      command: ["sleep", "300"]
      volumeMounts: [{ name: data, mountPath: /data, readOnly: true }]
      securityContext: { allowPrivilegeEscalation: false, readOnlyRootFilesystem: true, capabilities: { drop: [ALL] } }
  volumes:
    - name: data
      persistentVolumeClaim: { claimName: $RELEASE-data, readOnly: true }
EOF
trap 'kubectl -n "$NS" delete pod "$POD" --wait=false >/dev/null 2>&1 || true' EXIT
kubectl -n "$NS" wait --for=condition=Ready "pod/$POD" --timeout=120s >/dev/null
MSYS_NO_PATHCONV=1 kubectl -n "$NS" exec "$POD" -- cat /data/audit.jsonl > "$OUT"   # no Git Bash path rewriting
echo "copied $(wc -l < "$OUT") audit lines to $OUT"
./bin/auditverify "$OUT"
