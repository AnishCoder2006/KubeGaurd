package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"gopkg.in/yaml.v3"

	"github.com/AnishCoder2006/kubeguard/gateway/internal/agents"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/approval"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/audit"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/dryrun"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/injection"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/kube"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/pin"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/policy"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/proxy"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/telemetry"
)

// version is set at build time (-ldflags "-X main.version=v0.6.0"); the release image does this.
var version = "dev"

func main() {
	listen := flag.String("listen", ":8080", "address for agents")
	upstreamVer := flag.String("upstream-version", "0.1.3", "kubernetes-mcp-server version (tools checked in docs/tools-snapshot.json)")
	upstreamConfig := flag.String("upstream-config", "deploy/mcp-server.toml", "kubernetes-mcp-server config file")
	policyPath := flag.String("policy", "policies/base.yaml", "policy rules")
	agentsPath := flag.String("agents", "policies/agents.yaml", "agent keys and roles")
	auditPath := flag.String("audit", "audit.jsonl", "hash-chained audit log")
	agentKubeconfig := flag.String("agent-kubeconfig", "", "kubeconfig for agent-sa (make agent-kubeconfig); the MCP server and the gateway's own checks act as this identity")
	approvalsDB := flag.String("approvals-db", "data/approvals.db", "SQLite file for approval requests")
	approvalListen := flag.String("approval-listen", ":8090", "address for the approval page")
	approvalURL := flag.String("approval-url", "http://localhost:8090", "approval page base URL given to agents")
	ratePerSec := flag.Float64("rate", 10, "tools/call per second per agent")
	burst := flag.Int("burst", 30, "tools/call burst per agent")
	toolPins := flag.String("tool-pins", "policies/tool-pins.json", "reviewed tool fingerprints (make pins)")
	toolsPath := flag.String("tools", "policies/tools.yaml", "which tools return untrusted output")
	maxOutput := flag.Int("max-output", 128<<10, "bytes of tool output one call may return")
	upstreamCmd := flag.String("upstream-cmd", "", "run this MCP server instead of kubernetes-mcp-server (tests, e.g. the rug-pull server)")
	upstreamBin := flag.String("upstream-bin", "", "run this kubernetes-mcp-server binary (the container image ships one) instead of npx; must be --upstream-version")
	writePins := flag.String("write-pins", "", "write the upstream's current tool fingerprints to this file and exit")
	runbooksURL := flag.String("runbooks-url", "", "the runbook search (runbook-mcp) Streamable HTTP endpoint; its tools are mirrored beside kubernetes-mcp-server's")
	runbookPins := flag.String("runbook-pins", "policies/runbook-pins.json", "reviewed fingerprints of the runbook search's tools")
	writeRunbookPins := flag.String("write-runbook-pins", "", "write the runbook search's current tool fingerprints to this file and exit (needs --runbooks-url)")
	injectionURL := flag.String("injection-url", "", "the Prompt Guard sidecar's /score endpoint (e.g. http://127.0.0.1:8095/score); tool output it flags, or can't check, taints the session")
	injectionThreshold := flag.Float64("injection-threshold", 0.5, "Prompt Guard score at or above which an output is treated as an injection")
	metricsListen := flag.String("metrics-listen", "", "serve Prometheus metrics on this address at /metrics (e.g. :9464); its own port, so a NetworkPolicy can open it to the monitoring namespace only")
	flag.Parse()

	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	// SIGTERM is how Kubernetes stops the pod.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	tel, err := telemetry.Setup(ctx, version, telemetry.Options{Prometheus: *metricsListen != ""})
	if err != nil {
		fatal(log, "telemetry", err)
	}
	defer func() {
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := tel.Shutdown(sctx); err != nil {
			log.Error("flush telemetry", "err", err)
		}
	}()

	// Fail closed: if any of these can't be loaded, the gateway does not start.
	pol, err := policy.Load(*policyPath)
	if err != nil {
		fatal(log, "load policy", err)
	}
	reg, err := agents.Load(*agentsPath)
	if err != nil {
		fatal(log, "load agents", err)
	}
	if len(reg.Skipped) > 0 {
		log.Warn("agents without a key hash were skipped", "agents", reg.Skipped)
	}
	auditLog, err := audit.Open(*auditPath)
	if err != nil {
		fatal(log, "open audit log", err)
	}
	defer closeLogged(log, "audit log", auditLog)

	// --config verified for v0.1.3. Re-check with --help and refresh docs/tools-snapshot.json when bumping.
	cmd := exec.Command("npx", "-y", "kubernetes-mcp-server@"+*upstreamVer, "--config", *upstreamConfig)
	serverName, serverVersion := "kubernetes-mcp-server", *upstreamVer
	if *upstreamBin != "" {
		cmd = exec.Command(*upstreamBin, "--config", *upstreamConfig)
	}
	if *upstreamCmd != "" {
		f := strings.Fields(*upstreamCmd)
		cmd = exec.Command(f[0], f[1:]...)
		serverName, serverVersion = f[0], "custom"
	}
	// The MCP server and the gateway's own checks act as agent-sa, so RBAC and admission
	// apply to everything. No agent kubeconfig, no gateway.
	if *agentKubeconfig == "" {
		fatal(log, "agent kubeconfig", errors.New("--agent-kubeconfig is required (run make agent-kubeconfig)"))
	}
	kc, err := kube.FromKubeconfig(*agentKubeconfig)
	if err != nil {
		fatal(log, "agent kubeconfig (run make agent-kubeconfig)", err)
	}
	cmd.Env = append(withoutEnv(os.Environ(), "KUBECONFIG"), "KUBECONFIG="+*agentKubeconfig)

	if *writeRunbookPins != "" {
		if *runbooksURL == "" {
			fatal(log, "write runbook pins", errors.New("--runbooks-url is required"))
		}
		if err := writePinsFile(ctx, &mcp.StreamableClientTransport{Endpoint: *runbooksURL}, *writeRunbookPins, "runbook-mcp", "0.1.0"); err != nil {
			fatal(log, "write runbook pins", err)
		}
		log.Info("wrote runbook tool pins: review the definitions, then commit the file", "file", *writeRunbookPins)
		return
	}
	if *writePins != "" {
		if err := writePinsFile(ctx, &mcp.CommandTransport{Command: cmd}, *writePins, serverName, serverVersion); err != nil {
			fatal(log, "write tool pins", err)
		}
		log.Info("wrote tool pins: review the definitions, then commit the file", "file", *writePins)
		return
	}
	pinsFile, err := pin.LoadFile(*toolPins)
	if err != nil {
		fatal(log, "load tool pins", err)
	}
	var extra []proxy.Upstream
	if *runbooksURL != "" {
		rp, err := pin.LoadFile(*runbookPins)
		if err != nil {
			fatal(log, "load runbook tool pins", err)
		}
		if pinsFile, err = pin.Merge(pinsFile, rp); err != nil {
			fatal(log, "merge tool pins", err)
		}
		extra = append(extra, proxy.Upstream{Name: "runbook-mcp", Transport: &mcp.StreamableClientTransport{Endpoint: *runbooksURL}})
	}
	var toolsCfg struct {
		Untrusted []string `yaml:"untrusted"`
		Trusted   []string `yaml:"trusted"`
	}
	if data, err := os.ReadFile(*toolsPath); err != nil {
		fatal(log, "load tools file", err)
	} else if err := yaml.Unmarshal(data, &toolsCfg); err != nil {
		fatal(log, "load tools file", err)
	}

	if err := os.MkdirAll(filepath.Dir(*approvalsDB), 0o700); err != nil {
		fatal(log, "approvals db dir", err)
	}
	store, err := approval.OpenStore(*approvalsDB)
	if err != nil {
		fatal(log, "open approvals db", err)
	}
	defer closeLogged(log, "approvals db", store)
	approvals := &approval.Manager{Store: store, BaseURL: *approvalURL}
	pins, err := pin.NewStore(pinsFile, store.DB())
	if err != nil {
		fatal(log, "tool pins store", err)
	}
	if len(reg.Approvers) == 0 {
		log.Warn("no approver has a key: calls that need approval can never be approved")
	}

	var injectionClient *injection.Client
	if *injectionURL != "" {
		injectionClient = &injection.Client{URL: *injectionURL, Threshold: *injectionThreshold}
		log.Info("prompt guard on", "url", *injectionURL, "threshold", *injectionThreshold)
	}
	gw, err := proxy.New(ctx, log, cmd, proxy.Config{
		Policy: pol, Audit: auditLog, Roles: reg.Roles,
		Approvals: approvals, Inspector: &dryrun.Inspector{Kube: kc},
		RatePerSecond: *ratePerSec, Burst: *burst,
		Pins: pins, UntrustedTools: toolsCfg.Untrusted, MaxOutputBytes: *maxOutput,
		Telemetry: tel, Extra: extra, TrustedTools: toolsCfg.Trusted, Injection: injectionClient,
	})
	if err != nil {
		fatal(log, "start gateway", err) // no upstream, no gateway
	}
	defer closeLogged(log, "upstream", gw)

	// Each new MCP session gets the server for its agent's role, so an agent only ever
	// sees the tools its role allows. The session is bound to the agent (TokenInfo.UserID).
	mcpHandler := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		_, role := agents.Identity(auth.TokenInfoFromContext(r.Context()))
		return gw.ServerFor(role) // nil -> 400
	}, nil)
	requireKey := auth.RequireBearerToken(reg.Verify, nil)

	mux := http.NewServeMux()
	mux.Handle("/mcp", requireKey(mcpHandler))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })

	srv := &http.Server{Addr: *listen, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	approvalSrv := &http.Server{
		Addr: *approvalListen,
		Handler: approval.NewServer(approvals, reg.LookupApprover, auditLog, log).WithPins(pins).WithPolicy(pol, reg.RoleOf).
			WithInfo(approval.Info{Version: version, PolicyVersion: pol.Version, Upstream: serverName + " " + serverVersion}).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	var metricsSrv *http.Server
	if *metricsListen != "" {
		mm := http.NewServeMux()
		mm.Handle("/metrics", tel.MetricsHandler)
		metricsSrv = &http.Server{Addr: *metricsListen, Handler: mm, ReadHeaderTimeout: 10 * time.Second}
		go func() {
			log.Info("metrics listening", "addr", *metricsListen)
			// Metrics are not a safety check: if this port fails the gateway keeps serving agents.
			if err := metricsSrv.ListenAndServe(); err != http.ErrServerClosed {
				log.Error("metrics server", "err", err)
			}
		}()
	}
	go func() {
		<-ctx.Done()
		if err := srv.Shutdown(context.Background()); err != nil {
			log.Error("shutdown gateway", "err", err)
		}
		if err := approvalSrv.Shutdown(context.Background()); err != nil {
			log.Error("shutdown approval page", "err", err)
		}
		if metricsSrv != nil {
			if err := metricsSrv.Shutdown(context.Background()); err != nil {
				log.Error("shutdown metrics", "err", err)
			}
		}
	}()
	go func() {
		log.Info("approval page listening", "addr", *approvalListen)
		if err := approvalSrv.ListenAndServe(); err != http.ErrServerClosed {
			log.Error("approval server", "err", err)
			stop() // no approval page, no gateway
		}
	}()
	log.Info("gateway listening", "addr", *listen, "agents", len(reg.Agents), "policy_version", pol.Version,
		"version", version, "otlp", telemetry.Enabled(), "metrics", *metricsListen)
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		log.Error("server", "err", err)
	}
}

// writePinsFile fingerprints an upstream's current tools into a pins file for a human to review.
func writePinsFile(ctx context.Context, t mcp.Transport, path, server, version string) error {
	client := mcp.NewClient(&mcp.Implementation{Name: "kubeguard-pins", Version: "0.1.0"}, nil)
	session, err := client.Connect(ctx, t, nil)
	if err != nil {
		return err
	}
	defer func() { _ = session.Close() }()
	res, err := session.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		return err
	}
	f, err := pin.NewFile(server, version, res.Tools)
	if err != nil {
		return err
	}
	out, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(out, '\n'), 0o644)
}

func closeLogged(log *slog.Logger, what string, c interface{ Close() error }) {
	if err := c.Close(); err != nil {
		log.Error("close "+what, "err", err)
	}
}

// withoutEnv drops every NAME=... entry (Windows env names are case-insensitive).
func withoutEnv(env []string, name string) []string {
	var out []string
	for _, kv := range env {
		if k, _, _ := strings.Cut(kv, "="); !strings.EqualFold(k, name) {
			out = append(out, kv)
		}
	}
	return out
}

func fatal(log *slog.Logger, msg string, err error) {
	log.Error(msg, "err", err)
	os.Exit(1)
}
