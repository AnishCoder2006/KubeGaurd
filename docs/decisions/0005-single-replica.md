# ADR 0005: Run the gateway as one replica with a local hash-chained audit log

**Status:** accepted (week 6, December 2026)

## Context

Every decision must be recorded in a way that shows if entries were later changed or removed. The
gateway also keeps approval requests and trusted fingerprints. Both need a single, consistent
writer.

## Decision

The audit log is one append-only file, `audit.jsonl`. Each entry holds the hash of the previous
entry, and each is synced to disk before the call it records is forwarded
(`gateway/internal/audit/`). Approvals live in SQLite. In the cluster, the Helm chart runs one
replica with the `Recreate` rollout strategy and keeps both files on a ReadWriteOnce volume marked
`helm.sh/resource-policy: keep`, so uninstalling the chart does not delete the audit log.

## Alternatives considered

- **Several replicas behind a Service, or a HorizontalPodAutoscaler.** Two writers would fork the
  hash chain and split the approvals. This needs a shared store first.
- **A shared database for the audit log and approvals (for example Postgres).** The way to scale
  out later. It was more than this project needed at its current size.

## Consequences

- The chain is simple to verify: `make audit-verify` and `make audit-incluster` walk it and report
  the first broken link.
- There is no high availability. While the gateway pod restarts, agents cannot reach the cluster.
  That fails closed, but it is downtime.
- Syncing each entry to disk adds 0.5 to 6 ms per call on the test laptop's disk.
