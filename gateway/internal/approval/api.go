package approval

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AnishCoder2006/kubeguard/gateway/internal/audit"
)

// Info describes the running gateway, for the console's header and summary.
type Info struct {
	Version       string `json:"version"`
	PolicyVersion string `json:"policy_version"`
	Upstream      string `json:"upstream"`
}

// WithInfo sets what /api/v1/whoami and /api/v1/summary report about the gateway.
func (s *Server) WithInfo(i Info) *Server {
	s.info = i
	return s
}

// The console API (read-only, plus the live event stream). It sits behind the same approver-key
// check and security headers as the approval page; decisions still go through the CSRF-protected
// POST /approvals/{id}/approve|deny and /tools/{name}/approve.
func (s *Server) registerAPI(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/whoami", s.apiWhoami)
	mux.HandleFunc("GET /api/v1/summary", s.apiSummary)
	mux.HandleFunc("GET /api/v1/audit", s.apiAudit)
	mux.HandleFunc("GET /api/v1/audit/verify", s.apiVerify)
	mux.HandleFunc("GET /api/v1/approvals", s.apiApprovals)
	mux.HandleFunc("GET /api/v1/events", s.apiEvents)
}

func (s *Server) apiWhoami(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"approver": approverFrom(r), "gateway": s.info})
}

// Summary counts what happened in a recent window (default the last hour) from the audit log.
type Summary struct {
	Window           string `json:"window"`
	Calls            int    `json:"calls"`              // tool calls the gateway answered
	Allowed          int    `json:"allowed"`            // forwarded by an allow rule
	Denied           int    `json:"denied"`             // refused (policy, dry run, rate limit, pins, ...)
	Held             int    `json:"held"`               // answered "approval required"
	RunAfterApproval int    `json:"run_after_approval"` // forwarded by consuming a human approval
	UpstreamErrors   int    `json:"upstream_errors"`
	Redacted         int    `json:"redacted"`         // results with secrets masked or cut
	TaintedSessions  int    `json:"tainted_sessions"` // sessions that read untrusted output
	HumanApproved    int    `json:"human_approved"`
	HumanDenied      int    `json:"human_denied"`
	PendingNow       int    `json:"pending_now"`
	QuarantinedNow   int    `json:"quarantined_now"`
	ToolsPinned      int    `json:"tools_pinned"` // upstream tools the gateway checks against their pins
	Gateway          Info   `json:"gateway"`
	// Series splits the window into equal buckets, oldest first (the console's chart).
	Series []Bucket `json:"series"`
	// DenyRules counts refusals by rule, most first (at most 8).
	DenyRules []RuleCount `json:"deny_rules"`
}

// Bucket counts tool-call decisions in [Start, Start+width).
type Bucket struct {
	Start            time.Time `json:"start"`
	Allowed          int       `json:"allowed"`
	RunAfterApproval int       `json:"run_after_approval"`
	Held             int       `json:"held"`
	Denied           int       `json:"denied"`
}

// RuleCount is one rule and how many calls it refused.
type RuleCount struct {
	Rule  string `json:"rule"`
	Count int    `json:"count"`
}

