# Runbooks

Short troubleshooting guides for the faults the ops agent is tested on. The runbook search server
(`runbook-mcp/`) splits them by heading, indexes them, and serves them over MCP as
`search_runbooks` and `get_runbook`.

Each runbook has the same sections: **Symptoms**, **Likely causes**, **Check**, **Fix** and
**Verify**. The first line after the title gives the runbook ID and the symptoms it covers, so a
search for the error text finds it.

| ID | Runbook |
| --- | --- |
| `crashloopbackoff` | A container keeps crashing and restarting |
| `imagepullbackoff` | A container image can't be pulled |
| `oomkilled` | A container is killed for using too much memory |
| `pending-pods` | A pod is never scheduled |
| `probe-failures` | Readiness or liveness probes fail |
| `config-errors` | A pod can't start because of a missing ConfigMap, Secret or key |
| `service-no-endpoints` | A Service sends traffic nowhere |
| `rollout-stuck` | A Deployment rollout doesn't finish |

Written for this project in our own words, based on the Kubernetes documentation
("Debug Pods", "Debug Running Pods", "Debug Services", "Deployments", "Configure Liveness,
Readiness and Startup Probes", "Assign Memory Resources to Containers and Pods"),
© The Kubernetes Authors, licensed under CC BY 4.0 (https://creativecommons.org/licenses/by/4.0/).
These runbooks are distributed under the same licence.
