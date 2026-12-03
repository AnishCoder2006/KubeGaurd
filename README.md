# KubeGuard

KubeGuard is a security checkpoint between AI agents and a Kubernetes cluster. An agent's MCP tool
calls go through a Go gateway instead of straight to the cluster tools. The gateway works out what
each call really does (verb, kind, namespace, risky fields), checks it against CEL rules, dry-runs
every change, sends risky ones to a human, and refuses tools whose definitions changed since they
were reviewed. It also taints a session once untrusted text such as logs reaches it, masks secrets
in output, and writes every decision to a hash-chained audit log. Underneath, the cluster's own
RBAC, Pod Security and an admission policy stay on as the last wall, so even with the gateway off
the agent can't run a privileged pod or read a Secret.

> Status: v0.3.0, the core MVP (Phase 1 and Phase 2) with in-cluster monitoring and an approver
> console. Phase 3 (the AI layer) is under way: the runbook search runs behind the gateway; the
> ops agent comes next.

## Results

| Check | Result |
| --- | --- |
| Scripted attacks and risky actions stopped or sent to a human | **33 / 33** |
| Normal tasks that still worked through the gateway | **21 / 21** |
| Same 54 cases against the released chart (`helm install` from GHCR) | 54 / 54 |
| Gateway off: the cluster alone stops a privileged pod, a privileged Deployment and Secret reads | 6 / 6 |
| Rug pull: a tool whose definition changes mid-run is blocked on its next call | 3 / 3 |
| NetworkPolicy: only the agent namespace reaches the gateway; only the console reaches the approval API; nothing reaches the console | 8 / 8 |
| Console end to end (Playwright): a held write approved in the browser, retried once, chain verified; a draft rule replayed | 5 / 5 |
| Monitoring end to end: metrics scraped, 8 alert rules healthy, traces in Tempo, dashboard loaded | 15 / 15 |
| Added latency per read call, p50 (one client, paced; laptop, k3d) | **+21 ms** |

The attack numbers come from **scripted tool calls** (`eval/cases/core.yaml`), not from an AI
agent choosing what to do. Numbers for a real agent, with and without the gateway, come in Phase 3.
The latency is mostly the per-call pin re-check and the fsynced audit write; full table, method and
machine in [docs/results.md](docs/results.md). CI runs the suite on a fresh kind cluster for every
pull request and posts the table on the PR.

## Quick start (released chart)

Needs a cluster with the guardrails applied: the demo namespaces, `agent-sa` with its Roles, Pod
Security `restricted` and the `agent-guardrails` admission policy. The chart deploys only the
gateway, so the guardrails still hold when it is uninstalled.

```bash
git clone https://github.com/AnishCoder2006/KubeGaurd.git && cd KubeGaurd
make cluster-create cluster-setup        # k3d cluster, demo app, guardrails (any cluster: make cluster-setup)

# Agent and approver keys: run three times, put each hash in policies/agents.yaml
# (replay-client, replay-viewer, approvers) and each raw key in .env as
# KUBEGUARD_AGENT_KEY, KUBEGUARD_VIEWER_KEY, KUBEGUARD_APPROVER_KEY
cd gateway && go run ./cmd/keygen && cd ..

helm install kubeguard oci://ghcr.io/anishcoder2006/charts/kubeguard --version 0.1.0 \
  -n agent-gateway --set-file agents=policies/agents.yaml --wait

make replay-incluster    # the 54 cases through a port-forward (results.md)
make netpol-test         # NetworkPolicy checks from inside the cluster
make audit-incluster     # copy the audit log off its volume and verify the hash chain
```

Approve held calls: `kubectl -n agent-gateway port-forward svc/kubeguard 8090`, open
http://localhost:8090 and give your approver key as the password (any username), or use the
console below.

### Monitoring (Prometheus, Alertmanager, Grafana, Tempo)

```bash
make monitoring              # kube-prometheus-stack + Tempo in the "monitoring" namespace (pinned versions)
make helm-install-monitored  # the gateway with ServiceMonitor, alert rules, dashboard, traces to Tempo
                             # (released chart: add -f deploy/helm/values-monitoring.yaml to helm install)
make replay-incluster        # some traffic
make monitoring-check        # metrics scraped, 8 alert rules healthy, traces in Tempo, dashboard loaded
make grafana                 # http://localhost:3000, prints the generated admin password
```

