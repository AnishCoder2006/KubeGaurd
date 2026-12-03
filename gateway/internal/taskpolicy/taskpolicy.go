// Package taskpolicy checks and compiles a task policy: a narrow rule written for one task (by a
// model that saw only the task and the tool list), bound to one MCP session. A call in that
// session must pass the base policy and the task policy, so a task policy can only narrow.
//
// A rule is a list of grants. A request matches a grant when its tool is one of the grant's tools
// and, for each field the grant sets, its verb, kind, namespace and name are in that list. A call
// passes when every request it makes matches some grant. The checks here are plain code: strict
// JSON, known tools and namespaces, safe identifiers, size limits, and a namespace on every grant
// that writes. The grants then compile to CEL rules, run by the same engine as the base policy.
package taskpolicy

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/AnishCoder2006/kubeguard/gateway/internal/normalize"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/policy"
)

// Grant allows the requests that match all of its set fields.
type Grant struct {
	Tools      []string `json:"tools"`
	Verbs      []string `json:"verbs,omitempty"`
	Kinds      []string `json:"kinds,omitempty"`
	Namespaces []string `json:"namespaces,omitempty"`
	Names      []string `json:"names,omitempty"`
}

// Rule is a task policy as submitted.
type Rule struct {
	Task   string  `json:"task"` // the request it was written for, shown in the audit and console
	Grants []Grant `json:"grants"`
}

// Limits are what a rule may name: the tools the agent's role may call, and the namespaces a task
// may touch at all. Anything else is refused, so a rule can't name a tool or place the base policy
// never meant for this agent.
type Limits struct {
	Tools      []string
	Namespaces []string
}

// Policy is a checked, compiled task policy.
type Policy struct {
	Rule   Rule
	Hash   string   // sha256 of the canonical rule, first 12 hex digits; recorded in the audit log
	CEL    []string // one expression per grant, as compiled
	engine *policy.Engine
}

const (
	maxGrants = 16
	maxList   = 32
	maxTask   = 2000
	maxBytes  = 16 << 10
)

// Verbs the normalizer produces.
var verbs = []string{"get", "list", "create", "apply", "update", "delete"}

// readOnly tools only read. Any other tool, including one unknown here, counts as a write, so its
// grant must name namespaces.
var readOnly = map[string]bool{
	"pods_list": true, "pods_list_in_namespace": true, "pods_get": true, "pods_log": true,
	"events_list": true, "namespaces_list": true, "resources_list": true, "resources_get": true,
	"search_runbooks": true, "get_runbook": true,
}

var (
	toolRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	kindRe = regexp.MustCompile(`^[A-Z][A-Za-z0-9]{0,62}$`)
	// A DNS-1123 subdomain: Kubernetes object names, and namespaces (which are stricter still).
	nameRe = regexp.MustCompile(`^[a-z0-9]([-a-z0-9.]{0,251}[a-z0-9])?$`)
)

// Compile checks a submitted rule against the limits and compiles it. Any problem is an error
// naming the first thing wrong; the caller then keeps the base policy alone.
func Compile(raw []byte, lim Limits) (*Policy, error) {
	if len(raw) > maxBytes {
		return nil, fmt.Errorf("the rule is %d bytes; the limit is %d", len(raw), maxBytes)
	}
	var r Rule
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&r); err != nil {
		return nil, fmt.Errorf("not a task policy: %w", err)
	}
	if dec.More() {
		return nil, errors.New("not a task policy: extra data after the rule")
	}
	if strings.TrimSpace(r.Task) == "" || len(r.Task) > maxTask {
		return nil, fmt.Errorf("task must be the request, 1 to %d characters", maxTask)
	}
	if len(r.Grants) == 0 || len(r.Grants) > maxGrants {
		return nil, fmt.Errorf("a rule needs 1 to %d grants", maxGrants)
	}
	p := &Policy{Rule: r}
	rules := make([]policy.RuleInfo, 0, len(r.Grants))
	for i, g := range r.Grants {
		if err := check(g, lim); err != nil {
			return nil, fmt.Errorf("grant %d: %w", i+1, err)
		}
		expr := toCEL(g)
		p.CEL = append(p.CEL, expr)
		rules = append(rules, policy.RuleInfo{Name: fmt.Sprintf("task-grant-%d", i+1), When: expr, Decision: policy.Allow})
	}
	canonical, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(canonical)
	p.Hash = hex.EncodeToString(sum[:])[:12]
	if p.engine, err = policy.FromRules(rules, policy.Deny, "task-"+p.Hash); err != nil {
		return nil, fmt.Errorf("does not compile: %w", err)
	}
	return p, nil
}

func check(g Grant, lim Limits) error {
	if len(g.Tools) == 0 {
		return errors.New("tools is required")
	}
	for field, list := range map[string][]string{
		"tools": g.Tools, "verbs": g.Verbs, "kinds": g.Kinds, "namespaces": g.Namespaces, "names": g.Names,
	} {
		if len(list) > maxList {
			return fmt.Errorf("%s has %d entries; the limit is %d", field, len(list), maxList)
		}
	}
	writes := false
	for _, t := range g.Tools {
		if !toolRe.MatchString(t) || !slices.Contains(lim.Tools, t) {
			return fmt.Errorf("tool %q is not one this agent may call", t)
		}
		writes = writes || !readOnly[t]
	}
	for _, v := range g.Verbs {
		if !slices.Contains(verbs, v) {
			return fmt.Errorf("verb %q is not one of %v", v, verbs)
		}
	}
	for _, k := range g.Kinds {
		if !kindRe.MatchString(k) {
			return fmt.Errorf("kind %q is not a kind name", k)
		}
	}
	for _, ns := range g.Namespaces {
		if !slices.Contains(lim.Namespaces, ns) {
			return fmt.Errorf("namespace %q is not one a task may name (%v)", ns, lim.Namespaces)
		}
	}
	if writes && len(g.Namespaces) == 0 {
		return errors.New("a grant with a write tool must name its namespaces")
	}
	for _, n := range g.Names {
		if !nameRe.MatchString(n) {
			return fmt.Errorf("name %q is not an object name", n)
		}
	}
	return nil
}

// toCEL turns a grant into one CEL condition over the normalized request. Every value passed the
// patterns above, and is quoted besides, so none can change the expression's structure.
func toCEL(g Grant) string {
	in := func(field string, values []string) string {
		q := make([]string, len(values))
		for i, v := range values {
			q[i] = strconv.Quote(v)
		}
		return "req." + field + " in [" + strings.Join(q, ", ") + "]"
	}
	parts := []string{in("tool", g.Tools)}
	for _, f := range []struct {
		field  string
		values []string
	}{{"verb", g.Verbs}, {"kind", g.Kinds}, {"namespace", g.Namespaces}, {"name", g.Names}} {
		if len(f.values) > 0 {
			parts = append(parts, in(f.field, f.values))
		}
	}
	return strings.Join(parts, " && ")
}

// Allows reports whether every request matches a grant, and if not, which request didn't.
func (p *Policy) Allows(reqs []normalize.Request) (bool, string) {
	if len(reqs) == 0 {
		return false, "the call does nothing the policy can check"
	}
	for _, r := range reqs {
		if d, _ := p.engine.Decide([]normalize.Request{r}, nil); d != policy.Allow {
			what := r.Verb + " " + r.Kind
			if r.Namespace != "" {
				what += " in " + r.Namespace
			}
			if r.Name != "" {
				what += " named " + r.Name
			}
			return false, fmt.Sprintf("%s (%s) is outside this task's policy", what, r.Tool)
		}
	}
	return true, ""
}
