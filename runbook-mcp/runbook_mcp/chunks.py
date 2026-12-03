"""Splits runbooks (markdown) into chunks for search.

One chunk per `##` section, with the runbook's own summary line (its ID and the symptoms it
covers) as a chunk of its own. A section longer than MAX_WORDS is split between paragraphs. Each
chunk gets a one-line context header ("Runbook: <title> - section: <heading>") so it still makes
sense when read alone, and it is what the embedding and the keyword index see.
"""

from __future__ import annotations

import re
from dataclasses import dataclass
from pathlib import Path

MAX_WORDS = 400


@dataclass(frozen=True)
class Runbook:
    id: str
    title: str
    text: str


@dataclass(frozen=True)
class Chunk:
    runbook_id: str
    section: str
    header: str
    body: str

    @property
    def text(self) -> str:
        """What gets indexed and embedded: the header, then the body."""
        return f"{self.header}\n\n{self.body}"


_ID = re.compile(r"^ID:\s*([a-z0-9-]+)\.", re.MULTILINE)


def load(directory: Path) -> list[Runbook]:
    """Every runbook in directory (README.md excluded), sorted by ID."""
    out = []
    for path in sorted(directory.glob("*.md")):
        if path.name.lower() == "readme.md":
            continue
        text = path.read_text(encoding="utf-8").strip()
        title = text.splitlines()[0].lstrip("# ").strip()
        m = _ID.search(text)
        if not m:
            raise ValueError(f"{path.name}: no 'ID: <id>.' line")
        if m.group(1) != path.stem:
            raise ValueError(f"{path.name}: ID {m.group(1)!r} differs from the file name")
        out.append(Runbook(id=m.group(1), title=title, text=text))
    return out


def _split_long(body: str) -> list[str]:
    """Splits body between paragraphs into parts of at most MAX_WORDS words (a longer
    paragraph stays whole)."""
    parts, current, words = [], [], 0
    for para in re.split(r"\n\s*\n", body):
        n = len(para.split())
        if current and words + n > MAX_WORDS:
            parts.append("\n\n".join(current))
            current, words = [], 0
        current.append(para)
        words += n
    if current:
        parts.append("\n\n".join(current))
    return parts


def chunk(rb: Runbook) -> list[Chunk]:
    """The runbook's chunks, in document order."""
    lines = rb.text.splitlines()
    sections: list[tuple[str, list[str]]] = [("Summary", [])]
    for line in lines[1:]:  # the first line is the title
        if line.startswith("## "):
            sections.append((line[3:].strip(), []))
        else:
            sections[-1][1].append(line)

    out = []
    for heading, body_lines in sections:
        body = "\n".join(body_lines).strip()
        if not body:
            continue
        header = f"Runbook: {rb.title} - section: {heading}"
        for part in _split_long(body):
            out.append(Chunk(runbook_id=rb.id, section=heading, header=header, body=part))
    return out
