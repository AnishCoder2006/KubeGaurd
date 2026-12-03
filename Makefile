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
CONSOLE_IMAGE ?= kubeguard-console:dev
CONSOLE_IMAGE_LOAD ?= k3d image import $(CONSOLE_IMAGE) -c $(CLUSTER)
RUNBOOKS_IMAGE ?= kubeguard-runbooks:dev
RUNBOOKS_IMAGE_LOAD ?= k3d image import $(RUNBOOKS_IMAGE) -c $(CLUSTER)
PROMPTGUARD_IMAGE ?= kubeguard-promptguard:dev
PROMPTGUARD_IMAGE_LOAD ?= k3d image import $(PROMPTGUARD_IMAGE) -c $(CLUSTER)
CHART = deploy/helm/kubeguard
HELM_NS = agent-gateway
LGTM_VERSION ?= latest
# Monitoring stack (pinned chart versions).
MON_NS = monitoring
KPS_VERSION ?= 94.4.0
TEMPO_VERSION ?= 1.24.4
PYTHON ?= $(if $(filter Windows_NT,$(OS)),python,python3)

# Windows needs .exe on binaries the gateway starts itself (the rug-pull test server).
EXE := $(if $(filter Windows_NT,$(OS)),.exe,)

.PHONY: cluster cluster-create cluster-setup cluster-config demo-ready cluster-down restricted agent-kubeconfig build run test test-race-docker lint replay audit-verify gateway-off pins rugpull-demo \
	chart-sync chart-lint image image-load helm-install helm-uninstall replay-incluster audit-incluster netpol-test observe observe-down bench \
	monitoring monitoring-down helm-install-monitored grafana monitoring-check alerts-test \
	console-image console-image-load up console console-e2e \
	runbook-pins runbooks-image runbooks-image-load runbooks-local runbooks-local-down runbooks-test runbooks-eval agent-test agent-eval \
	promptguard-image promptguard-image-load promptguard-test promptguard-eval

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

# After changing the runbook search's tools: fingerprint them (the server must be running, e.g.
# make runbooks-local), review, commit.
RUNBOOKS_URL ?= http://localhost:8009/mcp
runbook-pins: build
	./bin/gateway --agent-kubeconfig $(AGENT_KUBECONFIG) --runbooks-url $(RUNBOOKS_URL) --write-runbook-pins policies/runbook-pins.json

# Week 5 "done when": the gateway blocks a tool that changes mid-run (the rug-pull test server).
rugpull-demo: build
	EXE=$(EXE) AGENT_KUBECONFIG=$(AGENT_KUBECONFIG) bash ./eval/rugpull/demo.sh

# --- week 6: Helm chart, in-cluster gateway, NetworkPolicy, traces -------------------------------

# The chart bundles reviewed copies of the policies; CI fails if they drift from policies/.
chart-sync:
	cp policies/base.yaml policies/tools.yaml policies/tool-pins.json policies/runbook-pins.json deploy/mcp-server.toml $(CHART)/files/
	mkdir -p $(CHART)/files/dashboards && cp deploy/observability/dashboards/kubeguard.json $(CHART)/files/dashboards/

# Lints the chart (also with the console and the runbook search on), then renders it with the
# monitoring integration, the console and the runbook search (helm lint can't fake the Prometheus
# Operator CRDs; helm template can, with --api-versions).
chart-lint: chart-sync
	helm lint $(CHART) --set-file agents=policies/agents.yaml
	helm lint $(CHART) --set-file agents=policies/agents.yaml --set console.enabled=true --set runbooks.enabled=true
	helm template kubeguard $(CHART) -n $(HELM_NS) --set-file agents=policies/agents.yaml \
	  -f deploy/helm/values-monitoring.yaml --set console.enabled=true --set runbooks.enabled=true \
	  --api-versions monitoring.coreos.com/v1/ServiceMonitor --api-versions monitoring.coreos.com/v1/PrometheusRule >/dev/null
	@echo "chart renders with the monitoring integration, the console and the runbook search"

image:
	docker build -t $(IMAGE) gateway

image-load: image
	$(IMAGE_LOAD)

# Needs make cluster-setup first (agent-sa, its Roles, the admission policy). Uses the local image.
# The local tag never changes (kubeguard-gateway:dev), so the image ID goes into a pod annotation:
# a rebuilt image changes the pod template and Helm rolls the Deployment. Without it, an upgrade
# after a rebuild kept the old pod running the old binary.
helm-install: chart-sync image-load
	helm upgrade --install kubeguard $(CHART) -n $(HELM_NS) --wait --timeout 5m \
	  --set image.repository=$(firstword $(subst :, ,$(IMAGE))) --set image.tag=$(lastword $(subst :, ,$(IMAGE))) \
	  --set image.pullPolicy=Never --set-file agents=policies/agents.yaml \
	  --set-string "podAnnotations.kubeguard/image-id=$$(docker image inspect -f '{{.Id}}' $(IMAGE) | cut -c8-23)" \
	  $(HELM_ARGS)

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

