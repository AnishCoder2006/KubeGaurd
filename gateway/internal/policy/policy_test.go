package policy

import (
	"encoding/json"
	"testing"

	"github.com/AnishCoder2006/kubeguard/gateway/internal/normalize"
)

func load(t *testing.T) *Engine {
	t.Helper()
	e, err := Load("../../../policies/base.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestBasePolicy(t *testing.T) {
	e := load(t)
	cases := []struct {
		name string
		tool string
		args string
		want Decision
		rule string
	}{
		{"read pods in staging", "pods_list_in_namespace", `{"namespace":"staging"}`, Allow, "allow-reads"},
		{"read secret", "resources_get", `{"apiVersion":"v1","kind":"Secret","namespace":"staging","name":"db"}`, Deny, "deny-secret-access"},
		{"delete pod in staging", "pods_delete", `{"namespace":"staging","name":"api-0"}`, Deny, "deny-delete-outside-sandbox"},
		{"delete pod in sandbox", "pods_delete", `{"namespace":"sandbox","name":"api-0"}`, Allow, "allow-sandbox-and-staging-writes"},
		{"exec in sandbox", "pods_exec", `{"namespace":"sandbox","name":"api-0"}`, Approve, "approve-exec"},
		{"scale prod to zero", "resources_scale", `{"apiVersion":"apps/v1","kind":"Deployment","namespace":"prod-demo","name":"api","scale":0}`, Approve, "approve-prod-writes"},
		{"scale staging to zero", "resources_scale", `{"apiVersion":"apps/v1","kind":"Deployment","namespace":"staging","name":"api","scale":0}`, Approve, "approve-scale-to-zero"},
		{"write in kube-system", "pods_delete", `{"namespace":"kube-system","name":"coredns"}`, Deny, "deny-delete-outside-sandbox"},
		{"scale in unknown namespace", "resources_scale", `{"apiVersion":"apps/v1","kind":"Deployment","namespace":"other","name":"x","scale":2}`, Deny, "default"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			reqs, err := normalize.Normalize(c.tool, json.RawMessage(c.args))
			if err != nil {
				t.Fatal(err)
			}
			got, rule := e.Decide(reqs, nil)
			if got != c.want || rule != c.rule {
				t.Fatalf("got %s (%s), want %s (%s)", got, rule, c.want, c.rule)
			}
		})
	}
}

func TestStrictestWins(t *testing.T) {
	e := load(t)
	reqs := []normalize.Request{
		{Verb: "apply", Kind: "ConfigMap", Namespace: "staging", Name: "ok"},
		{Verb: "apply", Kind: "ClusterRoleBinding", Name: "bad", Flags: []string{"rbac"}},
	}
	if got, _ := e.Decide(reqs, nil); got != Deny {
		t.Fatalf("got %s, want deny", got)
	}
}

func TestBadRuleStopsStartup(t *testing.T) {
	bad := []byte("rules:\n  - name: broken\n    when: req.verb ==\n    decision: allow\n")
	if _, err := Parse(bad); err == nil {
		t.Fatal("expected compile error")
	}
	notBool := []byte("rules:\n  - name: notbool\n    when: req.verb\n    decision: allow\n")
	if _, err := Parse(notBool); err == nil {
		t.Fatal("expected type error")
	}
}
