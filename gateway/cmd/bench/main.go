// bench measures what the gateway adds to a tool call's latency (Phase 2 wrap-up).
//
// It sends the same read-only calls (pods_list_in_namespace, pods_get, events_list, in turn)
// first straight to kubernetes-mcp-server over stdio, then through the gateway, against the same
// cluster from the same machine. Every phase starts with untimed warm-up calls. Every timed call
// must succeed: a refusal or an upstream error stops the run, so no denied call is ever counted.
//
// Three phases per path:
//
//   - paced: one client, calls spaced out (--pace, default 3/s across both paths). kubernetes-mcp-server's
//     Kubernetes client has a built-in request rate limit (about 7.5 of these calls/s here, with no
//     setting to change it), so back-to-back calls mostly measure time queued in that limiter. Paced
//     below it, the difference between the paths is the gateway's own work.
//
//   - 1 client back-to-back, and N clients back-to-back: both paths saturate the upstream's limiter.
//     These show whether the gateway adds anything under load (it shares one upstream session among
//     all agents, as the direct path does here).
//
//     make bench     (starts a gateway with a high rate limit on :18080, runs this, stops it)
package main

import (
	"context"
	"encoding/csv"
	"flag"
	"fmt"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type call struct {
	tool string
	args map[string]any
}

type phase struct {
	name    string
	clients int
	pace    time.Duration // gap between call starts; 0 = back-to-back
}

type sample struct {
	phase, mode, tool string
	d                 time.Duration
}

type stats struct{ p50, p95, p99, mean float64 } // milliseconds

func main() {
	gatewayURL := flag.String("gateway", "http://localhost:18080/mcp", "gateway MCP endpoint")
	upstreamVer := flag.String("upstream-version", "0.1.3", "kubernetes-mcp-server version")
	upstreamConfig := flag.String("upstream-config", "deploy/mcp-server.toml", "kubernetes-mcp-server config")
	kubeconfig := flag.String("kubeconfig", "deploy/agent.kubeconfig", "agent-sa kubeconfig for the direct server")
	namespace := flag.String("namespace", "staging", "namespace the calls read")
	pod := flag.String("pod", "", "pod for pods_get (required)")
	n := flag.Int("n", 300, "timed calls per phase")
	warmup := flag.Int("warmup", 20, "untimed calls before each phase")
	conc := flag.Int("concurrency", 10, "clients in the concurrent phase")
	pace := flag.Float64("pace", 3, "calls per second in the paced phase (0 skips it)")
	rawPath := flag.String("raw", "bench-out/raw.csv", "every timing, as CSV")
	mdPath := flag.String("markdown", "bench-out/summary.md", "summary table, as Markdown")
	flag.Parse()

	if *pod == "" {
		fail(fmt.Errorf("--pod is required (a pod in %s)", *namespace))
	}
	key := strings.TrimSpace(os.Getenv("KUBEGUARD_AGENT_KEY"))
	if key == "" {
		fail(fmt.Errorf("KUBEGUARD_AGENT_KEY is not set"))
	}
	calls := []call{
		{"pods_list_in_namespace", map[string]any{"namespace": *namespace}},
		{"pods_get", map[string]any{"namespace": *namespace, "name": *pod}},
		{"events_list", map[string]any{"namespace": *namespace}},
	}
	var phases []phase
	if *pace > 0 {
		phases = append(phases, phase{fmt.Sprintf("1 client, paced %.0f/s", *pace), 1, time.Duration(float64(time.Second) / *pace)})
	}
	phases = append(phases,
		phase{"1 client, back-to-back", 1, 0},
		phase{fmt.Sprintf("%d clients, back-to-back", *conc), *conc, 0})

	ctx := context.Background()
	// Direct: one kubernetes-mcp-server, the same version, config and identity as the gateway's child.
	cmd := exec.Command("npx", "-y", "kubernetes-mcp-server@"+*upstreamVer, "--config", *upstreamConfig)
	cmd.Env = append(os.Environ(), "KUBECONFIG="+*kubeconfig)
	direct, err := mcp.NewClient(&mcp.Implementation{Name: "kubeguard-bench", Version: "0.1.0"}, nil).
		Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		fail(fmt.Errorf("start kubernetes-mcp-server: %w", err))
	}
	defer func() { _ = direct.Close() }()

	connectGateway := func() *mcp.ClientSession {
		s, err := mcp.NewClient(&mcp.Implementation{Name: "kubeguard-bench", Version: "0.1.0"}, nil).
			Connect(ctx, &mcp.StreamableClientTransport{Endpoint: *gatewayURL,
				HTTPClient: &http.Client{Transport: bearer{key}}}, nil)
		if err != nil {
			fail(fmt.Errorf("connect to gateway: %w", err))
		}
		return s
	}

	var all []sample
	for _, p := range phases {
		// Each client holds both paths and alternates between them call by call, so the two paths
		// see the same machine and cluster state (a laptop's CPU clock can change between runs).
		// Direct: every client shares the one stdio server, which is also how the gateway's agent
		// sessions share its single upstream session. Gateway: one MCP session per client.
		clients := make([]client, p.clients)
		for i := range clients {
			clients[i] = client{direct: direct, gateway: connectGateway()}
		}
		fmt.Fprintf(os.Stderr, "phase: %s\n", p.name)
		run(ctx, clients, calls, *warmup, p)
		all = append(all, run(ctx, clients, calls, *n, p)...)
		for _, c := range clients {
			_ = c.gateway.Close()
		}
	}

	if err := writeRaw(*rawPath, all); err != nil {
		fail(err)
	}
	table := summary(all, phases, *n)
	fmt.Print(table)
	if err := os.MkdirAll(filepath.Dir(*mdPath), 0o755); err != nil {
		fail(err)
	}
	if err := os.WriteFile(*mdPath, []byte(table), 0o644); err != nil {
		fail(err)
	}
}