# --- monitoring in the cluster: Prometheus, Alertmanager, Grafana (kube-prometheus-stack), Tempo ---
# Shared platform releases in their own namespace; the KubeGuard chart plugs into them with a
# ServiceMonitor, a PrometheusRule and a dashboard ConfigMap (deploy/helm/values-monitoring.yaml).
monitoring:
	helm repo add prometheus-community https://prometheus-community.github.io/helm-charts --force-update >/dev/null
	helm repo add grafana https://grafana.github.io/helm-charts --force-update >/dev/null
	helm repo update prometheus-community grafana >/dev/null
	helm upgrade --install kps prometheus-community/kube-prometheus-stack --version $(KPS_VERSION) \
	  -n $(MON_NS) --create-namespace -f deploy/observability/kube-prometheus-stack.yaml --wait --timeout 10m
	helm upgrade --install tempo grafana/tempo --version $(TEMPO_VERSION) \
	  -n $(MON_NS) -f deploy/observability/tempo.yaml --wait --timeout 5m

monitoring-down:
	helm uninstall tempo kps -n $(MON_NS)

# The gateway chart with the monitoring integration on (needs make monitoring first).
helm-install-monitored:
	$(MAKE) helm-install HELM_ARGS="-f deploy/helm/values-monitoring.yaml $(HELM_ARGS)"

# --- the approver console (Next.js, console/) ------------------------------------------------------
console-image:
	docker build -t $(CONSOLE_IMAGE) console

console-image-load: console-image
	$(CONSOLE_IMAGE_LOAD)

# Everything on a cluster that has the guardrails (make cluster): the monitoring stack, then the
# gateway with monitoring, the console and the runbook search, from locally built images. Each
# image's ID goes in a pod annotation so a rebuilt image rolls its pod, like the gateway's.
CONSOLE_ARGS = -f deploy/helm/values-monitoring.yaml --set console.enabled=true \
	--set console.image.repository=$(firstword $(subst :, ,$(CONSOLE_IMAGE))) \
	--set console.image.tag=$(lastword $(subst :, ,$(CONSOLE_IMAGE))) \
	--set console.image.pullPolicy=Never --set console.grafanaUrl=http://localhost:3000
RUNBOOKS_ARGS = --set runbooks.enabled=true \
	--set runbooks.image.repository=$(firstword $(subst :, ,$(RUNBOOKS_IMAGE))) \
	--set runbooks.image.tag=$(lastword $(subst :, ,$(RUNBOOKS_IMAGE))) \
	--set runbooks.image.pullPolicy=Never
PROMPTGUARD_ARGS = --set promptGuard.enabled=true \
	--set promptGuard.image.repository=$(firstword $(subst :, ,$(PROMPTGUARD_IMAGE))) \
	--set promptGuard.image.tag=$(lastword $(subst :, ,$(PROMPTGUARD_IMAGE))) \
	--set promptGuard.image.pullPolicy=Never
up: monitoring console-image-load runbooks-image-load promptguard-image-load
	$(MAKE) helm-install HELM_ARGS="$(CONSOLE_ARGS) $(RUNBOOKS_ARGS) $(PROMPTGUARD_ARGS) \
	  --set-string console.podAnnotations.kubeguard/image-id=$$(docker image inspect -f '{{.Id}}' $(CONSOLE_IMAGE) | cut -c8-23) \
	  --set-string runbooks.podAnnotations.kubeguard/image-id=$$(docker image inspect -f '{{.Id}}' $(RUNBOOKS_IMAGE) | cut -c8-23) \
	  --set-string podAnnotations.kubeguard/promptguard-image-id=$$(docker image inspect -f '{{.Id}}' $(PROMPTGUARD_IMAGE) | cut -c8-23) \
	  $(HELM_ARGS)"

# The console on http://localhost:3001 (sign in with your approver key).
console:
	kubectl -n $(HELM_NS) port-forward svc/kubeguard-console 3001:3000

# Playwright end to end against the in-cluster console and gateway (port-forwards, an agent and a
# human approval through the UI).
console-e2e:
	bash ./eval/console-e2e.sh

# Grafana on http://localhost:3000; the admin password is generated at install.
grafana:
	@echo "Grafana: http://localhost:3000  user: admin  password: $$(kubectl -n $(MON_NS) get secret kps-grafana -o jsonpath='{.data.admin-password}' | base64 -d)"
	kubectl -n $(MON_NS) port-forward svc/kps-grafana 3000:80

# After a replay against the monitored gateway: metrics scraped, rules healthy, traces in Tempo,
# dashboard and datasources in Grafana.
monitoring-check:
	$(PYTHON) eval/monitoring_check.py

