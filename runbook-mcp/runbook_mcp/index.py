"""The runbook index in Postgres, and the four ways to search it.

Each chunk is stored with its text, a full-text index (tsvector) and its embedding (pgvector).
A search runs one of four setups, so the evaluation can compare them:

  keyword  Postgres full-text search: the query's words ORed, ranked by ts_rank_cd
  vector   cosine distance between the query's and the chunks' bge-small embeddings (HNSW)
  hybrid   both lists merged with Reciprocal Rank Fusion
  rerank   the hybrid top 10 scored again by the bge cross-encoder (the default)
"""

from __future__ import annotations

import math
import os
import threading
from dataclasses import dataclass
from functools import cached_property
from pathlib import Path

import numpy as np
import psycopg
from pgvector.psycopg import register_vector

from .chunks import Chunk, Runbook, chunk, load

EMBED_MODEL = os.environ.get("RUNBOOK_EMBED_MODEL", "BAAI/bge-small-en-v1.5")
RERANK_MODEL = os.environ.get("RUNBOOK_RERANK_MODEL", "BAAI/bge-reranker-base")
DIM = 384
# bge v1.5 retrieves better when a short query carries this instruction (passages go in as they are).
QUERY_PREFIX = "Represent this sentence for searching relevant passages: "
CANDIDATES = 20  # how many each method contributes before fusion
# The reranker reads only the fused top RERANK_TOP, each cut to RERANK_TOKENS: a 278M-parameter
# cross-encoder on a laptop CPU costs about 0.35 s per 145-token pair, and fusion already puts
# the right section in its top 10 (see the evaluation).
RERANK_TOP = int(os.environ.get("RUNBOOK_RERANK_TOP", "10"))
RERANK_TOKENS = 256
RRF_K = 60


def cpu_threads() -> int | None:
    """ONNX Runtime threads: the container's CPU quota when it has one (cgroup v2), else its default
    of one per CPU. Under a quota, one thread per host CPU gets paused by the kernel most of the
    time: a search took 20 s in a 2-CPU pod on an 18-CPU node."""
    try:
        quota, period = Path("/sys/fs/cgroup/cpu.max").read_text().split()
        return None if quota == "max" else max(1, math.ceil(int(quota) / int(period)))
    except (OSError, ValueError):
        return None


THREADS = cpu_threads()
MODES = ("keyword", "vector", "hybrid", "rerank")

SCHEMA = f"""
CREATE EXTENSION IF NOT EXISTS vector;
CREATE TABLE IF NOT EXISTS runbooks (
    id    text PRIMARY KEY,
    title text NOT NULL,
    body  text NOT NULL
);
CREATE TABLE IF NOT EXISTS chunks (
    id         bigserial PRIMARY KEY,
    runbook_id text NOT NULL REFERENCES runbooks (id) ON DELETE CASCADE,
    section    text NOT NULL,
    header     text NOT NULL,
    body       text NOT NULL,
    tsv        tsvector GENERATED ALWAYS AS (to_tsvector('english', header || ' ' || body)) STORED,
    embedding  vector({DIM}) NOT NULL
);
CREATE INDEX IF NOT EXISTS chunks_tsv ON chunks USING gin (tsv);
CREATE INDEX IF NOT EXISTS chunks_embedding ON chunks USING hnsw (embedding vector_cosine_ops);
"""

# The query's words as an OR query: a question rarely contains every word of the right chunk.
KEYWORD_SQL = """
WITH q AS (
    SELECT to_tsquery('english', string_agg(quote_literal(lexeme), ' | ')) AS query
    FROM unnest(tsvector_to_array(to_tsvector('english', %(q)s))) AS lexeme
)
SELECT c.id, ts_rank_cd(c.tsv, q.query) AS score
FROM chunks c, q
WHERE q.query IS NOT NULL AND c.tsv @@ q.query
ORDER BY score DESC, c.id
LIMIT %(n)s
"""

VECTOR_SQL = """
SELECT id, 1 - (embedding <=> %(v)s) AS score
FROM chunks
ORDER BY embedding <=> %(v)s, id
LIMIT %(n)s
"""


@dataclass(frozen=True)
class Hit:
    chunk_id: int
    runbook_id: str
    section: str
    score: float
    text: str  # header and body


def rrf(*ranked: list[int], k: int = RRF_K) -> list[tuple[int, float]]:
    """Reciprocal Rank Fusion: each list adds 1 / (k + rank) to an item's score; best first."""
    scores: dict[int, float] = {}
    for ids in ranked:
        for rank, i in enumerate(ids, start=1):
            scores[i] = scores.get(i, 0.0) + 1.0 / (k + rank)
    return sorted(scores.items(), key=lambda kv: (-kv[1], kv[0]))


