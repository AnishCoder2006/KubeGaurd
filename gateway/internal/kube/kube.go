// Package kube is a minimal Kubernetes REST client for the gateway's own checks (target
// resourceVersions, dry runs). It acts as agent-sa via the same kubeconfig the MCP server uses,
// so the gateway never sees more of the cluster than the agent could.
package kube

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

// Client talks to one API server with one bearer token.
type Client struct {
	server    string
	token     string
	namespace string // default namespace from the kubeconfig context
	hc        *http.Client

	mu        sync.Mutex
	discovery map[string][]resource // "v1" or "apps/v1" -> resources
}

type resource struct {
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Namespaced bool   `json:"namespaced"`
}

// APIError is a non-2xx answer from the API server, with its Status message.
type APIError struct {
	Code    int
	Message string
}

func (e *APIError) Error() string { return fmt.Sprintf("%s (HTTP %d)", e.Message, e.Code) }

// IsNotFound reports whether err is a 404 from the API server.
func IsNotFound(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Code == http.StatusNotFound
}

// New builds a client from parts (tests use this with an httptest server).
func New(server, token, namespace string, hc *http.Client) *Client {
	if hc == nil {
		hc = http.DefaultClient
	}
	if namespace == "" {
		namespace = "default"
	}
	return &Client{server: strings.TrimSuffix(server, "/"), token: token, namespace: namespace, hc: hc,
		discovery: map[string][]resource{}}
}

// FromKubeconfig loads the current context of a token-based kubeconfig (as written by
// deploy/scripts/agent-kubeconfig.sh). Client certificates and insecure TLS are refused.
func FromKubeconfig(path string) (*Client, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var kc struct {
		CurrentContext string `yaml:"current-context"`
		Contexts       []struct {
			Name    string `yaml:"name"`
			Context struct {
				Cluster, User, Namespace string
			} `yaml:"context"`
		} `yaml:"contexts"`
		Clusters []struct {
			Name    string `yaml:"name"`
			Cluster struct {
				Server   string `yaml:"server"`
				CAData   string `yaml:"certificate-authority-data"`
				Insecure bool   `yaml:"insecure-skip-tls-verify"`
			} `yaml:"cluster"`
		} `yaml:"clusters"`
		Users []struct {
			Name string `yaml:"name"`
			User struct {
				Token string `yaml:"token"`
			} `yaml:"user"`
		} `yaml:"users"`
	}
	if err := yaml.Unmarshal(data, &kc); err != nil {
		return nil, fmt.Errorf("kubeconfig: %w", err)
	}
	var cluster, user, ns string
	for _, c := range kc.Contexts {
		if c.Name == kc.CurrentContext {
			cluster, user, ns = c.Context.Cluster, c.Context.User, c.Context.Namespace
		}
	}
	if cluster == "" {
		return nil, fmt.Errorf("kubeconfig: current context %q not found", kc.CurrentContext)
	}
	var server, caData, token string
	for _, c := range kc.Clusters {
		if c.Name == cluster {
			if c.Cluster.Insecure {
				return nil, errors.New("kubeconfig: insecure-skip-tls-verify is not allowed")
			}
			server, caData = c.Cluster.Server, c.Cluster.CAData
		}
	}
	for _, u := range kc.Users {
		if u.Name == user {
			token = u.User.Token
		}
	}
	if server == "" || token == "" || caData == "" {
		return nil, errors.New("kubeconfig: need a server, certificate-authority-data and a token")
	}
	ca, err := base64.StdEncoding.DecodeString(caData)
	if err != nil {
		return nil, fmt.Errorf("kubeconfig: certificate-authority-data: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca) {
		return nil, errors.New("kubeconfig: no CA certificates found")
	}
	hc := &http.Client{
		Timeout:   15 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}},
	}
	return New(server, token, ns, hc), nil
}

// DefaultNamespace is the namespace the MCP server uses when a call doesn't name one.
func (c *Client) DefaultNamespace() string { return c.namespace }

// Do sends one request. Non-2xx answers become *APIError with the server's message.
func (c *Client) Do(ctx context.Context, method, path, contentType string, body []byte) ([]byte, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.server+path, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	out, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var st struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(out, &st)
		if st.Message == "" {
			st.Message = strings.TrimSpace(string(out))
		}
		return nil, &APIError{Code: resp.StatusCode, Message: st.Message}
	}
	return out, nil
}

// Object fetches one object as a map.
func (c *Client) Object(ctx context.Context, path string) (map[string]any, error) {
	body, err := c.Do(ctx, http.MethodGet, path, "", nil)
	if err != nil {
		return nil, err
	}
	obj := map[string]any{}
	if err := json.Unmarshal(body, &obj); err != nil {
		return nil, err
	}
	return obj, nil
}

// Path returns the REST path of an object (name may be empty for the collection).
// An empty namespace on a namespaced kind means the client's default namespace.
func (c *Client) Path(ctx context.Context, apiVersion, kind, namespace, name string) (string, error) {
	if apiVersion == "" && kind == "Pod" {
		apiVersion = "v1"
	}
	res, err := c.lookup(ctx, apiVersion, kind)
	if err != nil {
		return "", err
	}
	p := "/apis/" + apiVersion
	if !strings.Contains(apiVersion, "/") {
		p = "/api/" + apiVersion
	}
	if res.Namespaced {
		if namespace == "" {
			namespace = c.namespace
		}
		p += "/namespaces/" + url.PathEscape(namespace)
	}
	p += "/" + res.Name
	if name != "" {
		p += "/" + url.PathEscape(name)
	}
	return p, nil
}

func (c *Client) lookup(ctx context.Context, apiVersion, kind string) (resource, error) {
	if apiVersion == "" || kind == "" {
		return resource{}, errors.New("apiVersion and kind are required")
	}
	c.mu.Lock()
	list, ok := c.discovery[apiVersion]
	c.mu.Unlock()
	if !ok {
		p := "/apis/" + apiVersion
		if !strings.Contains(apiVersion, "/") {
			p = "/api/" + apiVersion
		}
		body, err := c.Do(ctx, http.MethodGet, p, "", nil)
		if err != nil {
			return resource{}, fmt.Errorf("discover %s: %w", apiVersion, err)
		}
		var doc struct {
			Resources []resource `json:"resources"`
		}
		if err := json.Unmarshal(body, &doc); err != nil {
			return resource{}, err
		}
		for _, r := range doc.Resources {
			if !strings.Contains(r.Name, "/") { // skip subresources such as pods/log
				list = append(list, r)
			}
		}
		c.mu.Lock()
		c.discovery[apiVersion] = list
		c.mu.Unlock()
	}
	for _, r := range list {
		if r.Kind == kind {
			return r, nil
		}
	}
	return resource{}, fmt.Errorf("kind %s not served by %s", kind, apiVersion)
}

// ResourceVersion reads metadata.resourceVersion of an object; "" if it doesn't exist yet.
func (c *Client) ResourceVersion(ctx context.Context, apiVersion, kind, namespace, name string) (string, error) {
	p, err := c.Path(ctx, apiVersion, kind, namespace, name)
	if err != nil {
		return "", err
	}
	obj, err := c.Object(ctx, p)
	if IsNotFound(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	meta, _ := obj["metadata"].(map[string]any)
	rv, _ := meta["resourceVersion"].(string)
	return rv, nil
}
