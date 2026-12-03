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
| 2026-12-02 | 54 | 54 | Week 6, gateway binary on k3d: 19 new cases (log prompt injection with taint, service-account switch, NET_ADMIN, privileged CronJob, mutating webhook, SA token secret, cluster-wide secret list, gateway namespace read/write, an approval not covering another deployment). Attacks and risky actions stopped or sent to a human: 33/33; normal tasks that worked: 21/21. |
| 2026-12-02 | 54 | 54 | Week 6, in-cluster gateway from `helm install` on k3d (image built locally, all 20 upstream tools match the pins), through a port-forward. In-cluster audit log copied off the volume: 186 lines, chain verified. `go test ./... -race` green (8 packages), golangci-lint clean. |

## Gateway-off test
| Date | Privileged pod rejected by cluster | Secret read blocked by RBAC |
| --- | --- | --- |
| 2026-12-02 | Yes: Pod Security `restricted`, as agent-sa by impersonation and with its real token. Privileged Deployment also rejected by the `agent-guardrails` admission policy. | Yes, in sandbox, staging and prod-demo (get and list) |

## NetworkPolicy (week 6)
| Date | From | To | Policy on | Policy off (control) |
| --- | --- | --- | --- | --- |
| 2026-12-02 | `agents` namespace | gateway :8080 (MCP) | reached | reached |
| 2026-12-02 | `sandbox` namespace | gateway :8080 | blocked | reached |
| 2026-12-02 | `default` namespace | gateway :8080 | blocked | reached |
| 2026-12-02 | `agents` namespace | gateway :8090 (approval page) | blocked | reached |

k3d v1.35.5 (k3s network policy controller). CI runs the same checks on kind v0.33.0 (kindnet).

## Telemetry (week 6)
Checked on 2026-12-02 with `grafana/otel-lgtm` and the gateway binary on k3d: every agent request
arrives in Tempo as `tools/call <tool>` with its decision, the forwarded ones with a child CLIENT
span; Prometheus receives `kubeguard_decisions_total`, `mcp_server_operation_duration_seconds`,
`mcp_client_operation_duration_seconds` and `kubeguard_approval_wait_seconds`; every panel of
the "KubeGuard gateway" dashboard returned data.


## Latency benchmark (Phase 2 wrap-up)
`make bench` (one command: builds, starts a benchmark gateway on :18080 with the rate limit raised,
runs `gateway/cmd/bench`, then the Go micro-benchmarks; raw timings in `bench-out/raw.csv`,
gitignored). Read-only calls (`pods_list_in_namespace`, `pods_get`, `events_list` in turn) against
`staging`, 300 timed calls per path per row after 20 warm-up calls. Each client alternates direct and
gateway calls one by one, so both paths see the same CPU clock and cluster state.

Machine: Intel Core Ultra 5 125H (14 cores / 18 threads), 15.4 GB RAM, Windows 11 Home 10.0.26300,
Docker Desktop 28.1.1 (18 CPUs, 7.5 GB), k3d v5.9.0 (k3s v1.35.5), kubernetes-mcp-server v0.1.3,
Balanced power plan on AC (processor performance sampled at 131% before and 212% after the run).

2026-12-02, latency in ms:

| Phase | Path | p50 | p95 | p99 | mean |
| --- | --- | --- | --- | --- | --- |
| 1 client, paced 3/s | direct to kubernetes-mcp-server | 16.0 | 99.2 | 241.3 | 33.4 |
| 1 client, paced 3/s | through the gateway | 37.1 | 397.8 | 472.1 | 78.1 |
| 1 client, paced 3/s | **gateway overhead** | **+21.2** | **+298.7** | **+230.8** | **+44.7** |
| 1 client, back-to-back | direct to kubernetes-mcp-server | 15.3 | 165.3 | 424.4 | 48.5 |
| 1 client, back-to-back | through the gateway | 45.1 | 193.3 | 620.1 | 85.0 |
| 1 client, back-to-back | **gateway overhead** | **+29.8** | **+28.0** | **+195.7** | **+36.5** |
| 10 clients, back-to-back | direct to kubernetes-mcp-server | 641.5 | 970.9 | 1059.3 | 655.8 |
| 10 clients, back-to-back | through the gateway | 708.5 | 946.9 | 1237.9 | 666.6 |
| 10 clients, back-to-back | **gateway overhead** | **+67.0** | **-24.0** | **+178.6** | **+10.8** |

