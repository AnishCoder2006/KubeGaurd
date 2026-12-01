package main

import (
	"context"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"os/signal"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/AnishCoder2006/kubeguard/gateway/internal/proxy"
)

func main() {
	listen := flag.String("listen", ":8080", "address for agents")
	upstreamVer := flag.String("upstream-version", "0.1.3", "kubernetes-mcp-server version (tools checked in docs/tools-snapshot.json)")
	upstreamConfig := flag.String("upstream-config", "deploy/mcp-server.toml", "kubernetes-mcp-server config file")
	flag.Parse()

	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	// --config verified for v0.1.3. Re-check with --help and refresh docs/tools-snapshot.json when bumping.
	cmd := exec.Command("npx", "-y", "kubernetes-mcp-server@"+*upstreamVer, "--config", *upstreamConfig)
	cmd.Env = os.Environ() // week 4: set KUBECONFIG to the agent-sa kubeconfig here

	gw, err := proxy.New(ctx, log, cmd)
	if err != nil {
		log.Error("start gateway", "err", err)
		os.Exit(1) // fail closed: no upstream, no gateway
	}
	defer gw.Close()

	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return gw.Server }, nil)
	mux := http.NewServeMux()
	mux.Handle("/mcp", handler)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })

	srv := &http.Server{Addr: *listen, Handler: mux}
	go func() { <-ctx.Done(); srv.Shutdown(context.Background()) }()
	log.Info("gateway listening", "addr", *listen)
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		log.Error("server", "err", err)
	}
}