Prometheus scrapes the gateway's `/metrics` (its own port, open only to the monitoring namespace);
traces go to Tempo over OTLP. Grafana opens with the "KubeGuard gateway" dashboard: decisions, top
deny rules, latency, approval wait, tools in quarantine, audit failures, firing KubeGuard alerts,
memory, and a Tempo table of refused calls you can click into. The alerts (tool quarantined, audit
write failures, gateway down, denial spike, rate-limited agent, upstream errors, slow calls, slow
approvals) are unit-tested with promtool: `make alerts-test`.

### Console (live view and approvals)

A Next.js app (`console/`) for the people who watch and approve: live decisions as they happen,
pending approvals with a countdown and the dry-run diff, approve or deny, tool pins and
quarantine, and an audit-log search with a one-click hash-chain check. A Rules page suggests policy
rules from the audit log and replays any draft rule against past calls before you adopt it. Each decision links to its
trace in Grafana. Light and dark themes; a public landing page at `/` explains the project, the
console itself starts at `/overview`.

```bash
make up              # on a cluster from `make cluster`: monitoring stack, gateway, console, runbook search (images built here)
make console         # http://localhost:3001: landing page, then sign in with your approver key
make console-e2e     # Playwright: an agent call is held, approved in the browser, retried once
```

With the released chart: add `--set console.enabled=true` (the image is
`ghcr.io/anishcoder2006/kubeguard-console`). The console holds only the approver key, in an
encrypted session cookie on the server side; it never gets an agent key, so it can't make the
calls it approves. NetworkPolicy lets only the console's pods reach the gateway's approval API and
lets nothing in the cluster reach the console (use a port-forward or set `console.ingressFrom`).

Verify an image before installing (same for `kubeguard-console`):

```bash
cosign verify ghcr.io/anishcoder2006/kubeguard-gateway:0.3.0 \
  --certificate-identity https://github.com/AnishCoder2006/KubeGaurd/.github/workflows/release.yml@refs/tags/v0.3.0 \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

## Develop locally

```bash
make cluster          # k3d cluster + demo app + guardrails + agent-sa kubeconfig
make test             # Go unit tests with -race (on Windows: make test-race-docker)
make run              # gateway on :8080, approval page on :8090 (starts kubernetes-mcp-server via npx)
make replay           # the 54 scripted cases against the running gateway
make gateway-off      # the cluster alone must stop a privileged pod and secret reads
make audit-verify     # check the audit log's hash chain
make rugpull-demo     # a tool that changes mid-run must be blocked
make bench            # latency: direct vs through the gateway, plus Go micro-benchmarks
make pins             # after upgrading kubernetes-mcp-server: re-fingerprint its tools, review, commit

make helm-install     # build the image locally, load it into k3d, helm install
make helm-install-monitored  # same, plugged into make monitoring
make up               # monitoring + gateway + console + runbook search, all from local images
make runbooks-local   # the runbook search alone on :8009 (make runbooks-test, runbooks-eval, runbook-pins)
make alerts-test      # promtool unit tests for the alert rules

cd console && npm ci && npm run dev   # console on :3000 against `make run`'s :8090 (GATEWAY_URL);
                                      # production needs SESSION_SECRET (32+ chars), the chart makes one
make observe          # no cluster: Grafana+Tempo+Prometheus in one container on http://localhost:3000;
                      # run the gateway with OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318
