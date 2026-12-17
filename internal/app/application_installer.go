package app

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api"
	"clusterdesk.local/clusterdesk/internal/kube"
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	rbacv1 "k8s.io/api/rbac/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/version"
)

// The stock K3s controller creates its own Job account and binding after
// acceptance. Require a separate operator attestation of that controller mode,
// check the effective role, and reject collisions before making a proposal.
func installerEvidence(ctx context.Context, k *kube.Clients, g applicationApproval, name string, report a.Report, compat a.Compatibility) a.Evidence {
	unknown := a.Evidence{State: a.Unknown}
	blocked := a.Evidence{State: a.Incompatible}
	if g.Reconciler != "flux" && (g.Reconciler != "k3s" || g.InstallerRole != "cluster-admin") {
		return unknown
	}
	dyn, err := k.Dynamic()
	if err != nil {
		return unknown
	}
	core, err := k.CoreV1()
	if err != nil {
		return unknown
	}
	v, err := core.RESTClient().Get().AbsPath("/version").DoRaw(ctx)
	var server struct {
		GitVersion string `json:"gitVersion"`
	}
	if err != nil || json.Unmarshal(v, &server) != nil {
		return unknown
	}
	installed, err := version.ParseSemantic(server.GitVersion)
	if err != nil || !strings.Contains(server.GitVersion, "k3s") {
		return unknown
	}
	if compat.MinimumKubernetes != "" {
		floor, err := version.ParseSemantic(compat.MinimumKubernetes)
		if err != nil || installed.LessThan(floor) {
			return blocked
		}
	}
	if compat.MinimumHost != "" {
		var contract struct{ Info struct{ Version string } }
		if json.Unmarshal(api.OpenAPI, &contract) != nil {
			return unknown
		}
		host, e := version.ParseSemantic(contract.Info.Version)
		floor, err := version.ParseSemantic(compat.MinimumHost)
		if err != nil || e != nil || host.LessThan(floor) {
			return blocked
		}
	}
	expected := slices.Clone(report.Objects)
	identity := ""
	if g.Reconciler == "flux" {
		if g.Flux == nil {
			return unknown
		}
		proof := g.Flux.permissions(ctx, k, g.Namespace, report.Installer)
		if proof.State != a.Satisfied {
			return proof
		}
		identity = proof.Identity
	} else {
		rbac := schema.GroupVersion{Group: "rbac.authorization.k8s.io", Version: "v1"}
		role, err := dyn.Resource(rbac.WithResource("clusterroles")).Get(ctx, g.InstallerRole, meta.GetOptions{})
		if err != nil {
			return applicationDiscoveryFailure(err)
		}
		var permissions rbacv1.ClusterRole
		if role.GetUID() == "" || runtime.DefaultUnstructuredConverter.FromUnstructured(role.Object, &permissions) != nil {
			return unknown
		}
		broad := false
		for _, r := range permissions.Rules {
			if len(r.ResourceNames) == 0 && slices.Contains(r.APIGroups, "*") && slices.Contains(r.Resources, "*") && slices.Contains(r.Verbs, "*") {
				broad = true
			}
		}
		if !broad {
			return blocked
		}
		binding := "helm-" + g.Namespace + "-" + name
		_, err = dyn.Resource(rbac.WithResource("clusterrolebindings")).Get(ctx, binding, meta.GetOptions{})
		if err == nil {
			return blocked
		}
		if applicationDiscoveryFailure(err).State != a.Missing {
			return unknown
		}
		expected = append(expected, "ServiceAccount/helm-"+name)
		identity = a.Digest([]any{role.GetUID(), role.GetResourceVersion(), g.InstallerRole, binding})
	}
	for _, id := range expected {
		kind, n, ok := strings.Cut(id, "/")
		if !ok || !kube.Name(n) {
			return blocked
		}
		var resource schema.GroupVersionResource
		switch kind {
		case "Service":
			continue // checked against the exact rendered Service in network discovery
		case "CronJob":
			if len(n) > 52 {
				return blocked
			}
			resource = schema.GroupVersionResource{Group: "batch", Version: "v1", Resource: "cronjobs"}
		case "ConfigMap":
			if n == "chart-content-"+name {
				return blocked
			}
			resource = schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}
		case "ServiceAccount":
			resource = schema.GroupVersionResource{Version: "v1", Resource: "serviceaccounts"}
		case "StatefulSet":
			resource = schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "statefulsets"}
			if len(n) > 61 {
				return blocked
			}
			_, err = dyn.Resource(schema.GroupVersionResource{Version: "v1", Resource: "pods"}).Namespace(g.Namespace).Get(ctx, n+"-0", meta.GetOptions{})
			if err == nil {
				return blocked
			}
			if applicationDiscoveryFailure(err).State != a.Missing {
				return unknown
			}
		case "Deployment":
			resource = schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "deployments"}
		default:
			return unknown
		}
		_, err := dyn.Resource(resource).Namespace(g.Namespace).Get(ctx, n, meta.GetOptions{})
		if err == nil {
			return blocked
		}
		if applicationDiscoveryFailure(err).State != a.Missing {
			return unknown
		}
	}
	return a.Evidence{State: a.Satisfied, Identity: a.Digest([]any{server.GitVersion, identity})}
}
