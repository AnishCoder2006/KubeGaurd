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

## "Approval required" holds the call until week 4
Calls a rule marks `approve` are refused with `kubeguard: approval required` and are not forwarded.
Week 4 replaces this with the approval page.

## Known limits
- The tool list is copied once at startup; tool changes are not noticed until week 5 (fingerprinting).
- Agent keys don't expire. Rotate by replacing the hash and restarting the gateway.

## Protocol versions seen
| Client | Version negotiated |
| --- | --- |
| Claude Code | (fill in) |
| Python smoke client | (fill in) |
