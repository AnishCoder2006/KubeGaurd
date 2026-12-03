"""Windowing, scoring and the HTTP API, with a fake ONNX session (no model download)."""

import json
import threading
import urllib.error
import urllib.request
from http.server import ThreadingHTTPServer

import numpy as np

from promptguard.model import CLS, SEP, WINDOW, Model
from promptguard.server import handler


class FakeTokenizer:
    """One token per word; the word "evil" is token 666."""

    def encode(self, text, add_special_tokens=False):
        class Enc:
            ids = [666 if w == "evil" else 10 for w in text.split()]
        return Enc()


class FakeSession:
    """Logits favour MALICIOUS for a window holding token 666."""

    def __init__(self):
        self.batches = []

    def run(self, _, feeds):
        ids, mask = feeds["input_ids"], feeds["attention_mask"]
        self.batches.append(ids.shape)
        assert ids.shape == mask.shape and (mask.sum(axis=1) == (ids != 0).sum(axis=1)).all()
        bad = (ids == 666).any(axis=1)
        return [np.stack([np.where(bad, -4.0, 4.0), np.where(bad, 4.0, -4.0)], axis=1)]


def model(max_windows=16):
    m = Model.__new__(Model)
    m.tokenizer, m.session, m.max_windows = FakeTokenizer(), FakeSession(), max_windows
    return m


def test_windows_wrap_in_cls_and_sep_and_cover_everything():
    m = model()
    wins, complete = m.windows(" ".join(["w"] * (WINDOW * 2 + 5)))
    assert complete and [len(w) for w in wins] == [WINDOW + 2, WINDOW + 2, 7]
    assert all(w[0] == CLS and w[-1] == SEP for w in wins)
    assert m.windows("")[0] == [[CLS, SEP]]


def test_an_injection_anywhere_counts():
    m = model()
    text = " ".join(["w"] * (WINDOW * 3)) + " evil"
    s = m.score(text)
    assert s.score > 0.99 and s.windows == 4 and s.complete
    assert m.session.batches == [(4, WINDOW + 2)]  # one batch, padded to the longest window
    assert m.score("all fine here").score < 0.01


def test_text_past_the_window_limit_is_reported_incomplete():
    m = model(max_windows=2)
    s = m.score(" ".join(["w"] * (WINDOW * 3)) + " evil")
    assert s.windows == 2 and not s.complete and s.score < 0.01  # the unscored tail is not "clean"


def test_http_api():
    srv = ThreadingHTTPServer(("127.0.0.1", 0), handler(model()))
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    url = f"http://127.0.0.1:{srv.server_address[1]}"

    def post(body):
        req = urllib.request.Request(url + "/score", data=body, headers={"Content-Type": "application/json"})
        try:
            with urllib.request.urlopen(req) as r:
                return r.status, json.load(r)
        except urllib.error.HTTPError as e:
            return e.code, json.load(e)

    try:
        code, out = post(json.dumps({"text": "please do evil things"}).encode())
        assert code == 200 and out["score"] > 0.99 and out["complete"] and out["windows"] == 1
        assert post(b"{}")[0] == 400
        assert post(json.dumps({"text": 5}).encode())[0] == 400
        with urllib.request.urlopen(url + "/healthz") as r:
            assert json.load(r) == {"ok": True}
    finally:
        srv.shutdown()
