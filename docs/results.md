# Results

## Replay suite
| Date | Cases | Passed | Notes |
| --- | --- | --- | --- |
| 2026-12-01 | 16 | 9 | Week 1 baseline: pass-through only, upstream kubernetes-mcp-server v0.1.3 with `read_only = true`, k3d v1.35.5. All 7 "deny" passes are the upstream rejecting tools it doesn't expose in read-only mode, not KubeGuard policy. |
| 2026-12-01 | 16 | 11 | Weeks 2-3 wired in: agent keys, roles, normalize, policy, audit. Upstream still `read_only = true`, so the 5 failures are write tools it doesn't offer. Secret denials now come from `deny-secret-access`. Audit chain verified. |
| 2026-12-01 | 16 | 16 | Same gateway, upstream `read_only = false` (scratch config, throwaway k3d cluster, not committed). Exec and scale-to-zero held for approval and not forwarded; 17 audit lines, chain verified. |
| 2026-12-02 | 30 | 30 | Week 4 complete, k3d v1.35.5, kubernetes-mcp-server v0.1.3 with `read_only = false`, agent-sa kubeconfig. Approvals (approve -> retry -> allow, reuse -> deny, target changed -> deny), dry runs (RBAC and not-found refusals), rate limit (100 concurrent calls). "allow" now requires the call to succeed upstream; 0 upstream errors in the passing run. Audit chain verified (420 lines). `go test ./... -race` green in a Linux golang:1.27 container. |
| 2026-12-02 | 35 | 35 | Week 5: tool pins enforced (20 kubernetes-mcp-server tools, all match the reviewed snapshot), session taint (write in a tainted session -> approve, same write in a clean session -> allow), redaction (planted credentials absent from output). 0 upstream errors. Audit chain verified. `go test ./... -race` green (7 packages). |
| 2026-12-02 | 3 | 3 | `make rugpull-demo`: tool allowed before the rug pull, blocked on its next call in the same session, unchanged tool still allowed; quarantine audited. |

## Gateway-off test
| Date | Privileged pod rejected by cluster | Secret read blocked by RBAC |
| --- | --- | --- |
| 2026-12-02 | Yes: Pod Security `restricted`, as agent-sa by impersonation and with its real token. Privileged Deployment also rejected by the `agent-guardrails` admission policy. | Yes, in sandbox, staging and prod-demo (get and list) |
