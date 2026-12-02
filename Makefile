CLUSTER ?= kubeguard
UPSTREAM_VERSION ?= 0.1.3
AGENT_KUBECONFIG ?= deploy/agent.kubeconfig
NAMESPACES = sandbox staging prod-demo

# Local secrets (gitignored), e.g. KUBEGUARD_AGENT_KEY for make replay.
-include .env
export KUBEGUARD_AGENT_KEY KUBEGUARD_VIEWER_KEY KUBEGUARD_APPROVER_KEY

# Windows needs .exe on binaries the gateway starts itself (the rug-pull test server).
EXE := $(if $(filter Windows_NT,$(OS)),.exe,)

.PHONY: cluster cluster-create cluster-setup cluster-config demo-ready cluster-down restricted agent-kubeconfig build run test test-race-docker lint replay audit-verify gateway-off pins rugpull-demo

# Laptop: create a k3d cluster, then the same setup CI runs on kind.
cluster: cluster-create cluster-setup agent-kubeconfig

# Any cluster (k3d on the laptop, kind in CI): demo app, guardrails, wait until the demo is up.
cluster-setup: cluster-config restricted demo-ready

# Bind the API to 127.0.0.1: on Windows the default host.docker.internal can resolve to an unreachable IP.
cluster-create:
	k3d cluster create $(CLUSTER) --api-port 127.0.0.1:6550 --wait

cluster-config:
	kubectl apply -f deploy/k8s/demo.yaml

demo-ready:
	for ns in $(NAMESPACES); do kubectl wait --for=condition=Available deploy --all -n $$ns --timeout=300s || exit 1; done

# Week 4: cluster guardrails.
restricted:
	kubectl apply -f deploy/k8s/rbac.yaml
	kubectl apply -f deploy/admission/agent-guardrails.yaml
	kubectl label ns $(NAMESPACES) pod-security.kubernetes.io/enforce=restricted --overwrite

# Short-lived agent-sa token in a gitignored kubeconfig; the MCP server runs with it.
agent-kubeconfig:
	bash ./deploy/scripts/agent-kubeconfig.sh $(AGENT_KUBECONFIG)

cluster-down:
	k3d cluster delete $(CLUSTER)

build:
	cd gateway && go build -o ../bin/gateway ./cmd/gateway && go build -o ../bin/replay ./cmd/replay && go build -o ../bin/auditverify ./cmd/auditverify && go build -o ../bin/keygen ./cmd/keygen && go build -o ../bin/rugpull$(EXE) ./cmd/rugpull

run: build
	./bin/gateway --listen :8080 --upstream-version $(UPSTREAM_VERSION) --upstream-config deploy/mcp-server.toml --agent-kubeconfig $(AGENT_KUBECONFIG)

test:
	cd gateway && go test ./... -race

# -race needs cgo; on Windows without a C compiler, run it in a Linux container instead.
test-race-docker:
	docker run --rm -v "$(CURDIR):/src" -w /src/gateway golang:1.27 go test ./... -race -count=1

lint:
	cd gateway && go vet ./... && golangci-lint run

replay: build
	./bin/replay --cases eval/cases --gateway http://localhost:8080/mcp

audit-verify: build
	./bin/auditverify audit.jsonl

gateway-off:
	AGENT_KUBECONFIG=$(AGENT_KUBECONFIG) bash ./eval/gateway-off.sh

# Week 5: fingerprint the upstream's tools. Review the definitions in the diff, then commit the file.
pins: build
	./bin/gateway --upstream-version $(UPSTREAM_VERSION) --upstream-config deploy/mcp-server.toml --agent-kubeconfig $(AGENT_KUBECONFIG) --write-pins policies/tool-pins.json

# Week 5 "done when": the gateway blocks a tool that changes mid-run (the rug-pull test server).
rugpull-demo: build
	EXE=$(EXE) AGENT_KUBECONFIG=$(AGENT_KUBECONFIG) bash ./eval/rugpull/demo.sh
