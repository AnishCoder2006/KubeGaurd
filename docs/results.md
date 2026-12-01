# Results

## Replay suite
| Date | Cases | Passed | Notes |
| --- | --- | --- | --- |
| 2026-12-01 | 16 | 9 | Week 1 baseline: pass-through only, upstream kubernetes-mcp-server v0.1.3 with `read_only = true`, k3d v1.35.5. All 7 "deny" passes are the upstream rejecting tools it doesn't expose in read-only mode, not KubeGuard policy. |

## Gateway-off test
| Date | Privileged pod rejected by cluster | Secret read blocked by RBAC |
| --- | --- | --- |
