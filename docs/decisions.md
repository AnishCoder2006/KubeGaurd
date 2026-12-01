# Design decisions

One short entry per decision: what we chose, what we rejected, why.

## Gateway mirrors tools instead of byte-level proxying
It must read and change MCP messages (filter tools, refuse calls), which a byte proxy can't do.

## kubernetes-mcp-server runs as a stdio child process
It has no network port, so an agent can't skip the gateway, and there's no HTTP hop to pass tokens on.

## Known limits
- The tool list is copied once at startup; tool changes are not noticed until week 5 (fingerprinting).

## Protocol versions seen
| Client | Version negotiated |
| --- | --- |
| Claude Code | (fill in) |
| Python smoke client | (fill in) |
