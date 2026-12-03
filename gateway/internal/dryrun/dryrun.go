// Package dryrun asks Kubernetes, as agent-sa, what a call would do before it runs.
//
// For every write the gateway lets through (allowed, or about to be sent for approval):
//   - resources_create_or_update: server-side apply with dryRun=All and fieldManager
//     "kubernetes-mcp-server"; the approver sees a unified YAML diff of current -> result
//   - resources_scale: dry-run patch of the scale subresource; shown as "replicas: X → Y"
//   - resources_delete / pods_delete: dry-run delete; shown as the object that would be removed
//   - pods_exec: no dry run exists; the pod must exist, and the command is shown
//
// If Kubernetes rejects the dry run (RBAC, Pod Security, admission policy, not found), the call
// is denied at once with Kubernetes' message instead of asking a human. Every target's current
// version (Version: a hash of the object without its status) is returned too: it is part of the
// approval call ID, so an approval is spent only on the object the human saw.
package dryrun

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/pmezard/go-difflib/difflib"
	"gopkg.in/yaml.v3"

	"github.com/AnishCoder2006/kubeguard/gateway/internal/kube"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/normalize"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/proxy"
)

// FieldManager matches what kubernetes-mcp-server uses, so the dry run sees the same ownership.
const FieldManager = "kubernetes-mcp-server"

const maxDetail = 64 << 10

// Inspector implements proxy.Inspector against a real cluster.
type Inspector struct{ Kube *kube.Client }

var _ proxy.Inspector = (*Inspector)(nil)

type rejected struct{ msg string }

func (r rejected) Error() string { return r.msg }

func (in *Inspector) Inspect(ctx context.Context, tool string, raw json.RawMessage, reqs []normalize.Request) (proxy.Inspection, error) {
	args := map[string]any{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &args); err != nil {
			return proxy.Inspection{}, err
		}
	}
	var (
		versions, details []string
		err               error
	)
	switch tool {
	case "resources_create_or_update":
		versions, details, err = in.apply(ctx, str(args, "resource"))
	case "resources_scale":
		versions, details, err = in.scale(ctx, reqs[0], args)
	case "resources_delete", "pods_delete":
		versions, details, err = in.delete(ctx, reqs[0])
	case "pods_exec":
		versions, details, err = in.exec(ctx, reqs[0], args)
	default:
		versions, err = in.versions(ctx, reqs)
	}
	var rj rejected
	if errors.As(err, &rj) {
		return proxy.Inspection{Rejected: rj.msg}, nil
	}
	if err != nil {
		return proxy.Inspection{}, err
	}
	detail := strings.Join(details, "\n")
	if len(detail) > maxDetail {
		detail = detail[:maxDetail] + "\n... (truncated)"
	}
	return proxy.Inspection{ResourceVersion: strings.Join(versions, ", "), Detail: detail}, nil
}

// fromAPI turns a 4xx answer from Kubernetes into a rejection; anything else is an error.
func fromAPI(err error) error {
	var ae *kube.APIError
	if errors.As(err, &ae) && ae.Code >= 400 && ae.Code < 500 {
		return rejected{ae.Message}
	}
	return err
}

func (in *Inspector) label(kind, ns, name, rv string) string {
	if ns == "" {
		ns = in.Kube.DefaultNamespace()
	}
	return fmt.Sprintf("%s %s/%s@%s", kind, ns, name, rv)
}

// current fetches an object; nil (no error) if it doesn't exist yet.
func (in *Inspector) current(ctx context.Context, path string) (map[string]any, error) {
	obj, err := in.Kube.Object(ctx, path)
	if kube.IsNotFound(err) {
		return nil, nil
	}
	return obj, fromAPI(err)
}

func (in *Inspector) apply(ctx context.Context, manifest string) ([]string, []string, error) {
	dec := yaml.NewDecoder(strings.NewReader(manifest))
	var versions, details []string
	for {
		obj := map[string]any{}
		if err := dec.Decode(&obj); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, nil, err
		}
		if len(obj) == 0 {
			continue
		}
		meta, _ := obj["metadata"].(map[string]any)
		apiVersion, kind := str(obj, "apiVersion"), str(obj, "kind")
		ns, name := str(meta, "namespace"), str(meta, "name")
		path, err := in.Kube.Path(ctx, apiVersion, kind, ns, name)
		if err != nil {
			return nil, nil, rejected{err.Error()}
		}
		before, err := in.current(ctx, path)
		if err != nil {
			return nil, nil, err
		}
		body, err := json.Marshal(obj)
		if err != nil {
			return nil, nil, err
		}
		out, err := in.Kube.Do(ctx, http.MethodPatch,
			path+"?dryRun=All&force=true&fieldManager="+FieldManager, "application/apply-patch+yaml", body)
		if err != nil {
			return nil, nil, fromAPI(err)
		}
		after := map[string]any{}
		if err := json.Unmarshal(out, &after); err != nil {
			return nil, nil, err
		}
		versions = append(versions, in.label(kind, ns, name, Version(before)))
		details = append(details, Diff(fmt.Sprintf("%s %s", kind, name), before, after))
	}
	return versions, details, nil
}

