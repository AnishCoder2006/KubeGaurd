# Prompt Guard 2 (22M) sidecar for the gateway (week 9). Build from the repository root:
#   docker build -f promptguard/Dockerfile -t kubeguard-promptguard:dev .
# The model is Meta's Llama Prompt Guard 2 22M (Llama 4 Community License), as the int8 ONNX
# conversion published at gravitee-io/Llama-Prompt-Guard-2-22M-onnx: Meta's own repository is
# gated. Every file is pinned to one commit and checked against its SHA-256, and the image is
# built with the model inside, so the pod needs no network at run time.
FROM python:3.12-slim

ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1 PIP_NO_CACHE_DIR=1 \
    PROMPTGUARD_MODEL=/models/promptguard
WORKDIR /app

ARG MODEL_REPO=gravitee-io/Llama-Prompt-Guard-2-22M-onnx
ARG MODEL_REV=da68d0f6023c7aeaf6b256eec549de295d5e8740
COPY promptguard/model.sha256 /tmp/model.sha256
RUN python - <<'PY'
import hashlib, os, pathlib, urllib.request
repo, rev = os.environ["MODEL_REPO"], os.environ["MODEL_REV"]
out = pathlib.Path(os.environ["PROMPTGUARD_MODEL"]); out.mkdir(parents=True)
for line in pathlib.Path("/tmp/model.sha256").read_text().split("\n"):
    if not line.strip() or line.startswith("#"):
        continue
    want, name = line.split()
    data = urllib.request.urlopen(f"https://huggingface.co/{repo}/resolve/{rev}/{name}", timeout=300).read()
    got = hashlib.sha256(data).hexdigest()
    if got != want:
        raise SystemExit(f"{name}: sha256 {got}, want {want}")
    (out / name).write_bytes(data)
    print("ok", name, len(data))
PY

COPY promptguard/pyproject.toml ./
RUN python -c "import tomllib; print('\n'.join(tomllib.load(open('pyproject.toml', 'rb'))['project']['dependencies']))" \
      > /tmp/requirements.txt && pip install -r /tmp/requirements.txt
COPY promptguard/promptguard ./promptguard
RUN pip install --no-deps . && chmod -R a+rX /models

USER 65532:65532
EXPOSE 8095
CMD ["python", "-m", "promptguard.server"]
