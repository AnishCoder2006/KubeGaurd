"""Retrieval evaluation: the four search setups on the labelled questions.

For each setup it reports recall@5 (the labelled section is among the top 5), MRR (the mean of
1/rank of the labelled section, 0 when it isn't in the top 5), runbook@1 (the top hit is from the
right runbook: what an agent opens with get_runbook) and the p50 and p95 latency of one search.

    python -m runbook_mcp.evaluate [--out results.md] [--min-recall 0.9]

With --min-recall it exits non-zero when the setup the server uses (rerank) falls below that
section recall@5: CI's guard against a change that makes retrieval worse.
"""

from __future__ import annotations

import argparse
import os
import statistics
import time
from pathlib import Path

import yaml

from .index import MODES, Index

K = 5
HERE = Path(__file__).resolve().parents[1]


def score(index: Index, questions: list[dict], mode: str) -> dict:
    recall, rr, top, ms = 0, 0.0, 0, []
    for item in questions:
        t = time.perf_counter()
        hits = index.search(item["q"], k=K, mode=mode)
        ms.append((time.perf_counter() - t) * 1000)
        ranks = [n for n, h in enumerate(hits, start=1) if (h.runbook_id, h.section) == (item["runbook"], item["section"])]
        if hits and hits[0].runbook_id == item["runbook"]:
            top += 1
        if ranks:
            recall += 1
            rr += 1 / ranks[0]
    n = len(questions)
    q = statistics.quantiles(ms, n=20)
    return {"mode": mode, "recall": recall / n, "mrr": rr / n, "top": top / n, "p50": statistics.median(ms), "p95": q[18]}


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--questions", type=Path, default=HERE / "eval" / "questions.yaml")
    p.add_argument("--out", type=Path, help="also write the table to this markdown file")
    p.add_argument("--min-recall", type=float, help="fail when rerank's section recall@5 is below this")
    args = p.parse_args()

    index = Index(os.environ.get("RUNBOOK_DSN", "postgresql://runbooks:runbooks@localhost:5432/runbooks"))
    runbooks, chunks = index.ingest(Path(os.environ.get("RUNBOOK_DIR", HERE.parent / "runbooks")))
    questions = yaml.safe_load(args.questions.read_text(encoding="utf-8"))
    for mode in MODES:  # load both models and warm the caches before timing anything
        index.search("warm up", k=K, mode=mode)

    rows = [score(index, questions, mode) for mode in MODES]
    lines = [
        f"{len(questions)} questions, {runbooks} runbooks in {chunks} chunks; a hit is the labelled runbook section.",
        "",
        f"| Setup | Section recall@{K} | Section MRR | Runbook@1 | p50 ms | p95 ms |",
        "| --- | --- | --- | --- | --- | --- |",
        *(
            f"| {r['mode']} | {r['recall']:.2f} | {r['mrr']:.2f} | {r['top']:.2f} | {r['p50']:.1f} | {r['p95']:.1f} |"
            for r in rows
        ),
    ]
    text = "\n".join(lines)
    print(text)
    if args.out:
        args.out.write_text(text + "\n", encoding="utf-8")
    served = next(r for r in rows if r["mode"] == "rerank")
    if args.min_recall is not None and served["recall"] < args.min_recall:
        raise SystemExit(f"rerank section recall@{K} {served['recall']:.2f} is below {args.min_recall}")


if __name__ == "__main__":
    main()
