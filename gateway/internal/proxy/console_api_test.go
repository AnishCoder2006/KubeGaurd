package proxy

import (
	"bufio"
	"encoding/json"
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