class Index:
    def __init__(self, dsn: str):
        self._conn = psycopg.connect(dsn, autocommit=True)
        self._conn.execute(SCHEMA)
        register_vector(self._conn)
        self._lock = threading.Lock()  # one connection, used by one search at a time

    # The models load on first use (bge-small is small; the reranker is about 1 GB).
    @cached_property
    def embedder(self):
        from fastembed import TextEmbedding

        return TextEmbedding(EMBED_MODEL, threads=THREADS)

    @cached_property
    def reranker(self):
        from fastembed.rerank.cross_encoder import TextCrossEncoder

        model = TextCrossEncoder(RERANK_MODEL, threads=THREADS)
        model.model.tokenizer.enable_truncation(max_length=RERANK_TOKENS)
        return model

    def ingest(self, directory: Path) -> tuple[int, int]:
        """Replaces the index with the runbooks in directory, in one transaction (a search never
        sees half an index). Returns (runbooks, chunks)."""
        runbooks: list[Runbook] = load(directory)
        chunks: list[Chunk] = [c for rb in runbooks for c in chunk(rb)]
        vectors = list(self.embedder.passage_embed([c.text for c in chunks]))
        with self._lock, self._conn.transaction():
            self._conn.execute("DELETE FROM runbooks")
            with self._conn.cursor() as cur:
                cur.executemany(
                    "INSERT INTO runbooks (id, title, body) VALUES (%s, %s, %s)",
                    [(rb.id, rb.title, rb.text) for rb in runbooks],
                )
                cur.executemany(
                    "INSERT INTO chunks (runbook_id, section, header, body, embedding) VALUES (%s, %s, %s, %s, %s)",
                    [(c.runbook_id, c.section, c.header, c.body, v) for c, v in zip(chunks, vectors)],
                )
        return len(runbooks), len(chunks)

    def _query_vector(self, query: str) -> np.ndarray:
        return next(iter(self.embedder.query_embed(QUERY_PREFIX + query)))

    def _ranked(self, sql: str, **params) -> list[tuple[int, float]]:
        with self._lock:
            return [(row[0], float(row[1])) for row in self._conn.execute(sql, params).fetchall()]

    def _hits(self, scored: list[tuple[int, float]]) -> list[Hit]:
        if not scored:
            return []
        with self._lock:
            rows = self._conn.execute(
                "SELECT id, runbook_id, section, header, body FROM chunks WHERE id = ANY(%s)",
                ([i for i, _ in scored],),
            ).fetchall()
        by_id = {r[0]: r for r in rows}
        return [
            Hit(chunk_id=i, runbook_id=by_id[i][1], section=by_id[i][2], score=s, text=f"{by_id[i][3]}\n\n{by_id[i][4]}")
            for i, s in scored
            if i in by_id
        ]

    def search(self, query: str, k: int = 5, mode: str = "rerank") -> list[Hit]:
        """The k best chunks for query, using one of MODES."""
        if mode not in MODES:
            raise ValueError(f"mode must be one of {MODES}")
        query = query.strip()
        if not query:
            return []
        n = max(k, CANDIDATES)
        keyword = self._ranked(KEYWORD_SQL, q=query, n=n) if mode != "vector" else []
        vector = self._ranked(VECTOR_SQL, v=self._query_vector(query), n=n) if mode != "keyword" else []
        if mode == "keyword":
            return self._hits(keyword[:k])
        if mode == "vector":
            return self._hits(vector[:k])
        fused = rrf([i for i, _ in keyword], [i for i, _ in vector])[:CANDIDATES]
        if mode == "hybrid":
            return self._hits(fused[:k])
        candidates = self._hits(fused[:RERANK_TOP])
        scores = list(self.reranker.rerank(query, [h.text for h in candidates]))
        best = sorted(zip(candidates, scores), key=lambda hs: -hs[1])[:k]
        return [Hit(h.chunk_id, h.runbook_id, h.section, float(s), h.text) for h, s in best]

    def runbook(self, runbook_id: str) -> tuple[str, str] | None:
        """(title, full text) of one runbook, or None."""
        with self._lock:
            row = self._conn.execute("SELECT title, body FROM runbooks WHERE id = %s", (runbook_id,)).fetchone()
        return (row[0], row[1]) if row else None

    def runbook_ids(self) -> list[str]:
        with self._lock:
            return [r[0] for r in self._conn.execute("SELECT id FROM runbooks ORDER BY id").fetchall()]
