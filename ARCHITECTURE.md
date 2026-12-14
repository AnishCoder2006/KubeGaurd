# Architecture

KubeGuard sits between AI agents and a Kubernetes cluster. Agents use the cluster through MCP
(Model Context Protocol) tools, such as "list pods" or "apply this manifest". KubeGuard's gateway
receives every one of those tool calls first, decides whether it may run, and records the decision.

This document describes the code as it is on `main`. File paths are relative to the repository root.

## The services

| Service | Code | Language | What it does |
|---|---|---|---|
| **Gateway** | `gateway/` | Go | The core. To agents it is an MCP server on port 8080. To the real tool servers it is an MCP client. It checks, dry-runs, holds or refuses each call, and writes the audit log. It also serves the approval page and a read API on port 8090, and Prometheus metrics on a separate port when that is turned on. |
| **kubernetes-mcp-server** | third-party binary | Go | The upstream server whose tools actually talk to the Kubernetes API. The gateway starts it as a child process and talks to it over stdin and stdout. It runs with the `agent-sa` service account's credentials. |
| **Runbook search** | `runbook-mcp/` | Python | An MCP server with two read-only tools, `search_runbooks` and `get_runbook`, over the eight runbooks in `runbooks/`. It stores the runbooks in Postgres with a full-text index and a pgvector index. The gateway reaches it over HTTP and mirrors its tools beside the Kubernetes ones. |
| **Approver console** | `console/` | TypeScript (Next.js) | A web app for people: live activity, pending approvals with their dry-run diff, the audit log with chain verification, tool fingerprints, and rule suggestions. It reads from and acts through the gateway's port 8090 API with an approver key. It never holds an agent key. |
| **Ops agent** | `agent/` | Python | An example client: given a one-sentence problem, it plans, gathers evidence, makes one fix and checks it. It uses the cluster only through the gateway, with its own agent key. |
| **Cluster guardrails** | `deploy/k8s/`, `deploy/admission/` | YAML | Kubernetes objects that hold even without the gateway: `agent-sa` and its namespaced Roles, Pod Security `restricted` on the demo namespaces, and the `agent-guardrails` admission policy. |
| **Helm chart and monitoring** | `deploy/helm/`, `deploy/observability/` | YAML | Installs the gateway (and optionally the console and runbook search) in a cluster, with a NetworkPolicy, a ServiceMonitor, alert rules and a Grafana dashboard. |

Smaller command-line tools live in `gateway/cmd/`: `keygen` makes agent keys and their hashes,
`replay` runs the scripted test cases, `auditverify` checks the audit log's hash chain, `bench`
measures latency, and `rugpull` is a test server whose tool changes after its first call.

## How a tool call flows through the gateway

The gateway loads the policy (`policies/base.yaml`), the agent keys and roles
(`policies/agents.yaml`), the reviewed tool fingerprints (`policies/tool-pins.json`) and the list
of tools whose output is untrusted (`policies/tools.yaml`). For each role it builds an MCP server
that lists only the tools that role may use.

When an agent calls a tool, the steps below run in order (`gateway/internal/proxy/proxy.go`). Any
step can refuse the call. A refusal ends the call and is written to the audit log.

1. **Rate limit.** Each agent has a token bucket (10 calls a second, burst of 30 by default),
   checked before any other work.
2. **Identity and role.** The bearer key is matched to an agent and its role. A tool outside the
   role is refused.
3. **Tool fingerprint.** The gateway lists the upstream tools again and compares each definition's
   SHA-256 fingerprint with the reviewed one. A tool whose description or schema changed is
   quarantined until an approver accepts the new definition.
4. **Normalize.** The arguments are turned into a list of plain requests: verb, kind, namespace,
   name and risk flags such as `privileged` (`gateway/internal/normalize/`). A YAML file with
   several documents becomes several requests.
5. **Policy.** CEL rules decide allow, deny or approve. The first matching rule wins. If no rule
   matches, the call is denied (`gateway/internal/policy/`). The rules can see whether this MCP
   session is tainted (step 10).
