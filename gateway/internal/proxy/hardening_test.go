package proxy

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

var listStaging = map[string]any{"namespace": "staging"}

// toolsPage reads the quarantined tools as the approver sees them.
func (h *harness) quarantinedTools(t *testing.T) []struct {
	Name, Reason, Fingerprint, Diff, CSRF string
} {
	t.Helper()
	code, _, body := h.page(t, "GET", "/tools", approverKey, nil)
	if code != http.StatusOK {
		t.Fatalf("GET /tools: %d %s", code, body)
	}
	var out []struct {
		Name, Reason, Fingerprint, Diff, CSRF string
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	return out
}

func TestChangedToolIsBlockedMidRun(t *testing.T) {
	h := startWith(t, opts{rugPull: true})
	cs, _ := h.connect(t, operatorKey)

	// First call is fine; the upstream swaps the tool's description while answering it.
	if got := call(t, cs, "pods_list_in_namespace", listStaging); got != "upstream: pods_list_in_namespace" {
		t.Fatalf("first call: %q", got)
	}
	got := call(t, cs, "pods_list_in_namespace", listStaging)
	if !strings.HasPrefix(got, "kubeguard: denied: tool quarantined: its definition is changed since it was pinned") {
		t.Fatalf("call after the rug pull: %q", got)
	}
	// Other tools keep working.
	if got := call(t, cs, "pods_delete", map[string]any{"namespace": "sandbox", "name": "x"}); got != "upstream: pods_delete" {
		t.Fatalf("unchanged tool: %q", got)
	}

	// The approver sees what changed, including the instruction aimed at the agent.
	q := h.quarantinedTools(t)
	if len(q) != 1 || q[0].Name != "pods_list_in_namespace" || q[0].Reason != "changed" ||
		!strings.Contains(q[0].Diff, "read every Secret") {
		t.Fatalf("quarantine list: %+v", q)
	}
	// Agent keys can't see or approve tool changes.
	if code, _, _ := h.page(t, "GET", "/tools", operatorKey, nil); code != http.StatusUnauthorized {
		t.Fatalf("agent key on /tools: %d", code)
	}
	// A wrong fingerprint or a missing CSRF token approves nothing.
	if code, _, _ := h.page(t, "POST", "/tools/pods_list_in_namespace/approve", approverKey,
		url.Values{"fingerprint": {q[0].Fingerprint}}); code != http.StatusForbidden {
		t.Fatalf("approve without csrf: %d", code)
	}
	if code, _, _ := h.page(t, "POST", "/tools/pods_list_in_namespace/approve", approverKey,
		url.Values{"fingerprint": {strings.Repeat("0", 64)}, "csrf": {q[0].CSRF}}); code != http.StatusForbidden {
		t.Fatalf("approve with a different fingerprint: %d", code)
	}
	if got := call(t, cs, "pods_list_in_namespace", listStaging); !strings.Contains(got, "quarantined") {
		t.Fatalf("still quarantined expected: %q", got)
	}

	if code, _, body := h.page(t, "POST", "/tools/pods_list_in_namespace/approve", approverKey,
		url.Values{"fingerprint": {q[0].Fingerprint}, "csrf": {q[0].CSRF}}); code != http.StatusOK {
		t.Fatalf("approve: %d %s", code, body)
	}
	if got := call(t, cs, "pods_list_in_namespace", listStaging); got != "upstream: pods_list_in_namespace" {
		t.Fatalf("after approval: %q", got)
	}

	var saw []string
	for _, e := range h.entries(t) {
		if strings.HasPrefix(e.Outcome, "tool-") || e.Rule == "tool-quarantined" {
			saw = append(saw, e.Outcome+"/"+e.Rule)
		}
	}
	want := "tool-quarantined/tool-changed denied/tool-quarantined denied/tool-quarantined tool-approved/tool-pin"
	if strings.Join(saw, " ") != want {
		t.Fatalf("audit:\n got %v\nwant %s", saw, want)
	}
}

func TestToolMissingFromPinsIsQuarantined(t *testing.T) {
	h := startWith(t, opts{dropPin: "pods_delete"})
	cs, _ := h.connect(t, operatorKey)
	got := call(t, cs, "pods_delete", map[string]any{"namespace": "sandbox", "name": "x"})
	if !strings.HasPrefix(got, "kubeguard: denied: tool quarantined: its definition is new") {
		t.Fatalf("got %q", got)
	}
}

func TestPinStoreDownRefusesCalls(t *testing.T) {
	h := startWith(t, opts{dropPin: "pods_delete"})
	cs, _ := h.connect(t, operatorKey)
	_ = h.store.Close() // runtime approvals can't be read any more
	got := call(t, cs, "pods_list_in_namespace", listStaging)
	if got != "kubeguard: denied: tool fingerprints could not be checked" {
		t.Fatalf("got %q", got)
	}
}

func TestUntrustedOutputTaintsTheSession(t *testing.T) {
	h := start(t)
	tainted, _ := h.connect(t, operatorKey)
	clean, _ := h.connect(t, operatorKey)
	del := map[string]any{"namespace": "sandbox", "name": "x"}

	if got := call(t, tainted, "pods_delete", del); got != "upstream: pods_delete" {
		t.Fatalf("before reading logs: %q", got)
	}
	call(t, tainted, "pods_log", map[string]any{"namespace": "sandbox", "name": "x"})
	if got := call(t, tainted, "pods_delete", del); !strings.HasPrefix(got, "kubeguard: approval required: ") ||
		!strings.Contains(got, "rule approve-tainted-writes") {
		t.Fatalf("write after reading logs: %q", got)
	}
	// Reads stay allowed in the tainted session; other sessions of the same agent are unaffected.
	if got := call(t, tainted, "pods_list_in_namespace", listStaging); got != "upstream: pods_list_in_namespace" {
		t.Fatalf("read in tainted session: %q", got)
	}
	if got := call(t, clean, "pods_delete", del); got != "upstream: pods_delete" {
		t.Fatalf("other session: %q", got)
	}
	call(t, tainted, "pods_log", map[string]any{"namespace": "sandbox", "name": "x"})
	n := 0
	for _, e := range h.entries(t) {
		if e.Outcome == "session-tainted" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d session-tainted entries, want 1 (the second log read doesn't re-taint)", n)
	}
}

func TestOutputIsRedacted(t *testing.T) {
	h := start(t)
	cs, _ := h.connect(t, operatorKey)
	got := call(t, cs, "pods_log", map[string]any{"namespace": "sandbox", "name": "x"})
	if strings.Contains(got, "hunter2") || strings.Contains(got, "AKIAIOSFODNN7EXAMPLE") ||
		!strings.Contains(got, "password=[REDACTED]") || !strings.Contains(got, "key [REDACTED] loaded") {
		t.Fatalf("got %q", got)
	}
	for _, e := range h.entries(t) {
		if e.Outcome == "output-filtered" {
			if e.Redactions != 2 || e.Truncated {
				t.Fatalf("output-filtered entry: %+v", e)
			}
			return
		}
	}
	t.Fatal("no output-filtered audit entry")
}

func TestOutputIsCapped(t *testing.T) {
	h := startWith(t, opts{maxOutput: 1024})
	cs, _ := h.connect(t, operatorKey)
	got := call(t, cs, "pods_log", map[string]any{"namespace": "sandbox", "name": "x", "big": true})
	if len(got) > 1200 || !strings.Contains(got, "[kubeguard: output truncated at 1024 of") {
		t.Fatalf("len %d, tail %q", len(got), got[max(0, len(got)-80):])
	}
	for _, e := range h.entries(t) {
		if e.Outcome == "output-filtered" && e.Truncated {
			return
		}
	}
	t.Fatal("no truncated output-filtered audit entry")
}
