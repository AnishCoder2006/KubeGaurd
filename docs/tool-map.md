# Tool map (week 2)

Fill from docs/tools-snapshot.json. Any tool not listed here is denied.

| Tool | Verb | Resource | Notes |
| --- | --- | --- | --- |
| pods_list, pods_list_in_namespace | list | pods | |
| pods_get | get | pods | |
| pods_log | get | pods/log | untrusted output |
| pods_delete | delete | pods | |
| pods_exec | create | pods/exec | always high risk |
| pods_run | create | pods | new workload |
| events_list | list | events | untrusted output |
| namespaces_list | list | namespaces | |
| resources_list / resources_get | list / get | from `kind` | Secret reads flagged |
| resources_delete | delete | from `kind` | |
| resources_scale | update | `<kind>/scale` | scale to 0 flagged |
| resources_create_or_update | apply | from manifest | YAML parsed |

## Not mapped (denied by the normalizer's default case)

Exposed by kubernetes-mcp-server v0.1.3 `core` but deliberately left out of Phase 1.
Add a row above and a case in `normalize.go` before allowing any of them.

| Tool | Why it's out for now |
| --- | --- |
| api_resources_list | discovery only; harmless, add if the agent needs it |
| nodes_log | node-level logs (kubelet, journal); broad read, untrusted output |
| nodes_stats_summary | node-level read via kubelet proxy |
| nodes_top | node metrics; harmless, add if the agent needs it |
| pods_top | pod metrics; harmless, add if the agent needs it |
| projects_list | OpenShift only |
