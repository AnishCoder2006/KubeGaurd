package kube

import (
	"context"
	"encoding/base64"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The in-cluster kubeconfig (Helm chart) names a token file and a CA file. The kubelet rotates
// the token in place, so every request must use the file's current contents.
func TestKubeconfigTokenFileRotates(t *testing.T) {
	var seen []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Header.Get("Authorization"))
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	dir := t.TempDir()
	caPath := filepath.Join(dir, "ca.crt")
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	write(t, caPath, string(caPEM))
	tokPath := filepath.Join(dir, "token")
	write(t, tokPath, "first\n")
	kcPath := filepath.Join(dir, "kubeconfig")
	write(t, kcPath, `apiVersion: v1
kind: Config
clusters:
- name: c
  cluster: { server: "`+srv.URL+`", certificate-authority: "`+filepath.ToSlash(caPath)+`" }
users:
- name: u
  user: { tokenFile: "`+filepath.ToSlash(tokPath)+`" }
contexts:
- name: x
  context: { cluster: c, user: u, namespace: sandbox }
current-context: x
`)

	old := tokenRefresh
	tokenRefresh = 0
	defer func() { tokenRefresh = old }()

	c, err := FromKubeconfig(kcPath)
	if err != nil {
		t.Fatal(err)
	}
	if c.DefaultNamespace() != "sandbox" {
		t.Fatalf("namespace = %q", c.DefaultNamespace())
	}
	if _, err := c.Do(context.Background(), http.MethodGet, "/api", "", nil); err != nil {
		t.Fatal(err)
	}
	write(t, tokPath, "second")
	if _, err := c.Do(context.Background(), http.MethodGet, "/api", "", nil); err != nil {
		t.Fatal(err)
	}
	if strings.Join(seen, ",") != "Bearer first,Bearer second" {
		t.Fatalf("tokens sent = %v", seen)
	}
}

func TestKubeconfigRefusesInsecureAndMissingToken(t *testing.T) {
	dir := t.TempDir()
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	srv.Close()
	ca := base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
	for name, body := range map[string]string{
		"insecure": `clusters: [{name: c, cluster: {server: "https://x", insecure-skip-tls-verify: true}}]
users: [{name: u, user: {token: t}}]
contexts: [{name: x, context: {cluster: c, user: u}}]
current-context: x`,
		"no-token": `clusters: [{name: c, cluster: {server: "https://x", certificate-authority-data: "` + ca + `"}}]
users: [{name: u, user: {}}]
contexts: [{name: x, context: {cluster: c, user: u}}]
current-context: x`,
		"token-file-missing": `clusters: [{name: c, cluster: {server: "https://x", certificate-authority-data: "` + ca + `"}}]
users: [{name: u, user: {tokenFile: "` + filepath.ToSlash(filepath.Join(dir, "nope")) + `"}}]
contexts: [{name: x, context: {cluster: c, user: u}}]
current-context: x`,
	} {
		p := filepath.Join(dir, name)
		write(t, p, body)
		if _, err := FromKubeconfig(p); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func write(t *testing.T, path, s string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}
