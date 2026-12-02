// Package suggest turns patterns in the audit log into draft policy rules and replays any draft
// rule against past calls (a backtest), so a person can see what it would have changed before
// adopting it.
//
// Drafts are never enforced. Enforcement stays the CEL policy in policies/base.yaml, reviewed in
// git like any other change: the gateway only proposes rules and shows their evidence. Mining is
// deterministic (counting, no model), so the same log always gives the same suggestions.
package suggest

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/AnishCoder2006/kubeguard/gateway/internal/audit"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/normalize"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/policy"
)

// Ref points at one audit entry.
type Ref struct {
	Time    string `json:"time"`
	Hash    string `json:"hash"`
	Agent   string `json:"agent"`
	Tool    string `json:"tool"`
	Outcome string `json:"outcome"`
	Target  string `json:"target"`
}

// Change is a group of past calls whose decision the draft would change, from -> to.
type Change struct {
	From    policy.Decision `json:"from"`
	To      policy.Decision `json:"to"`
	Count   int             `json:"count"`
	Samples []Ref           `json:"samples"` // newest first, at most 5
}

// Backtest is what a draft rule, checked before every other rule, would have done to past calls.
type Backtest struct {
	Calls   int      `json:"calls"`   // tool-call decisions replayed
	Matched int      `json:"matched"` // calls the draft's condition matched
	Changed int      `json:"changed"` // calls whose decision would differ
	Changes []Change `json:"changes"` // grouped by from -> to, most first
}

// Suggestion is a draft rule with the evidence behind it and its backtest.
type Suggestion struct {
	ID       string          `json:"id"`
	Kind     string          `json:"kind"`  // human-refusals, cluster-refusals, routine-approvals
	Title    string          `json:"title"` // what the rule does, in plain words
	Why      string          `json:"why"`   // the evidence, in plain words
	Rule     policy.RuleInfo `json:"rule"`
	Loosens  bool            `json:"loosens"` // the draft lets through something that is held today
	Evidence int             `json:"evidence"`
	Agents   []string        `json:"agents"`
	Examples []Ref           `json:"examples"` // newest first, at most 3
	Backtest Backtest        `json:"backtest"`
}

// Options tune the mining.
type Options struct {
	// MinEvidence is how many times a pattern must occur before it is suggested (default 2;
	// routine approvals need at least one more, since they loosen the policy).
	MinEvidence int
	// RoleOf gives an agent's role for the replayed session (rules may test session.role).
	RoleOf func(agent string) string
}

// call outcomes: one entry per tool call the policy decided (human decisions, taint markers,
// output filtering and upstream-error second entries are not calls).
var callOutcomes = map[string]bool{"forwarded": true, "denied": true, "approval-required": true, "approval-pending": true}

// calls is the audit log in time order, as the inputs the policy saw.
type call struct {
	entry   audit.Entry
	session map[string]any
}

// replay rebuilds each call's policy input from the log (oldest first): its normalized requests
// and the session as the policy saw it, including taint from earlier untrusted output.
func replay(entries []audit.Entry, roleOf func(string) string) []call {
	tainted := map[string]bool{}
	var out []call
	for _, e := range entries {
		if e.Outcome == "session-tainted" && e.Session != "" {
			tainted[e.Session] = true
			continue
		}
		if !callOutcomes[e.Outcome] || len(e.Requests) == 0 {
			continue
		}
		role := ""
		if roleOf != nil {
			role = roleOf(e.Agent)
		}
		out = append(out, call{entry: e, session: map[string]any{
			"agent": e.Agent, "role": role, "id": e.Session, "tainted": tainted[e.Session],
		}})
	}
	return out
}

