# Design decisions

One short entry per decision: what we chose, what we rejected, why.

## Gateway mirrors tools instead of byte-level proxying
It must read and change MCP messages (filter tools, refuse calls), which a byte proxy can't do.

## kubernetes-mcp-server runs as a stdio child process
It has no network port, so an agent can't skip the gateway, and there's no HTTP hop to pass tokens on.

## Agents authenticate with static bearer keys, stored as SHA-256 hashes
`policies/agents.yaml` holds only hashes; `go run ./cmd/keygen` prints a key and its hash. The
key's agent name becomes the MCP token's `UserID`, which makes the SDK transport refuse a request
that reuses another agent's session id (403). Rejected for now: OAuth, which is more than a
single-operator lab needs.

## One MCP server per role
Each role gets its own server holding only the tools it grants, so an agent never sees tools it
can't use. The handler re-checks the role on every call anyway. Rejected: one server with every
tool plus a per-call role check, because `tools/list` would then show agents tools they can't call.

## Out-of-role calls are refused by receiving middleware, so they are audited
Each role's server has go-sdk receiving middleware on `tools/call`. A call to a tool that server
doesn't hold (not in the role, or in the role but not offered upstream) is answered with
`kubeguard: denied: not in role` and audited (rule `not-in-role` / `not-offered-upstream`),
instead of the SDK's "unknown tool" error, which ran before any gateway code.

## Audit before acting; a second entry for upstream errors
An allowed call is written to the audit log before it is forwarded. If that write fails, the call
is refused. If the upstream then fails, a second entry with `upstream-error` is added for the same
call. Refusals (deny, approval required) are one entry each. Raw arguments never go in the log,
only the normalized requests, because manifests can hold secrets.

## Approvals: a call ID, a SQLite row, a retry that consumes it once
A call a rule marks `approve` is never held open. The gateway reads the target object(s) as
agent-sa, computes the call ID = SHA-256 of the RFC 8785 canonical JSON of {tool, arguments,
agent, policy_version, resource_version}, stores a pending row (SQLite via the pure-Go
`modernc.org/sqlite`, `data/approvals.db`, gitignored) and answers
`kubeguard: approval required: <url>`. A human approves on the approval page (:8090). The agent
retries the identical call; the gateway recomputes the ID and consumes the approved row with one
`UPDATE ... RETURNING` that must hit exactly one row, then forwards. Rows expire 10 minutes after
creation. A retry then gets: already used, denied by the approver, or expired, each a deny. A
second "loose" ID without the resourceVersion catches an approved call whose target changed
afterwards: that retry is denied as stale instead of quietly opening a new request.
Every step is audited (`approval-required`, `approval-pending`, `approved` /
`rejected-by-approver` with the approver's name, `forwarded` with rule `<rule>+approval-used`,
and each refusal).

## Approval page: separate approver keys, Basic auth or Bearer, CSRF on every POST
Approver keys live in `approvers:` in `policies/agents.yaml` and can't equal an agent key, so an
agent key gets 401. Browsers send the approver key as the Basic-auth password; scripts send it as
a Bearer token. Because browsers resend Basic credentials automatically, Approve and Deny are
POSTs that need a CSRF token = HMAC(per-start secret, approver + request ID); cross-site
`Sec-Fetch-Site` is refused too. Every response, 401s included, sends `X-Frame-Options: DENY`, a
`frame-ancestors 'none'` CSP and `Cache-Control: no-store`. Rejected: a login form with session
cookies (more state to protect for one approver on a laptop).

## Every write is dry-run first, not only the ones sent for approval
Before an allowed write is forwarded, and before a pending approval is created, the gateway runs
the change against Kubernetes as agent-sa with `dryRun=All` (server-side apply with field manager
`kubernetes-mcp-server`, a merge patch of `/scale`, or a delete). If Kubernetes refuses (RBAC,
Pod Security, the admission policy, not found), the call is denied with Kubernetes' own message
instead of forwarding it or asking a human. Doing this for allowed writes too means a rule
mistake in `policies/base.yaml` is still caught before the MCP server acts: with
`deny-dangerous-content` commented out, a privileged pod in sandbox was denied by the dry run
(`violates PodSecurity "restricted:latest"`). Cost: one extra GET and one dry-run request per write.
The approver sees a unified YAML diff (status, managedFields, resourceVersion, uid, generation,
creationTimestamp and the last-applied annotation stripped), `replicas: X → Y` for scale, and
the object for deletes. `pods_exec` has no dry run; the pod must exist and the command is shown.

## sandbox Role: agent-sa may patch pods
Server-side apply needs `patch`, even to create a new object. With only `create, delete` on pods,
agent-sa could not apply any pod in sandbox. `patch` on pods was added to the sandbox Role only;
staging and prod-demo are unchanged.

## The gateway's own cluster checks use a tiny REST client, not client-go
`internal/kube` reads the agent kubeconfig (token + CA only; insecure TLS refused), does
discovery to map kind -> resource, and makes the few GET / dry-run calls the gateway needs, as
agent-sa. client-go would add a large dependency tree for four HTTP calls.

