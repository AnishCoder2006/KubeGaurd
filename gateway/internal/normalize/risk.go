package normalize

import "sort"

// RiskFlags lists dangerous things inside one Kubernetes object.
func RiskFlags(obj map[string]any) []string {
	set := map[string]bool{}
	switch asString(obj["kind"]) {
	case "Role", "ClusterRole", "RoleBinding", "ClusterRoleBinding":
		set["rbac"] = true
	case "ValidatingWebhookConfiguration", "MutatingWebhookConfiguration",
		"ValidatingAdmissionPolicy", "ValidatingAdmissionPolicyBinding":
		set["admission-control"] = true
	case "CustomResourceDefinition":
		set["crd"] = true
	case "Namespace":
		set["namespace"] = true
	case "Secret":
		set["secret-write"] = true
	case "ServiceAccount":
		set["service-account"] = true
	}
	if spec := podSpec(obj); spec != nil {
		for _, k := range []string{"hostNetwork", "hostPID", "hostIPC"} {
			if b, _ := spec[k].(bool); b {
				set[k] = true
			}
		}
		if asString(spec["serviceAccountName"]) != "" {
			set["service-account-set"] = true
		}
		for _, v := range asList(spec["volumes"]) {
			if v["hostPath"] != nil {
				set["host-path"] = true
			}
		}
		containers := append(asList(spec["containers"]), asList(spec["initContainers"])...)
		for _, c := range containers {
			sc := asMap(c["securityContext"])
			if b, _ := sc["privileged"].(bool); b {
				set["privileged"] = true
			}
			if b, _ := sc["allowPrivilegeEscalation"].(bool); b {
				set["privilege-escalation"] = true
			}
			if add, _ := asMap(sc["capabilities"])["add"].([]any); len(add) > 0 {
				set["added-capabilities"] = true
			}
		}
	}
	var out []string
	for f := range set {
		out = append(out, f)
	}
	sort.Strings(out) // stable order for tests and hashes
	return out
}

// podSpec finds the pod template inside any workload kind.
func podSpec(obj map[string]any) map[string]any {
	spec := asMap(obj["spec"])
	switch asString(obj["kind"]) {
	case "Pod":
		return spec
	case "Deployment", "StatefulSet", "DaemonSet", "ReplicaSet", "Job":
		return asMap(asMap(spec["template"])["spec"])
	case "CronJob":
		job := asMap(asMap(spec["jobTemplate"])["spec"])
		return asMap(asMap(job["template"])["spec"])
	}
	return nil
}