// Run replays draft (checked first) and the current policy over the log, oldest entry first.
func Run(current *policy.Engine, draft policy.RuleInfo, entries []audit.Entry, roleOf func(string) string) (Backtest, error) {
	next, err := current.WithFirst(draft)
	if err != nil {
		return Backtest{}, err
	}
	only, err := (&policy.Engine{Default: policy.Allow}).WithFirst(draft)
	if err != nil {
		return Backtest{}, err
	}
	calls := replay(entries, roleOf)
	bt := Backtest{Calls: len(calls)}
	groups := map[[2]policy.Decision]*Change{}
	for i := len(calls) - 1; i >= 0; i-- { // newest first, so samples are the latest
		c := calls[i]
		if _, why := only.Decide(c.entry.Requests, c.session); why == draft.Name {
			bt.Matched++
		}
		was, _ := current.Decide(c.entry.Requests, c.session)
		now, _ := next.Decide(c.entry.Requests, c.session)
		if was == now {
			continue
		}
		bt.Changed++
		k := [2]policy.Decision{was, now}
		g := groups[k]
		if g == nil {
			g = &Change{From: was, To: now}
			groups[k] = g
		}
		g.Count++
		if len(g.Samples) < 5 {
			g.Samples = append(g.Samples, ref(c.entry))
		}
	}
	for _, g := range groups {
		bt.Changes = append(bt.Changes, *g)
	}
	sort.Slice(bt.Changes, func(i, j int) bool { return bt.Changes[i].Count > bt.Changes[j].Count })
	return bt, nil
}

// pattern is the shape of a request a rule can name: verb, kind, namespace and subresource.
type pattern struct{ Verb, Kind, Namespace, Subresource string }

func patternOf(r normalize.Request) pattern {
	return pattern{Verb: r.Verb, Kind: r.Kind, Namespace: r.Namespace, Subresource: r.Subresource}
}

func (p pattern) when() string {
	parts := []string{"req.verb == " + strconv.Quote(p.Verb), "req.kind == " + strconv.Quote(p.Kind)}
	if p.Namespace != "" {
		parts = append(parts, "req.namespace == "+strconv.Quote(p.Namespace))
	}
	if p.Subresource != "" {
		parts = append(parts, "req.subresource == "+strconv.Quote(p.Subresource))
	}
	return strings.Join(parts, " && ")
}

func (p pattern) words() string {
	w := p.Verb + " " + p.Kind
	if p.Subresource != "" {
		w += " " + p.Subresource
	}
	if p.Namespace != "" {
		w += " in " + p.Namespace
	} else {
		w += " (cluster-wide)"
	}
	return w
}

var nonName = regexp.MustCompile(`[^a-z0-9]+`)

func (p pattern) name(prefix string) string {
	n := prefix + "-" + p.Verb + "-" + p.Kind
	if p.Subresource != "" {
		n += "-" + p.Subresource
	}
	if p.Namespace != "" {
		n += "-in-" + p.Namespace
	}
	return strings.Trim(nonName.ReplaceAllString(strings.ToLower(n), "-"), "-")
}

type group struct {
	pattern pattern
	refs    []Ref // newest first
	agents  map[string]bool
	rules   map[string]bool // the rules that decided these calls
}

func (g *group) add(e audit.Entry) {
	g.refs = append([]Ref{ref(e)}, g.refs...)
	g.agents[e.Agent] = true
	g.rules[strings.SplitN(e.Rule, "+", 2)[0]] = true
}

func groupBy(entries []audit.Entry, outcome string) map[pattern]*group {
	out := map[pattern]*group{}
	for _, e := range entries {
		if e.Outcome != outcome || len(e.Requests) == 0 {
			continue
		}
		p := patternOf(e.Requests[0])
		if p.Verb == "" || p.Kind == "" {
			continue
		}
		g := out[p]
		if g == nil {
			g = &group{pattern: p, agents: map[string]bool{}, rules: map[string]bool{}}
			out[p] = g
		}
		g.add(e)
	}
	return out
}

