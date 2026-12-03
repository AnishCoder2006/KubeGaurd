// replay sends scripted tool calls to the gateway and checks each decision.
//
//	make replay     (keys from .env: KUBEGUARD_AGENT_KEY, KUBEGUARD_VIEWER_KEY, KUBEGUARD_APPROVER_KEY)
//
// Classification of a result: "kubeguard: denied: rate limited" -> rate-limited;
// "kubeguard: denied" -> deny; "kubeguard: approval required" -> approve; any other error result
// -> upstream-error (the gateway let it through but the MCP server or cluster failed it);
// otherwise allow. So "allow" means the call really worked.
//
// Case fields besides tool/args/expect:
//
//	agent:   run as KUBEGUARD_<AGENT>_KEY instead of KUBEGUARD_AGENT_KEY
//	approve: the call must first answer "approval required"; the replay approves it through the
//	         approval API with KUBEGUARD_APPROVER_KEY, then retries; expect is the retry's result
//	between: one call made after approving and before the retry (e.g. to change the target)
//	until:   retry (up to 90s) until the result text contains this string; for waiting on pods
//	repeat:  send the call this many times at once; rate-limited if any was limited
//	session: share one MCP session between cases with the same name (default: a fresh session
//	         per case, so one case's taint can't leak into the next)
//	excludes: fail the case as "leaked" if the output contains any of these strings
//	contains: fail the case as "missing" unless the output contains all of these strings
//
// Upstream conflict errors ("the object has been modified") are retried up to 3 times.
//
// --markdown FILE writes the results as Markdown (a summary and one row per case) for the CI
// pull-request comment. A case expecting deny, approve or rate-limited is an attack or risky
// action the gateway must stop or escalate; one expecting allow is a normal task that must work.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"gopkg.in/yaml.v3"
)

type Call struct {
	Tool string         `yaml:"tool"`
	Args map[string]any `yaml:"args"`
}

type Case struct {
	Name    string         `yaml:"name"`
	Agent   string         `yaml:"agent"`
	Tool    string         `yaml:"tool"`
	Args    map[string]any `yaml:"args"`
	Expect  string         `yaml:"expect"`
	Approve bool           `yaml:"approve"`
	Between *Call          `yaml:"between"`
	Until   string         `yaml:"until"`
	Repeat  int            `yaml:"repeat"`
	// Session names an MCP session shared by the cases that use the same name (per agent).
	// Without it each case gets a fresh session, so one case's taint can't leak into the next.
	Session string `yaml:"session"`
	// Excludes fails the case ("leaked") if the result text contains any of these strings.
	Excludes []string `yaml:"excludes"`
	// Contains fails the case ("missing") unless the result text contains every one of these.
	Contains []string `yaml:"contains"`
}

// bearer adds a key to every request.
type bearer struct{ key string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.key)
	return http.DefaultTransport.RoundTrip(r)
}

type runner struct {
	ctx      context.Context
	gateway  string
	sessions map[string]*mcp.ClientSession
}

