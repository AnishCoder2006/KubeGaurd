// Package proxy mirrors the tools of an upstream MCP server and forwards calls to it.
// Week 1: plain pass-through. Weeks 2-4 add normalize -> policy -> approval at the HOOK.
package proxy

import (
	"context"
	"fmt"
	"log/slog"
	"os/exec"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type Gateway struct {
	Server   *mcp.Server
	upstream *mcp.ClientSession
	log      *slog.Logger
}

// New starts the upstream MCP server as a stdio child process and mirrors its tools.
func New(ctx context.Context, log *slog.Logger, cmd *exec.Cmd) (*Gateway, error) {
	client := mcp.NewClient(&mcp.Implementation{Name: "kubeguard-upstream", Version: "0.1.0"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		return nil, fmt.Errorf("connect upstream: %w", err)
	}

	g := &Gateway{
		Server:   mcp.NewServer(&mcp.Implementation{Name: "kubeguard", Version: "0.1.0"}, nil),
		upstream: session,
		log:      log,
	}

	tools, err := session.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		return nil, fmt.Errorf("list upstream tools: %w", err)
	}
	for _, t := range tools.Tools {
		g.Server.AddTool(t, g.forward(t.Name))
	}
	log.Info("mirrored upstream tools", "count", len(tools.Tools))
	return g, nil
}

func (g *Gateway) forward(name string) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		start := time.Now()
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()

		// HOOK: weeks 2-4 add normalize -> policy -> approval here, before forwarding.

		res, err := g.upstream.CallTool(ctx, &mcp.CallToolParams{
			Name:      name,
			Arguments: req.Params.Arguments,
		})
		g.log.Info("tools/call",
			"tool", name,
			"args", string(req.Params.Arguments),
			"ms", time.Since(start).Milliseconds(),
			"error", err != nil,
		)
		return res, err
	}
}

// Denied builds the error result every refusal uses. The replay client looks for this prefix.
func Denied(reason string) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{&mcp.TextContent{Text: "kubeguard: denied: " + reason}},
	}
}

func (g *Gateway) Close() error { return g.upstream.Close() }