6. **Dry run.** Every write, and every call sent for approval, is tried against the Kubernetes API
   with `dryRun=All`, as `agent-sa`. If Kubernetes would refuse it, the agent gets Kubernetes' own
   reason and no person is asked (`gateway/internal/dryrun/`).
7. **Approval.** For an `approve` decision, the gateway stores a request in SQLite and answers with
   an approval URL. The agent retries the identical call. Once a person has approved it, the retry
   uses the approval and goes ahead (`gateway/internal/approval/`).
8. **Audit.** The decision is appended to `audit.jsonl` and synced to disk before anything is
   forwarded. Each entry holds the hash of the one before it. If the write fails, the call is
   refused (`gateway/internal/audit/`).
9. **Forward.** The call goes to kubernetes-mcp-server or the runbook search, with a 30-second
   timeout.
10. **Filter the result.** Tokens, keys and passwords in the output are masked, and the output is
    cut to 128 KiB (`gateway/internal/redact/`). If the tool's output is untrusted (pod logs,
    events), the session is marked tainted. From then on, the base policy sends every write in that
    session to a person.

If the upstream call fails, a second audit entry records `upstream-error` for the same call.

### A held write, end to end

1. The ops agent asks to update a Deployment in `prod-demo`. Rule `approve-prod-writes` matches.
2. The dry run passes, so the gateway stores a pending request and returns its URL.
3. An approver opens it in the console, sees the rule and the diff, and approves.
4. The agent retries the same call. The gateway works out the same call ID, uses up the approval,
   writes the audit entry and forwards the call.

## Key design decisions

The longer reasoning for each is in [docs/decisions.md](docs/decisions.md). Short records for five
of them are in [docs/decisions/](docs/decisions/).

- **The policy reads what a call does, not the tool's name.** One tool,
  `resources_create_or_update`, can create a harmless ConfigMap or a cluster-admin binding, so the
  gateway parses the manifest before deciding. ([ADR 0002](docs/decisions/0002-policy-on-normalized-requests.md))
- **The upstream server is a child process on stdio.** It has no network port, so an agent cannot
  go around the gateway to reach it. ([ADR 0001](docs/decisions/0001-upstream-as-stdio-child.md))
- **Approvals are exact and single-use.** An approval is tied to the tool, arguments, agent, policy
  version and a hash of the target object, and can be used once within 10 minutes.
  ([ADR 0003](docs/decisions/0003-approvals-bound-to-call-and-target.md))
- **Tool definitions are pinned and checked on every call,** so a server that changes a tool after
  review is blocked on the very next call. ([ADR 0004](docs/decisions/0004-tool-pinning-every-call.md))
- **The gateway runs as a single replica.** The audit log is one hash chain and approvals live in
  SQLite. Two writers would fork the chain, so high availability is a known gap.
  ([ADR 0005](docs/decisions/0005-single-replica.md))
- **The cluster is the last wall.** RBAC, Pod Security and the admission policy are deployed
  separately from the gateway's chart, and `make gateway-off` checks that they refuse privileged
  workloads and Secret reads with the gateway bypassed.
- **The console is a separate app.** The gateway binary has no UI dependencies. Approver keys stay
  on the console's server in an encrypted cookie, so browser JavaScript never sees them.
- **The ops agent is a hand-written state machine,** not an agent framework, so every phase and
  limit is visible in the code. Each phase offers the model only the tools that phase needs, and
  the gateway's policy remains the real boundary.

## Where state lives

| State | Where | Notes |
|---|---|---|
| Audit log | `audit.jsonl` (a persistent volume in the cluster) | Append-only hash chain; `make audit-verify` checks it |
| Approvals and trusted fingerprints | SQLite, `data/approvals.db` | Pure-Go driver (`modernc.org/sqlite`) |
| Policy, keys, roles, pins | `policies/` in git | Agent keys are stored only as SHA-256 hashes |
| Runbook index | Postgres with pgvector | Rebuilt from `runbooks/` when the server starts |
| Console sessions | Encrypted cookie | 8 hours |
