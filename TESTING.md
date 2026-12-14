# Testing

## One command

From a fresh clone:

```bash
make test                  # or: bash scripts/test-all.sh
SKIP_CONSOLE=1 make test   # without the console, the slowest part
```

**You need:** Go 1.26 or newer, Python 3.12 or newer, Node.js 20.9 or newer with npm, and bash
(Git Bash on Windows). No Kubernetes cluster, no Docker, and no API keys.

**What it runs:**

| Component | Steps | Tests |
|---|---|---|
| Gateway (Go) | `go vet`, `go build`, `go test` | 11 packages, with the race detector when a C compiler is available |
| Ops agent (Python) | `pytest` | 19 tests, against a fake gateway and a scripted model |
| Runbook search (Python) | `pytest` | 10 tests, with no database and no model download |
| Console (Next.js) | `npm ci`, `eslint`, `tsc`, `next build` | Lint, types and a production build |

The Python packages are installed into `.venv/` in the repository (ignored by git). The script
unsets every model and gateway key before it runs, so a pass shows that the unit tests need none.

**Race detector.** Go's `-race` needs cgo and a C compiler. Without one, the script runs the same
tests without `-race` and says so. `make test-race-docker` runs them with `-race` in a Linux
container, and CI always runs them with `-race`. `make test-go` runs only the Go tests, with `-race`.

## Suites that need more than a fresh clone

These are integration tests. They are not part of `make test`, because they need a cluster, Docker
or keys. CI runs those marked "CI" on every push and pull request.

| Suite | Command | Needs | CI |
|---|---|---|---|
| Replay: 54 scripted calls against a real gateway | `make replay`, `make replay-incluster` | A cluster (`make cluster`), and `KUBEGUARD_AGENT_KEY`, `KUBEGUARD_VIEWER_KEY`, `KUBEGUARD_APPROVER_KEY`: raw keys whose hashes are in `policies/agents.yaml` | Yes |
| Gateway off | `make gateway-off` | A cluster | Yes |
| Rug pull | `make rugpull-demo` | A cluster | Yes |
| Audit chain | `make audit-verify`, `make audit-incluster` | An audit log from a run | Yes |
| NetworkPolicy | `make netpol-test` | A cluster with the chart installed | Yes |
| Chart lint, alert rules | `make chart-lint`, `make alerts-test` | Helm; Docker for `promtool` | Yes |
| Monitoring | `make monitoring-check` | `make up` | Yes |
| Console end to end | `make console-e2e` | `make up`, Playwright's Chromium, the approver key | Yes |
| Runbook retrieval evaluation | `make runbooks-eval` | Postgres with pgvector (`make runbooks-local`); downloads the two models | Yes |
| Ops agent on planted faults | `make agent-eval` | `make up`, `KUBEGUARD_OPS_AGENT_KEY`, `KUBEGUARD_APPROVER_KEY`, and a model key: `GEMINI_API_KEY` (default) or `GROQ_API_KEY` | No: it calls a paid model |
| Latency benchmark | `make bench` | A cluster | No |

To make keys for a local cluster, run `cd gateway && go run ./cmd/keygen`, put each hash in
`policies/agents.yaml` and each key in `.env`. In CI the three replay keys come from the
repository secrets `CI_AGENT_KEY`, `CI_VIEWER_KEY` and `CI_APPROVER_KEY`. Without them, the CI jobs
that need them stop at their first step with a clear error.
