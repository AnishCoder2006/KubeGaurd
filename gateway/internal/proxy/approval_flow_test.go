package proxy

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

var execArgs = map[string]any{"namespace": "sandbox", "name": "api-0", "command": []string{"id"}}

// approvalID pulls the request ID out of "kubeguard: approval required: <base>/approvals/<id> (...".
func approvalID(t *testing.T, text string) string {
	t.Helper()
	rest, ok := strings.CutPrefix(text, "kubeguard: approval required: ")
	if !ok {
		t.Fatalf("not an approval-required answer: %q", text)
	}
	u, _, _ := strings.Cut(rest, " ")
	i := strings.LastIndex(u, "/approvals/")
	if i < 0 {
		t.Fatalf("no approval URL in %q", text)
	}
	return u[i+len("/approvals/"):]
}

// page sends one request to the approval page and returns status, headers and body.
func (h *harness) page(t *testing.T, method, path, key string, form url.Values) (int, http.Header, string) {
	t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, _ := http.NewRequest(method, h.approvalURL+path, body)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req.Header.Set("Accept", "application/json")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, string(b)
}

// decide approves or denies request id the way a browser would: read the CSRF token, then POST.
func (h *harness) decide(t *testing.T, id string, approve bool) int {
	t.Helper()
	code, _, body := h.page(t, "GET", "/approvals/"+id, approverKey, nil)
	if code != http.StatusOK {
		t.Fatalf("GET approval: %d %s", code, body)
	}
	var v struct {
		CSRF string `json:"csrf"`
	}
	if err := json.Unmarshal([]byte(body), &v); err != nil || v.CSRF == "" {
		t.Fatalf("no csrf in %s", body)
	}
	action := "deny"
	if approve {
		action = "approve"
	}
	code, _, _ = h.page(t, "POST", "/approvals/"+id+"/"+action, approverKey, url.Values{"csrf": {v.CSRF}})
	return code
}

func (h *harness) outcomes(t *testing.T) []string {
	var out []string
	for _, e := range h.entries(t) {
		out = append(out, e.Outcome+"/"+e.Rule)
	}
	return out
}

func TestApproveThenRetryRunsOnce(t *testing.T) {
	h := start(t)
	cs, _ := h.connect(t, operatorKey)

	id := approvalID(t, call(t, cs, "pods_exec", execArgs))
	if again := approvalID(t, call(t, cs, "pods_exec", execArgs)); again != id {
		t.Fatalf("retry before approval made a new request %s (want %s)", again, id)
	}
	if code := h.decide(t, id, true); code != http.StatusOK {
		t.Fatalf("approve: %d", code)
	}
	if got := call(t, cs, "pods_exec", execArgs); got != "upstream: pods_exec" {
		t.Fatalf("retry after approval: %q", got)
	}
	if got := call(t, cs, "pods_exec", execArgs); !strings.HasPrefix(got, "kubeguard: denied: this approval was already used") {
		t.Fatalf("second retry: %q", got)
	}
	want := []string{
		"approval-required/approve-exec",
		"approval-pending/approve-exec",
		"approved/approve-exec",
		"forwarded/approve-exec+approval-used",
		"denied/approval-already-used",
	}
	if got := h.outcomes(t); strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("audit:\n got %v\nwant %v", got, want)
	}
	for _, e := range h.entries(t) {
		if e.ApprovalID != id {
			t.Errorf("entry %s/%s has approval_id %q, want %q", e.Outcome, e.Rule, e.ApprovalID, id)
		}
	}
}

func TestChangedArgumentIsNotApproved(t *testing.T) {
	h := start(t)
	cs, _ := h.connect(t, operatorKey)
	id := approvalID(t, call(t, cs, "pods_exec", execArgs))
	h.decide(t, id, true)

	changed := map[string]any{"namespace": "sandbox", "name": "api-0", "command": []string{"id", "-u"}}
	got := call(t, cs, "pods_exec", changed)
	if other := approvalID(t, got); other == id {
		t.Fatalf("changed arguments reused the approval: %q", got)
	}
	// Reordered keys and the same values are the same call (RFC 8785 canonical JSON).
	reordered := map[string]any{"command": []string{"id"}, "name": "api-0", "namespace": "sandbox"}
	if got := call(t, cs, "pods_exec", reordered); got != "upstream: pods_exec" {
		t.Fatalf("same call, different key order: %q", got)
	}
}

func TestTargetChangedAfterApprovalIsRefused(t *testing.T) {
	h := start(t)
	cs, _ := h.connect(t, operatorKey)
	id := approvalID(t, call(t, cs, "pods_exec", execArgs))
	h.decide(t, id, true)
	h.inspector.set("101", "") // someone changed the pod after the human approved
	if got := call(t, cs, "pods_exec", execArgs); !strings.HasPrefix(got, "kubeguard: denied: the target object changed after approval") {
		t.Fatalf("got %q", got)
	}
}

