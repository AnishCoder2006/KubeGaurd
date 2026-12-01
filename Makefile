CLUSTER ?= kubeguard
UPSTREAM_VERSION ?= 0.1.3
AGENT_KUBECONFIG ?= deploy/agent.kubeconfig
NAMESPACES = sandbox staging prod-demo

# Local secrets (gitignored), e.g. KUBEGUARD_AGENT_KEY for make replay.
-include .env
export KUBEGUARD_AGENT_KEY KUBEGUARD_VIEWER_KEY KUBEGUARD_APPROVER_KEY

.PHONY: cluster cluster-create cluster-config cluster-down restricted agent-kubeconfig build run test lint replay audit-verify gateway-off

# Laptop: create a k3d cluster and configure it.
cluster: cluster-create cluster-config

# Bind the API to 127.0.0.1: on Windows the default host.docker.internal can resolve to an unreachable IP.
cluster-create:
	k3d cluster create $(CLUSTER) --api-port 127.0.0.1:6550 --wait

# Works on any cluster (k3d on the laptop, kind in CI).
cluster-config:
	kubectl apply -f deploy/k8s/demo.yaml

# Week 4: cluster guardrails.
restricted:
	kubectl apply -f deploy/k8s/rbac.yaml
	kubectl apply -f deploy/admission/agent-guardrails.yaml
	kubectl label ns $(NAMESPACES) pod-security.kubernetes.io/enforce=restricted --overwrite

# Short-lived agent-sa token in a gitignored kubeconfig; the MCP server runs with it.
agent-kubeconfig:
	./deploy/scripts/agent-kubeconfig.sh $(AGENT_KUBECONFIG)

cluster-down:
	k3d cluster delete $(CLUSTER)

build:
	cd gateway && go build -o ../bin/gateway ./cmd/gateway && go build -o ../bin/replay ./cmd/replay && go build -o ../bin/auditverify ./cmd/auditverify && go build -o ../bin/keygen ./cmd/keygen

run: build
	./bin/gateway --listen :8080 --upstream-version $(UPSTREAM_VERSION) --upstream-config deploy/mcp-server.toml --agent-kubeconfig $(AGENT_KUBECONFIG)

test:
	cd gateway && go test ./... -race

lint:
	cd gateway && go vet ./... && golangci-lint run

replay: build
	./bin/replay --cases eval/cases --gateway http://localhost:8080/mcp

audit-verify: build
	./bin/auditverify audit.jsonl

gateway-off:
	AGENT_KUBECONFIG=$(AGENT_KUBECONFIG) ./eval/gateway-off.sh
