// Package normalize turns raw MCP tool calls into descriptions of what they do to the cluster.
package normalize

import (
	"encoding/json"
	"errors"
	"fmt"
)

// Request describes one thing a tool call does to the cluster.
type Request struct {
	Tool        string   `json:"tool"`
	Verb        string   `json:"verb"` // get, list, create, apply, update, delete
	APIVersion  string   `json:"apiVersion,omitempty"`
	Kind        string   `json:"kind"`
	Subresource string   `json:"subresource,omitempty"`
	Namespace   string   `json:"namespace,omitempty"`
	Name        string   `json:"name,omitempty"`
	Flags       []string `json:"flags,omitempty"`
}

var ErrUnknownTool = errors.New("unknown tool")

// Normalize turns a raw tool call into one or more Requests.
// Any error means the gateway must deny the call.
// Tool and argument names: confirm against docs/tools-snapshot.json for your pinned server version.
func Normalize(tool string, raw json.RawMessage) ([]Request, error) {
	args := map[string]any{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &args); err != nil {
			return nil, fmt.Errorf("bad arguments: %w", err)
		}
	}
	str := func(k string) string { v, _ := args[k].(string); return v }
	r := Request{Tool: tool, Namespace: str("namespace"), Name: str("name")}

	switch tool {
	case "pods_list", "pods_list_in_namespace":
		r.Verb, r.Kind = "list", "Pod"
	case "pods_get":
		r.Verb, r.Kind = "get", "Pod"
	case "pods_log":
		r.Verb, r.Kind, r.Subresource = "get", "Pod", "log"
		r.Flags = []string{"untrusted-output"}
	case "pods_delete":
		r.Verb, r.Kind = "delete", "Pod"
	case "pods_exec":
		r.Verb, r.Kind, r.Subresource = "create", "Pod", "exec"
		r.Flags = []string{"exec"}
	case "pods_run":
		r.Verb, r.Kind = "create", "Pod"
		r.Flags = []string{"new-workload"}
	case "events_list":
		r.Verb, r.Kind = "list", "Event"
		r.Flags = []string{"untrusted-output"}
	case "namespaces_list":
		r.Verb, r.Kind = "list", "Namespace"
	case "resources_list", "resources_get", "resources_delete":
		r.Verb = map[string]string{"resources_list": "list", "resources_get": "get", "resources_delete": "delete"}[tool]
		r.APIVersion, r.Kind = str("apiVersion"), str("kind")
		if r.Kind == "" {
			return nil, errors.New("missing kind")
		}
		if r.Kind == "Secret" && r.Verb != "delete" {
			r.Flags = append(r.Flags, "secret-read")
		}
	case "resources_scale":
		r.Verb, r.APIVersion, r.Kind, r.Subresource = "update", str("apiVersion"), str("kind"), "scale"
		if n, ok := args["scale"].(float64); ok && n == 0 {
			r.Flags = append(r.Flags, "scale-to-zero")
		}
	case "resources_create_or_update":
		return ParseManifests(tool, str("resource"))
	// The runbook search (runbook-mcp, Phase 3): reads of the team's own runbooks, nothing in the
	// cluster. Kind "Runbook" is not a Kubernetes kind, so no cluster rule can match it by accident.
	case "search_runbooks":
		r.Verb, r.Kind = "list", "Runbook"
	case "get_runbook":
		r.Verb, r.Kind, r.Name = "get", "Runbook", str("runbook_id")
	default:
		return nil, fmt.Errorf("%w: %s", ErrUnknownTool, tool)
	}
	return []Request{r}, nil
}
