package proxy

import (
	"context"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// When this env var is set, the test binary acts as a fake upstream MCP server over stdio.
const fakeEnv = "KUBEGUARD_FAKE_UPSTREAM"

type echoArgs struct {
	Text string `json:"text"`
}

func TestMain(m *testing.M) {
	if os.Getenv(fakeEnv) == "1" {
		s := mcp.NewServer(&mcp.Implementation{Name: "fake-upstream", Version: "0.0.1"}, nil)
		mcp.AddTool(s, &mcp.Tool{Name: "echo", Description: "returns its input"},
			func(ctx context.Context, req *mcp.CallToolRequest, in echoArgs) (*mcp.CallToolResult, any, error) {
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "echo: " + in.Text}}}, nil, nil
			})
		if err := s.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestForwardsCalls(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), fakeEnv+"=1")
	gw, err := New(ctx, slog.New(slog.NewTextHandler(io.Discard, nil)), cmd)
	if err != nil {
		t.Fatal(err)
	}
	defer gw.Close()

	// Connect a client to the gateway's server in memory.
	ct, st := mcp.NewInMemoryTransports()
	if _, err := gw.Server.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.1"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	tools, err := cs.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 1 || tools.Tools[0].Name != "echo" {
		t.Fatalf("tools=%v err=%v", tools, err)
	}
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "echo", Arguments: map[string]any{"text": "hi"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Content[0].(*mcp.TextContent).Text; got != "echo: hi" {
		t.Fatalf("got %q", got)
	}
}
