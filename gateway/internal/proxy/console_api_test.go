package proxy

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/AnishCoder2006/kubeguard/gateway/internal/approval"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/audit"
)

// The console API on the approval server: approver keys only, read-only views of what the gateway
// did, and a live stream of audit entries.
func TestConsoleAPI(t *testing.T) {
	h := start(t)
	cs, err := h.connect(t, operatorKey)
	if err != nil {
		t.Fatal(err)
	}

	// Agent keys never reach the console API.
	if code, _, _ := h.page(t, "GET", "/api/v1/summary", operatorKey, nil); code != http.StatusUnauthorized {
		t.Fatalf("agent key on the console API: %d", code)
	}
	code, _, body := h.page(t, "GET", "/api/v1/whoami", approverKey, nil)
	if code != http.StatusOK || !strings.Contains(body, `"approver":"human"`) {
		t.Fatalf("whoami: %d %s", code, body)
	}

	// Subscribe before the calls, then make one call of each kind.
	stream := h.openEvents(t)
	call(t, cs, "pods_list_in_namespace", listStaging)                                                                       // allowed
	call(t, cs, "resources_get", map[string]any{"apiVersion": "v1", "kind": "Secret", "namespace": "staging", "name": "db"}) // denied
	call(t, cs, "pods_exec", execArgs)                                                                                       // held

	// Live: the three entries arrive in order, as they were written.
	var live []audit.Entry
	deadline := time.After(10 * time.Second)
	for len(live) < 3 {
		select {
		case e := <-stream:
			live = append(live, e)
		case <-deadline:
			t.Fatalf("live stream: got %d of 3 entries", len(live))
		}
	}
	if live[0].Tool != "pods_list_in_namespace" || live[1].Rule != "deny-secret-access" || live[2].Outcome != "approval-required" {
		t.Fatalf("live entries out of order or wrong: %+v", live)
	}

	var sum approval.Summary
	getJSON(t, h, "/api/v1/summary", &sum)
	if sum.Calls != 3 || sum.Allowed != 1 || sum.Denied != 1 || sum.Held != 1 || sum.PendingNow != 1 {
		t.Fatalf("summary: %+v", sum)
	}
	// The buckets add up to the totals, and the refusal is attributed to its rule.
	var b approval.Bucket
	for _, x := range sum.Series {
		b.Allowed, b.Held, b.Denied = b.Allowed+x.Allowed, b.Held+x.Held, b.Denied+x.Denied
	}
	if len(sum.Series) != 60 || b.Allowed != 1 || b.Held != 1 || b.Denied != 1 {
		t.Fatalf("series: %d buckets, totals %+v", len(sum.Series), b)
	}
	if len(sum.DenyRules) != 1 || sum.DenyRules[0] != (approval.RuleCount{Rule: "deny-secret-access", Count: 1}) {
		t.Fatalf("deny rules: %+v", sum.DenyRules)
	}
	if sum.ToolsPinned != len(fakeTools) {
		t.Fatalf("tools pinned: %d, want %d", sum.ToolsPinned, len(fakeTools))
	}
	if code, _, _ := h.page(t, "GET", "/api/v1/summary?buckets=0", approverKey, nil); code != http.StatusBadRequest {
		t.Fatalf("buckets=0: %d", code)
	}

	var denied []audit.Entry
	getJSON(t, h, "/api/v1/audit?decision=deny", &denied)
	if len(denied) != 1 || denied[0].Rule != "deny-secret-access" {
		t.Fatalf("audit filtered by decision: %+v", denied)
	}
	var found []audit.Entry
	getJSON(t, h, "/api/v1/audit?q=secret", &found) // free text matches the normalized target
	if len(found) != 1 {
		t.Fatalf("audit text search for 'secret': %d entries", len(found))
	}
	var all []audit.Entry
	getJSON(t, h, "/api/v1/audit?limit=2", &all)
	if len(all) != 2 || all[0].Outcome != "approval-required" {
		t.Fatalf("audit newest first with limit: %+v", all)
	}

	var verify struct {
		OK    bool `json:"ok"`
		Lines int  `json:"lines"`
	}
	getJSON(t, h, "/api/v1/audit/verify", &verify)
	if !verify.OK || verify.Lines != 3 {
		t.Fatalf("verify: %+v", verify)
	}

	var history []approval.Request
	getJSON(t, h, "/api/v1/approvals?state=all", &history)
	if len(history) != 1 || history[0].Tool != "pods_exec" || history[0].State != approval.Pending {
		t.Fatalf("approval history: %+v", history)
	}
	if code, _, _ := h.page(t, "GET", "/api/v1/approvals?state=bogus", approverKey, nil); code != http.StatusBadRequest {
		t.Fatalf("bad state: %d", code)
	}
}