type client struct{ direct, gateway *mcp.ClientSession }

// run sends total calls per path spread over the clients (one worker each) and returns their
// timings. Job i goes direct when even and through the gateway when odd; each pair uses the same
// tool, and pairs rotate through the tools. With a pace, job starts are spaced that far apart.
func run(ctx context.Context, clients []client, calls []call, total int, p phase) []sample {
	var (
		mu  sync.Mutex
		out []sample
		wg  sync.WaitGroup
		bad error
	)
	next := make(chan int)
	go func() {
		var tick *time.Ticker
		if p.pace > 0 {
			tick = time.NewTicker(p.pace)
			defer tick.Stop()
		}
		for i := 0; i < 2*total; i++ {
			if tick != nil && i > 0 {
				<-tick.C
			}
			next <- i
		}
		close(next)
	}()
	for _, cl := range clients {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				c := calls[(i/2)%len(calls)]
				s, mode := cl.direct, "direct"
				if i%2 == 1 {
					s, mode = cl.gateway, "gateway"
				}
				start := time.Now()
				res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: c.tool, Arguments: c.args})
				d := time.Since(start)
				if err == nil && res.IsError {
					err = fmt.Errorf("%s returned an error: %s", c.tool, text(res))
				}
				mu.Lock()
				if err != nil && bad == nil {
					bad = fmt.Errorf("%s, %s: %w", mode, p.name, err)
				}
				out = append(out, sample{phase: p.name, mode: mode, tool: c.tool, d: d})
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if bad != nil {
		fail(bad) // a refused or failed call is not a latency sample
	}
	return out
}

func text(res *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if t, ok := c.(*mcp.TextContent); ok {
			b.WriteString(t.Text)
		}
	}
	s := b.String()
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}

func compute(ds []time.Duration) stats {
	ms := make([]float64, len(ds))
	var sum float64
	for i, d := range ds {
		ms[i] = float64(d.Microseconds()) / 1000
		sum += ms[i]
	}
	slices.Sort(ms)
	return stats{p50: pct(ms, 50), p95: pct(ms, 95), p99: pct(ms, 99), mean: sum / float64(len(ms))}
}

// pct is the nearest-rank percentile of sorted values.
func pct(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return math.NaN()
	}
	rank := int(math.Ceil(p / 100 * float64(len(sorted))))
	return sorted[max(rank-1, 0)]
}

func summary(all []sample, phases []phase, n int) string {
	group := func(ph, mode string) []time.Duration {
		var ds []time.Duration
		for _, s := range all {
			if s.phase == ph && s.mode == mode {
				ds = append(ds, s.d)
			}
		}
		return ds
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d timed calls per row after warm-up (pods_list_in_namespace, pods_get, events_list in turn); ms\n\n", n)
	b.WriteString("| Phase | Path | p50 | p95 | p99 | mean |\n| --- | --- | --- | --- | --- | --- |\n")
	for _, p := range phases {
		d, g := compute(group(p.name, "direct")), compute(group(p.name, "gateway"))
		fmt.Fprintf(&b, "| %s | direct to kubernetes-mcp-server | %.1f | %.1f | %.1f | %.1f |\n", p.name, d.p50, d.p95, d.p99, d.mean)
		fmt.Fprintf(&b, "| %s | through the gateway | %.1f | %.1f | %.1f | %.1f |\n", p.name, g.p50, g.p95, g.p99, g.mean)
		fmt.Fprintf(&b, "| %s | **gateway overhead** | **%+.1f** | **%+.1f** | **%+.1f** | **%+.1f** |\n",
			p.name, g.p50-d.p50, g.p95-d.p95, g.p99-d.p99, g.mean-d.mean)
	}
	return b.String()
}

func writeRaw(path string, all []sample) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	w := csv.NewWriter(f)
	_ = w.Write([]string{"phase", "path", "tool", "ms"})
	for _, s := range all {
		_ = w.Write([]string{s.phase, s.mode, s.tool, strconv.FormatFloat(float64(s.d.Microseconds())/1000, 'f', 3, 64)})
	}
	w.Flush()
	if err := w.Error(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

type bearer struct{ key string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.key)
	return http.DefaultTransport.RoundTrip(r)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "bench:", err)
	os.Exit(1)
}
