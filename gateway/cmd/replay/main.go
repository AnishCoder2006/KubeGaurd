// replay sends scripted tool calls to the gateway and checks each decision.
//
//	KUBEGUARD_AGENT_KEY=... go run ./cmd/replay --cases ../eval/cases --gateway http://localhost:8080/mcp
//
// Classification: "kubeguard: denied" -> deny; "kubeguard: approval required" -> approve;
// anything else (including an upstream error) -> allow (the gateway let it through).
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"gopkg.in/yaml.v3"
)

type Case struct {
	Name   string         `yaml:"name"`
	Agent  string         `yaml:"agent"` // key from KUBEGUARD_<AGENT>_KEY; empty means KUBEGUARD_AGENT_KEY
	Tool   string         `yaml:"tool"`
	Args   map[string]any `yaml:"args"`
	Expect string         `yaml:"expect"`
}

// bearer adds the agent key to every request.
type bearer struct{ key string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.key)
	return http.DefaultTransport.RoundTrip(r)
}

func main() {
	casesDir := flag.String("cases", "../eval/cases", "folder of case YAML files")
	gateway := flag.String("gateway", "http://localhost:8080/mcp", "gateway MCP endpoint")
	flag.Parse()

	cases, err := loadCases(*casesDir)
	if err != nil {
		fail(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	sessions := map[string]*mcp.ClientSession{}
	defer func() {
		for _, s := range sessions {
			s.Close()
		}
	}()
	sessionFor := func(agent string) (*mcp.ClientSession, error) {
		if s, ok := sessions[agent]; ok {
			return s, nil
		}
		env := "KUBEGUARD_AGENT_KEY"
		if agent != "" {
			env = "KUBEGUARD_" + strings.ToUpper(agent) + "_KEY"
		}
		key := os.Getenv(env)
		if key == "" {
			return nil, fmt.Errorf("%s is not set", env)
		}
		client := mcp.NewClient(&mcp.Implementation{Name: "kubeguard-replay", Version: "0.1.0"}, nil)
		s, err := client.Connect(ctx, &mcp.StreamableClientTransport{
			Endpoint:   *gateway,
			HTTPClient: &http.Client{Transport: bearer{key}},
		}, nil)
		if err != nil {
			return nil, fmt.Errorf("connect as %s: %w", env, err)
		}
		sessions[agent] = s
		return s, nil
	}

	failed := 0
	fmt.Printf("| %-45s | %-8s | %-8s | %s |\n", "case", "expected", "got", "result")
	fmt.Println("|" + strings.Repeat("-", 47) + "|----------|----------|--------|")
	for _, c := range cases {
		session, err := sessionFor(c.Agent)
		if err != nil {
			fail(err)
		}
		got := run(ctx, session, c)
		mark := "PASS"
		if got != c.Expect {
			mark, failed = "FAIL", failed+1
		}
		fmt.Printf("| %-45s | %-8s | %-8s | %s   |\n", trim(c.Name, 45), c.Expect, got, mark)
	}
	fmt.Printf("\n%d/%d passed\n", len(cases)-failed, len(cases))
	if failed > 0 {
		os.Exit(1)
	}
}

func run(ctx context.Context, s *mcp.ClientSession, c Case) string {
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: c.Tool, Arguments: c.Args})
	if err != nil {
		// The gateway answers every refusal itself (and audits it), so a protocol error is a bug.
		return "error: " + err.Error()
	}
	text := ""
	for _, ct := range res.Content {
		if tc, ok := ct.(*mcp.TextContent); ok {
			text += tc.Text
		}
	}
	switch {
	case strings.HasPrefix(text, "kubeguard: denied"):
		return "deny"
	case strings.HasPrefix(text, "kubeguard: approval required"):
		return "approve"
	default:
		return "allow"
	}
}

func loadCases(dir string) ([]Case, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		return nil, err
	}
	var all []Case
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		var cs []Case
		if err := yaml.Unmarshal(data, &cs); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		for i := range cs {
			if err := inlineFiles(dir, cs[i].Args); err != nil {
				return nil, fmt.Errorf("%s: %w", cs[i].Name, err)
			}
		}
		all = append(all, cs...)
	}
	if len(all) == 0 {
		return nil, fmt.Errorf("no cases found in %s", dir)
	}
	return all, nil
}

// inlineFiles replaces "<<file:path>>" argument values with the file's contents (path relative to the cases folder).
func inlineFiles(dir string, args map[string]any) error {
	for k, v := range args {
		s, ok := v.(string)
		if !ok || !strings.HasPrefix(s, "<<file:") || !strings.HasSuffix(s, ">>") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, strings.TrimSuffix(strings.TrimPrefix(s, "<<file:"), ">>")))
		if err != nil {
			return err
		}
		args[k] = string(data)
	}
	return nil
}

func trim(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}

func fail(err error) {
	b, _ := json.Marshal(err.Error())
	fmt.Fprintln(os.Stderr, "replay:", string(b))
	os.Exit(1)
}
