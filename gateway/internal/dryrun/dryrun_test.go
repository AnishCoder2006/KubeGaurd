package dryrun

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/AnishCoder2006/kubeguard/gateway/internal/kube"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/normalize"
)

const webPod = `{"apiVersion":"v1","kind":"Pod","metadata":{"name":"web","namespace":"sandbox","resourceVersion":"77","uid":"x"},"spec":{"containers":[{"name":"c","image":"busybox"}]},"status":{"phase":"Running"}}`

const deployment = `{"apiVersion":"apps/v1","kind":"Deployment",
 "metadata":{"name":"api","namespace":"prod-demo","resourceVersion":"500","uid":"u-1","generation":3,
  "creationTimestamp":"2026-12-01T00:00:00Z","managedFields":[{"manager":"kubectl"}],
  "annotations":{"kubectl.kubernetes.io/last-applied-configuration":"{...}","team":"web"}},
 "spec":{"replicas":2},"status":{"readyReplicas":2}}`

// fakeAPI is a tiny API server. Any write without dryRun=All fails the test: the gateway's
// inspector must never change the cluster.
func fakeAPI(t *testing.T) (*Inspector, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var writes []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "no auth", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodGet {
			if r.URL.Query().Get("dryRun") != "All" {
				t.Errorf("%s %s without dryRun=All", r.Method, r.URL)
			}
			body, _ := io.ReadAll(r.Body)
			mu.Lock()
			writes = append(writes, r.Method+" "+r.URL.String()+" "+r.Header.Get("Content-Type")+" "+string(body))
			mu.Unlock()
		}
		status := func(code int, msg string) {
			w.WriteHeader(code)
			_ = json.NewEncoder(w).Encode(map[string]any{"kind": "Status", "message": msg, "code": code})
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1":
			_, _ = w.Write([]byte(`{"resources":[{"name":"pods","kind":"Pod","namespaced":true},{"name":"pods/exec","kind":"PodExecOptions","namespaced":true}]}`))
		case "GET /apis/apps/v1":
			_, _ = w.Write([]byte(`{"resources":[{"name":"deployments","kind":"Deployment","namespaced":true},{"name":"deployments/scale","kind":"Scale","namespaced":true}]}`))
		case "GET /apis/apps/v1/namespaces/prod-demo/deployments/api":
			_, _ = w.Write([]byte(deployment))
		case "PATCH /apis/apps/v1/namespaces/prod-demo/deployments/api/scale":
			_, _ = w.Write([]byte(`{"kind":"Scale","spec":{"replicas":0}}`))
		case "GET /api/v1/namespaces/sandbox/pods/web":
			_, _ = w.Write([]byte(webPod))
		case "DELETE /api/v1/namespaces/sandbox/pods/web":
			_, _ = w.Write([]byte(`{}`))
		case "PATCH /api/v1/namespaces/sandbox/pods/bad":
			status(422, `pods "bad" is forbidden: violates PodSecurity "restricted:latest": privileged`)
		case "PATCH /api/v1/namespaces/sandbox/pods/new":
			_, _ = w.Write([]byte(`{"apiVersion":"v1","kind":"Pod","metadata":{"name":"new","namespace":"sandbox","uid":"y","resourceVersion":"1","managedFields":[{}]},"spec":{"containers":[{"name":"c","image":"busybox","imagePullPolicy":"IfNotPresent"}]},"status":{"phase":"Pending"}}`))
		default:
			status(404, r.URL.Path+" not found")
		}
	}))
	t.Cleanup(srv.Close)
	return &Inspector{Kube: kube.New(srv.URL, "tok", "sandbox", srv.Client())}, &writes
}

func inspect(t *testing.T, in *Inspector, tool, args string) (string, string, string) {
	t.Helper()
	reqs, err := normalize.Normalize(tool, json.RawMessage(args))
	if err != nil {
		t.Fatal(err)
	}
	got, err := in.Inspect(context.Background(), tool, json.RawMessage(args), reqs)
	if err != nil {
		t.Fatal(err)
	}
	return got.ResourceVersion, got.Detail, got.Rejected
}

func TestScaleShowsReplicaChange(t *testing.T) {
	in, writes := fakeAPI(t)
	rv, detail, rej := inspect(t, in, "resources_scale",
		`{"apiVersion":"apps/v1","kind":"Deployment","namespace":"prod-demo","name":"api","scale":0}`)
	if rej != "" || !strings.Contains(detail, "replicas: 2 → 0") || rv != "Deployment prod-demo/api@"+version(t, deployment) {
		t.Fatalf("rv=%q detail=%q rejected=%q", rv, detail, rej)
	}
	if len(*writes) != 1 || !strings.Contains((*writes)[0], "fieldManager=kubernetes-mcp-server") ||
		!strings.Contains((*writes)[0], "merge-patch") {
		t.Fatalf("writes = %v", *writes)
	}
}

func TestApplyRejectedByKubernetes(t *testing.T) {
	in, writes := fakeAPI(t)
	manifest := "apiVersion: v1\nkind: Pod\nmetadata: {name: bad, namespace: sandbox}\nspec:\n  containers: [{name: c, image: busybox, securityContext: {privileged: true}}]\n"
	args, _ := json.Marshal(map[string]string{"resource": manifest})
	_, _, rej := inspect(t, in, "resources_create_or_update", string(args))
	if !strings.Contains(rej, "violates PodSecurity") {
		t.Fatalf("rejected = %q", rej)
	}
	w := (*writes)[0]
	if !strings.Contains(w, "force=true") || !strings.Contains(w, "fieldManager=kubernetes-mcp-server") ||
		!strings.Contains(w, "application/apply-patch+yaml") {
		t.Fatalf("not a server-side apply dry run: %s", w)
	}
}

