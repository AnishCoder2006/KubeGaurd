package normalize

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	maxManifestBytes = 256 << 10 // 256 KB
	maxDocs          = 10
)

// ParseManifests reads one or more YAML documents and returns one Request each.
func ParseManifests(tool, text string) ([]Request, error) {
	if len(text) == 0 || len(text) > maxManifestBytes {
		return nil, errors.New("manifest empty or too large")
	}
	dec := yaml.NewDecoder(strings.NewReader(text))
	var out []Request
	for {
		var node yaml.Node
		err := dec.Decode(&node)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil { // yaml.v3 also rejects duplicate keys here
			return nil, fmt.Errorf("bad yaml: %w", err)
		}
		if usesAnchors(&node) {
			return nil, errors.New("yaml anchors and aliases are not allowed")
		}
		obj := map[string]any{}
		if err := node.Decode(&obj); err != nil {
			return nil, err
		}
		if len(obj) == 0 {
			continue // empty document between ---
		}
		meta := asMap(obj["metadata"])
		r := Request{Tool: tool, Verb: "apply",
			APIVersion: asString(obj["apiVersion"]), Kind: asString(obj["kind"]),
			Namespace: asString(meta["namespace"]), Name: asString(meta["name"]),
			Flags: RiskFlags(obj)}
		if r.Kind == "" || r.Name == "" {
			return nil, errors.New("every document needs kind and metadata.name")
		}
		out = append(out, r)
		if len(out) > maxDocs {
			return nil, errors.New("too many documents")
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no documents")
	}
	return out, nil
}

func usesAnchors(n *yaml.Node) bool {
	if n.Kind == yaml.AliasNode || n.Anchor != "" {
		return true
	}
	for _, c := range n.Content {
		if usesAnchors(c) {
			return true
		}
	}
	return false
}

func asMap(v any) map[string]any { m, _ := v.(map[string]any); return m }
func asString(v any) string      { s, _ := v.(string); return s }
func asList(v any) []map[string]any {
	l, _ := v.([]any)
	var out []map[string]any
	for _, x := range l {
		if m := asMap(x); m != nil {
			out = append(out, m)
		}
	}
	return out
}
