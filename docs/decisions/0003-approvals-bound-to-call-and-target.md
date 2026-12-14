# ADR 0003: Bind approvals to the exact call and a hash of the target, used once

**Status:** accepted (week 4); target version changed twice in Phase 3 (December 2026)

## Context

A person approving "scale `api` in `prod-demo`" approves one specific change to one object as it
was when they looked. Approving must not also let through "scale `api` to 0", a call from another
agent, or the same call after someone else changed the Deployment.

## Decision

The gateway never holds a call open. For an `approve` decision it computes a call ID: SHA-256 over
the canonical JSON (RFC 8785) of the tool, arguments, agent, policy version and the target's
version. It stores a pending row in SQLite and answers with an approval URL. The agent retries the
identical call. If an approved, unexpired row matches, one `UPDATE ... RETURNING` uses it up and
the call goes ahead (`gateway/internal/approval/`). Requests expire after 10 minutes.

The target's version is a hash of the object without its status, together with its uid and
generation.

## Alternatives considered

- **Hold the call open until someone decides.** Ties up connections for minutes and breaks MCP
  clients' timeouts.
- **`metadata.resourceVersion` as the target's version.** This was the first version. The ops
  agent's evaluation showed that every status update changes it: a crash-looping Deployment's
  status changed between approval and retry, and an approved fix was refused as stale (fixed in
  `0360450`).
- **Hash without uid and generation.** The next version. A Deployment deleted and re-created with
  the same content hashed the same, so a new request matched an approval already used and was
  refused (fixed in `b1c5b35`).

## Consequences

- An approval cannot be reused, widened, or carried over to a changed object.
- Agents must be written to retry the identical call after an approval. The ops agent does this,
  and asks again once if the target changed in between.
- One approval is enough. Nothing separates approvers from the people who run agents, and an
  approved `pods_exec` runs a command whose effect cannot be dry-run. Both are listed as known
  limits.
