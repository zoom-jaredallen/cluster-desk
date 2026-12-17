package app

import (
	"context"
	"encoding/json"
	"strings"

	"clusterdesk.local/clusterdesk/internal/kube"
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	auth "k8s.io/api/authorization/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

const helmLayer = "application/vnd.cncf.helm.chart.content.v1.tar+gzip"

var fluxSourceResource = schema.GroupVersionResource{Group: "source.toolkit.fluxcd.io", Version: "v1", Resource: "ocirepositories"}
var fluxApplicationResource = schema.GroupVersionResource{Group: "helm.toolkit.fluxcd.io", Version: "v2", Resource: "helmreleases"}

// The source and restricted installer account must already exist in the
// target namespace. This adapter cannot create or retarget either of them.
type fluxProfile struct {
	Source     string `json:"source"`
	SourceUID  string `json:"sourceUID"`
	Account    string `json:"account"`
	AccountUID string `json:"accountUID"`
	URL        string `json:"url"`
	Manifest   string `json:"manifest"`
	Archive    string `json:"archive"`
	Git        bool   `json:"git"`
}

func fluxReady(o *u.Unstructured) bool {
	gen, _, _ := u.NestedInt64(o.Object, "status", "observedGeneration")
	if gen < 1 || gen != o.GetGeneration() || o.GetDeletionTimestamp() != nil {
		return false
	}
	conditions, _, _ := u.NestedSlice(o.Object, "status", "conditions")
	for _, item := range conditions {
		c, _ := item.(map[string]any)
		if c["type"] == "Ready" && c["status"] == "True" && c["observedGeneration"] == gen {
			return true
		}
	}
	return false
}
func (p fluxProfile) matches(o *u.Unstructured, ns string) bool {
	if !fluxReady(o) || o.GetName() != p.Source || o.GetNamespace() != ns || string(o.GetUID()) != p.SourceUID || p.SourceUID == "" {
		return false
	}
	spec, _, _ := u.NestedMap(o.Object, "spec")
	for key, value := range spec {
		switch key {
		case "url", "interval", "timeout", "ref", "layerSelector":
		case "provider":
			if value != "generic" {
				return false
			}
		default:
			return false
		}
	}
	ref, _, _ := u.NestedMap(spec, "ref")
	layer, _, _ := u.NestedMap(spec, "layerSelector")
	revision := field(o.Object, "status", "artifact", "revision")
	return spec["url"] == p.URL && spec["suspend"] != true && spec["insecure"] != true && len(ref) == 1 && ref["digest"] == p.Manifest &&
		len(layer) == 2 && layer["mediaType"] == helmLayer && layer["operation"] == "copy" && field(o.Object, "status", "artifact", "digest") == p.Archive &&
		(revision == p.Manifest || strings.HasSuffix(revision, "@"+p.Manifest))
}

func (p fluxProfile) verify(ctx context.Context, k *kube.Clients, ns string) (a.Evidence, error) {
	d, err := k.Dynamic()
	if err != nil {
		return a.Evidence{State: a.Unknown}, err
	}
	obj, err := d.Resource(fluxSourceResource).Namespace(ns).Get(ctx, p.Source, meta.GetOptions{})
	if err != nil {
		return applicationDiscoveryFailure(err), err
	}
	if !p.matches(obj, ns) {
		return a.Evidence{State: a.Incompatible}, nil
	}
	core, err := k.CoreV1()
	if err != nil {
		return a.Evidence{State: a.Unknown}, err
	}
	sa, err := core.ServiceAccounts(ns).Get(ctx, p.Account, meta.GetOptions{})
	if err != nil {
		return applicationDiscoveryFailure(err), err
	}
	if sa.DeletionTimestamp != nil || sa.UID == "" || string(sa.UID) != p.AccountUID {
		return a.Evidence{State: a.Incompatible}, nil
	}
	return a.Evidence{State: a.Satisfied, Identity: a.Digest([]any{p, obj.GetGeneration(), sa.ResourceVersion})}, nil
}

// SubjectAccessReview checks the installer's actual rights, separately
// from the caller's permission to submit a HelmRelease. Qualification must
// additionally prove admission enforcement and absence of extra grants.
func (p fluxProfile) permissions(ctx context.Context, k *kube.Clients, ns string, rules []a.Rule) a.Evidence {
	api, err := k.AuthorizationV1()
	if err != nil {
		return a.Evidence{State: a.Unknown}
	}
	rules = append([]a.Rule{{Resource: "secrets", Scope: ns, Verbs: []string{"get", "list", "watch", "create", "update", "patch", "delete"}}}, rules...)
	for _, r := range rules {
		if r.Scope != ns || len(r.Verbs) == 0 {
			return a.Evidence{State: a.Incompatible}
		}
		resource, group, _ := strings.Cut(r.Resource, ".")
		for _, verb := range r.Verbs {
			request := p.accessReview(ns, auth.ResourceAttributes{Namespace: ns, Verb: verb, Resource: resource, Group: group})
			answer, e := api.SubjectAccessReviews().Create(ctx, request, meta.CreateOptions{})
			if e != nil {
				return applicationDiscoveryFailure(e)
			}
			if answer.Status.EvaluationError != "" {
				return a.Evidence{State: a.Unknown}
			}
			if !answer.Status.Allowed || answer.Status.Denied {
				return a.Evidence{State: a.Incompatible}
			}
		}
	}
	return a.Evidence{State: a.Satisfied, Identity: a.Digest([]any{p.AccountUID, rules})}
}

func (p fluxProfile) release(ns, name string, values []byte) (map[string]any, error) {
	var settings map[string]any
	if len(values) > 64<<10 || json.Unmarshal(values, &settings) != nil || settings == nil || a.Digest(settings) != "sha256:"+deskDigest(values) {
		return nil, kube.E(409, "Cannot bind exact release settings")
	}
	return map[string]any{"releaseName": name, "interval": "15m", "targetNamespace": ns, "storageNamespace": ns, "serviceAccountName": p.Account,
		"chartRef": map[string]any{"kind": "OCIRepository", "name": p.Source}, "values": settings,
		"install": map[string]any{"crds": "Skip", "disableHooks": true, "createNamespace": false},
		"test":    map[string]any{"enable": false}, "upgrade": map[string]any{"crds": "Skip", "disableHooks": true}}, nil
}

func inspectFluxRelease(rec applicationRecord, obj *u.Unstructured) applicationRecord {
	rec = inspectApplicationOwner(rec, obj)
	if rec.Operation.State == "investigate" {
		return rec
	}
	digest := field(obj.Object, "status", "lastAttemptedRevisionDigest")
	if digest != "" && digest != rec.Flux.Manifest {
		rec.Operation.State = "investigate"
		rec.Operation.NextCheck = "Flux attempted a different chart digest. Inspect source history."
		return rec
	}
	conditions, _, _ := u.NestedSlice(obj.Object, "status", "conditions")
	for _, raw := range conditions {
		c, _ := raw.(map[string]any)
		if (c["type"] == "Failed" || c["type"] == "Stalled") && c["status"] == "True" && c["observedGeneration"] == obj.GetGeneration() {
			rec.Operation.State = "failed"
			rec.Operation.NextCheck = "Check the failed Flux reconciliation and retained claims before recovery."
			return rec
		}
	}
	if !fluxReady(obj) || digest == "" {
		rec.Operation.State = "reconciling"
		rec.Operation.NextCheck = "Wait for the current HelmRelease generation and chart digest."
	}
	return rec
}

// Probe dangerous grants independently of the positive installer rules.
// These samples supplement the operator's full role review. A denial in
// kube-system alone cannot establish isolation from every namespace.
func (p fluxProfile) checkScope(ctx context.Context, k *kube.Clients, ns string) error {
	blocked := kube.E(409, "Verify a namespace-restricted Flux installer account before installing.")
	api, err := k.AuthorizationV1()
	if err != nil {
		return blocked
	}
	for _, attr := range []auth.ResourceAttributes{
		{Namespace: ns, Verb: "create", Group: "rbac.authorization.k8s.io", Resource: "rolebindings"},
		{Namespace: ns, Verb: "create", Group: "helm.toolkit.fluxcd.io", Resource: "helmreleases"},
		{Namespace: ns, Verb: "patch", Group: "source.toolkit.fluxcd.io", Resource: "ocirepositories"},
		{Namespace: ns, Verb: "create", Resource: "pods"},
		{Namespace: ns, Verb: "create", Resource: "serviceaccounts", Subresource: "token"},
		{Namespace: "kube-system", Verb: "list", Resource: "secrets"},
		{Verb: "create", Resource: "namespaces"},
		{Verb: "create", Group: "rbac.authorization.k8s.io", Resource: "clusterrolebindings"},
	} {
		req := p.accessReview(ns, attr)
		answer, err := api.SubjectAccessReviews().Create(ctx, req, meta.CreateOptions{})
		if err != nil || answer.Status.EvaluationError != "" || answer.Status.Allowed {
			return blocked
		}
	}
	return nil
}

func (p fluxProfile) accessReview(ns string, attr auth.ResourceAttributes) *auth.SubjectAccessReview {
	return &auth.SubjectAccessReview{Spec: auth.SubjectAccessReviewSpec{
		User:               "system:serviceaccount:" + ns + ":" + p.Account,
		Groups:             []string{"system:serviceaccounts", "system:serviceaccounts:" + ns, "system:authenticated"},
		ResourceAttributes: &attr,
	}}
}
