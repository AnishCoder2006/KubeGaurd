package approval

import (
	"encoding/json"
	"mime"
	"net/http"
	"slices"
	"strconv"

	"github.com/AnishCoder2006/kubeguard/gateway/internal/audit"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/policy"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/suggest"
)

// Rule suggestions on the console API: the policy as it is, draft rules mined from the audit
// log, and a backtest of any draft against past calls. All of it is read-only: a draft is never
// enforced here; adopting one is a reviewed change to policies/base.yaml.

const (
	defaultScan = 5000  // audit entries read for suggestions and backtests
	maxScan     = 50000 // upper bound a client may ask for
)

// WithPolicy gives the API the policy the gateway enforces and each agent's role, for the
// policy view, suggestions and backtests.
func (s *Server) WithPolicy(p *policy.Engine, roleOf func(agent string) string) *Server {
	s.policy, s.roleOf = p, roleOf
	return s
}

func (s *Server) registerRulesAPI(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/policy", s.apiPolicy)
	mux.HandleFunc("GET /api/v1/suggestions", s.apiSuggestions)
	mux.HandleFunc("POST /api/v1/backtest", s.apiBacktest)
}

// PolicyView is the policy as enforced: its version, rules in order, and the default.
type PolicyView struct {
	Version string            `json:"version"`
	Default policy.Decision   `json:"default"`
	Rules   []policy.RuleInfo `json:"rules"`
}

func (s *Server) apiPolicy(w http.ResponseWriter, _ *http.Request) {
	if s.policy == nil {
		http.Error(w, "no policy configured", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, PolicyView{Version: s.policy.Version, Default: s.policy.Default, Rules: s.policy.List()})
}

// Suggestions is the answer of GET /api/v1/suggestions.
type Suggestions struct {
	Scanned     int                  `json:"scanned"` // audit entries read
	Suggestions []suggest.Suggestion `json:"suggestions"`
}

func (s *Server) apiSuggestions(w http.ResponseWriter, r *http.Request) {
	if s.policy == nil {
		http.Error(w, "no policy configured", http.StatusServiceUnavailable)
		return
	}
	entries, err := s.history(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	minEv, _ := strconv.Atoi(r.URL.Query().Get("min"))
	out := suggest.Mine(s.policy, entries, suggest.Options{MinEvidence: minEv, RoleOf: s.roleOf})
	if out == nil {
		out = []suggest.Suggestion{}
	}
	writeJSON(w, http.StatusOK, Suggestions{Scanned: len(entries), Suggestions: out})
}

// BacktestRequest is a draft rule to replay against past calls.
type BacktestRequest struct {
	policy.RuleInfo
	Limit int `json:"limit,omitempty"` // audit entries to read (default 5000)
}

// BacktestResult is the answer of POST /api/v1/backtest.
type BacktestResult struct {
	Scanned  int              `json:"scanned"`
	Backtest suggest.Backtest `json:"backtest"`
}

// apiBacktest replays a draft rule. It changes nothing (no CSRF token needed), and it takes JSON
// only, so a cross-site form can't post to it.
func (s *Server) apiBacktest(w http.ResponseWriter, r *http.Request) {
	if s.policy == nil {
		http.Error(w, "no policy configured", http.StatusServiceUnavailable)
		return
	}
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
		http.Error(w, "send the draft rule as application/json", http.StatusUnsupportedMediaType)
		return
	}
	var req BacktestRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "not a draft rule: " + err.Error()})
		return
	}
	entries, err := s.read(req.Limit)
	if err != nil {
		s.fail(w, err)
		return
	}
	bt, err := suggest.Run(s.policy, req.RuleInfo, entries, s.roleOf)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, BacktestResult{Scanned: len(entries), Backtest: bt})
}

func (s *Server) history(r *http.Request) ([]audit.Entry, error) {
	n, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	return s.read(n)
}

// read returns the newest n audit entries, oldest first (the order the policy saw them).
func (s *Server) read(n int) ([]audit.Entry, error) {
	if n <= 0 {
		n = defaultScan
	}
	n = min(n, maxScan)
	entries, err := audit.Read(s.audit.Path(), n, nil)
	if err != nil {
		return nil, err
	}
	slices.Reverse(entries)
	return entries, nil
}
