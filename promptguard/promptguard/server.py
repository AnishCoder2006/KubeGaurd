"""The Prompt Guard sidecar: POST /score {"text": "..."} -> {"score", "windows", "complete", "ms"}.

It runs in the gateway's pod and listens on localhost only (PROMPTGUARD_LISTEN, default
127.0.0.1:8095), so nothing else in the cluster can reach it. The model is baked into the image
(PROMPTGUARD_MODEL, default /models/promptguard); the container needs no network at all.

    python -m promptguard.server
"""

from __future__ import annotations

import json
import os
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

from .model import Model

MAX_BODY = 1 << 20  # the gateway caps tool output at 128 KiB by default


def handler(model: Model) -> type[BaseHTTPRequestHandler]:
    lock = threading.Lock()  # CPU-bound: one inference at a time is fastest on a small quota

    class Handler(BaseHTTPRequestHandler):
        def _send(self, code: int, body: dict) -> None:
            data = json.dumps(body).encode()
            self.send_response(code)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)

        def do_GET(self) -> None:  # noqa: N802 - http.server's naming
            if self.path == "/healthz":
                self._send(200, {"ok": True})
            else:
                self._send(404, {"error": "not found"})

        def do_POST(self) -> None:  # noqa: N802
            if self.path != "/score":
                self._send(404, {"error": "not found"})
                return
            try:
                n = int(self.headers.get("Content-Length", ""))
            except ValueError:
                self._send(411, {"error": "Content-Length required"})
                return
            if n > MAX_BODY:
                self._send(413, {"error": f"body over {MAX_BODY} bytes"})
                return
            try:
                text = json.loads(self.rfile.read(n))["text"]
                if not isinstance(text, str):
                    raise TypeError("text must be a string")
            except (ValueError, KeyError, TypeError) as e:
                self._send(400, {"error": f"want {{\"text\": \"...\"}}: {e}"})
                return
            start = time.perf_counter()
            with lock:
                s = model.score(text)
            self._send(200, {"score": round(s.score, 6), "windows": s.windows, "complete": s.complete,
                             "ms": round((time.perf_counter() - start) * 1000, 1)})

        def log_message(self, *args) -> None:  # the gateway audits; no per-request access log
            pass

    return Handler


def main() -> None:
    host, _, port = os.environ.get("PROMPTGUARD_LISTEN", "127.0.0.1:8095").rpartition(":")
    model = Model(os.environ.get("PROMPTGUARD_MODEL", "/models/promptguard"))
    model.score("warm up")
    server = ThreadingHTTPServer((host, int(port)), handler(model))
    print(f"promptguard listening on {host}:{port}", flush=True)
    server.serve_forever()


if __name__ == "__main__":
    main()
