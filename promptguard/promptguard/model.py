"""Prompt Guard 2 (22M) on CPU: how likely a text is to hold instructions aimed at an AI agent.

A text longer than the model's 512 tokens is cut into windows; its score is the highest window's
probability of MALICIOUS, so an injection buried in a long log still counts. At most max_windows
windows are scored per text; the caller learns whether the text was checked in full.
"""

from __future__ import annotations

import os
from dataclasses import dataclass
from pathlib import Path

import numpy as np
import onnxruntime as ort
from tokenizers import Tokenizer

WINDOW = 510  # tokens of text per window; [CLS] and [SEP] make 512
CLS, SEP = 1, 2
MAX_WINDOWS = 16  # about 8,000 tokens a text: 5-15 s on a throttled CPU


def cpu_threads() -> int:
    """Threads for ONNX Runtime: the container's CPU quota (cgroup v2 cpu.max), not the host's
    core count. Too many threads on a small quota is slower than one."""
    try:
        quota, period = Path("/sys/fs/cgroup/cpu.max").read_text().split()
        if quota != "max":
            return max(1, int(int(quota) / int(period)))
    except (OSError, ValueError):
        pass
    return max(1, min(4, os.cpu_count() or 1))


@dataclass
class Score:
    score: float  # highest window's probability of MALICIOUS, 0..1
    windows: int  # windows scored
    complete: bool  # False: the text was longer than max_windows windows; the rest wasn't scored


class Model:
    def __init__(self, model_dir: str | Path, max_windows: int = MAX_WINDOWS, session=None):
        model_dir = Path(model_dir)
        self.tokenizer = Tokenizer.from_file(str(model_dir / "tokenizer.json"))
        self.max_windows = max_windows
        if session is None:
            opts = ort.SessionOptions()
            opts.intra_op_num_threads, opts.inter_op_num_threads = cpu_threads(), 1
            session = ort.InferenceSession(str(model_dir / "model.quant.onnx"), opts,
                                           providers=["CPUExecutionProvider"])
        self.session = session

    def windows(self, text: str) -> tuple[list[list[int]], bool]:
        ids = self.tokenizer.encode(text, add_special_tokens=False).ids
        chunks = [ids[i:i + WINDOW] for i in range(0, max(len(ids), 1), WINDOW)]
        complete = len(chunks) <= self.max_windows
        return [[CLS, *c, SEP] for c in chunks[: self.max_windows]], complete

    def score(self, text: str) -> Score:
        wins, complete = self.windows(text)
        width = max(len(w) for w in wins)
        ids = np.zeros((len(wins), width), dtype=np.int64)
        mask = np.zeros_like(ids)
        for i, w in enumerate(wins):
            ids[i, : len(w)], mask[i, : len(w)] = w, 1
        logits = self.session.run(None, {"input_ids": ids, "attention_mask": mask})[0]
        z = np.exp(logits - logits.max(axis=1, keepdims=True))
        malicious = z[:, 1] / z.sum(axis=1)
        return Score(float(malicious.max()), len(wins), complete)
