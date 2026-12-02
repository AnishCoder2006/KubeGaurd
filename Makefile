CLUSTER ?= kubeguard
UPSTREAM_VERSION ?= 0.1.3
AGENT_KUBECONFIG ?= deploy/agent.kubeconfig
NAMESPACES = sandbox staging prod-demo

# Local secrets (gitignored), e.g. KUBEGUARD_AGENT_KEY for make replay.
-include .env
export KUBEGUARD_AGENT_KEY KUBEGUARD_VIEWER_KEY KUBEGUARD_APPROVER_KEY

# Week 6: in-cluster gateway.
IMAGE ?= kubeguard-gateway:dev
IMAGE_LOAD ?= k3d image import $(IMAGE) -c $(CLUSTER)    # CI (kind): kind load docker-image $(IMAGE) --name kubeguard
CHART = deploy/helm/kubeguard
HELM_NS = agent-gateway
LGTM_VERSION ?= latest

# Windows needs .exe on binaries the gateway starts itself (the rug-pull test server).
EXE := $(if $(filter Windows_NT,$(OS)),.exe,)

.PHONY: cluster cluster-create cluster-setup cluster-config demo-ready cluster-down restricted agent-kubeconfig build run test test-race-docker lint replay audit-verify gateway-off pins rugpull-demo \
	chart-sync chart-lint image image-load helm-install helm-uninstall replay-incluster audit-incluster netpol-test observe observe-down bench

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
	cd gateway && go build -o ../bin/gateway ./cmd/gateway && go build -o ../bin/replay ./cmd/replay && go build -o ../bin/auditverify ./cmd/auditverify && go build -o ../bin/keygen ./cmd/keygen && go build -o ../bin/rugpull$(EXE) ./cmd/rugpull && go build -o ../bin/bench ./cmd/bench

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

# --- week 6: Helm chart, in-cluster gateway, NetworkPolicy, traces -------------------------------

# The chart bundles reviewed copies of the policies; CI fails if they drift from policies/.
chart-sync:
	cp policies/base.yaml policies/tools.yaml policies/tool-pins.json deploy/mcp-server.toml $(CHART)/files/

chart-lint: chart-sync
	helm lint $(CHART) --set-file agents=policies/agents.yaml

image:
	docker build -t $(IMAGE) gateway

image-load: image
	$(IMAGE_LOAD)

# Needs make cluster-setup first (agent-sa, its Roles, the admission policy). Uses the local image.
helm-install: chart-sync image-load
	helm upgrade --install kubeguard $(CHART) -n $(HELM_NS) --wait --timeout 5m \
	  --set image.repository=$(firstword $(subst :, ,$(IMAGE))) --set image.tag=$(lastword $(subst :, ,$(IMAGE))) \
	  --set image.pullPolicy=Never --set-file agents=policies/agents.yaml $(HELM_ARGS)

helm-uninstall:
	helm uninstall kubeguard -n $(HELM_NS)

# The replay suite against the in-cluster gateway, through a port-forward (stop make run first:
# it needs ports 8080 and 8090). Writes results.md, the table CI posts on pull requests.
replay-incluster: build
	bash ./eval/incluster.sh

# Copy the in-cluster audit log out (helper pod on the same volume) and verify its hash chain.
audit-incluster: build
	bash ./eval/incluster-audit.sh

# Only the agent namespace may reach the gateway: a pod there gets through, one in sandbox doesn't.
netpol-test:
	bash ./eval/netpol.sh

# Grafana + Tempo + Prometheus in one container (grafana/otel-lgtm) with the KubeGuard dashboard.
# Then: OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318 make run, and open http://localhost:3000
observe:
	docker run -d --name kubeguard-lgtm -p 3000:3000 -p 4317:4317 -p 4318:4318 \
	  -v "$(CURDIR)/deploy/observability/dashboards:/otel-lgtm/kubeguard-dashboards:ro" \
	  -v "$(CURDIR)/deploy/observability/dashboards.yaml:/otel-lgtm/grafana/conf/provisioning/dashboards/kubeguard.yaml:ro" \
	  grafana/otel-lgtm:$(LGTM_VERSION)

observe-down:
	docker rm -f kubeguard-lgtm

# Latency: direct to kubernetes-mcp-server vs through the gateway (1 and 10 clients), plus the Go
# micro-benchmarks for the policy check and the normalizer. Results in bench-out/ (gitignored).
bench: build agent-kubeconfig
	bash ./eval/bench.sh
