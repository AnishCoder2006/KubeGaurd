package main

import (
	"context"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/AnishCoder2006/kubeguard/gateway/internal/agents"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/audit"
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
	agentKubeconfig := flag.String("agent-kubeconfig", "", "kubeconfig for agent-sa (make agent-kubeconfig); the MCP server acts as this identity")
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
	defer auditLog.Close()

	// --config verified for v0.1.3. Re-check with --help and refresh docs/tools-snapshot.json when bumping.
	cmd := exec.Command("npx", "-y", "kubernetes-mcp-server@"+*upstreamVer, "--config", *upstreamConfig)
	cmd.Env = os.Environ()
	if *agentKubeconfig != "" {
		// The MCP server acts as agent-sa, so RBAC and admission apply to everything it does.
		if _, err := os.Stat(*agentKubeconfig); err != nil {
			fatal(log, "agent kubeconfig (run make agent-kubeconfig)", err)
		}
		cmd.Env = append(withoutEnv(cmd.Env, "KUBECONFIG"), "KUBECONFIG="+*agentKubeconfig)
	} else {
		log.Warn("no --agent-kubeconfig: the MCP server uses your own kubeconfig, not agent-sa")
	}

	gw, err := proxy.New(ctx, log, cmd, proxy.Config{Policy: pol, Audit: auditLog, Roles: reg.Roles})
	if err != nil {
		fatal(log, "start gateway", err) // no upstream, no gateway
	}
	defer gw.Close()

	// Each new MCP session gets the server for its agent's role, so an agent only ever
	// sees the tools its role allows. The session is bound to the agent (TokenInfo.UserID).
	mcpHandler := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		_, role := agents.Identity(auth.TokenInfoFromContext(r.Context()))
		return gw.ServerFor(role) // nil -> 400
	}, nil)
	requireKey := auth.RequireBearerToken(reg.Verify, nil)

	mux := http.NewServeMux()
	mux.Handle("/mcp", requireKey(mcpHandler))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })

	srv := &http.Server{Addr: *listen, Handler: mux}
	go func() { <-ctx.Done(); srv.Shutdown(context.Background()) }()
	log.Info("gateway listening", "addr", *listen, "agents", len(reg.Agents), "policy_version", pol.Version)
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		log.Error("server", "err", err)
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
