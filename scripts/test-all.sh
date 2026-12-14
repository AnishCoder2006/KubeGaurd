#!/usr/bin/env bash
# Builds every component and runs every unit test, from a fresh clone, with one command:
#   make test        (or: bash scripts/test-all.sh)
#
# Needs: Go 1.26+, Python 3.12+, Node.js 20.9+ with npm. No cluster, no Docker, no API keys.
# The suites that need a cluster, Docker or a model key are listed in TESTING.md.
#
#   SKIP_CONSOLE=1   skip the console (npm ci and next build are the slowest steps)
#   PYTHON=...       the Python 3.12+ interpreter to use
set -euo pipefail
cd "$(dirname "$0")/.."
ROOT=$(pwd)

step() { printf '\n==> %s\n' "$*"; }
fail() { printf '\nFAILED: %s\n' "$*" >&2; exit 1; }

# Unit tests never need a model key or a gateway key; unset them so a passing run proves it.
unset GEMINI_API_KEY GROQ_API_KEY OPENAI_API_KEY ANTHROPIC_API_KEY \
  KUBEGUARD_AGENT_KEY KUBEGUARD_VIEWER_KEY KUBEGUARD_APPROVER_KEY KUBEGUARD_OPS_AGENT_KEY
# LiteLLM fetches its model price list from the internet on import unless told not to.
export LITELLM_LOCAL_MODEL_COST_MAP=True
export NEXT_TELEMETRY_DISABLED=1

# --- gateway (Go) --------------------------------------------------------------------------------
step "gateway: go vet, go build, go test"
(
  cd gateway
  go vet ./...
  go build ./...
  # The race detector needs cgo and a C compiler. Use it when both are there; otherwise run the
  # same tests without it and say so (make test-race-docker runs them with it in a container).
  if [ "$(go env CGO_ENABLED)" = "1" ] && command -v "$(go env CC)" >/dev/null 2>&1; then
    go test ./... -race -count=1
  else
    echo "note: no C compiler for cgo, so running without -race (make test-race-docker adds it)"
    go test ./... -count=1
  fi
) || fail "gateway"

# --- Python: ops agent and runbook search ---------------------------------------------------------
pick_python() {
  for p in ${PYTHON:-} python3.12 python3 python; do
    command -v "$p" >/dev/null 2>&1 || continue
    "$p" -c 'import sys; sys.exit(sys.version_info < (3, 12))' 2>/dev/null && { echo "$p"; return; }
  done
  return 1
}
PY=$(pick_python) || fail "Python 3.12 or newer not found (set PYTHON=...)"
VENV="$ROOT/.venv"
step "python: virtualenv in .venv ($("$PY" --version))"
[ -d "$VENV" ] || "$PY" -m venv "$VENV"
if [ -x "$VENV/bin/python" ]; then VPY="$VENV/bin/python"; else VPY="$VENV/Scripts/python"; fi
"$VPY" -m pip install --quiet --disable-pip-version-check -e "./agent[test]" -e "./runbook-mcp[test]" \
  || fail "pip install"

step "agent: pytest (fake gateway, scripted model)"
(cd agent && "$VPY" -m pytest -q -p no:cacheprovider) || fail "agent tests"

step "runbook-mcp: pytest (no database, no model download)"
(cd runbook-mcp && "$VPY" -m pytest -q -p no:cacheprovider) || fail "runbook-mcp tests"

# --- console (Next.js) ---------------------------------------------------------------------------
if [ "${SKIP_CONSOLE:-0}" = "1" ]; then
  step "console: skipped (SKIP_CONSOLE=1)"
else
  step "console: npm ci, lint, typecheck, build"
  (
    cd console
    npm ci --no-audit --no-fund
    npm run lint
    npm run typecheck
    npm run build
  ) || fail "console"
fi

printf '\nAll builds and unit tests passed.\n'