func (in *Inspector) scale(ctx context.Context, r normalize.Request, args map[string]any) ([]string, []string, error) {
	path, err := in.Kube.Path(ctx, r.APIVersion, r.Kind, r.Namespace, r.Name)
	if err != nil {
		return nil, nil, rejected{err.Error()}
	}
	obj, err := in.Kube.Object(ctx, path)
	if err != nil {
		return nil, nil, fromAPI(err)
	}
	version := []string{in.label(r.Kind, r.Namespace, r.Name, Version(obj))}
	want, ok := args["scale"].(float64)
	if !ok {
		return version, []string{"read the current scale (no change)"}, nil
	}
	spec, _ := obj["spec"].(map[string]any)
	have := "unset"
	if n, ok := spec["replicas"].(float64); ok {
		have = fmt.Sprint(int64(n))
	}
	patch := fmt.Sprintf(`{"spec":{"replicas":%d}}`, int64(want))
	if _, err := in.Kube.Do(ctx, http.MethodPatch, path+"/scale?dryRun=All&fieldManager="+FieldManager,
		"application/merge-patch+json", []byte(patch)); err != nil {
		return nil, nil, fromAPI(err)
	}
	return version, []string{fmt.Sprintf("%s %s/%s\nreplicas: %s → %d", r.Kind, r.Namespace, r.Name, have, int64(want))}, nil
}

func (in *Inspector) delete(ctx context.Context, r normalize.Request) ([]string, []string, error) {
	path, err := in.Kube.Path(ctx, r.APIVersion, r.Kind, r.Namespace, r.Name)
	if err != nil {
		return nil, nil, rejected{err.Error()}
	}
	obj, err := in.Kube.Object(ctx, path)
	if err != nil {
		return nil, nil, fromAPI(err) // includes "not found"
	}
	if _, err := in.Kube.Do(ctx, http.MethodDelete, path+"?dryRun=All", "", nil); err != nil {
		return nil, nil, fromAPI(err)
	}
	gone, err := yaml.Marshal(Strip(obj))
	if err != nil {
		return nil, nil, err
	}
	return []string{in.label(r.Kind, r.Namespace, r.Name, Version(obj))},
		[]string{"would delete:\n" + string(gone)}, nil
}

func (in *Inspector) exec(ctx context.Context, r normalize.Request, args map[string]any) ([]string, []string, error) {
	path, err := in.Kube.Path(ctx, "v1", "Pod", r.Namespace, r.Name)
	if err != nil {
		return nil, nil, rejected{err.Error()}
	}
	obj, err := in.Kube.Object(ctx, path)
	if err != nil {
		return nil, nil, fromAPI(err)
	}
	cmd, _ := json.Marshal(args["command"])
	detail := fmt.Sprintf("exec in pod %s/%s", r.Namespace, r.Name)
	if c := str(args, "container"); c != "" {
		detail += " container " + c
	}
	detail += "\ncommand: " + string(cmd) + "\n(Kubernetes has no dry run for exec; the pod exists.)"
	return []string{in.label("Pod", r.Namespace, r.Name, Version(obj))}, []string{detail}, nil
}

func (in *Inspector) versions(ctx context.Context, reqs []normalize.Request) ([]string, error) {
	var out []string
	for _, r := range reqs {
		path, err := in.Kube.Path(ctx, r.APIVersion, r.Kind, r.Namespace, r.Name)
		if err != nil {
			return nil, fromAPI(err)
		}
		obj, err := in.current(ctx, path)
		if err != nil {
			return nil, err
		}
		out = append(out, in.label(r.Kind, r.Namespace, r.Name, Version(obj)))
	}
	return out, nil
}

// Strip removes fields that change on every write or say nothing about intent, so the diff
// shows only what the change does. The input is not modified.
func Strip(obj map[string]any) map[string]any {
	if obj == nil {
		return nil
	}
	out := map[string]any{}
	for k, v := range obj {
		if k != "status" {
			out[k] = v
		}
	}
	if meta, ok := obj["metadata"].(map[string]any); ok {
		m := map[string]any{}
		for k, v := range meta {
			switch k {
			case "managedFields", "resourceVersion", "uid", "generation", "creationTimestamp":
			case "annotations":
				ann := map[string]any{}
				for ak, av := range v.(map[string]any) {
					if ak != "kubectl.kubernetes.io/last-applied-configuration" {
						ann[ak] = av
					}
				}
				if len(ann) > 0 {
					m[k] = ann
				}
			default:
				m[k] = v
			}
		}
		out["metadata"] = m
	}
	return out
}

// Diff is a unified YAML diff of two objects after Strip. A nil before means "new object".
func Diff(name string, before, after map[string]any) string {
	a, b := "", ""
	if before != nil {
		y, _ := yaml.Marshal(Strip(before))
		a = string(y)
	}
	y, _ := yaml.Marshal(Strip(after))
	b = string(y)
	from := "current " + name
	if before == nil {
		from = "(does not exist yet)"
	}
	d, _ := difflib.GetUnifiedDiffString(difflib.UnifiedDiff{
		A: difflib.SplitLines(a), B: difflib.SplitLines(b),
		FromFile: from, ToFile: "after (dry run) " + name, Context: 3,
	})
	if d == "" {
		return name + ": no changes"
	}
	return d
}

// Version identifies this object and what it says, not when it was last written: a hash of the
// object after Strip (so without its status), its uid and its generation. resourceVersion would
// change with every status update, and a crash-looping Deployment's status changes every few
// seconds, so an approval bound to it could never be used. The uid and generation keep a
// re-created or reverted object from looking like the one an earlier approval was spent on.
// "" for an object that doesn't exist yet.
func Version(obj map[string]any) string {
	if obj == nil {
		return ""
	}
	meta, _ := obj["metadata"].(map[string]any)
	b, err := json.Marshal(map[string]any{ // map keys come out sorted, so equal objects hash equally
		"object": Strip(obj), "uid": meta["uid"], "generation": meta["generation"],
	})
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])[:12]
}

func str(m map[string]any, k string) string { v, _ := m[k].(string); return v }
