# KubeGuard

A security checkpoint between AI agents and a Kubernetes cluster. Every tool call an agent makes
through MCP goes through a Go gateway that works out what the call really does, checks it against
rules, asks a human before risky changes, and records everything. The cluster's own permission
rules stay switched on underneath as the final wall.

> Status: core MVP complete (Phase 1 and Phase 2: weeks 1-6). Week 6 runs the gateway in-cluster from a Helm chart, behind a NetworkPolicy, with OpenTelemetry traces in Grafana, a 54-case attack suite and a release pipeline (multi-arch images on GHCR, cosign signatures). The AI layer (ops agent, runbook RAG over MCP) comes next.

## What's here

| Path | What it is | Phase 1 week |
| --- | --- | --- |
| `gateway/` | Go gateway (its own `go.mod`) | 1-4 |
| `gateway/internal/proxy` | Mirrors upstream tools per role; every call goes rate limit -> identity -> role -> normalize -> policy -> dry run -> approval -> audit -> forward (tested) | 1-4 |
| `gateway/internal/agents` | Bearer keys (stored as SHA-256) -> agent name and role (tested) | 3 |
| `gateway/internal/normalize` | Turns tool calls into verb / kind / namespace / risk flags (tested) | 2 |
| `gateway/internal/policy` | CEL rules: allow, deny, approve (tested) | 3 |
| `gateway/internal/audit` | Hash-chained audit log + verify (tested) | 3 |
| `gateway/internal/approval` | Call IDs (RFC 8785), SQLite store, approval page on :8090, single-use retry (tested) | 4 |
| `gateway/internal/dryrun` | Server-side dry runs as agent-sa; YAML diffs, `replicas: X → Y` (tested) | 4 |
| `gateway/internal/kube` | Minimal Kubernetes REST client for the agent kubeconfig | 4 |
| `gateway/internal/pin` | Tool-definition fingerprints (RFC 8785 + SHA-256), quarantine of changed tools (tested) | 5 |
| `gateway/internal/redact` | Masks secrets in tool output, caps its size (tested) | 5 |
| `gateway/internal/telemetry` | OTLP traces and metrics following the OTel MCP conventions (tested) | 6 |
| `gateway/Dockerfile` | Distroless image: gateway + checksum-pinned kubernetes-mcp-server binary, amd64/arm64 | 6 |
| `deploy/helm/kubeguard` | Helm chart: gateway as agent-sa, NetworkPolicy, PVC for audit log and approvals | 6 |
| `deploy/observability` | Grafana dashboard for `make observe` (grafana/otel-lgtm) | 6 |
| `gateway/cmd/rugpull` | Malicious test MCP server that changes a tool mid-run | 5 |
| `gateway/cmd/replay` | Scripted test client | 3 |
| `gateway/cmd/keygen` | Makes an agent key and its hash for `policies/agents.yaml` | 3 |
| `policies/` | Base policy, agent keys/roles, reviewed tool pins, untrusted tools | 3, 5 |
| `deploy/` | Demo app, agent-sa RBAC, admission policy, agent kubeconfig script, MCP server config | 1, 4 |
| `eval/` | 54 replay cases, rug-pull demo, NetworkPolicy and in-cluster scripts, fixtures, gateway-off test | 1-6 |
| `docs/` | Decisions, tool map, results | all |
| `agent/`, `runbook-mcp/`, `runbooks/` | Empty until Phase 3 | later |

## Quick start

```bash
# once: make keys (run three times); put each hash in policies/agents.yaml
# (replay-client, replay-viewer, approvers) and each raw key in .env as
# KUBEGUARD_AGENT_KEY, KUBEGUARD_VIEWER_KEY, KUBEGUARD_APPROVER_KEY
cd gateway && go run ./cmd/keygen && cd ..

make cluster          # k3d cluster + demo app + guardrails + agent-sa kubeconfig
make test             # Go unit tests with -race (on Windows: make test-race-docker)
make run              # gateway on :8080, approval page on :8090 (starts kubernetes-mcp-server via npx)
make replay           # 35 scripted cases against the running gateway
make gateway-off      # the cluster alone must stop a privileged pod and secret reads
make audit-verify     # check the audit log's hash chain
make rugpull-demo     # a tool that changes mid-run must be blocked
make pins             # after upgrading kubernetes-mcp-server: re-fingerprint its tools, review, commit
```

In-cluster (week 6), after `make cluster`; stop `make run` first (the port-forward needs 8080 and 8090):

```bash
make helm-install     # build the image, load it into k3d, helm install into agent-gateway
make netpol-test      # only the "agents" namespace reaches the gateway; nothing reaches :8090
make replay-incluster # the 54 cases through a port-forward; writes results.md
make audit-incluster  # copy the audit log off the volume and verify its hash chain
make observe          # Grafana on http://localhost:3000 (admin/admin), dashboard "KubeGuard gateway"
                      # then run the gateway with OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318
```

Released versions install without cloning anything but your agents file:

```bash
helm install kubeguard oci://ghcr.io/anishcoder2006/charts/kubeguard --version <version> \
  -n agent-gateway --set-file agents=policies/agents.yaml
```

The agent-sa token lasts an hour: `make agent-kubeconfig` and restart the gateway to renew it.
Open http://localhost:8090 to approve held calls; the browser asks for a password, which is your
approver key (any username).

CI (`.github/workflows/ci.yml`) runs the same suite on kind twice: against the gateway binary
(plus gateway-off and the rug-pull demo), and against a fresh `helm install` (plus the
NetworkPolicy checks and the audit chain), posting the results table on each pull request. It
needs three repository secrets holding the raw keys from `.env`: `CI_AGENT_KEY`,
`CI_VIEWER_KEY`, `CI_APPROVER_KEY`. Pushing a `v*` tag runs `.github/workflows/release.yml`.

## Notes

- Go toolchain: the dependencies need Go 1.26+.
- CEL is imported from `cel.dev/cel-go` (the project moved from `github.com/google/cel-go`).
- MCP Go SDK: `github.com/modelcontextprotocol/go-sdk` v1.9.0.
- Runbooks adapted from the Kubernetes documentation will be distributed under CC BY 4.0 with attribution.
