// Package dryrun asks Kubernetes, as agent-sa, what a call would touch before it runs.
//
// Inspect reads every target object's resourceVersion (part of the approval call ID, so an
// approval goes stale when the object changes).
package dryrun

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/AnishCoder2006/kubeguard/gateway/internal/kube"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/normalize"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/proxy"
)

// Inspector implements proxy.Inspector against a real cluster.
type Inspector struct{ Kube *kube.Client }

var _ proxy.Inspector = (*Inspector)(nil)

func (in *Inspector) Inspect(ctx context.Context, tool string, args json.RawMessage, reqs []normalize.Request) (proxy.Inspection, error) {
	var out proxy.Inspection
	var versions []string
	for _, r := range reqs {
		rv, err := in.Kube.ResourceVersion(ctx, r.APIVersion, r.Kind, r.Namespace, r.Name)
		if err != nil {
			return out, fmt.Errorf("%s %s: %w", r.Kind, r.Name, err)
		}
		versions = append(versions, fmt.Sprintf("%s %s/%s@%s", r.Kind, namespaceOr(r.Namespace, in.Kube.DefaultNamespace()), r.Name, rv))
	}
	out.ResourceVersion = strings.Join(versions, ", ")
	return out, nil
}

func namespaceOr(ns, def string) string {
	if ns == "" {
		return def
	}
	return ns
}
