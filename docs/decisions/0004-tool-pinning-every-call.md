# ADR 0004: Pin tool definitions in git and check them on every call

**Status:** accepted (week 5, December 2026)

## Context

An MCP server can change a tool's description or input schema after a person has reviewed it.
That is a "rug pull": the model reads the new text and may follow instructions hidden in it, while
the reviewer approved something else.

## Decision

Each upstream tool's whole definition is fingerprinted as SHA-256 of its RFC 8785 canonical JSON
(`gateway/internal/pin/`). The reviewed fingerprints are committed in `policies/tool-pins.json`
(`make pins` writes them, and a person reviews the diff). On every tool call the gateway lists the
upstream tools again and refuses a tool whose fingerprint changed or that the pins do not know,
with "tool quarantined". An approver can trust one exact new fingerprint from the approval page.

## Alternatives considered

- **Check only when the server sends `notifications/tools/list_changed`.** In a test with only the
  notification, the very next call still went through. Checking on every call makes "blocked on
  its next call" certain.

## Consequences

- `make rugpull-demo` (also in CI) shows a tool allowed before it changes and blocked on its next
  call, in the same session.
- Re-listing and fingerprinting about 20 tools costs about 3.6 ms of CPU per call plus one stdio
  round trip, part of the gateway's +21 ms median overhead ([docs/results.md](../results.md)).
- Pinning catches change, not intent. A tool server that was malicious from the start passes once
  someone accepts its first fingerprint.
- If the pins cannot be read, calls are refused.
