package approval

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/AnishCoder2006/kubeguard/gateway/internal/audit"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/pin"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/policy"
)

// Server is the approval page. Only approver keys are accepted; agent keys get 401.
type Server struct {
	m        *Manager
	approver func(key string) (name string, ok bool)
	audit    *audit.Log
	log      *slog.Logger
	secret   []byte // CSRF HMAC key, new on every start
	pins     *pin.Store
	info     Info
	policy   *policy.Engine            // rule suggestions and backtests (rules.go)
	roleOf   func(agent string) string // agent -> role, for replayed sessions
}

func NewServer(m *Manager, approver func(string) (string, bool), auditLog *audit.Log, log *slog.Logger) *Server {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		panic(err)
	}
	return &Server{m: m, approver: approver, audit: auditLog, log: log, secret: secret}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/approvals", http.StatusSeeOther)
	})
	mux.HandleFunc("GET /approvals", s.list)
	mux.HandleFunc("GET /approvals/{id}", s.show)
	mux.HandleFunc("POST /approvals/{id}/approve", s.decide(true))
	mux.HandleFunc("POST /approvals/{id}/deny", s.decide(false))
	mux.HandleFunc("GET /tools", s.listTools)
	mux.HandleFunc("POST /tools/{name}/approve", s.approveTool)
	s.registerAPI(mux)
	s.registerRulesAPI(mux)
	return securityHeaders(s.requireApprover(mux))
}

// securityHeaders runs on every response, including 401s.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

type ctxKey struct{}

// requireApprover accepts an approver key as a Bearer token or as the Basic-auth password.
func (s *Server) requireApprover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := ""
		if v, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
			key = v
		} else if _, pw, ok := r.BasicAuth(); ok {
			key = pw
		}
		name, ok := s.approver(key)
		if !ok {
			w.Header().Set("WWW-Authenticate", `Basic realm="kubeguard approvals", charset="UTF-8"`)
			http.Error(w, "approver key required", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r.WithContext(contextWith(r, name)))
	})
}

func approverFrom(r *http.Request) string {
	name, _ := r.Context().Value(ctxKey{}).(string)
	return name
}

func (s *Server) csrf(approver, id string) string {
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte(approver + "\x00" + id))
	return hex.EncodeToString(mac.Sum(nil))
}

func wantsJSON(r *http.Request) bool {
	return r.URL.Query().Get("format") == "json" || strings.Contains(r.Header.Get("Accept"), "application/json")
}

func (s *Server) list(w http.ResponseWriter, r *http.Request) {
	reqs, err := s.m.Store.ListPending(r.Context(), s.m.now())
	if err != nil {
		s.fail(w, err)
		return
	}
	if wantsJSON(r) {
		writeJSON(w, http.StatusOK, reqs)
		return
	}
	render(w, listPage, map[string]any{"Requests": reqs, "Approver": approverFrom(r)})
}

type view struct {
	*Request
	CSRF     string `json:"csrf"`
	Expired  bool   `json:"expired"`
	Approver string `json:"-"`
	Flags    []string
}

func (s *Server) show(w http.ResponseWriter, r *http.Request) {
	req, err := s.m.Store.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	if req == nil {
		http.NotFound(w, r)
		return
	}
	name := approverFrom(r)
	v := view{Request: req, CSRF: s.csrf(name, req.ID), Expired: !s.m.now().Before(req.ExpiresAt), Approver: name}
	seen := map[string]bool{}
	for _, nr := range req.Requests {
		for _, f := range nr.Flags {
			if !seen[f] {
				seen[f] = true
				v.Flags = append(v.Flags, f)
			}
		}
	}
	if wantsJSON(r) {
		writeJSON(w, http.StatusOK, v)
		return
	}
	render(w, detailPage, v)
}

func (s *Server) decide(approve bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			http.Error(w, "cross-site request refused", http.StatusForbidden)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
		id, name := r.PathValue("id"), approverFrom(r)
		got := r.PostFormValue("csrf")
		if want := s.csrf(name, id); subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
			http.Error(w, "missing or invalid CSRF token", http.StatusForbidden)
			return
		}
		req, err := s.m.Store.Get(r.Context(), id)
		if err != nil {
			s.fail(w, err)
			return
		}
		if req == nil {
			http.NotFound(w, r)
			return
		}
		outcome := "approved"
		if !approve {
			outcome = "rejected-by-approver"
		}
		// No audit, no action: the decision is logged before it takes effect.
		entry := audit.Entry{
			Time: s.m.now().Format(time.RFC3339Nano), Agent: req.Agent, Tool: req.Tool, Requests: req.Requests,
			Decision: "approve", Rule: req.Rule, PolicyVersion: req.PolicyVersion, Outcome: outcome,
			ApprovalID: req.ID, Approver: name,
		}
		if err := s.audit.Append(entry); err != nil {
			s.fail(w, err)
			return
		}
		updated, err := s.m.Decide(r.Context(), id, name, approve)
		if err != nil {
			entry.Time, entry.Outcome = s.m.now().Format(time.RFC3339Nano), "decision-not-applied"
			if aerr := s.audit.Append(entry); aerr != nil {
				s.log.Error("audit append failed", "err", aerr)
			}
			if !errors.Is(err, ErrNoChange) {
				s.fail(w, err)
				return
			}
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		s.log.Info("approval decision", "id", id, "approver", name, "outcome", outcome, "agent", req.Agent, "tool", req.Tool)
		if wantsJSON(r) {
			writeJSON(w, http.StatusOK, updated)
			return
		}
		http.Redirect(w, r, "/approvals/"+id, http.StatusSeeOther)
	}
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	s.log.Error("approval page", "err", err)
	http.Error(w, "internal error", http.StatusInternalServerError)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func render(w http.ResponseWriter, t *template.Template, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := t.Execute(w, data); err != nil {
		http.Error(w, "template error", http.StatusInternalServerError)
	}
}