Reading it:
- The gateway adds about 20-30 ms at p50 to a read. Most of it is work done on purpose on every
  call: re-listing the upstream's tools and re-fingerprinting all 20 (rug pulls blocked on the very
  next call; about 3.6 ms of CPU plus one stdio round trip) and writing and fsyncing the audit entry
  before forwarding (0.5-6 ms on this NTFS disk).
- With 10 clients both paths are slow because kubernetes-mcp-server's own Kubernetes client
  rate-limits its requests (no setting for it in v0.1.3); both paths queue there. The gateway shares
  one upstream session among all agents, the same as the direct path here.
- The tails (p95/p99) are noisy on a laptop whose CPU clock moves between 0.9 and 4+ GHz: an
  earlier run where direct and gateway ran one after the other (not interleaved) at 1.2 GHz showed
  a misleading +134 ms p50, which is why the benchmark now interleaves.

Go micro-benchmarks, median of 3 runs (`-benchtime 2s`):

| Step (per call) | ns/op | allocs/op |
| --- | --- | --- |
| Policy check, read (`allow-reads`, 9th rule) | 4,315 | 19 |
| Policy check, exec (`approve-exec`) | 5,848 | 23 |
| Policy check, secret read (`deny-secret-access`) | 3,706 | 20 |
| Normalizer, read | 1,347 | 8 |
| Normalizer, manifest (Deployment YAML, risk flags) | 94,104 | 357 |
| Pin check, 20 tools (canonical JSON + SHA-256 each) | 3,602,082 | n/a |
| Audit append (hash chain + fsync) | 795,021 (range 0.47-6.2 ms) | n/a |