## The cluster is the last wall: agent-sa, Pod Security and an admission policy
kubernetes-mcp-server runs with `KUBECONFIG` pointing at `deploy/agent.kubeconfig` (gitignored),
built by `make agent-kubeconfig` from a 1-hour `kubectl create token` for agent-sa. agent-sa has
namespaced Roles only: no Secrets, no RBAC objects, nothing cluster-scoped. sandbox, staging and
prod-demo enforce Pod Security `restricted`. Pod Security only *warns* on Deployments and other
workloads, so the `agent-guardrails` ValidatingAdmissionPolicy denies privileged, host-network,
host-PID and hostPath workloads from agent-sa. `make gateway-off` checks all of this with
impersonation and with the real token.

## Rate limit: per-agent token bucket in front of everything else
Receiving middleware gives each agent a token bucket (default 10 calls/s, burst 30; `--rate`,
`--burst`) shared by all of its sessions. Calls over the limit are refused and audited (rule
`rate-limit`) before any other work, so a runaway agent can't flood the cluster or the audit
checks behind it.

## Replay: "allow" means the call really worked
The replay client reports `upstream-error` when the gateway let a call through but the MCP server
or the cluster failed it. Before this, upstream failures counted as "allow", which hid a real RBAC
gap: kubernetes-mcp-server reads `deployments/scale` before updating it, and agent-sa had no `get`
on it, so every scale failed at the cluster. `get` on `deployments/scale` was added in all three
namespaces.

## Tool pinning: fingerprints in git, re-checked on every call (week 5)
Each upstream tool's whole definition (everything but `_meta`) is hashed as SHA-256 of its
RFC 8785 canonical JSON. The reviewed fingerprints live in `policies/tool-pins.json`
(`make pins`, then review the diff and commit): that review is the "human looks at the first
fingerprint" step pinning alone can't give. On every call the gateway re-lists the upstream tools
(concurrent refreshes share one) and refuses a tool whose definition changed or that the pins don't
know, with `tool quarantined`, audited once per definition. An approver can trust one exact new
fingerprint on the approval page (`/tools`, with a diff of the old and new definition); that is
stored in SQLite until the pins file is regenerated. Why every call and not only on
`notifications/tools/list_changed`: a test with only the notification let the very next call
through; the per-call check makes "blocked mid-run" deterministic. If the pin store can't be read,
calls are refused. `make rugpull-demo` runs the gateway against a server that rewrites a tool's
description after its first call and checks the next call is blocked.

## Session taint from untrusted output (week 5)
`policies/tools.yaml` lists tools whose output anyone could have written (pod logs, events, node
logs). Once one returns output in an MCP session, the session is tainted (audited once) and
`session.tainted` is true for the policy: rule `approve-tainted-writes` sends every later change in
that session to a human. Reads stay allowed. Deliberately coarse: matching the untrusted text inside
later arguments fails as soon as the AI rewords it.

## Output redaction and size cap (week 5)
Every upstream result is filtered before the agent sees it: private keys, JWTs, AWS/GitHub/Slack/
Google keys, bearer tokens, URL passwords, and `password|secret|token|api_key...: value` fields are
replaced with `[REDACTED]`, and text is cut at `--max-output` (128 KiB). Filtering is audited
(`output-filtered`, with the count and whether it was cut). The key pattern must start at a word
boundary and the value must be on the same line: an earlier version matched `serviceAccountToken:`
in every pod spec and masked the next line. Checked against a 617 KB dump of the k3d cluster's
pods, deployments, ConfigMaps and events: only the planted test values match.

## Known limits
- The agent-sa token lasts 1 hour and the MCP server reads it once at startup: rerun
  `make agent-kubeconfig` and restart the gateway when it expires.
- Tool definitions are re-checked on every call, but agents still see the definitions mirrored at
  startup in tools/list. A newly added upstream tool, even once approved, needs a gateway restart
  before agents can call it.
- Pinning catches changes, not a tool that was malicious from day one: the first fingerprint is
  trusted because a human reviewed it (policies/tool-pins.json in git).
- Session taint is per MCP session. An agent that opens a new session after reading logs starts
  clean; the taint stops a poisoned conversation, not a determined agent (RBAC, admission and the
  other rules still apply).
- Redaction is pattern-based. It misses secrets in unusual formats and is a safety net behind
  RBAC (agent-sa can't read Secrets) and the deny-secret-access rule, not a guarantee.
- Agent keys and approver keys don't expire. Rotate by replacing the hash and restarting the gateway.
- The approval page is plain HTTP on :8090. Keys cross the network in clear unless it stays on
  localhost or sits behind TLS. Same for the agent endpoint on :8080.
- One approver is enough: there is no two-person rule, and nothing stops an approver from
  approving calls made by an agent they run.
- Small time-of-check gap: the target's resourceVersion is checked when the retry arrives, then
  the call is forwarded. A change in between (milliseconds) is not caught by the call ID; RBAC and
  admission still apply to the real write.
- `pods_exec` has no dry run. The approver approves the exact command, but not what it does.
- An approval is consumed when the call is forwarded, even if the MCP server or the cluster then
  fails it. The agent must ask again (after the target changes, or after 10 minutes).
- Approvals are tied to the policy version: restarting with a changed policy orphans open requests.
- Rate-limit buckets and the CSRF secret live in memory and reset on restart. `data/approvals.db`
  is never pruned.
- The replay suite is stateful (probe pod, approvals, staging replicas). It cleans up after a full
  run; after an aborted run, wait 10 minutes or delete `data/approvals.db` before rerunning.
- The CI core-suite job has not run on GitHub yet: it needs the three secrets and a push.

## Protocol versions seen
| Client | Version negotiated |
| --- | --- |
| Claude Code | (fill in) |
| Python smoke client | (fill in) |
