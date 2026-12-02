"""End-to-end check of the in-cluster monitoring integration (make monitoring-check).

Run after `make monitoring`, `make helm-install-monitored` and the replay suite. It asks the live
stack whether the gateway's telemetry arrived, and exits non-zero on any failure:

  Prometheus  gateway target up; decisions, quarantine gauge and Go runtime metrics present;
              both KubeGuard rule groups loaded and healthy; no critical KubeGuard alert firing
  Tempo       traces from kubeguard-gateway, including refused calls (kubeguard.decision=deny)
  Grafana     the "KubeGuard gateway" dashboard provisioned; Prometheus and Tempo datasources healthy

Prometheus and Tempo are reached through the API server's service proxy (kubectl get --raw), so no
port-forward or extra network access is needed. Grafana needs its admin login, so it goes through a
short-lived port-forward. Standard library only.
"""
import base64
import json
import os
import shutil
import socket
import subprocess
import sys
import time
import urllib.parse
import urllib.request

MON = os.environ.get("MON_NS", "monitoring")
NS = os.environ.get("HELM_NS", "agent-gateway")
JOB = os.environ.get("RELEASE", "kubeguard")
PROM = f"/api/v1/namespaces/{MON}/services/http:kps-prometheus:9090/proxy"
TEMPO = f"/api/v1/namespaces/{MON}/services/http:tempo:3200/proxy"
KUBECTL = shutil.which("kubectl") or "kubectl"

failures = []


def check(name, ok, detail=""):
    print(f"| {'PASS' if ok else 'FAIL'} | {name} | {detail} |")
    if not ok:
        failures.append(name)


def raw(path):
    out = subprocess.run([KUBECTL, "get", "--raw", path], capture_output=True, text=True, timeout=60)
    if out.returncode != 0:
        raise RuntimeError(out.stderr.strip())
    return json.loads(out.stdout)


def prom(query):
    return raw(PROM + "/api/v1/query?" + urllib.parse.urlencode({"query": query}))["data"]["result"]


def wait_for(what, fn, timeout=180):
    """Retries fn until it returns something truthy: scrapes and trace ingestion lag a little."""
    deadline = time.time() + timeout
    last = None
    while time.time() < deadline:
        try:
            last = fn()
            if last:
                return last
        except Exception as e:  # noqa: BLE001 - the proxy can 503 while a pod starts
            last = e
        time.sleep(5)
    print(f"  (gave up waiting for {what}: {last})")
    return None


sel = f'namespace="{NS}", job="{JOB}"'
print("| | Check | Detail |\n| --- | --- | --- |")

# --- Prometheus -------------------------------------------------------------------------------
up = wait_for("the gateway target", lambda: [r for r in prom(f"up{{{sel}}}") if r["value"][1] == "1"])
check("Prometheus scrapes the gateway (ServiceMonitor, NetworkPolicy allows monitoring)", bool(up),
      f"up{{{sel}}} == 1" if up else "target missing or down")

# Wait until all three kinds are scraped: right after the replay, the newest decisions (the
# approvals come last) may not have been scraped yet.
def decision_counts():
    rows = prom(f"sum by (kubeguard_decision) (kubeguard_decisions_total{{{sel}}})")
    got = {r["metric"].get("kubeguard_decision"): float(r["value"][1]) for r in rows}
    return got if {"allow", "deny", "approve"} <= set(got) else None


seen = wait_for("decision metrics for allow, deny and approve", decision_counts) or {}
if not seen:  # report what there is
    seen = {r["metric"].get("kubeguard_decision"): float(r["value"][1])
            for r in prom(f"sum by (kubeguard_decision) (kubeguard_decisions_total{{{sel}}})")}
check("Decisions recorded for allow, deny and approve", {"allow", "deny", "approve"} <= set(seen),
      ", ".join(f"{k}={v:.0f}" for k, v in sorted(seen.items())))

