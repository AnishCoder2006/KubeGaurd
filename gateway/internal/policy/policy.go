// Package policy evaluates CEL rules over normalized requests: allow, approve or deny.
package policy

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"

	"cel.dev/cel-go/cel"
	"gopkg.in/yaml.v3"

	"github.com/AnishCoder2006/kubeguard/gateway/internal/normalize"
)

type Decision string

const (
	Allow   Decision = "allow"
	Approve Decision = "approve"
	Deny    Decision = "deny"
)

type rule struct {
	Name     string   `yaml:"name"`
	When     string   `yaml:"when"`
	Decision Decision `yaml:"decision"`
	prg      cel.Program
}

type Engine struct {
	Rules   []rule   `yaml:"rules"`
	Default Decision `yaml:"default"`
	// TaskNamespaces are the namespaces a task policy may name (week 9); none means task
	// policies are refused.
	TaskNamespaces []string `yaml:"task_namespaces"`
	Version        string   `yaml:"-"` // hash of the policy file, recorded in every audit entry
}

// Load reads and compiles a policy file. Any bad rule stops startup.
func Load(path string) (*Engine, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(data)
}

func Parse(data []byte) (*Engine, error) {
	var e Engine
	if err := yaml.Unmarshal(data, &e); err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	e.Version = hex.EncodeToString(sum[:])[:12]

	for i := range e.Rules {
		if err := e.Rules[i].compile(); err != nil {
			return nil, err
		}
	}
	if e.Default == "" {
		e.Default = Deny
	}
	return &e, nil
}

// FromRules compiles rules built in code (a task policy's grants), checked in order like a file's.
func FromRules(rules []RuleInfo, def Decision, version string) (*Engine, error) {
	e := &Engine{Default: def, Version: version}
	for _, d := range rules {
		r := rule{Name: d.Name, When: d.When, Decision: d.Decision}
		if err := r.compile(); err != nil {
			return nil, err
		}
		e.Rules = append(e.Rules, r)
	}
	return e, nil
}

func newEnv() (*cel.Env, error) {
	return cel.NewEnv(
		cel.Variable("req", cel.MapType(cel.StringType, cel.DynType)),
		cel.Variable("session", cel.MapType(cel.StringType, cel.DynType)),
	)
}

func (r *rule) compile() error {
	switch r.Decision {
	case Allow, Approve, Deny:
	default:
		return fmt.Errorf("rule %s: unknown decision %q", r.Name, r.Decision)
	}
	env, err := newEnv()
	if err != nil {
		return err
	}
	ast, iss := env.Compile(r.When)
	if iss.Err() != nil {
		return fmt.Errorf("rule %s: %w", r.Name, iss.Err())
	}
	if ast.OutputType() != cel.BoolType {
		return fmt.Errorf("rule %s must return true or false", r.Name)
	}
	r.prg, err = env.Program(ast)
	return err
}

// RuleInfo is one rule as written in the policy file.
type RuleInfo struct {
	Name     string   `json:"name"`
	When     string   `json:"when"`
	Decision Decision `json:"decision"`
}

// List returns the rules in the order they are checked.
func (e *Engine) List() []RuleInfo {
	out := make([]RuleInfo, len(e.Rules))
	for i, r := range e.Rules {
		out[i] = RuleInfo{Name: r.Name, When: r.When, Decision: r.Decision}
	}
	return out
}

// WithFirst returns a copy of the engine with one more rule checked before all the others: a
// draft from rule suggestions or the console's playground, replayed against the audit log. It
// is never used to decide a live call.
func (e *Engine) WithFirst(d RuleInfo) (*Engine, error) {
	if d.Name == "" {
		return nil, fmt.Errorf("the rule needs a name")
	}
	r := rule{Name: d.Name, When: d.When, Decision: d.Decision}
	if err := r.compile(); err != nil {
		return nil, err
	}
	out := &Engine{Rules: append([]rule{r}, e.Rules...), Default: e.Default, Version: e.Version + "+draft"}
	return out, nil
}

// Decide checks every Request a call produces. The strictest result wins: deny > approve > allow.
func (e *Engine) Decide(reqs []normalize.Request, session map[string]any) (Decision, string) {
	if len(reqs) == 0 {
		return Deny, "no requests"
	}
	final, why := Allow, ""
	for _, r := range reqs {
		d, ruleName := e.one(r, session)
		if why == "" || rank(d) > rank(final) {
			final, why = d, ruleName
		}
	}
	return final, why
}

func (e *Engine) one(r normalize.Request, session map[string]any) (Decision, string) {
	flags := make([]any, len(r.Flags))
	for i, f := range r.Flags {
		flags[i] = f
	}
	if session == nil {
		session = map[string]any{}
	}
	input := map[string]any{
		"req": map[string]any{"tool": r.Tool, "verb": r.Verb, "apiVersion": r.APIVersion, "kind": r.Kind,
			"subresource": r.Subresource, "namespace": r.Namespace, "name": r.Name, "flags": flags},
		"session": session,
	}
	for _, ru := range e.Rules {
		out, _, err := ru.prg.Eval(input)
		if err != nil {
			return Deny, "error in rule " + ru.Name // fail closed
		}
		if b, ok := out.Value().(bool); ok && b {
			return ru.Decision, ru.Name
		}
	}
	return e.Default, "default"
}

func rank(d Decision) int {
	return map[Decision]int{Allow: 0, Approve: 1, Deny: 2}[d]
}