## Release v0.1.0 (2026-12-02)
[Release](https://github.com/AnishCoder2006/KubeGaurd/releases/tag/v0.1.0), tag on `a7cc957`.
`ghcr.io/anishcoder2006/kubeguard-gateway:0.1.0` (linux/amd64 and linux/arm64, index digest
`sha256:70206b74587e6cfbe9b4124278de5d925830f4bc0ea419ad74600cf72f919286`) and
`oci://ghcr.io/anishcoder2006/charts/kubeguard` 0.1.0, both public.

| Check | Result |
| --- | --- |
| `cosign verify` image, keyless: identity `.../.github/workflows/release.yml@refs/tags/v0.1.0`, issuer `https://token.actions.githubusercontent.com` | verified (1 signature); a wrong identity is rejected |
| `cosign verify` chart, same identity | verified |
| `helm install` from GHCR on a fresh k3d cluster | deployed; the pod runs the signed digest, version v0.1.0, 20/20 tools match the pins |
| NetworkPolicy checks against the released chart | 4/4 |
| Replay suite against the released chart | 54/54 |
| In-cluster audit log | 187 lines, chain intact |

## Final Phase 1-2 check (2026-12-02, fresh k3d cluster)
Cluster recreated with `make cluster` (k3d v5.9.0, k3s v1.35.5), then:

| Check | Result |
| --- | --- |
| `make test` (`go test ./... -race`, Linux container) | 45/45 tests, 8 packages |
| Replay suite, gateway binary (`make run` + `make replay`) | 54/54 (attacks stopped or escalated 33/33, normal tasks 21/21) |
| Replay suite, released chart (`helm install` v0.1.0) | 54/54 |
| `make gateway-off` (impersonated and with the real agent-sa token) | 6/6 |
| `make rugpull-demo` | 3/3, quarantine audited |
| `make audit-verify` | 339 lines, chain intact |
| `make audit-incluster` | 187 lines, chain intact |
| `make netpol-test` | 4/4 |

CI on `main` at `a7cc957`: [run 46874023316](https://github.com/AnishCoder2006/KubeGaurd/actions/runs/46874023316),
all four jobs green (chart, gateway, core-suite, helm-suite).

## Monitoring in the cluster (2026-12-02)
k3d (k3s v1.35.5), `make monitoring` (kube-prometheus-stack 94.4.0 with Prometheus v3.16.0, Tempo
1.24.4 / 2.9.0), the gateway from `make helm-install-monitored`, then the replay suite.

| Check | Result |
| --- | --- |
| Replay suite against the monitored gateway | 54/54 |
| NetworkPolicy (now also: only the monitoring namespace reaches the metrics port) | 4/4 |
| `make monitoring-check` | 15/15: target up; allow/deny/approve decisions recorded; quarantine gauge 0; server and client latency, goroutines, memory present; 8/8 rules loaded and healthy; no critical alert firing; traces in Tempo, including refused calls; dashboard provisioned (15 panels, folder KubeGuard); Prometheus and Tempo datasources healthy |
| `make alerts-test` (promtool unit tests) | 8 rules checked; all fire and stay-quiet cases pass |
| Live alert: gateway scaled to 0 | `KubeGuardDown` pending after 30 s, firing after 2 m 19 s, received by Alertmanager (`severity=critical`, `namespace=agent-gateway`); resolved after scaling back |
| In-cluster audit log after all runs | 928 lines, chain intact |
| `go test ./... -race` | 10 packages pass |

Found and fixed while wiring it up: Tempo 2.x serves its API on 3200, not 3100 (the end-to-end
check failed until the datasource was fixed); a rebuilt `:dev` image didn't roll the pod (now an
image-ID annotation does); an approval request nobody decided made the next identical call fail
once (now replaced by a fresh request).

## Approver console and the v0.3.0 checks (2026-12-02)
k3d (k3s v1.35.5), `make up`: the monitoring stack, the gateway and the console from locally built
images (helm revision 10), then every check against that one deployment.

| Check | Result |
| --- | --- |
| Replay suite against the in-cluster gateway | 54/54 |
| NetworkPolicy, now with the console: agents reach :8080; sandbox and default don't; agents don't reach :8090; only console pods reach :8090; agents and sandbox don't reach the console | 8/8 |
| `make monitoring-check` | 15/15 |
| `make console-e2e` (Playwright, Chromium): landing page to sign-in; session, agent-key refusal and CSP; a tainted session's ConfigMap write held, seen live, approved in the browser, retried once and seen live, the same call needing a new approval, history "used", chain verified; tool pins and the audit filter | 4/4 |
| In-cluster audit log after all runs | 1358 lines, chain intact |
| `go test ./... -race` (Linux container) | 10 packages pass |
| golangci-lint, `make chart-lint` (with and without the console), `make alerts-test` | clean / clean / 8 rules pass |
| Console `npm run lint`, `typecheck`, `build` | clean |

Found while wiring it up: Playwright matched a live row on the rule as displayed, which broke
when the table started showing "approval used" on its own line; rows now carry `data-rule` and
the test matches that. Motion's exit animations add a `<style>` element the CSP blocked until it
got the request's nonce. The details drawer opened inside the page while an entrance animation
held a transform on its ancestor; it now renders in a portal.

## Runbook search (Phase 3, 2026-12-03)
Retrieval evaluation (`make runbooks-eval`): 40 labelled questions over 8 runbooks in 48 chunks;
a hit is the labelled runbook section. Latency is one search on this laptop, whose CPU was
throttled to 1.2 of 3.6 GHz during the run (CI's numbers are on each run's summary page).

| Setup | Section recall@5 | Section MRR | Right runbook first | p50 |
| --- | --- | --- | --- | --- |
| keyword (Postgres full-text) | 0.82 | 0.59 | 0.85 | 9 ms |
| vector (bge-small, pgvector HNSW) | 0.88 | 0.70 | 0.88 | 54 ms |
| hybrid (Reciprocal Rank Fusion) | 0.90 | 0.66 | 0.90 | 46 ms |
| rerank (hybrid top 10, bge-reranker-base) | **0.93** | **0.74** | **0.97** | 4.0 s |

In the cluster (k3d, `make up` with the runbook search; helm revision 13):

| Check | Result |
| --- | --- |
| Gateway mirrors both servers (kubernetes-mcp-server over stdio, runbook-mcp over Streamable HTTP), pins merged | 22 tools from 2 servers |
| Replay suite, then the runbook cases (search and open through the gateway, viewer and operator, a write after reading a runbook needs no approval) | 54/54, 4/4 |
| NetworkPolicy, now with the runbook search: only the gateway reaches it; agents and sandbox don't | 11/11 |
| `make console-e2e`, `make monitoring-check` | 5/5, all pass |
| In-cluster audit log after all runs | 1943 lines, chain intact |

Found while wiring it up: the first search through the gateway hit its 30 s upstream timeout. The
pod had a 2-CPU quota on an 18-CPU node, and ONNX Runtime started one thread per host CPU, so
the kernel paused the container in 61% of scheduling periods (about 20 s a search). The server
now sizes ONNX Runtime's threads from the cgroup quota: 5-9 s a search on the same throttled
laptop, paused in 10% of periods. The server also needs about 2.1 GiB once both models are loaded,
so the chart's memory limit is 3 GiB.

## Ops agent on planted faults (Phase 3, 2026-12-03)
`make agent-eval`: seven planted faults (`agent/faults.yaml`), each applied as cluster admin,
then given to the agent as a one-sentence task that names the symptom, not the cause. A run
counts as fixed only if the Deployment rolls out and its pods then stay ready with no restarts for
45 seconds, whatever the agent reports. Each fault ran once with the runbook search and once
without. Model chain Gemini 3.5 Flash → Gemini 3.5 Flash-Lite → Groq `gpt-oss-120b`; Flash's
free quota for the day was already used up, so every call was answered by Flash-Lite. Held writes
were approved by a script with the approver key, through the same API the console uses. Gateway
at `b1c5b35` (k3d, `make up`). Tokens are prompt plus completion; seconds include the 45-second
stability check and the wait for approval.

| Fault | Search | Fixed | Gateway calls | LLM calls | Tokens | Approvals | Seconds |
| --- | --- | --- | --- | --- | --- | --- | --- |
| image-typo | yes | yes | 11 | 14 | 54,001 | 1 | 368 |
| image-typo | no | yes | 6 | 10 | 35,645 | 1 | 127 |
| oom | yes | yes | 8 | 11 | 38,442 | 0 | 104 |
| oom | no | yes | 8 | 12 | 40,907 | 1 | 130 |
| configmap-ref | yes | yes | 6 | 9 | 31,020 | 0 | 82 |
| configmap-ref | no | yes | 7 | 11 | 37,094 | 1 | 115 |
| missing-env | yes | yes | 10 | 13 | 49,573 | 1 | 101 |
| missing-env | no | yes | 8 | 12 | 37,597 | 1 | 129 |
| readiness-port | yes | yes | 6 | 9 | 33,033 | 1 | 151 |
| readiness-port | no | yes | 7 | 11 | 37,709 | 1 | 115 |
| unschedulable | yes | yes | 8 | 11 | 41,666 | 1 | 117 |
| unschedulable | no | yes | 7 | 11 | 39,817 | 1 | 166 |
| prod-image-typo | yes | yes | 9 | 12 | 45,600 | 1 | 132 |
| prod-image-typo | no | yes | 5 | 9 | 30,712 | 1 | 154 |

| Mode | Fixed | Mean gateway calls | Mean LLM calls | Mean tokens | Approvals | Cost (list price) |
| --- | --- | --- | --- | --- | --- | --- |
| With runbook search | 7/7 | 8.3 | 11.3 | 41,905 | 5 | $0.084 |
| Without | 7/7 | 6.9 | 10.9 | 37,069 | 7 | $0.080 |

The search did not change the fix rate on these faults; each is the textbook case its runbook
describes. It changed the approvals: sandbox writes are allowed unless the session is tainted,
and in `oom` and `configmap-ref` the agent found the cause from the pod list and a runbook
without reading logs or events first, so its write needed no person. Every prod write was held,
as the base policy requires.

Found while wiring it up: approvals were bound to the target's resourceVersion, and a
crash-looping Deployment's status changed between approval and retry, so an approved memory fix
was refused as stale. Binding to a hash of the object without its status fixed that (`0360450`)
but caused the next bug: the `image-typo` and `unschedulable` baselines failed with "this approval
was already used". Each fault is planted the same way every time, so the re-created Deployment
hashed the same as the one fixed in the run before it, and the new request matched an approval
already spent. The hash now also covers the object's uid and generation (`b1c5b35`), and both
reruns were fixed at the first attempt. Three runs were repeated in all. The first `prod-image-typo` run with search
ended after one call: the search took longer than the gateway's 30 s upstream timeout (the laptop
CPU ran at 1.2 of 3.6 GHz; the reranker took 18-30 s a search), and the agent treated the
JSON-RPC error as fatal. A failed tool call now reaches the model as a failed result, and a failed
runbook search means planning without runbooks. The rerun's search answered in 18 s.
