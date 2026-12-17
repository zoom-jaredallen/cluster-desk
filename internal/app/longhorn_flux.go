package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/gitvm"
	"clusterdesk.local/clusterdesk/internal/kube"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func lhFluxOwner(o *u.Unstructured) string {
	labels := o.GetLabels()
	owner := fluxOwner(labels)
	if owner == "" || len(o.GetOwnerReferences()) != 0 {
		return ""
	}
	delete(labels, "kustomize.toolkit.fluxcd.io/name")
	delete(labels, "kustomize.toolkit.fluxcd.io/namespace")
	annotations := o.GetAnnotations()
	delete(annotations, "reconcile.fluxcd.io/requestedAt")
	fields := slices.DeleteFunc(o.GetManagedFields(), func(f meta.ManagedFieldsEntry) bool {
		if f.Manager == "kustomize-controller" {
			return true
		}
		// Flux's Helm reconciler maintains its own finalizer and status.
		// Any declaration it owns outside those fields is a conflicting writer.
		if o.GetAPIVersion() != "helm.toolkit.fluxcd.io/v2" || o.GetKind() != "HelmRelease" || f.Manager != "helm-controller" {
			return false
		}
		if f.Subresource == "status" {
			return true
		}
		if f.Subresource != "" || f.FieldsV1 == nil {
			return false
		}
		var owned map[string]map[string]json.RawMessage
		if json.Unmarshal(f.FieldsV1.Raw, &owned) != nil {
			return false
		}
		metadata := owned["f:metadata"]
		return len(owned) == 1 && len(metadata) == 1 && metadata["f:finalizers"] != nil
	})
	if externallyManaged(meta.ObjectMeta{Labels: labels, Annotations: annotations, ManagedFields: fields, DeletionTimestamp: o.GetDeletionTimestamp()}) {
		return ""
	}
	return owner
}
func lhChartKey(name string) string {
	return map[string]string{"v1-data-engine": "v1DataEngine", "v2-data-engine": "v2DataEngine", "default-data-locality": "defaultDataLocality", "replica-auto-balance": "replicaAutoBalance", "taint-toleration": "taintToleration"}[name]
}
func lhDesired(a string) bool {
	return strings.HasPrefix(a, "update") || slices.Contains([]string{"node", "disk", "addDisk", "removeDisk", "setting", "edit", "offlineReplicaRebuilding"}, a)
}
func (p *lhPlan) fluxPlan(s *Server, r *http.Request, in client.LonghornIntent, obj *u.Unstructured, g gitvm.Git) error {
	deny := kube.E(409, "Verify the Flux owner, configured Git connection, manifest path and setting source. Only supported desired-state edits can be committed.")
	if os.Getenv("CLUSTERDESK_LONGHORN_FLUX") != "true" || !s.gitAdmin(r) || !lhDesired(in.Action) || !g.Valid() || g.Token == "" || !gitvm.SafePath(in.Manifest) {
		return deny
	}
	source := obj
	patch := map[string]any{"spec": p.body}
	release := os.Getenv("CLUSTERDESK_LONGHORN_FLUX_RELEASE")
	if in.Action == "setting" {
		patch = p.body
		if k := lhChartKey(in.Name); k != "" && release != "" {
			if lhManaged(obj) || in.Manifest != os.Getenv("CLUSTERDESK_LONGHORN_FLUX_MANIFEST") {
				return deny
			}
			d, err := p.c.Dynamic()
			if err != nil {
				return deny
			}
			source, err = driftRead(p.ctx, d, "HelmRelease", p.providerNamespace, release, "")
			if err != nil || !gitReady(source) || gitText(source.Object, "spec", "chart", "spec", "chart") != "longhorn" {
				return deny
			}
			if ns := gitText(source.Object, "spec", "targetNamespace"); ns != "" && ns != p.providerNamespace {
				return deny
			}
			for _, key := range []string{"chartRef", "valuesFrom", "postRenderers", "kubeConfig"} {
				if _, ok, _ := u.NestedFieldNoCopy(source.Object, "spec", key); ok {
					return deny
				}
			}
			current, found, _ := u.NestedFieldNoCopy(source.Object, "spec", "values", "defaultSettings", k)
			if !found || fmt.Sprint(current) != gitText(obj.Object, "value") {
				return deny
			}
			value := p.body["value"]
			switch current.(type) {
			case bool:
				if value != "true" && value != "false" {
					return deny
				}
				value = value == "true"
			case string:
			default:
				return deny
			}
			patch = map[string]any{"spec": map[string]any{"values": map[string]any{"defaultSettings": map[string]any{k: value}}}}
			p.release = release
		}
	} else {
		if count, ok := p.body["replicaCount"]; ok {
			delete(p.body, "replicaCount")
			p.body["numberOfReplicas"] = count
		}
		for _, k := range []string{"snapshotMaxSize", "replicaRebuildingBandwidthLimit"} {
			if raw, ok := p.body[k].(string); ok {
				q, err := resource.ParseQuantity(raw)
				if err != nil {
					return deny
				}
				p.body[k] = fmt.Sprint(q.Value())
			}
		}
	}
	p.flux = lhFluxOwner(source)
	if p.flux == "" {
		return deny
	}
	gv := source.GroupVersionKind()
	id := p.providerNamespace + "_" + source.GetName() + "_" + gv.Group + "_" + gv.Kind
	src, e := fluxSourceFor(p.ctx, p.c, p.flux, false, g, map[string]string{id: gv.Version})
	if e != nil {
		return e
	}
	sha, err := g.Head(p.ctx)
	if err != nil || sha != src.Revision {
		return deny
	}
	change, err := gitvm.Longhorn(func(file string) (string, error) { return g.File(p.ctx, sha, file) }, src.Root, in.Manifest, source.GetAPIVersion(), source.GetKind(), p.providerNamespace, source.GetName(), patch)
	if err != nil {
		return deny
	}
	p.identity = lhDigest([]string{src.Identity, g.Repo, g.Branch, string(source.GetUID())})
	p.versions = append(p.versions, p.flux, p.identity, sha, source.GetResourceVersion(), change.Path, lhDigest(change.Content))
	p.impact = fmt.Sprintf("Commit to %s · %s · %s at %s. Flux %s will reconcile this change.", g.Repo, g.Branch, change.Path, sha, p.flux)
	p.apply = func(dry bool) error {
		if dry {
			return nil
		}
		commit, err := g.Commit(p.ctx, sha, "Update Longhorn "+obj.GetKind()+" "+in.Name, change)
		if err != nil {
			return kube.E(502, "Git could not confirm the commit. Check the branch before retrying.")
		}
		p.commit = commit
		return nil
	}
	return nil
}
func (t lhTask) fluxApplied(q longhornRequest) bool {
	_, g := gitConfig()
	if !g.Valid() || t.Commit == "" {
		return false
	}
	name, group, kind, v, uid := t.Name, "longhorn.io", lhCollections[t.Kind].kind, "v1beta2", t.UID
	if t.Release != "" {
		d, e := q.c.Dynamic()
		if e != nil {
			return false
		}
		hr, e := driftRead(q.ctx, d, "HelmRelease", q.providerNamespace, t.Release, "")
		if e != nil || lhFluxOwner(hr) != t.Flux || !gitReady(hr) {
			return false
		}
		name, group, kind, v, uid = t.Release, "helm.toolkit.fluxcd.io", "HelmRelease", "v2", string(hr.GetUID())
	}
	src, e := fluxSourceFor(q.ctx, q.c, t.Flux, false, g, map[string]string{q.providerNamespace + "_" + name + "_" + group + "_" + kind: v})
	return e == nil && src.Revision == t.Commit && lhDigest([]string{src.Identity, g.Repo, g.Branch, uid}) == t.Identity
}