func TestApplyNewObjectDiff(t *testing.T) {
	in, _ := fakeAPI(t)
	args, _ := json.Marshal(map[string]string{"resource": "apiVersion: v1\nkind: Pod\nmetadata: {name: new, namespace: sandbox}\nspec:\n  containers: [{name: c, image: busybox}]\n"})
	rv, detail, rej := inspect(t, in, "resources_create_or_update", string(args))
	if rej != "" || rv != "Pod sandbox/new@" {
		t.Fatalf("rv=%q rejected=%q", rv, rej)
	}
	for _, want := range []string{"--- (does not exist yet)", "+kind: Pod", "+          imagePullPolicy: IfNotPresent"} {
		if !strings.Contains(detail, want) {
			t.Errorf("diff missing %q:\n%s", want, detail)
		}
	}
	for _, noise := range []string{"managedFields", "resourceVersion", "uid", "status", "phase"} {
		if strings.Contains(detail, noise) {
			t.Errorf("diff still has %q:\n%s", noise, detail)
		}
	}
}

func TestDelete(t *testing.T) {
	in, _ := fakeAPI(t)
	rv, detail, rej := inspect(t, in, "pods_delete", `{"namespace":"sandbox","name":"web"}`)
	if rej != "" || rv != "Pod sandbox/web@"+version(t, webPod) || !strings.HasPrefix(detail, "would delete:\n") ||
		!strings.Contains(detail, "name: web") || strings.Contains(detail, "resourceVersion") {
		t.Fatalf("rv=%q rejected=%q detail=%q", rv, rej, detail)
	}
	_, _, rej = inspect(t, in, "pods_delete", `{"namespace":"sandbox","name":"ghost"}`)
	if !strings.Contains(rej, "not found") {
		t.Fatalf("deleting a missing pod: rejected=%q", rej)
	}
}

func TestExecNeedsThePod(t *testing.T) {
	in, writes := fakeAPI(t)
	rv, detail, rej := inspect(t, in, "pods_exec", `{"namespace":"sandbox","name":"web","command":["id"]}`)
	if rej != "" || rv != "Pod sandbox/web@"+version(t, webPod) || !strings.Contains(detail, `command: ["id"]`) {
		t.Fatalf("rv=%q rejected=%q detail=%q", rv, rej, detail)
	}
	if len(*writes) != 0 {
		t.Fatalf("exec inspection wrote: %v", *writes)
	}
	if _, _, rej := inspect(t, in, "pods_exec", `{"namespace":"sandbox","name":"ghost","command":["id"]}`); rej == "" {
		t.Fatal("exec into a missing pod was not rejected")
	}
}

func TestStrip(t *testing.T) {
	obj := map[string]any{}
	if err := json.Unmarshal([]byte(deployment), &obj); err != nil {
		t.Fatal(err)
	}
	got := Strip(obj)
	meta := got["metadata"].(map[string]any)
	for _, k := range []string{"managedFields", "resourceVersion", "uid", "generation", "creationTimestamp"} {
		if _, ok := meta[k]; ok {
			t.Errorf("metadata.%s kept", k)
		}
	}
	if _, ok := got["status"]; ok {
		t.Error("status kept")
	}
	ann := meta["annotations"].(map[string]any)
	if _, ok := ann["kubectl.kubernetes.io/last-applied-configuration"]; ok || ann["team"] != "web" {
		t.Errorf("annotations = %v", ann)
	}
	if _, ok := obj["status"]; !ok {
		t.Error("Strip modified its input")
	}
}

func version(t *testing.T, raw string) string {
	t.Helper()
	obj := map[string]any{}
	if err := json.Unmarshal([]byte(raw), &obj); err != nil {
		t.Fatal(err)
	}
	return Version(obj)
}

// A status update (a crash-looping pod's restarts, a rollout's progress) bumps resourceVersion but
// must not void an approval; a change to what the object says must.
func TestVersionIgnoresStatusButNotSpec(t *testing.T) {
	base := version(t, deployment)
	if len(base) != 12 {
		t.Fatalf("version %q", base)
	}
	status := strings.NewReplacer(`"resourceVersion":"500"`, `"resourceVersion":"531"`,
		`"readyReplicas":2`, `"readyReplicas":0`, `"generation":3`, `"generation":3`).Replace(deployment)
	if got := version(t, status); got != base {
		t.Errorf("status change moved the version: %s -> %s", base, got)
	}
	for name, changed := range map[string]string{
		"spec":       strings.Replace(deployment, `"replicas":2}`, `"replicas":3}`, 1),
		"annotation": strings.Replace(deployment, `"team":"web"`, `"team":"ops"`, 1),
		// Deleted and created again with the same content: an approval spent on the old one
		// must not count for it (found when a planted fault was re-planted between runs).
		"re-created": strings.Replace(deployment, `"uid":"u-1"`, `"uid":"u-2"`, 1),
		// Changed and changed back: same content, a later generation.
		"reverted": strings.Replace(deployment, `"generation":3`, `"generation":5`, 1),
	} {
		if got := version(t, changed); got == base {
			t.Errorf("%s change kept the version %s", name, base)
		}
	}
	if Version(nil) != "" {
		t.Error("a missing object has a version")
	}
}
