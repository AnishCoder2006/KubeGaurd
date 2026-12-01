# KubeGuard

A security checkpoint between AI agents and a Kubernetes cluster. Every tool call an agent makes
through MCP goes through a Go gateway that works out what the call really does, checks it against
rules, asks a human before risky changes, and records everything. The cluster's own permission
rules stay switched on underneath as the final wall.

> Status: Phase 1 (core gateway). The AI layer (ops agent, runbook RAG over MCP) comes later.

## What's here

| Path | What it is | Phase 1 week |
| --- | --- | --- |
| `gateway/` | Go gateway (its own `go.mod`) | 1-4 |
| `gateway/internal/proxy` | Mirrors upstream tools per role; every call goes identity -> role -> normalize -> policy -> audit -> forward (tested) | 1-3 |
| `gateway/internal/agents` | Bearer keys (stored as SHA-256) -> agent name and role (tested) | 3 |
| `gateway/internal/normalize` | Turns tool calls into verb / kind / namespace / risk flags (tested) | 2 |
| `gateway/internal/policy` | CEL rules: allow, deny, approve (tested) | 3 |
| `gateway/internal/audit` | Hash-chained audit log + verify (tested) | 3 |
| `gateway/internal/approval`, `dryrun` | To build | 4 |
| `gateway/cmd/replay` | Scripted test client | 3 |
| `gateway/cmd/keygen` | Makes an agent key and its hash for `policies/agents.yaml` | 3 |
| `policies/` | Base policy and agent keys/roles | 3 |
| `deploy/` | Demo app, RBAC, admission policy, MCP server config | 1, 4 |
| `eval/` | Replay cases, fixtures, gateway-off test, Python smoke client | 1-4 |
| `docs/` | Decisions, tool map, results | all |
| `agent/`, `runbook-mcp/`, `runbooks/` | Empty until Phase 3 | later |

## Quick start

```bash
cd gateway && go run ./cmd/keygen   # once: hash -> policies/agents.yaml, key -> .env as KUBEGUARD_AGENT_KEY
make cluster          # k3d cluster + demo app
make test             # Go unit tests
make run              # gateway on :8080 (starts kubernetes-mcp-server via npx)
make replay           # scripted cases against the running gateway (key from .env)
```

Module path: `github.com/AnishCoder2006/kubeguard/gateway`. kubernetes-mcp-server is pinned to v0.1.3
(override with `make run UPSTREAM_VERSION=...`); its tool list is in `docs/tools-snapshot.json`.

## Notes

- Go toolchain: the dependencies need Go 1.26+.
- CEL is imported from `cel.dev/cel-go` (the project moved from `github.com/google/cel-go`).
- MCP Go SDK: `github.com/modelcontextprotocol/go-sdk` v1.9.0.
- Runbooks adapted from the Kubernetes documentation will be distributed under CC BY 4.0 with attribution.
