package app

import (
	"net/http"
	"slices"
	"strconv"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	v1 "k8s.io/api/core/v1"
	m "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const accessRelease = "clusterdesk.local/access-release"

// Only the two resources of a freshly verified release may supply a web
// backend. Never remove management markers from the live objects or relax
// externallyManaged for generic targets, chart Services or other writers.
func applicationHelmOwner(meta m.ObjectMeta, release string) bool {
	if release == "" || meta.Namespace == "" || len(meta.OwnerReferences) != 0 ||
		meta.Labels[serviceManager] != "Helm" ||
		meta.Annotations["meta.helm.sh/release-name"] != release ||
		meta.Annotations["meta.helm.sh/release-namespace"] != meta.Namespace {
		return false
	}
	copy := meta.DeepCopy()
	delete(copy.Labels, serviceManager)
	delete(copy.Labels, "helm.sh/chart")
	delete(copy.Annotations, "meta.helm.sh/release-name")
	delete(copy.Annotations, "meta.helm.sh/release-namespace")
	copy.ManagedFields = slices.DeleteFunc(copy.ManagedFields, func(f m.ManagedFieldsEntry) bool { return f.Manager == "helm" })
	return !externallyManaged(*copy)
}

var accessChanged = kube.E(409, "The private web backend changed or is unavailable. Reopen access setup.")

// Re-read the caller's journal and observe the actual Helm controller,
// fingerprints and ready endpoints. Never authorize from browser hints.
func (s *Server) applicationAccess(r *http.Request, h *http.Client, in client.LBChange, inventory *lbInventory) (lbBinding, error) {
	if len(in.ApplicationId) != 32 || !batchID.MatchString(in.ApplicationId) || in.ServiceUID == "" ||
		!lbWorkloadKind(in.Target.Kind) || (in.Type != "NodePort" && in.Type != "LoadBalancer") || len(in.Ports) != 1 {
		return lbBinding{}, accessChanged
	}
	k := kube.NewClients(s.Cluster.Base, h)
	scope, err := (&installationEngine{server: s}).scope(r, k)
	if err != nil {
		return lbBinding{}, err
	}
	prior, err := s.accessRecord(scope, in.ApplicationId)
	if err != nil {
		return lbBinding{}, err
	}
	rec, err := prior.observe(r.Context(), k, inventory.replicaSets)
	if err != nil {
		return lbBinding{}, err
	}
	return inventory.webBinding(in, rec, prior.UIDs)
}

func (s *Server) accessRecord(scope applicationScope, id string) (applicationRecord, error) {
	if len(id) != 32 || !batchID.MatchString(id) {
		return applicationRecord{}, accessChanged
	}
	rows, err := readApplications(s.Activity.db, scope, "", id)
	if err != nil {
		return applicationRecord{}, storeError(err)
	}
	if len(rows) != 1 || rows[0].Flux != nil || rows[0].Operation.State != "endpointsReady" ||
		rows[0].Operation.UID == "" || rows[0].Operation.Namespace != scope.Namespace {
		return applicationRecord{}, accessChanged
	}
	return rows[0], nil
}

// Every ready endpoint must be the same pod and controller just observed
// in the selector scan. The installer bounds this set to eight replicas.
func (b lbBinding) matchesPods(pods []*v1.Pod) bool {
	if len(pods) == 0 || len(pods) != len(b.members) {
		return false
	}
	for _, pod := range pods {
		owner := m.GetControllerOf(pod)
		if owner == nil || pod.DeletionTimestamp != nil || !slices.Contains(b.members, lbMember{Pod: pod.Name, PodUID: pod.UID, Owner: owner.Name, OwnerUID: owner.UID}) {
			return false
		}
	}
	return true
}

func (a *lbInventory) accessBinding(kind, name, release string) lbBinding {
	return a.workloadBinding(lbBinding{
		target: client.LBTarget{Kind: kind, Name: name},
		labels: map[string]string{serviceManager: "cluster-desk", accessRelease: release},
	}, release)
}

func (a *lbInventory) webBinding(in client.LBChange, rec applicationRecord, pinned map[string]string) (lbBinding, error) {
	t, web := in.Target, rec.observedBackend
	if rec.Operation.State != "endpointsReady" || rec.observedService == "" || in.Name == rec.observedService ||
		web == nil || web.ServiceUID != in.ServiceUID || web.TargetPort == nil ||
		web.Kind != t.Kind || web.Name != t.Name || web.UID == "" || web.UID != t.UID || web.Version == "" || web.Version != t.Version ||
		pinned["Service/"+rec.observedService] != in.ServiceUID || pinned[t.Kind+"/"+t.Name] != t.UID ||
		in.Ports[0].Protocol != "TCP" || in.Ports[0].Target != strconv.Itoa(*web.TargetPort) ||
		(in.Type != "LoadBalancer" && in.Ports[0].Port != rec.HTTPPort) {
		return lbBinding{}, accessChanged
	}
	b := a.accessBinding(t.Kind, t.Name, rec.Operation.Name)
	if b.target.Reason != "" || b.target.UID != t.UID || b.target.Version != t.Version || !b.matchesPods(rec.observedPods) {
		return lbBinding{}, accessChanged
	}
	return b, nil
}