func getJSON(t *testing.T, h *harness, path string, v any) {
	t.Helper()
	code, _, body := h.page(t, "GET", path, approverKey, nil)
	if code != http.StatusOK {
		t.Fatalf("GET %s: %d %s", path, code, body)
	}
	if err := json.Unmarshal([]byte(body), v); err != nil {
		t.Fatalf("GET %s: %v in %s", path, err, body)
	}
}

// openEvents subscribes to /api/v1/events and decodes "audit" events onto a channel.
func (h *harness) openEvents(t *testing.T) <-chan audit.Entry {
	t.Helper()
	req, _ := http.NewRequest("GET", h.approvalURL+"/api/v1/events", nil)
	req.Header.Set("Authorization", "Bearer "+approverKey)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if ct := resp.Header.Get("Content-Type"); resp.StatusCode != http.StatusOK || ct != "text/event-stream" {
		t.Fatalf("events: %d %s", resp.StatusCode, ct)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	out := make(chan audit.Entry, 16)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				var e audit.Entry
				if json.Unmarshal([]byte(data), &e) == nil {
					out <- e
				}
			}
		}
	}()
	// The subscription exists once the stream's opening comment has been sent; give the handler a
	// moment to register before the test writes entries.
	time.Sleep(100 * time.Millisecond)
	return out
}

// Rule suggestions on the console API: the policy view, mined suggestions and a backtest of a
// draft against the calls just made. Approver keys only; the backtest takes JSON only.
func TestRulesAPI(t *testing.T) {
	h := start(t)
	cs, err := h.connect(t, operatorKey)
	if err != nil {
		t.Fatal(err)
	}
	call(t, cs, "pods_list_in_namespace", listStaging)                                                                       // allowed
	call(t, cs, "resources_get", map[string]any{"apiVersion": "v1", "kind": "Secret", "namespace": "staging", "name": "db"}) // denied

	if code, _, _ := h.page(t, "GET", "/api/v1/policy", operatorKey, nil); code != http.StatusUnauthorized {
		t.Fatalf("agent key on the policy view: %d", code)
	}
	var pol approval.PolicyView
	getJSON(t, h, "/api/v1/policy", &pol)
	if len(pol.Rules) < 5 || pol.Default != "deny" || pol.Version == "" || pol.Rules[0].When == "" {
		t.Fatalf("policy view: %+v", pol)
	}
	var sug approval.Suggestions
	getJSON(t, h, "/api/v1/suggestions", &sug)
	if sug.Scanned < 2 || sug.Suggestions == nil {
		t.Fatalf("suggestions: %+v", sug)
	}

	post := func(key, ctype, body string) (int, string) {
		req, _ := http.NewRequest("POST", h.approvalURL+"/api/v1/backtest", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Content-Type", ctype)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	draft := `{"name":"no-staging-reads","when":"req.namespace == \"staging\" && req.verb == \"list\"","decision":"deny"}`
	if code, _ := post(operatorKey, "application/json", draft); code != http.StatusUnauthorized {
		t.Fatalf("agent key on the backtest: %d", code)
	}
	if code, _ := post(approverKey, "application/x-www-form-urlencoded", draft); code != http.StatusUnsupportedMediaType {
		t.Fatalf("a form post must be refused: %d", code)
	}
	if code, body := post(approverKey, "application/json", `{"name":"x","when":"req.kind ==","decision":"deny"}`); code != http.StatusBadRequest || !strings.Contains(body, "error") {
		t.Fatalf("a broken rule: %d %s", code, body)
	}
	code, body := post(approverKey, "application/json", draft)
	var res approval.BacktestResult
	if code != http.StatusOK || json.Unmarshal([]byte(body), &res) != nil {
		t.Fatalf("backtest: %d %s", code, body)
	}
	bt := res.Backtest
	if bt.Calls != 2 || bt.Matched != 1 || bt.Changed != 1 || bt.Changes[0].From != "allow" || bt.Changes[0].To != "deny" ||
		bt.Changes[0].Samples[0].Tool != "pods_list_in_namespace" {
		t.Fatalf("backtest result: %+v", bt)
	}
}
