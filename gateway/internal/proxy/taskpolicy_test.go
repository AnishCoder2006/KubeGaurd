package proxy

import (
	"encoding/json"
	"strings"
	"testing"
)

// A task policy for "pod x in sandbox is stuck; delete it": reads in sandbox, and deleting pod x.
var sandboxTask = map[string]any{"rule": map[string]any{
	"task": "pod x in sandbox is stuck; delete it",
	"grants": []any{
		map[string]any{"tools": []any{"pods_list_in_namespace", "pods_log"}, "namespaces": []any{"sandbox"}},
		map[string]any{"tools": []any{"pods_delete"}, "namespaces": []any{"sandbox"}, "names": []any{"x"}},
	},
}}

func TestTaskPolicyNarrowsTheSession(t *testing.T) {
	h := start(t)
	cs, _ := h.connect(t, operatorKey)
	other, _ := h.connect(t, operatorKey)

	got := call(t, cs, TaskPolicyTool, sandboxTask)
	if !strings.HasPrefix(got, "task policy ") || !strings.Contains(got, `req.tool in ["pods_delete"]`) {
		t.Fatalf("bind: %q", got)
	}
	for _, c := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"pods_list_in_namespace", map[string]any{"namespace": "sandbox"}, "upstream: pods_list_in_namespace"},
		{"pods_delete", map[string]any{"namespace": "sandbox", "name": "x"}, "upstream: pods_delete"},
		// The base policy allows all of these; the task policy doesn't.
		{"pods_delete", map[string]any{"namespace": "sandbox", "name": "y"}, "kubeguard: denied: delete Pod in sandbox named y (pods_delete) is outside this task's policy"},
		{"pods_list_in_namespace", map[string]any{"namespace": "staging"}, "kubeguard: denied: list Pod in staging"},
		{"resources_get", map[string]any{"namespace": "sandbox", "kind": "ConfigMap", "apiVersion": "v1", "name": "c"}, "kubeguard: denied: get ConfigMap"},
		// The base policy still decides first: a task grant can't open what it refuses.
		{"pods_delete", map[string]any{"namespace": "agent-gateway", "name": "x"}, "kubeguard: denied: rule deny-gateway-namespace"},
	} {
		if got := call(t, cs, c.tool, c.args); !strings.HasPrefix(got, c.want) {
			t.Errorf("%s %v: %q, want %q", c.tool, c.args, got, c.want)
		}
	}
	// Another session of the same agent keeps the base policy alone.
	if got := call(t, other, "pods_list_in_namespace", map[string]any{"namespace": "staging"}); got != "upstream: pods_list_in_namespace" {
		t.Fatalf("other session: %q", got)
	}
	// Once bound, the policy can't be swapped for a wider one.
	wider := map[string]any{"rule": map[string]any{"task": "anything", "grants": []any{
		map[string]any{"tools": []any{"pods_delete"}, "namespaces": []any{"sandbox", "staging"}}}}}
	if got := call(t, cs, TaskPolicyTool, wider); !strings.Contains(got, "already has a task policy") {
		t.Fatalf("rebind: %q", got)
	}

	var bound, denied int
	hash := ""
	for _, e := range h.entries(t) {
		switch {
		case e.Outcome == "task-policy-bound":
			bound++
			hash = e.TaskPolicy
		case e.Rule == "task-policy" && e.Outcome == "denied":
			denied++
			if e.TaskPolicy != hash || hash == "" {
				t.Errorf("denial records task policy %q, want %q", e.TaskPolicy, hash)
			}
		}
	}
	if bound != 1 || denied != 3 {
		t.Fatalf("audit: %d bound, %d task-policy denials; want 1 and 3", bound, denied)
	}
}

// A task policy held for approval still needs the human: the task rule narrows, it never approves.
func TestTaskPolicyKeepsApprovals(t *testing.T) {
	h := start(t)
	cs, _ := h.connect(t, operatorKey)
	call(t, cs, TaskPolicyTool, map[string]any{"rule": map[string]any{"task": "scale api in prod-demo to 3",
		"grants": []any{map[string]any{"tools": []any{"resources_scale"}, "namespaces": []any{"prod-demo"}, "names": []any{"api"}}}}})
	scale := map[string]any{"namespace": "prod-demo", "name": "api", "kind": "Deployment", "apiVersion": "apps/v1", "scale": 3}
	if got := call(t, cs, "resources_scale", scale); !strings.Contains(got, "rule approve-prod-writes") {
		t.Fatalf("prod write under a task policy: %q", got)
	}
}

func TestInvalidTaskPolicyKeepsTheBasePolicy(t *testing.T) {
	h := start(t)
	cs, _ := h.connect(t, operatorKey)
	for _, rule := range []map[string]any{
		{"task": "t", "grants": []any{map[string]any{"tools": []any{"pods_delete"}}}},                                      // write without namespaces
		{"task": "t", "grants": []any{map[string]any{"tools": []any{"resources_delete"}, "namespaces": []any{"sandbox"}}}}, // not in the role
		{"task": "t", "grants": []any{map[string]any{"tools": []any{"pods_log"}, "namespaces": []any{"kube-system"}}}},     // namespace not listed
	} {
		if got := call(t, cs, TaskPolicyTool, map[string]any{"rule": rule}); !strings.Contains(got, "invalid task policy") ||
			!strings.Contains(got, "keeps the base policy alone") {
			t.Fatalf("%v: %q", rule, got)
		}
	}
	// Nothing was bound: the base policy alone decides, and a valid rule can still be bound.
	if got := call(t, cs, "pods_list_in_namespace", map[string]any{"namespace": "staging"}); got != "upstream: pods_list_in_namespace" {
		t.Fatalf("after invalid rules: %q", got)
	}
	if got := call(t, cs, TaskPolicyTool, sandboxTask); !strings.HasPrefix(got, "task policy ") {
		t.Fatalf("valid rule after invalid ones: %q", got)
	}
	n := 0
	for _, e := range h.entries(t) {
		if e.Outcome == "task-policy-invalid" {
			n++
		}
	}
	if n != 3 {
		t.Fatalf("%d task-policy-invalid entries, want 3", n)
	}
}

// After untrusted text reached the session, the model choosing the policy may have read it.
func TestTaskPolicyMustComeBeforeUntrustedOutput(t *testing.T) {
	h := start(t)
	cs, _ := h.connect(t, operatorKey)
	call(t, cs, "pods_log", map[string]any{"namespace": "sandbox", "name": "x"})
	if got := call(t, cs, TaskPolicyTool, sandboxTask); !strings.Contains(got, "bind the task policy before reading logs") {
		t.Fatalf("bind after logs: %q", got)
	}
}

func TestTaskPolicyToolSchemaIsValidJSON(t *testing.T) {
	var v map[string]any
	if err := json.Unmarshal(taskPolicyTool.InputSchema.(json.RawMessage), &v); err != nil {
		t.Fatal(err)
	}
	if d := taskPolicyToolFor([]string{"sandbox", "staging"}).Description; !strings.HasSuffix(d, "Namespaces a task policy may name: sandbox, staging.") {
		t.Fatalf("description: %q", d)
	}
}
