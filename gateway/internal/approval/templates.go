package approval

import (
	"context"
	"html/template"
	"net/http"
)

func contextWith(r *http.Request, approver string) context.Context {
	return context.WithValue(r.Context(), ctxKey{}, approver)
}

const style = `<style>
body{font:15px/1.5 system-ui,sans-serif;max-width:60rem;margin:2rem auto;padding:0 1rem;color:#1a1a1a}
table{border-collapse:collapse;width:100%;margin:1rem 0}th,td{text-align:left;padding:.4rem .6rem;border-bottom:1px solid #ddd}
pre{background:#f5f5f5;padding:1rem;overflow:auto;font-size:13px}.flag{background:#fde2e1;color:#8a1c14;padding:.1rem .4rem;border-radius:3px;margin-right:.3rem}
.state{font-weight:600}button{font:inherit;padding:.5rem 1.2rem;margin-right:.5rem;cursor:pointer}
.approve{background:#1f7a3a;color:#fff;border:0}.deny{background:#a4251b;color:#fff;border:0}.muted{color:#666}
</style>`

var listPage = template.Must(template.New("list").Parse(`<!doctype html><html><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1"><title>KubeGuard approvals</title>` + style + `</head><body>
<h1>Pending approvals</h1><p class="muted">Signed in as {{.Approver}}. Requests expire 10 minutes after they are made.
<a href="/tools">Quarantined tools &rarr;</a></p>
{{if .Requests}}<table><tr><th>Agent</th><th>Tool</th><th>Rule</th><th>Expires</th><th></th></tr>
{{range .Requests}}<tr><td>{{.Agent}}</td><td>{{.Tool}}</td><td>{{.Rule}}</td><td>{{.ExpiresAt.Format "15:04:05 MST"}}</td>
<td><a href="/approvals/{{.ID}}">Review</a></td></tr>{{end}}</table>
{{else}}<p>Nothing is waiting.</p>{{end}}</body></html>`))

var detailPage = template.Must(template.New("detail").Parse(`<!doctype html><html><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1"><title>Approval {{.ID}}</title>` + style + `</head><body>
<p><a href="/approvals">&larr; All pending</a></p>
<h1>{{.Agent}} wants to run {{.Tool}}</h1>
<p>State: <span class="state">{{.State}}</span>{{if .Approver}} by {{.Approver}}{{end}}{{if .Expired}} (expired){{end}}
 &middot; rule <code>{{.Rule}}</code> &middot; policy <code>{{.PolicyVersion}}</code>
 &middot; expires {{.ExpiresAt.Format "15:04:05 MST"}}</p>
{{if .Flags}}<p>Risk flags: {{range .Flags}}<span class="flag">{{.}}</span>{{end}}</p>{{end}}
<h2>What it does</h2>
<table><tr><th>Verb</th><th>Kind</th><th>Namespace</th><th>Name</th><th>Flags</th></tr>
{{range .Requests}}<tr><td>{{.Verb}}{{if .Subresource}} ({{.Subresource}}){{end}}</td><td>{{.Kind}}</td><td>{{.Namespace}}</td><td>{{.Name}}</td>
<td>{{range .Flags}}<span class="flag">{{.}}</span>{{end}}</td></tr>{{end}}</table>
<h2>Dry run</h2>{{if .Detail}}<pre>{{.Detail}}</pre>{{else}}<p class="muted">No dry-run output for this call.</p>{{end}}
<p class="muted">Target resourceVersion: <code>{{.ResourceVersion}}</code> &middot; call ID <code>{{.CallID}}</code></p>
{{if and (eq (printf "%s" .State) "pending") (not .Expired)}}
<form method="post" action="/approvals/{{.ID}}/approve" style="display:inline"><input type="hidden" name="csrf" value="{{.CSRF}}"><button class="approve">Approve</button></form>
<form method="post" action="/approvals/{{.ID}}/deny" style="display:inline"><input type="hidden" name="csrf" value="{{.CSRF}}"><button class="deny">Deny</button></form>
<p class="muted">Approval lets the agent run this exact call once, within 10 minutes, if the target hasn't changed.</p>
{{end}}</body></html>`))