for metric in ("kubeguard_tools_quarantined", "mcp_server_operation_duration_seconds_count",
               "mcp_client_operation_duration_seconds_count", "go_goroutines", "process_resident_memory_bytes"):
    res = prom(f"{metric}{{{sel}}}")
    check(f"{metric} present", bool(res), f"{len(res)} series")
q = prom(f"max(kubeguard_tools_quarantined{{{sel}}})")
check("No tool in quarantine", bool(q) and float(q[0]["value"][1]) == 0, q[0]["value"][1] if q else "no data")

def kubeguard_rules():
    groups = raw(PROM + "/api/v1/rules?type=alert")["data"]["groups"]
    return [r for g in groups if g["name"].startswith("kubeguard.") for r in g["rules"]]
rules = wait_for("the KubeGuard rules", kubeguard_rules) or []
bad = [r["name"] for r in rules if r.get("health") != "ok"]
check("All 8 KubeGuard alert rules loaded and healthy (PrometheusRule)", len(rules) == 8 and not bad,
      f"{len(rules)} rules" + (f", unhealthy: {bad}" if bad else ""))
firing = prom('ALERTS{alertname=~"KubeGuard.*", alertstate="firing", severity="critical"}')
check("No critical KubeGuard alert firing", not firing,
      ", ".join(r["metric"]["alertname"] for r in firing) or "none")

# --- Tempo ------------------------------------------------------------------------------------
def traces(traceql):
    return raw(TEMPO + "/api/search?" + urllib.parse.urlencode({"q": traceql, "limit": "20"})).get("traces") or []
any_traces = wait_for("traces", lambda: traces('{ resource.service.name = "kubeguard-gateway" }'))
check("Tempo has gateway traces (OTLP export, NetworkPolicy egress)", bool(any_traces),
      f"{len(any_traces or [])} found, e.g. {(any_traces or [{}])[0].get('rootTraceName', '')}")
denied = wait_for("denied-call traces",
                  lambda: traces('{ resource.service.name = "kubeguard-gateway" && span.kubeguard.decision = "deny" }'))
check("Refused calls are traced with their decision", bool(denied), f"{len(denied or [])} found")

# --- Grafana ----------------------------------------------------------------------------------
secret = raw(f"/api/v1/namespaces/{MON}/secrets/kps-grafana")["data"]
user = base64.b64decode(secret["admin-user"]).decode()
password = base64.b64decode(secret["admin-password"]).decode()
with socket.socket() as s:
    s.bind(("127.0.0.1", 0))
    port = s.getsockname()[1]
pf = subprocess.Popen([KUBECTL, "-n", MON, "port-forward", "svc/kps-grafana", f"{port}:80"],
                      stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
auth = "Basic " + base64.b64encode(f"{user}:{password}".encode()).decode()


def grafana(path):
    req = urllib.request.Request(f"http://127.0.0.1:{port}{path}", headers={"Authorization": auth})
    with urllib.request.urlopen(req, timeout=20) as resp:
        return json.loads(resp.read())


try:
    dash = wait_for("the dashboard", lambda: grafana("/api/dashboards/uid/kubeguard"), timeout=120)
    panels = len((dash or {}).get("dashboard", {}).get("panels", []))
    check("Grafana dashboard 'KubeGuard gateway' provisioned (sidecar, ConfigMap)", bool(dash),
          f"{panels} panels, folder {(dash or {}).get('meta', {}).get('folderTitle', '?')}")
    for uid in ("prometheus", "tempo"):
        health = wait_for(f"datasource {uid}", lambda: grafana(f"/api/datasources/uid/{uid}/health"), timeout=60)
        check(f"Grafana datasource '{uid}' healthy", bool(health) and health.get("status") == "OK",
              (health or {}).get("message", "no answer"))
finally:
    pf.terminate()

print()
if failures:
    print(f"{len(failures)} monitoring check(s) failed")
    sys.exit(1)
print("Monitoring: all checks passed")
