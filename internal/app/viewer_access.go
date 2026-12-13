package app

import (
	"crypto/sha256"
	"fmt"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"encoding/json"
	"go.yaml.in/yaml/v3"
	rbac "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// viewerAccess only proposes additional list permissions after fresh discovery.
// Namespace and deployment subject are distinct. A publisher never supplies
// the identity, role name or verb. Existing grants are never modified here.
func viewerAccess(plan *client.ExtensionPlan, ns, hostNS, account string) error {
	if ns != "" && !kube.Label(ns) {
		return kube.E(400, "Enter a valid namespace for permission review")
	}
	plan.AccessNamespace = ns
	plan.AccessRisk = "Existing access"
	if ns == "" {
		plan.AccessRisk = "All namespaces · review only"
	}
	if kube.Label(hostNS) && kube.Name(account) {
		plan.AccessSubject = "system:serviceaccount:" + hostNS + ":" + account
	}
	nameFor := func(v *client.ExtensionInfo) string {
		return fmt.Sprintf("desk-view-%x", sha256.Sum256([]byte(hostNS+"/"+account+"/"+v.Name+"/"+v.Digest)))[:34]
	}
	if plan.Current != nil && plan.Current.Verified && ns != "" && plan.AccessSubject != "" && (plan.Candidate == nil || plan.Candidate.Digest != plan.Current.Digest) {
		plan.RetireGrant = nameFor(plan.Current)
	}
	if plan.Candidate == nil {
		plan.AccessRisk = "Check retained access"
		return nil
	}
	var rules []rbac.PolicyRule
	for _, d := range plan.Dependencies {
		switch d.State {
		case "allowed":
			continue
		case "denied":
			if !kube.Name(d.Group) || !kube.Label(d.Resource) || d.Resource == "secrets" {
				return kube.E(422, "Invalid viewer resource")
			}
			rules = append(rules, rbac.PolicyRule{APIGroups: []string{d.Group}, Resources: []string{d.Resource}, Verbs: []string{"list"}})
		default:
			plan.AccessRisk = "Unverified · export blocked"
			return nil
		}
	}
	if len(rules) == 0 || ns == "" {
		return nil
	}
	if plan.AccessSubject == "" {
		plan.AccessRisk = "Denied · no managed service account"
		return nil
	}
	plan.AccessRisk = "Elevated · namespace read"
	name := nameFor(plan.Candidate)
	meta := metav1.ObjectMeta{Name: name, Namespace: ns, Labels: map[string]string{"app.kubernetes.io/managed-by": "cluster-desk", "clusterdesk.local/viewer": plan.Candidate.Name}, Annotations: map[string]string{"clusterdesk.local/manifest": plan.Candidate.Digest, "clusterdesk.local/signer": plan.Signer}}
	role := rbac.Role{TypeMeta: metav1.TypeMeta{APIVersion: rbac.SchemeGroupVersion.String(), Kind: "Role"}, ObjectMeta: meta, Rules: rules}
	binding := rbac.RoleBinding{TypeMeta: metav1.TypeMeta{APIVersion: rbac.SchemeGroupVersion.String(), Kind: "RoleBinding"}, ObjectMeta: meta, Subjects: []rbac.Subject{{Kind: "ServiceAccount", Name: account, Namespace: hostNS}}, RoleRef: rbac.RoleRef{APIGroup: rbac.GroupName, Kind: "Role", Name: name}}
	for _, obj := range []any{role, binding} {
		b, err := json.Marshal(obj)
		if err != nil {
			return err
		}
		var data map[string]any
		if err = json.Unmarshal(b, &data); err != nil {
			return err
		}
		delete(data["metadata"].(map[string]any), "creationTimestamp")
		out, err := yaml.Marshal(data)
		if err != nil {
			return err
		}
		if plan.RbacYaml != "" {
			plan.RbacYaml += "---\n"
		}
		plan.RbacYaml += string(out)
	}
	return nil
}