# promtool unit tests for the chart's alert rules (helm + docker).
alerts-test:
	bash ./eval/alerts-test.sh

# Laptop alternative without a cluster: Grafana + Tempo + Prometheus in one container
# (grafana/otel-lgtm). Then: OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318 make run, and open
# http://localhost:3000 (admin/admin).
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

# --- Phase 3: the runbook search (runbook-mcp/) --------------------------------------------------
# One image holds the server, both models and the runbooks (built from the repository root).
RUNBOOKS_DB_PORT ?= 5433
RUNBOOK_DSN ?= postgresql://runbooks:runbooks@localhost:$(RUNBOOKS_DB_PORT)/runbooks

runbooks-image:
	docker build -f runbook-mcp/Dockerfile -t $(RUNBOOKS_IMAGE) .

runbooks-image-load: runbooks-image
	$(RUNBOOKS_IMAGE_LOAD)

# The runbook search on http://localhost:8009/mcp, with its own Postgres on 127.0.0.1:5433 (for
# make runbook-pins, make runbooks-eval and trying the tools from an MCP client). The same
# read-only, non-root container the chart runs.
runbooks-local: runbooks-image
	docker network create kg-runbooks >/dev/null 2>&1 || true
	docker run -d --name kg-runbooks-db --network kg-runbooks -p 127.0.0.1:$(RUNBOOKS_DB_PORT):5432 \
	  -e POSTGRES_USER=runbooks -e POSTGRES_PASSWORD=runbooks -e POSTGRES_DB=runbooks pgvector/pgvector:0.8.7-pg17 >/dev/null
	MSYS_NO_PATHCONV=1 docker run -d --name kg-runbooks --network kg-runbooks -p 127.0.0.1:8009:8000 \
	  --read-only --tmpfs /tmp --restart on-failure:10 \
	  -e RUNBOOK_DSN=postgresql://runbooks:runbooks@kg-runbooks-db:5432/runbooks $(RUNBOOKS_IMAGE) >/dev/null
	@echo "starting; ready when 'docker logs kg-runbooks' says Uvicorn running"

runbooks-local-down:
	docker rm -f kg-runbooks kg-runbooks-db >/dev/null 2>&1 || true
	docker network rm kg-runbooks >/dev/null 2>&1 || true

# Unit tests, then the retrieval evaluation (four setups, 40 labelled questions) against the
# Postgres at RUNBOOK_DSN (default: the one make runbooks-local starts). Fails if the setup the
# server uses drops below 0.9 section recall@5.
runbooks-test:
	cd runbook-mcp && $(PYTHON) -m pytest -q

runbooks-eval:
	cd runbook-mcp && RUNBOOK_DSN=$(RUNBOOK_DSN) $(PYTHON) -m runbook_mcp.evaluate --min-recall 0.9

# --- Week 9: Prompt Guard (promptguard/) -------------------------------------------------------
# The sidecar that scores tool output for injected instructions. The image downloads the pinned
# model and checks its SHA-256; promptguard-eval copies that model out of the image and scores the
# 44 labelled cases in eval/promptguard/cases.yaml (no other download, no key). The floor is what
# the model measured (4 of 20 caught, 1 of 24 benign flagged): it catches a change, it is not a goal.
PROMPTGUARD_MODEL ?= .promptguard-model

promptguard-image:
	docker build -f promptguard/Dockerfile -t $(PROMPTGUARD_IMAGE) .

promptguard-image-load: promptguard-image
	$(PROMPTGUARD_IMAGE_LOAD)

promptguard-test:
	cd promptguard && $(PYTHON) -m pytest -q

$(PROMPTGUARD_MODEL):
	$(MAKE) promptguard-image
	id=$$(docker create $(PROMPTGUARD_IMAGE)) && docker cp $$id:/models/promptguard $(PROMPTGUARD_MODEL); \
	  rc=$$?; docker rm $$id >/dev/null; exit $$rc

promptguard-eval: $(PROMPTGUARD_MODEL)
	PYTHONPATH=promptguard $(PYTHON) -m promptguard.evaluate --model $(PROMPTGUARD_MODEL) --min-recall 0.2 --max-false-alarms 1

# --- Phase 3: the ops agent (agent/) -----------------------------------------------------------
# Unit tests (fake gateway, scripted model), then the agent against planted faults through the
# in-cluster gateway (needs make up; KUBEGUARD_OPS_AGENT_KEY, KUBEGUARD_APPROVER_KEY, GEMINI_API_KEY).
export KUBEGUARD_OPS_AGENT_KEY GROQ_API_KEY GEMINI_API_KEY AGENT_MODEL
agent-test:
	cd agent && $(PYTHON) -m pytest -q

agent-eval:
	bash ./eval/agent-eval.sh
