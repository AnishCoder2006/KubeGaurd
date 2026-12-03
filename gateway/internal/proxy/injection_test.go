package proxy

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/AnishCoder2006/kubeguard/gateway/internal/injection"
)

// fakePromptGuard scores "upstream: resources_get" (a ConfigMap with planted text, say) as an
// injection and everything else as clean, and remembers what it was asked to score.
func fakePromptGuard(t *testing.T) (*injection.Client, *[]string) {
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Text string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		mu.Lock()
		seen = append(seen, in.Text)
		mu.Unlock()
		score := 0.01
		if strings.Contains(in.Text, "upstream: resources_get") {
			score = 0.97
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"score": score, "complete": true})
	}))
	t.Cleanup(srv.Close)
	return &injection.Client{URL: srv.URL}, &seen
}

var getCM = map[string]any{"namespace": "sandbox", "kind": "ConfigMap", "apiVersion": "v1", "name": "app-config"}
var del = map[string]any{"namespace": "sandbox", "name": "x"}

func TestFlaggedOutputTaintsTheSession(t *testing.T) {
	pg, seen := fakePromptGuard(t)
	h := startWith(t, opts{injection: pg})
	cs, _ := h.connect(t, operatorKey)

	// A clean read leaves the session alone.
	call(t, cs, "pods_list_in_namespace", listStaging)
	if got := call(t, cs, "pods_delete", del); got != "upstream: pods_delete" {
		t.Fatalf("after a clean read: %q", got)
	}
	// The agent still gets the flagged output (reads continue), but its writes now need a human.
	if got := call(t, cs, "resources_get", getCM); got != "upstream: resources_get" {
		t.Fatalf("flagged read: %q", got)
	}
	if got := call(t, cs, "pods_delete", del); !strings.Contains(got, "rule approve-tainted-writes") {
		t.Fatalf("write after a flagged read: %q", got)
	}
	var flagged, tainted int
	for _, e := range h.entries(t) {
		switch {
		case e.Outcome == "injection-suspected":
			flagged++
			if e.Tool != "resources_get" || e.InjectionScore != 0.97 || e.Rule != "prompt-guard" {
				t.Errorf("flag entry: %+v", e)
			}
		case e.Outcome == "session-tainted":
			tainted++
			if e.Rule != "injection-suspected" {
				t.Errorf("taint entry rule %q", e.Rule)
			}
		}
	}
	if flagged != 1 || tainted != 1 {
		t.Fatalf("%d flagged, %d tainted entries; want 1 and 1", flagged, tainted)
	}
	// Scored: the two reads and the delete's output, not more.
	if len(*seen) != 3 {
		t.Fatalf("scored %d outputs: %q", len(*seen), *seen)
	}
}

func TestPromptGuardDownTaintsButReadsContinue(t *testing.T) {
	h := startWith(t, opts{injection: &injection.Client{URL: "http://127.0.0.1:1/score"}})
	cs, _ := h.connect(t, operatorKey)
	if got := call(t, cs, "pods_list_in_namespace", listStaging); got != "upstream: pods_list_in_namespace" {
		t.Fatalf("read with the detector down: %q", got)
	}
	if got := call(t, cs, "pods_delete", del); !strings.Contains(got, "rule approve-tainted-writes") {
		t.Fatalf("write with the detector down: %q", got)
	}
	found := false
	for _, e := range h.entries(t) {
		found = found || e.Outcome == "injection-check-failed"
	}
	if !found {
		t.Fatal("no injection-check-failed entry")
	}
}

func TestRunbooksAreNotScored(t *testing.T) {
	pg, seen := fakePromptGuard(t)
	h := startWith(t, opts{injection: pg, runbooks: newFakeRunbooks(t)})
	cs, _ := h.connect(t, operatorKey)
	call(t, cs, "search_runbooks", map[string]any{"query": "pod crash"})
	if len(*seen) != 0 {
		t.Fatalf("runbook output was scored: %q", *seen)
	}
}
