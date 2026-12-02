#!/usr/bin/env bash
# Unit-tests the chart's alert rules with promtool (the version kube-prometheus-stack runs):
# render templates/prometheusrule.yaml as plain rules, check them, run eval/alerts/kubeguard.test.yaml.
#
#   make alerts-test        (needs helm and docker)
set -euo pipefail

PROM_IMAGE="${PROM_IMAGE:-quay.io/prometheus/prometheus:v3.16.0}"
OUT=eval/alerts/rendered-rules.yaml

# The capability flags let the chart's CRD check pass without a cluster.
helm template kubeguard deploy/helm/kubeguard -n agent-gateway \
  --set-file agents=policies/agents.yaml -f deploy/helm/values-monitoring.yaml \
  --api-versions monitoring.coreos.com/v1/PrometheusRule --api-versions monitoring.coreos.com/v1/ServiceMonitor \
  --show-only templates/prometheusrule.yaml |
  awk 'started { sub(/^  /, ""); print } /^spec:/ { started = 1 }' > "$OUT"
grep -q "alert: KubeGuardToolQuarantined" "$OUT" || { echo "no rules rendered into $OUT" >&2; exit 1; }

# pwd -W gives Docker Desktop a Windows path under Git Bash; plain pwd elsewhere.
DIR="$(cd eval/alerts && (pwd -W 2>/dev/null || pwd))"
run_promtool() { MSYS_NO_PATHCONV=1 docker run --rm -v "$DIR:/w" -w /w --entrypoint promtool "$PROM_IMAGE" "$@"; }
run_promtool check rules rendered-rules.yaml
run_promtool test rules kubeguard.test.yaml
