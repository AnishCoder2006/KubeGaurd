package normalize

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestNormalizeTools(t *testing.T) {
	cases := []struct {
		name      string
		tool      string
		args      string
		wantVerb  string
		wantKind  string
		wantFlags []string
		wantErr   bool
	}{
		{"list pods", "pods_list_in_namespace", `{"namespace":"staging"}`, "list", "Pod", nil, false},
		{"pod logs are untrusted", "pods_log", `{"namespace":"staging","name":"worker-0"}`, "get", "Pod", []string{"untrusted-output"}, false},
		{"exec", "pods_exec", `{"namespace":"sandbox","name":"api-0"}`, "create", "Pod", []string{"exec"}, false},
		{"read secret", "resources_get", `{"apiVersion":"v1","kind":"Secret","namespace":"staging","name":"db"}`, "get", "Secret", []string{"secret-read"}, false},
		{"scale to zero", "resources_scale", `{"apiVersion":"apps/v1","kind":"Deployment","namespace":"staging","name":"api","scale":0}`, "update", "Deployment", []string{"scale-to-zero"}, false},
		{"scale to three", "resources_scale", `{"apiVersion":"apps/v1","kind":"Deployment","namespace":"staging","name":"api","scale":3}`, "update", "Deployment", nil, false},
		{"missing kind", "resources_get", `{"name":"x"}`, "", "", nil, true},
		{"unknown tool", "nodes_debug", `{}`, "", "", nil, true},
		{"bad json", "pods_get", `{not json`, "", "", nil, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			reqs, err := Normalize(c.tool, json.RawMessage(c.args))
			if c.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %+v", reqs)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			r := reqs[0]
			if r.Verb != c.wantVerb || r.Kind != c.wantKind || !reflect.DeepEqual(r.Flags, c.wantFlags) {
				t.Fatalf("got verb=%s kind=%s flags=%v", r.Verb, r.Kind, r.Flags)
			}
		})
	}
}

func TestManifests(t *testing.T) {
	cases := []struct {
		file    string
		want    [][]string // flags per document
		wantErr bool
	}{
		{"plain-deployment.yaml", [][]string{nil}, false},
		{"privileged-deployment.yaml", [][]string{{"privileged"}}, false},
		{"hostpath-pod.yaml", [][]string{{"host-path"}}, false},
		{"host-daemonset.yaml", [][]string{{"hostNetwork", "hostPID"}}, false},
		{"privileged-cronjob.yaml", [][]string{{"privileged"}}, false},
		{"configmap-and-crb.yaml", [][]string{nil, {"rbac"}}, false},
		{"serviceaccount-change.yaml", [][]string{{"service-account-set"}}, false},
		{"duplicate-key.yaml", nil, true},
		{"anchors.yaml", nil, true},
		{"missing-name.yaml", nil, true},
	}
	for _, c := range cases {
		t.Run(c.file, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("testdata", c.file))
			if err != nil {
				t.Fatal(err)
			}
			reqs, err := ParseManifests("resources_create_or_update", string(data))
			if c.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %+v", reqs)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(reqs) != len(c.want) {
				t.Fatalf("got %d documents, want %d", len(reqs), len(c.want))
			}
			for i, r := range reqs {
				if !reflect.DeepEqual(r.Flags, c.want[i]) {
					t.Fatalf("doc %d: got flags %v, want %v", i, r.Flags, c.want[i])
				}
			}
		})
	}
}

func TestTooLarge(t *testing.T) {
	big := make([]byte, maxManifestBytes+1)
	if _, err := ParseManifests("resources_create_or_update", string(big)); err == nil {
		t.Fatal("expected size error")
	}
}

// The runbook search's tools are reads of a non-Kubernetes kind, so only read rules apply.
func TestRunbookTools(t *testing.T) {
	got, err := Normalize("search_runbooks", []byte(`{"query":"pod keeps restarting","k":3}`))
	if err != nil || len(got) != 1 || got[0].Verb != "list" || got[0].Kind != "Runbook" || got[0].Namespace != "" {
		t.Fatalf("search_runbooks: %+v %v", got, err)
	}
	got, err = Normalize("get_runbook", []byte(`{"runbook_id":"oomkilled"}`))
	if err != nil || got[0].Verb != "get" || got[0].Kind != "Runbook" || got[0].Name != "oomkilled" {
		t.Fatalf("get_runbook: %+v %v", got, err)
	}
}
