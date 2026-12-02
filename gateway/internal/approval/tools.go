package approval

import (
	"crypto/subtle"
	"html/template"
	"net/http"
	"time"

	"github.com/AnishCoder2006/kubeguard/gateway/internal/audit"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/pin"
)

// WithPins adds the "tool changes" pages: quarantined tools, their diffs, and approve.
func (s *Server) WithPins(p *pin.Store) *Server {
	s.pins = p
	return s
}

type toolView struct {
	pin.Status
	Diff string `json:"diff"`
	CSRF string `json:"csrf"`
}

func (s *Server) toolViews(approver string) []toolView {
	var out []toolView
	for _, st := range s.pins.Quarantined() {
		out = append(out, toolView{
			Status: st,
			Diff:   pin.Diff(st.PinnedDef, st.CurrentDef),
			CSRF:   s.csrf(approver, "tool:"+st.Name+":"+st.Fingerprint),
		})
	}
	return out
}

func (s *Server) listTools(w http.ResponseWriter, r *http.Request) {
	if s.pins == nil {
		http.NotFound(w, r)
		return
	}
	views := s.toolViews(approverFrom(r))
	if wantsJSON(r) {
		writeJSON(w, http.StatusOK, views)
		return
	}
	render(w, toolsPage, map[string]any{"Tools": views, "Approver": approverFrom(r)})
}

func (s *Server) approveTool(w http.ResponseWriter, r *http.Request) {
	if s.pins == nil {
		http.NotFound(w, r)
		return
	}
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		http.Error(w, "cross-site request refused", http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	name, approver := r.PathValue("name"), approverFrom(r)
	fp := r.PostFormValue("fingerprint")
	want := s.csrf(approver, "tool:"+name+":"+fp)
	if subtle.ConstantTimeCompare([]byte(r.PostFormValue("csrf")), []byte(want)) != 1 {
		http.Error(w, "missing or invalid CSRF token", http.StatusForbidden)
		return
	}
	// No audit, no action.
	entry := audit.Entry{
		Time: s.m.now().Format(time.RFC3339Nano), Tool: name, Decision: "approve", Rule: "tool-pin",
		Outcome: "tool-approved", Approver: approver, Fingerprint: fp,
	}
	if err := s.audit.Append(entry); err != nil {
		s.fail(w, err)
		return
	}
	if err := s.pins.Approve(r.Context(), name, fp, approver); err != nil {
		entry.Time, entry.Outcome = s.m.now().Format(time.RFC3339Nano), "decision-not-applied"
		if aerr := s.audit.Append(entry); aerr != nil {
			s.log.Error("audit append failed", "err", aerr)
		}
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	s.log.Info("tool definition approved", "tool", name, "fingerprint", fp, "approver", approver)
	if wantsJSON(r) {
		writeJSON(w, http.StatusOK, map[string]string{"tool": name, "fingerprint": fp, "approved_by": approver})
		return
	}
	http.Redirect(w, r, "/tools", http.StatusSeeOther)
}

var toolsPage = template.Must(template.New("tools").Parse(`<!doctype html><html><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1"><title>KubeGuard tool changes</title>` + style + `</head><body>
<p><a href="/approvals">&larr; Pending calls</a></p>
<h1>Quarantined tools</h1>
<p class="muted">Signed in as {{.Approver}}. A tool is quarantined when its definition differs from the reviewed pin
(<code>policies/tool-pins.json</code>) or the pins don't know it. Calls to it are refused until you approve the exact
definition shown. A changed description can carry instructions aimed at the agent: read it.</p>
{{range .Tools}}<h2>{{.Name}} <span class="flag">{{.Reason}}</span></h2>
<p class="muted">fingerprint <code>{{.Fingerprint}}</code></p>
<pre>{{.Diff}}</pre>
<form method="post" action="/tools/{{.Name}}/approve"><input type="hidden" name="fingerprint" value="{{.Fingerprint}}">
<input type="hidden" name="csrf" value="{{.CSRF}}"><button class="approve">Trust this definition</button></form>
<p class="muted">To keep it after a restart without asking again, also regenerate and commit the pins: <code>make pins</code>.</p>
{{else}}<p>No tool is quarantined.</p>{{end}}</body></html>`))
