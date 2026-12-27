package app

import (
	"strconv"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	auth "k8s.io/api/authorization/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/dynamic"
)

type proposalLive struct {
	dep                              *apps.Deployment
	owner, source, identity, applied string
	current                          bool
}

func (l proposalLive) image(container string) string {
	for _, c := range l.dep.Spec.Template.Spec.Containers {
		if c.Name == container {
			return c.Image
		}
	}
	return ""
}
func (l proposalLive) describe(out *client.WorkloadProposal) {
	out.UID, out.Kustomization, out.GitRepository = string(l.dep.UID), l.owner, l.source
	out.AppliedRevision = l.applied
	out.Desired, out.Ready = new(int(*l.dep.Spec.Replicas)), new(int(l.dep.Status.ReadyReplicas))
	for _, c := range l.dep.Spec.Template.Spec.Containers {
		out.Containers = append(out.Containers, c.Name)
	}
}

func (q proposalSession) allowed(ns, group, resource, name string) bool {
	a := auth.ResourceAttributes{Namespace: ns, Group: group, Version: "v1", Resource: resource, Verb: "list", Name: name}
	if name != "" {
		a.Verb = "get"
	}
	if group == "autoscaling" {
		a.Version = "v2"
	}
	ok, err := q.clients.Review(q.ctx, a)
	return err == nil && ok
}

func proposalExclusive(dep *apps.Deployment) bool {
	if len(dep.OwnerReferences) != 0 || dep.DeletionTimestamp != nil || k3sManaged(dep.ObjectMeta) || fluxOwner(dep.Labels) == "" {
		return false
	}
	// Permit only the expected Flux ownership markers. Reuse the existing
	// external-manager check on the remaining metadata.
	m := dep.ObjectMeta.DeepCopy()
	delete(m.Labels, "kustomize.toolkit.fluxcd.io/name")
	delete(m.Labels, "kustomize.toolkit.fluxcd.io/namespace")
	for i, f := range m.ManagedFields {
		if f.Manager == "kustomize-controller" {
			m.ManagedFields[i].Manager = ""
		}
	}
	return !externallyManaged(*m)
}

