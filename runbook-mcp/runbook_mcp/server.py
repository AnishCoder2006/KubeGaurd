"""The runbook search, served over MCP.

Two read-only tools: search_runbooks returns short snippets with their runbook IDs, and
get_runbook returns one runbook in full. The runbooks are our own content, so the gateway can
mark these tools trusted (pod logs stay untrusted).

    python -m runbook_mcp.server              stdio (an MCP client starts it)
    python -m runbook_mcp.server --http 8000  Streamable HTTP on /mcp (in the cluster)

Settings: RUNBOOK_DSN (Postgres with pgvector), RUNBOOK_DIR (the runbooks, loaded into the
index at start), RUNBOOK_EMBED_MODEL and RUNBOOK_RERANK_MODEL (fastembed model names).
"""

from __future__ import annotations

import argparse
import logging
import os
from pathlib import Path

from mcp.server.mcpserver import MCPServer
from mcp.types import ToolAnnotations

from .index import Index

SNIPPET_CHARS = 600
log = logging.getLogger("runbook-mcp")


def build(index: Index) -> MCPServer:
    server = MCPServer(
        name="runbook-mcp",
        version="0.1.0",
        instructions="Search the team's Kubernetes runbooks before acting: search_runbooks with the symptom or "
        "error text, then get_runbook for the steps.",
    )
    read_only = ToolAnnotations(read_only_hint=True, idempotent_hint=True, open_world_hint=False)

    def tool(fn):
        # The docstring on one line is the description the agent reads (and the gateway pins).
        # Plain text results: a structured copy would only double what goes through the gateway.
        return server.tool(description=" ".join(fn.__doc__.split()), annotations=read_only, structured_output=False)(fn)

    @tool
    def search_runbooks(query: str, k: int = 5) -> str:
        """Search the Kubernetes runbooks for a symptom, error message or question (for example
        "pod restarts with exit code 137"). Returns up to k matching sections (1-10, default 5),
        best first, each with its runbook ID for get_runbook."""
        k = min(max(k, 1), 10)
        hits = index.search(query, k=k)
        if not hits:
            return "No runbook matches that query."
        out = []
        for n, h in enumerate(hits, start=1):
            snippet = h.text if len(h.text) <= SNIPPET_CHARS else h.text[:SNIPPET_CHARS].rsplit(" ", 1)[0] + " ..."
            out.append(f"{n}. runbook {h.runbook_id}, section {h.section!r} (score {h.score:.2f})\n{snippet}")
        return "\n\n".join(out)

    @tool
    def get_runbook(runbook_id: str) -> str:
        """The full text of one runbook, by the ID search_runbooks returned (for example
        "crashloopbackoff")."""
        found = index.runbook(runbook_id.strip())
        if not found:
            return f"No runbook with ID {runbook_id!r}. Known IDs: {', '.join(index.runbook_ids())}."
        return found[1]

    return server


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--http", type=int, metavar="PORT", help="serve Streamable HTTP on this port instead of stdio")
    p.add_argument("--host", default="0.0.0.0", help="address for --http (default 0.0.0.0)")
    args = p.parse_args()
    logging.basicConfig(level=logging.INFO, format="%(asctime)s %(levelname)s %(name)s %(message)s")

    index = Index(os.environ.get("RUNBOOK_DSN", "postgresql://runbooks:runbooks@localhost:5432/runbooks"))
    directory = Path(os.environ.get("RUNBOOK_DIR", Path(__file__).resolve().parents[2] / "runbooks"))
    runbooks, chunks = index.ingest(directory)
    log.info("indexed %d runbooks as %d chunks from %s", runbooks, chunks, directory)
    index.reranker  # noqa: B018 - load the reranker before the first request, not during it

    server = build(index)
    if args.http:
        server.run("streamable-http", host=args.host, port=args.http, stateless_http=True)
    else:
        server.run()


if __name__ == "__main__":
    main()
