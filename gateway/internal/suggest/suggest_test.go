package suggest

import (
	"fmt"
	"strings"
	"testing"

	"github.com/AnishCoder2006/kubeguard/gateway/internal/audit"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/normalize"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/policy"
)

func basePolicy(t *testing.T) *policy.Engine {
	t.Helper()
	p, err := policy.Load("../../../policies/base.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

type logb struct {
	entries []audit.Entry
	n       int
}

func (l *logb) add(session, outcome, rule string, r normalize.Request) {
	l.n++
	l.entries = append(l.entries, audit.Entry{
		Time: fmt.Sprintf("2026-12-03T10:%02d:00Z", l.n), Agent: "replay-client", Tool: r.Tool, Session: session,
		Requests: []normalize.Request{r}, Rule: rule, Outcome: outcome, Hash: fmt.Sprintf("h%03d", l.n),
	})
}

var (
	readSandbox  = normalize.Request{Tool: "pods_list", Verb: "list", Kind: "Pod", Namespace: "sandbox"}
	writeSandbox = normalize.Request{Tool: "resources_create_or_update", Verb: "apply", Kind: "ConfigMap", Namespace: "sandbox", Name: "app"}
	updateProd   = normalize.Request{Tool: "resources_create_or_update", Verb: "apply", Kind: "Deployment", Namespace: "prod-demo", Name: "api"}
	podStaging   = normalize.Request{Tool: "pods_run", Verb: "create", Kind: "Pod", Namespace: "staging", Name: "probe"}
	scaleProd    = normalize.Request{Tool: "resources_scale", Verb: "update", Kind: "Deployment", Subresource: "scale", Namespace: "prod-demo", Name: "worker"}
)

// The backtest replays past calls with the draft checked first, rebuilds session taint from the
// log, and reports exactly which decisions would change.
func TestRunReplaysWithTaint(t *testing.T) {
	var l logb
	l.add("clean", "forwarded", "allow-sandbox-and-staging-writes", writeSandbox)      // allow today
	l.add("tainted", "forwarded", "allow-reads", readSandbox)                          // allow, unchanged
	l.add("tainted", "session-tainted", "untrusted-output", readSandbox)               // not a call: taints the session
	l.add("tainted", "approval-required", "approve-tainted-writes", writeSandbox)      // approve today (tainted)
	l.add("tainted", "approved", "approve-tainted-writes", writeSandbox)               // human decision: not a call
	l.add("tainted", "upstream-error", "allow-sandbox-and-staging-writes", podStaging) // second entry: not a call

	draft := policy.RuleInfo{Name: "deny-configmap-writes-in-sandbox", Decision: policy.Deny,
		When: `req.kind == "ConfigMap" && req.namespace == "sandbox" && req.verb != "get" && req.verb != "list"`}
	bt, err := Run(basePolicy(t), draft, l.entries, nil)
	if err != nil {
		t.Fatal(err)
	}
	if bt.Calls != 3 || bt.Matched != 2 || bt.Changed != 2 {
		t.Fatalf("calls/matched/changed = %d/%d/%d, want 3/2/2", bt.Calls, bt.Matched, bt.Changed)
	}
	got := map[string]int{}
	for _, c := range bt.Changes {
		got[string(c.From)+"->"+string(c.To)] = c.Count
	}
	if got["allow->deny"] != 1 || got["approve->deny"] != 1 {
		t.Fatalf("changes: %+v (the tainted write was held, the clean one allowed)", bt.Changes)
	}

	// A broken draft is an error, not a silent empty result.
	if _, err := Run(basePolicy(t), policy.RuleInfo{Name: "bad", When: "req.kind ==", Decision: policy.Deny}, l.entries, nil); err == nil {
		t.Fatal("a draft that doesn't compile must fail")
	}
	if _, err := Run(basePolicy(t), policy.RuleInfo{Name: "x", When: "true", Decision: "maybe"}, l.entries, nil); err == nil {
		t.Fatal("an unknown decision must fail")
	}
}

// Rules may test the agent's role: the backtest fills it in from the registry.
func TestRunUsesRoles(t *testing.T) {
	var l logb
	l.add("s", "forwarded", "allow-reads", readSandbox)
	draft := policy.RuleInfo{Name: "viewers-read-nothing", When: `session.role == "viewer"`, Decision: policy.Deny}
	bt, err := Run(basePolicy(t), draft, l.entries, func(string) string { return "viewer" })
	if err != nil || bt.Changed != 1 {
		t.Fatalf("with role viewer: %+v %v", bt, err)
	}
	bt, _ = Run(basePolicy(t), draft, l.entries, func(string) string { return "operator" })
	if bt.Changed != 0 {
		t.Fatalf("with role operator nothing changes: %+v", bt)
	}
}

func TestMine(t *testing.T) {
	var l logb
	// Approvers refused the same prod update twice: suggest refusing it outright.
	for range 2 {
		l.add("a", "approval-required", "approve-prod-writes", updateProd)
		l.add("a", "rejected-by-approver", "approve-prod-writes", updateProd)
	}
	// The cluster refused a pod the gateway allowed, twice.
	for range 2 {
		l.add("b", "forwarded", "allow-sandbox-and-staging-writes", podStaging)
		l.add("b", "upstream-error", "allow-sandbox-and-staging-writes", podStaging)
	}
	// Approvers approved the same prod scale three times: a routine approval (loosens).
	for range 3 {
		l.add("c", "approval-required", "approve-prod-writes", scaleProd)
		l.add("c", "approved", "approve-prod-writes", scaleProd)
	}
	// Writes held because the session was tainted are never suggested for loosening.
	l.add("d", "session-tainted", "untrusted-output", readSandbox)
	for range 3 {
		l.add("d", "approval-required", "approve-tainted-writes", writeSandbox)
		l.add("d", "approved", "approve-tainted-writes", writeSandbox)
	}

	out := Mine(basePolicy(t), l.entries, Options{})
	kinds := map[string]Suggestion{}
	for _, s := range out {
		kinds[s.Kind] = s
		if s.Backtest.Changed == 0 || s.ID == "" || len(s.Examples) == 0 {
			t.Fatalf("suggestion without evidence or effect: %+v", s)
		}
	}
	if len(out) != 3 {
		t.Fatalf("want 3 suggestions, got %d: %+v", len(out), out)
	}
	h := kinds["human-refusals"]
	if h.Rule.Decision != policy.Deny || h.Evidence != 2 || h.Rule.Name != "deny-apply-deployment-in-prod-demo" ||
		h.Rule.When != `req.verb == "apply" && req.kind == "Deployment" && req.namespace == "prod-demo"` {
		t.Fatalf("human refusals: %+v", h)
	}
	if c := kinds["cluster-refusals"]; c.Rule.Decision != policy.Deny || c.Evidence != 2 || !strings.Contains(c.Title, "create Pod in staging") {
		t.Fatalf("cluster refusals: %+v", c)
	}
	r := kinds["routine-approvals"]
	if !r.Loosens || r.Rule.Decision != policy.Allow || !strings.Contains(r.Rule.When, `req.subresource == "scale"`) {
		t.Fatalf("routine approvals: %+v", r)
	}
	if out[len(out)-1].Kind != "routine-approvals" {
		t.Fatal("suggestions that loosen the policy come last")
	}

	// Nothing is suggested below the evidence threshold, or when the policy already does it.
	if got := Mine(basePolicy(t), l.entries, Options{MinEvidence: 5}); len(got) != 0 {
		t.Fatalf("min evidence 5: %+v", got)
	}
	var already logb
	del := normalize.Request{Tool: "resources_delete", Verb: "delete", Kind: "Deployment", Namespace: "prod-demo", Name: "api"}
	for range 3 {
		already.add("e", "forwarded", "allow-sandbox-and-staging-writes", podStaging) // keeps the log non-trivial
		already.add("e", "rejected-by-approver", "approve-prod-writes", del)          // deny-delete-outside-sandbox already refuses it
	}
	for _, s := range Mine(basePolicy(t), already.entries, Options{}) {
		if s.Kind == "human-refusals" {
			t.Fatalf("a rule the policy already enforces must not be suggested: %+v", s)
		}
	}
}
