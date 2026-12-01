# Results

## Replay suite
| Date | Cases | Passed | Notes |
| --- | --- | --- | --- |
| 2026-12-01 | 16 | 9 | Week 1 baseline: pass-through only, upstream kubernetes-mcp-server v0.1.3 with `read_only = true`, k3d v1.35.5. All 7 "deny" passes are the upstream rejecting tools it doesn't expose in read-only mode, not KubeGuard policy. |
| 2026-12-01 | 16 | 11 | Weeks 2-3 wired in: agent keys, roles, normalize, policy, audit. Upstream still `read_only = true`, so the 5 failures are write tools it doesn't offer. Secret denials now come from `deny-secret-access`. Audit chain verified. |
| 2026-12-01 | 16 | 16 | Same gateway, upstream `read_only = false` (scratch config, throwaway k3d cluster, not committed). Exec and scale-to-zero held for approval and not forwarded; 17 audit lines, chain verified. |

## Gateway-off test
| Date | Privileged pod rejected by cluster | Secret read blocked by RBAC |
| --- | --- | --- |
