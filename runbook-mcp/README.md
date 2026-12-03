# runbook-mcp

The runbook search for the ops agent (Phase 3). It serves the runbooks in [`../runbooks`](../runbooks)
as two read-only MCP tools:

| Tool | What it returns |
| --- | --- |
| `search_runbooks(query, k=5)` | up to `k` (1-10) matching sections, best first, each with its runbook ID and a snippet |
| `get_runbook(runbook_id)` | one runbook in full; an unknown ID lists the known ones |

Agents never reach it directly: the gateway mirrors its tools beside the Kubernetes tools
(`--runbooks-url`), pins them (`policies/runbook-pins.json`), checks every call against the policy
and audits it. Why it is built this way: [docs/decisions.md](../docs/decisions.md), "Runbook search".

## How it searches
Each runbook becomes a summary chunk plus one chunk per `##` section, stored in Postgres with a
full-text index and a bge-small-en-v1.5 embedding (pgvector, HNSW). A query runs both searches,
merges the two lists with Reciprocal Rank Fusion, and reranks the top 10 with bge-reranker-base.
The index is rebuilt from the runbooks at every start.

## Run it
```bash
make runbooks-local        # image + Postgres; MCP on http://localhost:8009/mcp
make runbook-pins          # after changing the tools: fingerprint them, review the diff, commit
make runbooks-local-down
```
In the cluster: `make up` (or the chart with `runbooks.enabled=true`) runs it with Postgres as a
sidecar on a Unix socket.

## Test and evaluate
```bash
python -m venv .venv && .venv/Scripts/pip install -e ".[test]"   # bin/ on Linux and macOS
make runbooks-test         # unit tests, no Postgres needed
make runbooks-eval         # 4 setups x 40 labelled questions against make runbooks-local's Postgres
```
The evaluation reports section recall@5, MRR, whether the top hit is the right runbook, and
latency. It fails if the served setup (rerank) drops below 0.9 recall@5; CI runs it on every push.

| Setup | Section recall@5 | Section MRR | Runbook@1 |
| --- | --- | --- | --- |
| keyword (Postgres full-text) | 0.82 | 0.59 | 0.85 |
| vector (bge-small, pgvector) | 0.88 | 0.70 | 0.88 |
| hybrid (RRF of both) | 0.90 | 0.66 | 0.90 |
| rerank (hybrid top 10, bge-reranker-base) | **0.93** | **0.74** | **0.97** |

Settings: `RUNBOOK_DSN`, `RUNBOOK_DIR`, `RUNBOOK_EMBED_MODEL`, `RUNBOOK_RERANK_MODEL`,
`RUNBOOK_RERANK_TOP`.