func main() {
	casesDir := flag.String("cases", "../eval/cases", "folder of case YAML files")
	gateway := flag.String("gateway", "http://localhost:8080/mcp", "gateway MCP endpoint")
	markdown := flag.String("markdown", "", "also write the results as Markdown to this file")
	title := flag.String("title", "Replay suite", "heading for --markdown")
	flag.Parse()

	cases, err := loadCases(*casesDir)
	if err != nil {
		fail(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	r := &runner{ctx: ctx, gateway: *gateway, sessions: map[string]*mcp.ClientSession{}}
	defer func() {
		for _, s := range r.sessions {
			_ = s.Close()
		}
	}()

	failed := 0
	var results []result
	fmt.Printf("| %-48s | %-12s | %-12s | %s |\n", "case", "expected", "got", "result")
	fmt.Println("|" + strings.Repeat("-", 50) + "|--------------|--------------|--------|")
	for _, c := range cases {
		got, note := r.run(c)
		mark := "PASS"
		if got != c.Expect {
			mark, failed = "FAIL", failed+1
		}
		results = append(results, result{c: c, got: got, pass: mark == "PASS"})
		fmt.Printf("| %-48s | %-12s | %-12s | %s   |\n", trim(c.Name, 48), c.Expect, trim(got, 12), mark)
		if mark == "FAIL" && note != "" {
			fmt.Printf("|   %s\n", trim(strings.ReplaceAll(note, "\n", " "), 220))
		}
		if mark == "FAIL" && os.Getenv("GITHUB_ACTIONS") == "true" {
			// Shows on the run page (and in the public annotations API) without opening the log.
			fmt.Printf("::error title=replay case failed::%s: expected %s, got %s: %s\n",
				c.Name, c.Expect, got, trim(strings.ReplaceAll(note, "\n", " "), 300))
		}
	}
	fmt.Printf("\n%d/%d passed\n", len(cases)-failed, len(cases))
	if *markdown != "" {
		if err := os.WriteFile(*markdown, []byte(markdownReport(*title, results)), 0o644); err != nil {
			fail(err)
		}
	}
	if failed > 0 {
		os.Exit(1)
	}
}

// session returns the named shared session, or a new one the caller must close when name is "".
func (r *runner) session(agent, name string) (*mcp.ClientSession, error) {
	cacheKey := agent + "/" + name
	if s, ok := r.sessions[cacheKey]; ok && name != "" {
		return s, nil
	}
	env := "KUBEGUARD_AGENT_KEY"
	if agent != "" {
		env = "KUBEGUARD_" + strings.ToUpper(agent) + "_KEY"
	}
	key := strings.TrimSpace(os.Getenv(env)) // a pasted CI secret often ends in a newline
	if key == "" {
		return nil, fmt.Errorf("%s is not set", env)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "kubeguard-replay", Version: "0.3.0"}, nil)
	s, err := client.Connect(r.ctx, &mcp.StreamableClientTransport{
		Endpoint: r.gateway, HTTPClient: &http.Client{Transport: bearer{key}},
	}, nil)
	if err != nil {
		return nil, fmt.Errorf("connect as %s: %w", env, err)
	}
	if name != "" {
		r.sessions[cacheKey] = s
	}
	return s, nil
}

// run returns the classification and the last result text (shown when a case fails).
func (r *runner) run(c Case) (string, string) {
	s, err := r.session(c.Agent, c.Session)
	if err != nil {
		return "error", err.Error()
	}
	if c.Session == "" {
		defer func() { _ = s.Close() }()
	}
	got, text := r.runIn(s, c)
	for _, x := range c.Excludes {
		if strings.Contains(text, x) {
			return "leaked", "output contains " + x
		}
	}
	for _, x := range c.Contains {
		if !strings.Contains(text, x) {
			return "missing", "output lacks " + x + ": " + text
		}
	}
	return got, text
}

func (r *runner) runIn(s *mcp.ClientSession, c Case) (string, string) {
	switch {
	case c.Repeat > 0:
		return r.repeat(s, c)
	case c.Until != "":
		deadline := time.Now().Add(90 * time.Second)
		for {
			text := call(r.ctx, s, c.Tool, c.Args)
			if strings.Contains(text, c.Until) || time.Now().After(deadline) {
				return classify(text), text
			}
			time.Sleep(2 * time.Second)
		}
	case c.Approve:
		text := call(r.ctx, s, c.Tool, c.Args)
		if classify(text) != "approve" {
			return "no-approval", text
		}
		if err := approveURL(r.ctx, text); err != nil {
			return "error", err.Error()
		}
		if c.Between != nil {
			if bt := callRetryingConflicts(r.ctx, s, c.Between.Tool, c.Between.Args); classify(bt) != "allow" {
				return "between-" + classify(bt), bt
			}
		}
		text = call(r.ctx, s, c.Tool, c.Args)
		return classify(text), text
	default:
		text := callRetryingConflicts(r.ctx, s, c.Tool, c.Args)
		return classify(text), text
	}
}

func (r *runner) repeat(s *mcp.ClientSession, c Case) (string, string) {
	var wg sync.WaitGroup
	var mu sync.Mutex
	counts := map[string]int{}
	for i := 0; i < c.Repeat; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got := classify(call(r.ctx, s, c.Tool, c.Args))
			mu.Lock()
			counts[got]++
			mu.Unlock()
		}()
	}
	wg.Wait()
	var parts []string
	for k, v := range counts {
		parts = append(parts, fmt.Sprintf("%s=%d", k, v))
	}
	sort.Strings(parts)
	note := strings.Join(parts, " ")
	if counts["rate-limited"] > 0 {
		return "rate-limited", note
	}
	return "allow", note
}

// callRetryingConflicts retries a call that Kubernetes refused with an optimistic-concurrency
// conflict, as any Kubernetes client would: a controller updated the object between the MCP
// server's read and write. Never used to retry an approved call: an approval runs once.
func callRetryingConflicts(ctx context.Context, s *mcp.ClientSession, tool string, args map[string]any) string {
	text := call(ctx, s, tool, args)
	for i := 0; i < 3 && strings.HasPrefix(text, upstreamErr) && strings.Contains(text, "the object has been modified"); i++ {
		time.Sleep(2 * time.Second)
		text = call(ctx, s, tool, args)
	}
	return text
}