func (s *Server) apiSummary(w http.ResponseWriter, r *http.Request) {
	window := time.Hour
	if v := r.URL.Query().Get("window"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 || d > 30*24*time.Hour {
			http.Error(w, "window must be a duration up to 720h, e.g. 1h", http.StatusBadRequest)
			return
		}
		window = d
	}
	buckets := 60
	if v := r.URL.Query().Get("buckets"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 500 {
			http.Error(w, "buckets must be 1 to 500", http.StatusBadRequest)
			return
		}
		buckets = n
	}
	now := s.m.now()
	since := now.Add(-window)
	width := window / time.Duration(buckets)
	entries, err := audit.Read(s.audit.Path(), 0, func(e audit.Entry) bool {
		t, err := time.Parse(time.RFC3339Nano, e.Time)
		return err == nil && !t.Before(since)
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	sum := Summary{Window: window.String(), Gateway: s.info, Series: make([]Bucket, buckets)}
	for i := range sum.Series {
		sum.Series[i].Start = since.Add(time.Duration(i) * width).UTC()
	}
	bucket := func(e audit.Entry) *Bucket {
		t, err := time.Parse(time.RFC3339Nano, e.Time)
		if err != nil {
			return &Bucket{}
		}
		i := int(t.Sub(since) / width)
		if i < 0 || i >= buckets {
			i = buckets - 1 // a clock a hair ahead lands in the last bucket
		}
		return &sum.Series[i]
	}
	denyRules := map[string]int{}
	for _, e := range entries {
		switch e.Outcome {
		case "forwarded":
			sum.Calls++
			if e.Decision == "allow" {
				sum.Allowed++
				bucket(e).Allowed++
			} else {
				sum.RunAfterApproval++
				bucket(e).RunAfterApproval++
			}
		case "denied":
			sum.Calls++
			sum.Denied++
			bucket(e).Denied++
			denyRules[e.Rule]++
		case "approval-required", "approval-pending":
			sum.Calls++
			sum.Held++
			bucket(e).Held++
		case "upstream-error":
			sum.UpstreamErrors++
		case "output-filtered":
			sum.Redacted++
		case "session-tainted":
			sum.TaintedSessions++
		case "approved":
			sum.HumanApproved++
		case "rejected-by-approver":
			sum.HumanDenied++
		}
	}
	pending, err := s.m.Store.ListPending(r.Context(), s.m.now())
	if err != nil {
		s.fail(w, err)
		return
	}
	sum.PendingNow = len(pending)
	if s.pins != nil {
		sum.QuarantinedNow = len(s.pins.Quarantined())
		sum.ToolsPinned = s.pins.Count()
	}
	for rule, n := range denyRules {
		sum.DenyRules = append(sum.DenyRules, RuleCount{Rule: rule, Count: n})
	}
	slices.SortFunc(sum.DenyRules, func(a, b RuleCount) int {
		if a.Count != b.Count {
			return b.Count - a.Count
		}
		return strings.Compare(a.Rule, b.Rule)
	})
	if len(sum.DenyRules) > 8 {
		sum.DenyRules = sum.DenyRules[:8]
	}
	if sum.DenyRules == nil {
		sum.DenyRules = []RuleCount{}
	}
	writeJSON(w, http.StatusOK, sum)
}

// apiAudit returns audit entries, newest first, filtered by exact agent/tool/decision/outcome and
// a free-text q over tool, rule, agent, approver, approval ID, session and the normalized targets.
func (s *Server) apiAudit(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	exact := map[string]string{}
	for _, k := range []string{"agent", "tool", "decision", "outcome", "session"} {
		if v := q.Get(k); v != "" {
			exact[k] = v
		}
	}
	text := strings.ToLower(strings.TrimSpace(q.Get("q")))
	entries, err := audit.Read(s.audit.Path(), limit, func(e audit.Entry) bool {
		for k, v := range exact {
			got := map[string]string{"agent": e.Agent, "tool": e.Tool, "decision": e.Decision,
				"outcome": e.Outcome, "session": e.Session}[k]
			if got != v {
				return false
			}
		}
		if text == "" {
			return true
		}
		hay := strings.ToLower(strings.Join([]string{e.Tool, e.Rule, e.Agent, e.Approver, e.ApprovalID, e.Session, targets(e)}, " "))
		return strings.Contains(hay, text)
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	if entries == nil {
		entries = []audit.Entry{}
	}
	writeJSON(w, http.StatusOK, entries)
}

func targets(e audit.Entry) string {
	var parts []string
	for _, r := range e.Requests {
		parts = append(parts, fmt.Sprintf("%s %s %s/%s %s", r.Verb, r.Kind, r.Namespace, r.Name, strings.Join(r.Flags, " ")))
	}
	return strings.Join(parts, " ")
}

func (s *Server) apiVerify(w http.ResponseWriter, _ *http.Request) {
	lines, err := audit.Verify(s.audit.Path())
	res := map[string]any{"ok": err == nil, "lines": lines}
	if err != nil {
		res["error"] = err.Error()
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) apiApprovals(w http.ResponseWriter, r *http.Request) {
	var (
		reqs []*Request
		err  error
	)
	switch r.URL.Query().Get("state") {
	case "", "pending":
		reqs, err = s.m.Store.ListPending(r.Context(), s.m.now())
	case "all":
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		reqs, err = s.m.Store.ListRecent(r.Context(), limit)
	default:
		http.Error(w, "state must be pending or all", http.StatusBadRequest)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	if reqs == nil {
		reqs = []*Request{}
	}
	writeJSON(w, http.StatusOK, reqs)
}

// apiEvents streams each audit entry as it is written (Server-Sent Events, event "audit"), with a
// comment every 15s so proxies keep the connection open.
func (s *Server) apiEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprint(w, ": kubeguard audit stream\n\n")
	flusher.Flush()

	events, cancel := s.audit.Subscribe(256)
	defer cancel()
	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ping.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case e, ok := <-events:
			if !ok {
				return
			}
			data, err := json.Marshal(e)
			if err != nil {
				continue
			}
			if _, err := fmt.Fprintf(w, "id: %s\nevent: audit\ndata: %s\n\n", e.Hash, data); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}