func TestExpiredRequestsAreRefused(t *testing.T) {
	h := start(t)
	cs, _ := h.connect(t, operatorKey)

	// Approved, but retried after 10 minutes.
	id := approvalID(t, call(t, cs, "pods_exec", execArgs))
	h.decide(t, id, true)
	h.clock.advance(10*time.Minute + time.Second)
	if got := call(t, cs, "pods_exec", execArgs); !strings.HasPrefix(got, "kubeguard: denied: approval expired") {
		t.Fatalf("retry after expiry: %q", got)
	}

	// Never approved in time: the approver can't approve it late.
	id2 := approvalID(t, call(t, cs, "pods_exec", execArgs))
	if id2 == id {
		t.Fatal("expired request was reused")
	}
	h.clock.advance(11 * time.Minute)
	if code := h.decide(t, id2, true); code != http.StatusConflict {
		t.Fatalf("late approval: status %d, want 409", code)
	}

	// The agent asks again: a request nobody decided is retired and a fresh one opened right away,
	// rather than a refusal the agent has to retry past.
	got := call(t, cs, "pods_exec", execArgs)
	if !strings.HasPrefix(got, "kubeguard: approval required: ") {
		t.Fatalf("retry after an undecided request expired: %q", got)
	}
	if id3 := approvalID(t, got); id3 == id2 {
		t.Fatal("the expired request was reused")
	}
}

// An undecided request that expired doesn't block the same call later (it used to be refused once).
func TestUndecidedExpiredRequestIsReplaced(t *testing.T) {
	h := start(t)
	cs, _ := h.connect(t, operatorKey)
	id := approvalID(t, call(t, cs, "pods_exec", execArgs))
	h.clock.advance(time.Hour)
	got := call(t, cs, "pods_exec", execArgs)
	if !strings.HasPrefix(got, "kubeguard: approval required: ") || approvalID(t, got) == id {
		t.Fatalf("after expiry: %q", got)
	}
	h.decide(t, approvalID(t, got), true)
	if got := call(t, cs, "pods_exec", execArgs); !strings.HasPrefix(got, "upstream: pods_exec") {
		t.Fatalf("approved retry: %q", got)
	}
}

func TestApproverCanDeny(t *testing.T) {
	h := start(t)
	cs, _ := h.connect(t, operatorKey)
	id := approvalID(t, call(t, cs, "pods_exec", execArgs))
	h.decide(t, id, false)
	if got := call(t, cs, "pods_exec", execArgs); got != "kubeguard: denied: denied by approver human" {
		t.Fatalf("got %q", got)
	}
}

func TestApprovalPageAuthAndHeaders(t *testing.T) {
	h := start(t)
	cs, _ := h.connect(t, operatorKey)
	id := approvalID(t, call(t, cs, "pods_exec", execArgs))

	for _, key := range []string{"", operatorKey, viewerKey} {
		for _, p := range []struct{ method, path string }{
			{"GET", "/approvals"}, {"GET", "/approvals/" + id}, {"POST", "/approvals/" + id + "/approve"},
		} {
			code, hdr, _ := h.page(t, p.method, p.path, key, url.Values{})
			if code != http.StatusUnauthorized {
				t.Errorf("%s %s with key %.8q: status %d, want 401", p.method, p.path, key, code)
			}
			if hdr.Get("X-Frame-Options") != "DENY" {
				t.Errorf("%s %s: X-Frame-Options %q on a 401", p.method, p.path, hdr.Get("X-Frame-Options"))
			}
		}
	}

	code, hdr, _ := h.page(t, "GET", "/approvals/"+id, approverKey, nil)
	if code != http.StatusOK || hdr.Get("X-Frame-Options") != "DENY" {
		t.Fatalf("approver GET: %d, X-Frame-Options %q", code, hdr.Get("X-Frame-Options"))
	}
	// Approver key as the Basic-auth password (what a browser sends) also works.
	req, _ := http.NewRequest("GET", h.approvalURL+"/approvals/"+id, nil)
	req.SetBasicAuth("human", approverKey)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "op wants to run pods_exec") {
		t.Fatalf("browser view: %d", resp.StatusCode)
	}

	for _, csrf := range []string{"", "0000"} {
		if code, _, _ := h.page(t, "POST", "/approvals/"+id+"/approve", approverKey, url.Values{"csrf": {csrf}}); code != http.StatusForbidden {
			t.Errorf("POST with csrf %q: status %d, want 403", csrf, code)
		}
	}
	if code, _, _ := h.page(t, "GET", "/approvals/"+id+"/approve", approverKey, nil); code == http.StatusOK {
		t.Error("approve accepted a GET")
	}
	// Still pending: none of the refused attempts changed anything.
	if got := call(t, cs, "pods_exec", execArgs); approvalID(t, got) != id {
		t.Fatalf("request changed state after refused attempts: %q", got)
	}
}

func TestDryRunRejectionDeniesWithoutAsking(t *testing.T) {
	h := start(t)
	cs, _ := h.connect(t, operatorKey)
	h.inspector.set("100", `pods "api-0" not found`)
	got := call(t, cs, "pods_exec", execArgs)
	if got != `kubeguard: denied: kubernetes rejected the dry run: pods "api-0" not found` {
		t.Fatalf("got %q", got)
	}
}