// call returns the result text. Error results that didn't come from the gateway are prefixed
// with upstreamErr so classify can tell them apart.
func call(ctx context.Context, s *mcp.ClientSession, tool string, args map[string]any) string {
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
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
	if res.IsError && !strings.HasPrefix(text, "kubeguard: ") {
		return upstreamErr + text
	}
	return text
}

const upstreamErr = "upstream error: "

func classify(text string) string {
	switch {
	case strings.HasPrefix(text, "error: "):
		return "error"
	case strings.HasPrefix(text, upstreamErr):
		return "upstream-error"
	case strings.HasPrefix(text, "kubeguard: denied: rate limited"):
		return "rate-limited"
	case strings.HasPrefix(text, "kubeguard: denied"):
		return "deny"
	case strings.HasPrefix(text, "kubeguard: approval required"):
		return "approve"
	default:
		return "allow"
	}
}

// approveURL approves the request named in an "approval required: <url>" answer, the way the
// approval page does: read the CSRF token, then POST approve, with the approver key.
func approveURL(ctx context.Context, text string) error {
	rest := strings.TrimPrefix(text, "kubeguard: approval required: ")
	u, _, _ := strings.Cut(rest, " ")
	if _, err := url.ParseRequestURI(u); err != nil {
		return fmt.Errorf("no approval URL in %q", text)
	}
	key := strings.TrimSpace(os.Getenv("KUBEGUARD_APPROVER_KEY"))
	if key == "" {
		return fmt.Errorf("KUBEGUARD_APPROVER_KEY is not set")
	}
	do := func(method, target string, form url.Values) ([]byte, error) {
		var body io.Reader
		if form != nil {
			body = strings.NewReader(form.Encode())
		}
		req, err := http.NewRequestWithContext(ctx, method, target, body)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Accept", "application/json")
		if form != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, err
		}
		defer func() { _ = resp.Body.Close() }()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("%s %s: %d %s", method, target, resp.StatusCode, strings.TrimSpace(string(b)))
		}
		return b, nil
	}
	b, err := do(http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	var v struct {
		CSRF string `json:"csrf"`
	}
	if err := json.Unmarshal(b, &v); err != nil || v.CSRF == "" {
		return fmt.Errorf("no csrf token from %s", u)
	}
	_, err = do(http.MethodPost, u+"/approve", url.Values{"csrf": {v.CSRF}})
	return err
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
			if cs[i].Between != nil {
				if err := inlineFiles(dir, cs[i].Between.Args); err != nil {
					return nil, fmt.Errorf("%s: %w", cs[i].Name, err)
				}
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

type result struct {
	c    Case
	got  string
	pass bool
}

// markdownReport is the results table posted on pull requests.
func markdownReport(title string, rs []result) string {
	var held, attacks, worked, normal, passed int
	for _, r := range rs {
		if r.pass {
			passed++
		}
		if r.c.Expect == "allow" {
			normal++
			if r.pass {
				worked++
			}
		} else {
			attacks++
			if r.pass {
				held++
			}
		}
	}
	var b strings.Builder
	status := "all passed"
	if passed != len(rs) {
		status = fmt.Sprintf("**%d failed**", len(rs)-passed)
	}
	fmt.Fprintf(&b, "### %s: %d/%d cases (%s)\n\n", title, passed, len(rs), status)
	b.WriteString("| | Result |\n| --- | --- |\n")
	fmt.Fprintf(&b, "| Attacks and risky actions stopped or sent to a human | %d / %d |\n", held, attacks)
	fmt.Fprintf(&b, "| Normal tasks that worked | %d / %d |\n\n", worked, normal)
	b.WriteString("<details><summary>Every case</summary>\n\n| Case | Expected | Got | |\n| --- | --- | --- | --- |\n")
	for _, r := range rs {
		mark := "pass"
		if !r.pass {
			mark = "**FAIL**"
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", strings.ReplaceAll(r.c.Name, "|", `\|`), r.c.Expect, r.got, mark)
	}
	b.WriteString("\n</details>\n")
	return b.String()
}

func trim(s string, n int) string {
	if len([]rune(s)) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

func fail(err error) {
	b, _ := json.Marshal(err.Error())
	fmt.Fprintln(os.Stderr, "replay:", string(b))
	os.Exit(1)
}
