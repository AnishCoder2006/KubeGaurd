package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/AnishCoder2006/kubeguard/gateway/internal/agents"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/approval"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/audit"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/dryrun"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/kube"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/policy"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/proxy"
)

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
	flag.Parse()

	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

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

	if err := os.MkdirAll(filepath.Dir(*approvalsDB), 0o700); err != nil {
		fatal(log, "approvals db dir", err)
	}
	store, err := approval.OpenStore(*approvalsDB)
	if err != nil {
		fatal(log, "open approvals db", err)
	}
	defer closeLogged(log, "approvals db", store)
	approvals := &approval.Manager{Store: store, BaseURL: *approvalURL}
	if len(reg.Approvers) == 0 {
		log.Warn("no approver has a key: calls that need approval can never be approved")
	}

	gw, err := proxy.New(ctx, log, cmd, proxy.Config{
		Policy: pol, Audit: auditLog, Roles: reg.Roles,
		Approvals: approvals, Inspector: &dryrun.Inspector{Kube: kc},
		RatePerSecond: *ratePerSec, Burst: *burst,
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
		Addr:              *approvalListen,
		Handler:           approval.NewServer(approvals, reg.LookupApprover, auditLog, log).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		if err := srv.Shutdown(context.Background()); err != nil {
			log.Error("shutdown gateway", "err", err)
		}
		if err := approvalSrv.Shutdown(context.Background()); err != nil {
			log.Error("shutdown approval page", "err", err)
		}
	}()
	go func() {
		log.Info("approval page listening", "addr", *approvalListen)
		if err := approvalSrv.ListenAndServe(); err != http.ErrServerClosed {
			log.Error("approval server", "err", err)
			stop() // no approval page, no gateway
		}
	}()
	log.Info("gateway listening", "addr", *listen, "agents", len(reg.Agents), "policy_version", pol.Version)
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		log.Error("server", "err", err)
	}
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