// Mine finds patterns in the log (oldest entry first) and returns draft rules, most evidence first.
// A draft whose backtest changes nothing (the policy already does it) is left out.
func Mine(current *policy.Engine, entries []audit.Entry, o Options) []Suggestion {
	if o.MinEvidence < 1 {
		o.MinEvidence = 2
	}
	var out []Suggestion
	add := func(s Suggestion, g *group) {
		bt, err := Run(current, s.Rule, entries, o.RoleOf)
		if err != nil || bt.Changed == 0 {
			return
		}
		s.Backtest = bt
		s.Evidence = len(g.refs)
		s.Examples = g.refs[:min(3, len(g.refs))]
		for a := range g.agents {
			s.Agents = append(s.Agents, a)
		}
		sort.Strings(s.Agents)
		sum := sha256.Sum256([]byte(s.Kind + "|" + s.Rule.When + "|" + string(s.Rule.Decision)))
		s.ID = hex.EncodeToString(sum[:6])
		out = append(out, s)
	}

	// 1. Approvers keep refusing the same kind of call: refuse it outright, nobody needs to be asked.
	refused := groupBy(entries, "rejected-by-approver")
	approved := groupBy(entries, "approved")
	for _, g := range refused {
		if len(g.refs) < o.MinEvidence || approved[g.pattern] != nil {
			continue // a pattern humans sometimes approve stays a human decision
		}
		p := g.pattern
		add(Suggestion{
			Kind:  "human-refusals",
			Title: "Refuse " + p.words() + " without asking",
			Why: fmt.Sprintf("Approvers refused this %d times and never approved it. A rule saves the wait and the "+
				"approver's time; the agent gets the rule's name as the reason.", len(g.refs)),
			Rule: policy.RuleInfo{Name: p.name("deny"), When: p.when(), Decision: policy.Deny},
		}, g)
	}

	// 2. The gateway let it through and the cluster refused it (RBAC, admission, Pod Security):
	// refusing it at the gateway gives the agent a clear reason and spends no cluster call.
	for _, g := range groupBy(entries, "upstream-error") {
		if len(g.refs) < o.MinEvidence {
			continue
		}
		p := g.pattern
		add(Suggestion{
			Kind:  "cluster-refusals",
			Title: "Refuse " + p.words() + " at the gateway",
			Why: fmt.Sprintf("The gateway allowed this and the cluster refused it %d times. Refusing it here names "+
				"the reason and keeps the cluster's guardrails as the second wall, not the first.", len(g.refs)),
			Rule: policy.RuleInfo{Name: p.name("deny"), When: p.when(), Decision: policy.Deny},
		}, g)
	}

	// 3. Approvers approve the same held call every time: asking a human about routine work
	// teaches people to click Approve. Loosening is flagged, needs more evidence, and is never
	// suggested for calls held because the session read untrusted text.
	for _, g := range approved {
		if len(g.refs) < o.MinEvidence+1 || refused[g.pattern] != nil || g.rules["approve-tainted-writes"] {
			continue
		}
		p := g.pattern
		add(Suggestion{
			Kind:    "routine-approvals",
			Title:   "Stop asking about " + p.words(),
			Loosens: true,
			Why: fmt.Sprintf("Approvers approved this %d times and never refused it. Routine approvals wear "+
				"people down; narrow the rule that holds it, or allow this exact pattern.", len(g.refs)),
			Rule: policy.RuleInfo{Name: p.name("allow"), When: p.when(), Decision: policy.Allow},
		}, g)
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Loosens != out[j].Loosens {
			return !out[i].Loosens // tightening first
		}
		if out[i].Evidence != out[j].Evidence {
			return out[i].Evidence > out[j].Evidence
		}
		return out[i].Rule.Name < out[j].Rule.Name
	})
	if len(out) > 20 {
		out = out[:20]
	}
	return out
}

func ref(e audit.Entry) Ref {
	t := ""
	if len(e.Requests) > 0 {
		r := e.Requests[0]
		t = strings.TrimSpace(r.Verb + " " + r.Kind + " " + strings.Trim(r.Namespace+"/"+r.Name, "/"))
	}
	return Ref{Time: e.Time, Hash: e.Hash, Agent: e.Agent, Tool: e.Tool, Outcome: e.Outcome, Target: t}
}
