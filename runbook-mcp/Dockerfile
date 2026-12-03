# Runbook search over MCP. Build from the repository root (the runbooks are part of the image):
#   docker build -f runbook-mcp/Dockerfile -t kubeguard-runbooks:dev .
# Both models are downloaded at build time, so the pod needs no internet access at run time.
FROM python:3.12-slim

ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1 PIP_NO_CACHE_DIR=1 \
    FASTEMBED_CACHE_PATH=/models HF_HUB_OFFLINE=0 \
    RUNBOOK_DIR=/runbooks
WORKDIR /app

COPY runbook-mcp/pyproject.toml ./
COPY runbook-mcp/runbook_mcp ./runbook_mcp
RUN pip install . && \
    python -c "from fastembed import TextEmbedding; from fastembed.rerank.cross_encoder import TextCrossEncoder; \
TextEmbedding('BAAI/bge-small-en-v1.5'); TextCrossEncoder('BAAI/bge-reranker-base')" && \
    chmod -R a+rX /models

COPY runbooks /runbooks

# Models are only read from here on.
ENV HF_HUB_OFFLINE=1
USER 65532:65532
EXPOSE 8000
CMD ["python", "-m", "runbook_mcp.server", "--http", "8000"]
