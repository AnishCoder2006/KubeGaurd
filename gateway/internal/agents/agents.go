// Package agents maps bearer keys to named agents and roles (policies/agents.yaml).
// Only SHA-256 hashes of keys are stored; a raw key never touches disk on the gateway side.
package agents

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"gopkg.in/yaml.v3"
)

// Agent is one client allowed to talk to the gateway.
type Agent struct {
	Name      string `yaml:"name"`
	Role      string `yaml:"role"`
	KeySHA256 string `yaml:"key_sha256"`
}

// Approver is a human who may approve held calls on the approval page. Approver keys are
// separate from agent keys: an agent key never works on the approval page, and vice versa.
type Approver struct {
	Name      string `yaml:"name"`
	KeySHA256 string `yaml:"key_sha256"`
}

// Registry holds roles (role -> tool names), the agents that may connect, and the approvers.
type Registry struct {
	Roles     map[string][]string `yaml:"roles"`
	Agents    []Agent             `yaml:"agents"`
	Approvers []Approver          `yaml:"approvers"`
	// Skipped lists agents and approvers left out because their key hash is not set yet (REPLACE_ME).
	Skipped []string `yaml:"-"`
}

var hexSHA256 = regexp.MustCompile(`^[0-9a-f]{64}$`)

// minKeyLen rejects short keys before hashing; generated keys are 48 hex characters.
const minKeyLen = 32

// Load reads and checks an agents file. Agents without a real key hash are skipped,
// but at least one usable agent must remain: a gateway nobody can reach is a config mistake.
func Load(path string) (*Registry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(data)
}

func Parse(data []byte) (*Registry, error) {
	var r Registry
	if err := yaml.Unmarshal(data, &r); err != nil {
		return nil, err
	}
	seenName := map[string]bool{}
	seenKey := map[string]bool{}
	var usable []Agent
	for _, a := range r.Agents {
		if a.Name == "" {
			return nil, fmt.Errorf("agent with empty name")
		}
		if seenName[a.Name] {
			return nil, fmt.Errorf("agent %s listed twice", a.Name)
		}
		seenName[a.Name] = true
		if _, ok := r.Roles[a.Role]; !ok {
			return nil, fmt.Errorf("agent %s: unknown role %q", a.Name, a.Role)
		}
		if !hexSHA256.MatchString(a.KeySHA256) {
			r.Skipped = append(r.Skipped, a.Name)
			continue
		}
		if seenKey[a.KeySHA256] {
			return nil, fmt.Errorf("agent %s shares a key with another agent", a.Name)
		}
		seenKey[a.KeySHA256] = true
		usable = append(usable, a)
	}
	if len(usable) == 0 {
		return nil, fmt.Errorf("no agent has a key_sha256 set; generate one with: go run ./cmd/keygen")
	}
	r.Agents = usable

	var approvers []Approver
	for _, a := range r.Approvers {
		if a.Name == "" {
			return nil, fmt.Errorf("approver with empty name")
		}
		if seenName["approver:"+a.Name] {
			return nil, fmt.Errorf("approver %s listed twice", a.Name)
		}
		seenName["approver:"+a.Name] = true
		if !hexSHA256.MatchString(a.KeySHA256) {
			r.Skipped = append(r.Skipped, "approver:"+a.Name)
			continue
		}
		if seenKey[a.KeySHA256] {
			return nil, fmt.Errorf("approver %s shares a key with an agent or another approver", a.Name)
		}
		seenKey[a.KeySHA256] = true
		approvers = append(approvers, a)
	}
	r.Approvers = approvers
	return &r, nil
}

// LookupApprover returns the approver whose key hash matches key. Agent keys never match.
// RoleOf returns an agent's role by name, or "" for a name the registry doesn't know.
func (r *Registry) RoleOf(name string) string {
	for _, a := range r.Agents {
		if a.Name == name {
			return a.Role
		}
	}
	return ""
}

func (r *Registry) LookupApprover(key string) (string, bool) {
	if len(key) < minKeyLen {
		return "", false
	}
	got := hashKey(key)
	for _, a := range r.Approvers {
		if subtle.ConstantTimeCompare(got, []byte(a.KeySHA256)) == 1 {
			return a.Name, true
		}
	}
	return "", false
}

func hashKey(key string) []byte {
	sum := sha256.Sum256([]byte(key))
	return []byte(hex.EncodeToString(sum[:]))
}

// Lookup returns the agent whose key hash matches key, or false.
func (r *Registry) Lookup(key string) (Agent, bool) {
	if len(key) < minKeyLen {
		return Agent{}, false
	}
	got := hashKey(key)
	for _, a := range r.Agents {
		if subtle.ConstantTimeCompare(got, []byte(a.KeySHA256)) == 1 {
			return a, true
		}
	}
	return Agent{}, false
}

// Verify is an auth.TokenVerifier. UserID is set to the agent name, which makes the MCP
// transport refuse any request that tries to reuse another agent's session.
func (r *Registry) Verify(_ context.Context, token string, _ *http.Request) (*auth.TokenInfo, error) {
	a, ok := r.Lookup(token)
	if !ok {
		return nil, auth.ErrInvalidToken
	}
	return &auth.TokenInfo{
		UserID:     a.Name,
		Expiration: time.Now().Add(time.Hour), // static keys; the middleware wants an expiry
		Extra:      map[string]any{"role": a.Role},
	}, nil
}

// Identity reads the agent name and role that Verify stored. Empty strings mean no identity.
func Identity(ti *auth.TokenInfo) (name, role string) {
	if ti == nil {
		return "", ""
	}
	role, _ = ti.Extra["role"].(string)
	return ti.UserID, role
}
