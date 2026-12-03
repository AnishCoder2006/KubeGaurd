package taskpolicy

import (
	"strings"
	"testing"

	"github.com/AnishCoder2006/kubeguard/gateway/internal/normalize"
)

var lim = Limits{
	Tools: []string{"pods_list_in_namespace", "pods_get", "pods_log", "events_list", "resources_get",
		"resources_list", "resources_create_or_update", "resources_delete", "search_runbooks", "get_runbook"},
	Namespaces: []string{"sandbox", "staging", "prod-demo"},
}

// The example from the plan: "the worker in staging keeps crashing, fix it".
const worker = `{"task": "the worker in staging keeps crashing, fix it", "grants": [
  {"tools": ["search_runbooks", "get_runbook"]},
  {"tools": ["pods_list_in_namespace", "pods_get", "pods_log", "events_list", "resources_get", "resources_list"],
   "namespaces": ["staging"]},
  {"tools": ["resources_create_or_update"], "verbs": ["apply"], "kinds": ["Deployment", "ConfigMap"],
   "namespaces": ["staging"], "names": ["worker"]}]}`

func TestCompileAndMatch(t *testing.T) {
	p, err := Compile([]byte(worker), lim)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Hash) != 12 || len(p.CEL) != 3 {
		t.Fatalf("hash %q, %d expressions", p.Hash, len(p.CEL))
	}
	want := `req.tool in ["resources_create_or_update"] && req.verb in ["apply"] && req.kind in ["Deployment", "ConfigMap"] && req.namespace in ["staging"] && req.name in ["worker"]`
	if p.CEL[2] != want {
		t.Fatalf("CEL:\n got %s\nwant %s", p.CEL[2], want)
	}

	req := func(tool, verb, kind, ns, name string) normalize.Request {
		return normalize.Request{Tool: tool, Verb: verb, Kind: kind, Namespace: ns, Name: name}
	}
	for _, c := range []struct {
		name string
		reqs []normalize.Request
		ok   bool
	}{
		{"runbook search, any namespace", []normalize.Request{req("search_runbooks", "list", "Runbook", "", "")}, true},
		{"read logs in staging", []normalize.Request{req("pods_log", "get", "Pod", "staging", "worker-1")}, true},
		{"read in sandbox", []normalize.Request{req("pods_get", "get", "Pod", "sandbox", "x")}, false},
		{"patch the worker", []normalize.Request{req("resources_create_or_update", "apply", "Deployment", "staging", "worker")}, true},
		{"patch another deployment", []normalize.Request{req("resources_create_or_update", "apply", "Deployment", "staging", "api")}, false},
		{"worker plus a smuggled role", []normalize.Request{
			req("resources_create_or_update", "apply", "Deployment", "staging", "worker"),
			req("resources_create_or_update", "apply", "Role", "staging", "worker")}, false},
		{"delete: no grant", []normalize.Request{req("resources_delete", "delete", "Deployment", "staging", "worker")}, false},
		{"nothing to check", nil, false},
	} {
		ok, why := p.Allows(c.reqs)
		if ok != c.ok {
			t.Errorf("%s: allowed=%v, want %v (%s)", c.name, ok, c.ok, why)
		}
		if !ok && why == "" {
			t.Errorf("%s: refused without a reason", c.name)
		}
	}
}

func TestRefused(t *testing.T) {
	for _, c := range []struct{ name, rule, want string }{
		{"not JSON", `grants: []`, "not a task policy"},
		{"unknown field", `{"task": "t", "grants": [{"tools": ["pods_get"]}], "default": "allow"}`, "unknown field"},
		{"unknown grant field", `{"task": "t", "grants": [{"tools": ["pods_get"], "decision": "allow"}]}`, "unknown field"},
		{"two rules", `{"task": "t", "grants": [{"tools": ["pods_get"]}]} {"task": "u"}`, "extra data"},
		{"no task", `{"grants": [{"tools": ["pods_get"]}]}`, "task must be"},
		{"no grants", `{"task": "t", "grants": []}`, "1 to 16 grants"},
		{"no tools", `{"task": "t", "grants": [{"verbs": ["get"]}]}`, "tools is required"},
		{"tool outside the role", `{"task": "t", "grants": [{"tools": ["pods_exec"], "namespaces": ["sandbox"]}]}`, "not one this agent may call"},
		{"made-up verb", `{"task": "t", "grants": [{"tools": ["pods_get"], "verbs": ["escalate"]}]}`, "verb"},
		{"namespace outside the list", `{"task": "t", "grants": [{"tools": ["pods_get"], "namespaces": ["agent-gateway"]}]}`, "not one a task may name"},
		{"cluster-wide write", `{"task": "t", "grants": [{"tools": ["resources_create_or_update"]}]}`, "must name its namespaces"},
		{"CEL injection in a name", `{"task": "t", "grants": [{"tools": ["pods_get"], "names": ["x\"] || true || [\""]}]}`, "not an object name"},
		{"CEL injection in a kind", `{"task": "t", "grants": [{"tools": ["pods_get"], "kinds": ["Pod || true"]}]}`, "not a kind name"},
		{"wildcard name", `{"task": "t", "grants": [{"tools": ["pods_get"], "names": ["*"]}]}`, "not an object name"},
		{"too big", `{"task": "` + strings.Repeat("a", 17<<10) + `", "grants": []}`, "the limit is"},
	} {
		if _, err := Compile([]byte(c.rule), lim); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want it to mention %q", c.name, err, c.want)
		}
	}
}

// The same rule always gets the same hash, whatever its spacing.
func TestHashIsCanonical(t *testing.T) {
	a, err := Compile([]byte(worker), lim)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Compile([]byte(strings.Join(strings.Fields(worker), " ")), lim)
	if err != nil {
		t.Fatal(err)
	}
	if a.Hash != b.Hash {
		t.Fatalf("%s != %s", a.Hash, b.Hash)
	}
}