func (q proposalSession) live(name string) (proposalLive, error) {
	var live proposalLive
	denied := kube.E(403, "Verify access to the Deployment, ReplicaSets, Pods, autoscalers and Flux sources.")
	ns := q.namespace
	if !q.allowed(ns, "apps", "deployments", name) || !q.allowed(ns, "apps", "replicasets", "") || !q.allowed(ns, "", "pods", "") ||
		!q.allowed(ns, "autoscaling", "horizontalpodautoscalers", "") || !q.allowed("", driftResources["Kustomization"].Group, "kustomizations", "") {
		return live, denied
	}
	api, err := q.clients.AppsV1()
	if err != nil {
		return live, err
	}
	dep, err := api.Deployments(ns).Get(q.ctx, name, meta.GetOptions{})
	if err != nil {
		return live, workErr(err)
	}
	if !diagnosticIdentity(dep, ns, name) || dep.Generation < 1 || dep.Spec.Replicas == nil || len(dep.Spec.Template.Spec.Containers) == 0 || !proposalExclusive(dep) {
		return live, kube.E(409, "Choose a Deployment managed exclusively by a local Flux Kustomization.")
	}
	live.dep, live.owner = dep, fluxOwner(dep.Labels)
	d, err := q.clients.Dynamic()
	if err != nil {
		return live, err
	}
	ks, err := q.uniqueInventory(d, live.owner, ns+"_"+name+"_apps_Deployment")
	if err != nil {
		return live, err
	}
	deny := kube.E(409, "Verify the configured workload directory, plain Flux source and branch. Remove transforms before proposing a change.")
	root := strings.TrimPrefix(gitText(ks.Object, "spec", "path"), "./")
	if root == "" {
		root = "."
	}
	if root != q.root || ks.GetGeneration() < 1 || ks.GetDeletionTimestamp() != nil || gitFlag(ks.Object, "spec", "suspend") ||
		gitText(ks.Object, "spec", "sourceRef", "kind") != "GitRepository" ||
		proposalSpecHas(ks, "kubeConfig", "images", "patches", "patchesJson6902", "patchesStrategicMerge", "components", "postBuild", "commonMetadata", "namePrefix", "nameSuffix", "targetNamespace", "decryption") {
		return live, deny
	}
	sn := gitText(ks.Object, "spec", "sourceRef", "namespace")
	if sn == "" {
		sn = ks.GetNamespace()
	}
	source := gitText(ks.Object, "spec", "sourceRef", "name")
	if !kube.Label(sn) || !storageValidName(source) {
		return live, deny
	}
	if !q.allowed(sn, driftResources["GitRepository"].Group, "gitrepositories", source) {
		return live, denied
	}
	src, err := driftRead(q.ctx, d, "GitRepository", sn, source, "")
	if err != nil {
		return live, err
	}
	ref, _, _ := u.NestedMap(src.Object, "spec", "ref")
	if src.GetGeneration() < 1 || src.GetDeletionTimestamp() != nil || gitFlag(src.Object, "spec", "suspend") ||
		proposalSpecHas(src, "include", "ignore", "sparseCheckout") || gitFlag(src.Object, "spec", "recurseSubmodules") ||
		!gitMatches(gitText(src.Object, "spec", "url"), q.git.Repo) || len(ref) != 1 || ref["branch"] != q.git.Branch {
		return live, deny
	}
	live.source = sn + "/" + source
	live.identity = string(ks.GetUID()) + ":" + strconv.FormatInt(ks.GetGeneration(), 10) + "/" + string(src.GetUID()) + ":" + strconv.FormatInt(src.GetGeneration(), 10)
	revision := gitText(ks.Object, "status", "lastAppliedRevision")
	prefix := q.git.Branch + "@sha1:"
	if strings.HasPrefix(revision, prefix) {
		applied := strings.TrimPrefix(revision, prefix)
		if len(applied) == 40 && strings.Trim(applied, "0123456789abcdef") == "" {
			live.applied = applied
		}
	}
	live.current = live.applied != "" && gitReady(ks) && gitReady(src) && gitText(src.Object, "status", "artifact", "revision") == revision
	return live, nil
}

func proposalSpecHas(o *u.Unstructured, keys ...string) bool {
	for _, key := range keys {
		if _, found, err := u.NestedFieldNoCopy(o.Object, "spec", key); found || err != nil {
			return true
		}
	}
	return false
}

// Labels alone cannot exclude a second reconciler. Check the entire bounded
// inventory across namespaces, retaining only the owning Kustomization.
func (q proposalSession) uniqueInventory(d dynamic.Interface, owner, id string) (*u.Unstructured, error) {
	var match *u.Unstructured
	deny := kube.E(409, "Verify that exactly one Flux Kustomization owns this Deployment in its inventory.")
	budget := rolloutMaxPages
	resource := driftResources["Kustomization"]
	err := rolloutList(q.ctx, &budget, meta.ListOptions{}, func(opts meta.ListOptions) ([]u.Unstructured, string, error) {
		page, err := d.Resource(resource).List(q.ctx, opts)
		if err != nil {
			return nil, "", diagnosticReadError(err, "Cannot verify Flux inventories.")
		}
		if page.GetKind() != "KustomizationList" || page.GetAPIVersion() != resource.GroupVersion().String() {
			return nil, "", deny
		}
		return page.Items, page.GetContinue(), nil
	}, func(ks *u.Unstructured) error {
		if !rolloutIdentity(ks, "", "") || ks.GetAPIVersion() != resource.GroupVersion().String() || ks.GetKind() != "Kustomization" {
			return deny
		}
		entries, _, err := u.NestedSlice(ks.Object, "status", "inventory", "entries")
		if err != nil {
			return deny
		}
		for _, item := range entries {
			entry, ok := item.(map[string]any)
			if !ok || gitText(entry, "id") == "" {
				return deny
			}
			if entry["id"] != id {
				continue
			}
			if match != nil || entry["v"] != "v1" || ks.GetNamespace()+"/"+ks.GetName() != owner {
				return deny
			}
			match = ks
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if match == nil {
		return nil, deny
	}
	return match, nil
}
