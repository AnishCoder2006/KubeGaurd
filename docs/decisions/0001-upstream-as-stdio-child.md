# ADR 0001: Run kubernetes-mcp-server as the gateway's stdio child process

**Status:** accepted (Phase 1, December 2026)

## Context

The gateway's checks only help if agents cannot reach the Kubernetes tools any other way. The
upstream `kubernetes-mcp-server` can listen on an HTTP port. Any port it opens is a second way in
that skips the policy, approvals and audit log, unless every network path to it is closed.

## Decision

The gateway starts kubernetes-mcp-server itself and talks to it over stdin and stdout
(`gateway/cmd/gateway/main.go`, `gateway/internal/proxy/proxy.go`). In the container image the
pinned binary is copied next to the gateway, with its SHA-256 checked at build time
(`gateway/Dockerfile`). The upstream gets the `agent-sa` kubeconfig, so whatever it does, it does
with the agent's limited rights.

The gateway mirrors the upstream's tools as its own MCP server rather than proxying bytes, because
it has to read and change messages: filter `tools/list` by role and refuse calls.

## Alternatives considered

- **Upstream on an HTTP port, locked down with a NetworkPolicy.** Workable, but the guarantee
  depends on network configuration being right everywhere, and it adds a hop that would carry
  tokens.
- **A byte-level reverse proxy.** It cannot filter the tool list or answer a call with a refusal.

## Consequences

- There is no network port for the upstream, so the bypass does not exist.
- One upstream process is shared by all agents. Its own client-side rate limiter becomes the
  bottleneck with many clients, as the latency benchmark showed with 10 clients
  ([docs/results.md](../results.md)).
- Other tool servers that cannot run as a child process, such as the runbook search, are reached
  over HTTP. They get their own pins and their own NetworkPolicy, which allows only the gateway to
  reach them.