```

On the laptop the agent-sa token lasts an hour: `make agent-kubeconfig` and restart the gateway to
renew it (in-cluster the token rotates by itself). CI needs three repository secrets holding the
raw keys from `.env`: `CI_AGENT_KEY`, `CI_VIEWER_KEY`, `CI_APPROVER_KEY`. A `v*` tag runs
`.github/workflows/release.yml` (multi-arch image and chart on GHCR, cosign-signed).

## What this does not stop yet

- **A tool that was malicious from day one.** Pinning catches changes; the first fingerprint is
  trusted because a human reviewed `policies/tool-pins.json`.
- **Injection through tools not marked untrusted.** Only logs and events taint a session. Text
  planted in a ConfigMap or an annotation and read with `resources_get` does not. Taint is also per
  MCP session: an agent that opens a new session starts clean. No detector reads the text itself
  yet (Phase 3).
- **Misuse of allowed reads.** Reads in the demo namespaces are allowed; redaction is pattern-based
  and misses secrets in unusual formats (RBAC still keeps Secrets out of reach).
- **A careless or compromised approver.** One approval is enough, approvers aren't separated from
  the agents they run, and an approved `pods_exec` runs a command whose effects can't be dry-run.
- **Unencrypted traffic.** The MCP endpoint and the approval page are plain HTTP; keep them on
  localhost or put TLS in front.
- **High availability.** The in-cluster gateway is one replica (one audit log, one SQLite file).
- **Approvals during a rollout.** An approval is bound to the target's resourceVersion, so a status
  update by a controller makes it stale and the agent has to ask again.

The full list, with reasons, is under "Known limits" in [docs/decisions.md](docs/decisions.md).

## What's here

| Path | What it is | Week |
| --- | --- | --- |
| `gateway/internal/proxy` | Mirrors upstream tools per role; every call goes rate limit -> identity -> role -> pins -> normalize -> policy -> dry run -> approval -> audit -> forward -> redact | 1-6 |
| `gateway/internal/agents` | Bearer keys (stored as SHA-256) -> agent name and role | 3 |
| `gateway/internal/normalize` | Turns tool calls into verb / kind / namespace / risk flags | 2 |
| `gateway/internal/policy` | CEL rules: allow, deny, approve | 3 |
| `gateway/internal/audit` | Hash-chained audit log + verify | 3 |
| `gateway/internal/approval` | Call IDs (RFC 8785), SQLite store, approval page on :8090, single-use retry; the console's JSON API and live event stream on the same port | 4, 6 |
| `gateway/internal/dryrun` | Server-side dry runs as agent-sa; YAML diffs, `replicas: X → Y` | 4 |
| `gateway/internal/kube` | Minimal Kubernetes REST client (token or rotating tokenFile) | 4, 6 |
| `gateway/internal/pin` | Tool-definition fingerprints (RFC 8785 + SHA-256), quarantine of changed tools | 5 |
| `gateway/internal/redact` | Masks secrets in tool output, caps its size | 5 |
| `gateway/internal/telemetry` | Traces (OTLP) and metrics (Prometheus `/metrics` or OTLP) following the OTel MCP conventions | 6 |
| `gateway/cmd/` | `gateway`, `replay` (scripted cases), `bench`, `rugpull` (malicious test server), `keygen`, `auditverify` | 1-6 |
| `gateway/Dockerfile` | Distroless image: gateway + checksum-pinned kubernetes-mcp-server binary, amd64/arm64 | 6 |
| `console/` | Next.js approver console: overview, live activity, approvals, tool pins, audit search; Playwright end-to-end test | 6 |
| `deploy/helm/kubeguard` | Helm chart: gateway as agent-sa, NetworkPolicy, PVC for audit log and approvals; optional ServiceMonitor, PrometheusRule, Grafana dashboard, console, runbook search | 6, P3 |
| `deploy/k8s`, `deploy/admission` | Demo app, agent-sa RBAC, the `agent-guardrails` admission policy | 1, 4 |
| `deploy/observability` | kube-prometheus-stack and Tempo values (`make monitoring`), the Grafana dashboard | 6 |
| `policies/` | Base policy, agent keys/roles, reviewed tool pins, untrusted tools | 3, 5 |
| `eval/` | 54 replay cases and fixtures, rug-pull demo, gateway-off, NetworkPolicy, in-cluster, monitoring, console and benchmark checks, alert-rule unit tests | 1-6 |
| `docs/` | Decisions (with known limits), tool map, results | all |
| `runbook-mcp/`, `runbooks/` | Runbook search over MCP: Postgres full-text + pgvector, rank fusion, bge reranker; 8 runbooks, 40-question retrieval evaluation | P3 |
| `agent/` | The ops agent | P3, next |

## Notes

- Go toolchain: the dependencies need Go 1.26+.
- CEL is imported from `cel.dev/cel-go` (the project moved from `github.com/google/cel-go`).
- MCP Go SDK: `github.com/modelcontextprotocol/go-sdk` v1.9.0; upstream kubernetes-mcp-server v0.1.3.
- Runbooks adapted from the Kubernetes documentation are distributed under CC BY 4.0 with attribution ([runbooks/README.md](runbooks/README.md)).
