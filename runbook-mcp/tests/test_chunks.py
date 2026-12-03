from pathlib import Path

import pytest
import yaml

from runbook_mcp.chunks import MAX_WORDS, Runbook, chunk, load
from runbook_mcp.index import rrf

ROOT = Path(__file__).resolve().parents[2]


def test_every_runbook_loads_and_has_the_five_sections():
    runbooks = load(ROOT / "runbooks")
    assert len(runbooks) == 8
    for rb in runbooks:
        sections = {c.section for c in chunk(rb)}
        assert {"Summary", "Symptoms", "Likely causes", "Check", "Fix", "Verify"} <= sections, rb.id


def test_chunks_carry_a_context_header():
    rb = Runbook(id="x", title="X: a test", text="# X: a test\n\nID: x. Covers: y.\n\n## Fix\n\nDo this.")
    chunks = chunk(rb)
    assert [c.section for c in chunks] == ["Summary", "Fix"]
    assert chunks[1].header == "Runbook: X: a test - section: Fix"
    assert chunks[1].text.startswith("Runbook: X: a test - section: Fix\n\nDo this.")


def test_long_sections_split_between_paragraphs():
    para = " ".join(["word"] * 150)
    rb = Runbook(id="x", title="X", text="# X\n\nID: x.\n\n## Check\n\n" + "\n\n".join([para] * 5))
    parts = [c for c in chunk(rb) if c.section == "Check"]
    assert len(parts) == 3  # 150 + 150 words fit in 400, a third paragraph doesn't
    assert all(len(c.body.split()) <= MAX_WORDS for c in parts)


def test_id_must_match_the_file_name(tmp_path):
    (tmp_path / "a.md").write_text("# A\n\nID: b. Covers: x.\n", encoding="utf-8")
    with pytest.raises(ValueError, match="differs"):
        load(tmp_path)


def test_rrf_rewards_items_ranked_high_by_either_list():
    fused = rrf([1, 2, 3], [3, 4])
    assert [i for i, _ in fused][:2] == [3, 1]  # 3 is in both lists; 1 is first in one
    assert fused[0][1] == pytest.approx(1 / 63 + 1 / 61)


def test_every_eval_label_names_a_real_section():
    sections = {(c.runbook_id, c.section) for rb in load(ROOT / "runbooks") for c in chunk(rb)}
    questions = yaml.safe_load((ROOT / "runbook-mcp" / "eval" / "questions.yaml").read_text(encoding="utf-8"))
    assert len(questions) == 40
    missing = [q for q in questions if (q["runbook"], q["section"]) not in sections]
    assert not missing, missing


def test_onnx_threads_follow_the_cpu_quota(monkeypatch):
    from pathlib import Path

    from runbook_mcp.index import cpu_threads

    for cpu_max, want in [("200000 100000", 2), ("150000 100000", 2), ("50000 100000", 1), ("max 100000", None)]:
        monkeypatch.setattr(Path, "read_text", lambda self, *a, v=cpu_max, **k: v)
        assert cpu_threads() == want, cpu_max
    monkeypatch.setattr(Path, "read_text", lambda self, *a, **k: (_ for _ in ()).throw(FileNotFoundError()))
    assert cpu_threads() is None
