package app

import (
	"context"
	"encoding/base64"
	"maps"
	"net/http"
	"regexp"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

type controllerInput struct {
	archive []byte
	image   string
}

var applicationChart = schema.GroupVersionResource{Group: "helm.cattle.io", Version: "v1", Resource: "helmcharts"}
var pinnedInstaller = regexp.MustCompile(`^docker\.io/rancher/klipper-helm@sha256:[0-9a-f]{64}$`)

const operationMarker = "marketplace.clusterdesk.local/operation"

func (in controllerInput) spec(ctx context.Context, k *kube.Clients, p preparedApplication, name string) (map[string]any, error) {
	budget, valid := helmBudget(p.grant.HelmTimeoutSeconds)
	if !valid || budget != "" && p.grant.Reconciler != "k3s" {
		return nil, kube.E(409, "Review the approved Helm timeout.")
	}
	if p.grant.Reconciler == "flux" && p.grant.Flux != nil {
		f := p.grant.Flux
		if verified, err := f.verify(ctx, k, p.grant.Namespace); err != nil || verified.State != a.Satisfied || "sha256:"+deskDigest(in.archive) != p.archiveDigest || len(in.archive) == 0 || len(in.archive) > 512<<10 {
			return nil, kube.E(409, "Flux source no longer matches the reviewed archive")
		}
		return f.release(p.grant.Namespace, name, p.values)
	}
	if p.grant.Reconciler != "k3s" || !pinnedInstaller.MatchString(in.image) || len(in.archive) == 0 || len(in.archive) > 512<<10 || "sha256:"+deskDigest(in.archive) != p.archiveDigest || len(p.values) == 0 || len(p.values) > 64<<10 {
		return nil, kube.E(409, "Controller inputs differ from the verified package")
	}
	d, err := k.Dynamic()
	if err != nil {
		return nil, kube.E(503, "Controller verification unavailable")
	}
	// K3s automatically merges a HelmChartConfig with the same name, even
	// when the HelmChart contains inline values and an exact chart archive.
	cfg := applicationChart
	cfg.Resource = "helmchartconfigs"
	_, err = d.Resource(cfg).Namespace(p.grant.Namespace).Get(ctx, name, meta.GetOptions{})
	if err == nil {
		return nil, kube.E(409, "A HelmChartConfig could override the reviewed values")
	}
	if applicationDiscoveryFailure(err).State != a.Missing {
		return nil, kube.E(503, "Cannot exclude controller value overrides")
	}
	spec := map[string]any{"chartContent": base64.StdEncoding.EncodeToString(in.archive), "valuesContent": string(p.values), "jobImage": in.image, "targetNamespace": p.grant.Namespace, "driver": "secret", "failurePolicy": "abort"}
	if budget != "" {
		spec["timeout"] = budget
	}
	return spec, nil
}

func (rec applicationRecord) resource() schema.GroupVersionResource {
	if rec.Flux != nil {
		return fluxApplicationResource
	}
	return applicationChart
}

func controllerObject(rec applicationRecord, spec map[string]any) *u.Unstructured {
	obj := &u.Unstructured{Object: map[string]any{"apiVersion": "helm.cattle.io/v1", "kind": "HelmChart", "spec": spec}}
	obj.SetNamespace(rec.Scope.Namespace)
	obj.SetName(rec.Operation.Name)
	obj.SetAnnotations(map[string]string{operationMarker: rec.Operation.Id})
	if rec.Flux != nil {
		obj.SetAPIVersion("helm.toolkit.fluxcd.io/v2")
		obj.SetKind("HelmRelease")
	}
	return obj
}
func submitApplication(ctx context.Context, k *kube.Clients, rec applicationRecord, spec map[string]any) applicationRecord {
	d, err := k.Dynamic()
	if err != nil || a.Digest(spec) != rec.SpecDigest {
		return rec
	}
	obj := controllerObject(rec, spec)
	if rec.Flux != nil && rec.Flux.Git {
		return rec
	}
	result, err := d.Resource(rec.resource()).Namespace(rec.Scope.Namespace).Create(ctx, obj, meta.CreateOptions{FieldValidation: "Strict"})
	if err != nil {
		if applicationDiscoveryFailure(err).State == a.Denied {
			rec.Operation.State = "denied"
			rec.Operation.NextCheck = "Check admission and installer access. Verify absence before recovery."
		}
		return rec
	}
	if rec.Flux != nil {
		return inspectFluxRelease(rec, result)
	}
	return inspectApplicationOwner(rec, result)
}

func inspectApplicationOwner(rec applicationRecord, obj *u.Unstructured) applicationRecord {
	uid := string(obj.GetUID())
	if uid == "" || obj.GetName() != rec.Operation.Name || obj.GetNamespace() != rec.Scope.Namespace || obj.GetAnnotations()[operationMarker] != rec.Operation.Id || rec.Operation.UID != "" && uid != rec.Operation.UID || obj.GetDeletionTimestamp() != nil || a.Digest(obj.Object["spec"]) != rec.SpecDigest {
		rec.Operation.State = "investigate"
		rec.Operation.NextCheck = "Controller identity or settings changed. Inspect the release before further changes."
		return rec
	}
	rec.Operation.UID = uid
	rec.Operation.State = "reconciling"
	rec.Operation.NextCheck = "Check installer completion, owned workloads and private service health."
	conditions, _, _ := u.NestedSlice(obj.Object, "status", "conditions")
	for _, raw := range conditions {
		c, _ := raw.(map[string]any)
		if c["type"] == "Failed" && c["status"] == "True" {
			rec.Operation.State = "failed"
			rec.Operation.NextCheck = "Inspect the installer Job and retained claims before recovery."
		}
	}
	return rec
}

func observeApplication(ctx context.Context, k *kube.Clients, rec applicationRecord) (applicationRecord, error) {
	return rec.observe(ctx, k, nil)
}

// A guided access plan supplies its complete, namespace-scoped ReplicaSet
// list. Other observations use direct reads. Neither path persists the list.
func (rec applicationRecord) observe(ctx context.Context, k *kube.Clients, owners map[string]meta.ObjectMeta) (applicationRecord, error) {
	d, err := k.Dynamic()
	if err != nil {
		return rec, kube.E(503, "Controller unavailable")
	}
	obj, err := d.Resource(rec.resource()).Namespace(rec.Scope.Namespace).Get(ctx, rec.Operation.Name, meta.GetOptions{})
	if err != nil {
		if applicationDiscoveryFailure(err).State != a.Missing {
			return rec, kube.SDKError(err)
		}
		if rec.Operation.State != "denied" && rec.Operation.State != "reserved" && rec.Operation.State != "pendingGit" {
			rec.Operation.State = "unknown"
			rec.Operation.NextCheck = "No matching controller object found. Verify Activity and the cluster before retrying."
		}
		return rec, nil
	}
	if rec.Flux != nil {
		proof, err := rec.Flux.verify(ctx, k, rec.Scope.Namespace)
		if err != nil {
			return rec, kube.E(503, "Flux source verification unavailable")
		}
		if proof.State != a.Satisfied {
			rec.Operation.State = "investigate"
			rec.Operation.NextCheck = "Check the pinned Flux source and installer."
			return rec, nil
		}
		rec = inspectFluxRelease(rec, obj)
		if rec.Operation.State != "reconciling" || !fluxReady(obj) || field(obj.Object, "status", "lastAttemptedRevisionDigest") != rec.Flux.Manifest {
			return rec, nil
		}
		return observePrivateInventory(ctx, k, rec, owners)
	}
	rec = inspectApplicationOwner(rec, obj)
	if rec.Operation.State == "investigate" {
		return rec, nil
	}
	cfg := applicationChart
	cfg.Resource = "helmchartconfigs"
	_, err = d.Resource(cfg).Namespace(rec.Scope.Namespace).Get(ctx, rec.Operation.Name, meta.GetOptions{})
	if err == nil {
		rec.Operation.State = "investigate"
		rec.Operation.NextCheck = "A HelmChartConfig can override this installation. Verify effective values."
		return rec, nil
	}
	if applicationDiscoveryFailure(err).State != a.Missing {
		return rec, kube.E(503, "Verify controller overrides before relying on this operation")
	}
	if rec.Operation.State == "reconciling" {
		return observePrivateInventory(ctx, k, rec, owners)
	}
	return rec, nil
}

func (e *installationEngine) read(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	w.Header().Set("Cache-Control", "private, no-store")
	k := kube.NewClients(e.server.Cluster.Base, c)
	scope, err := e.scope(r, k)
	if err != nil {
		return err
	}
	name, id := r.PathValue("name"), r.PathValue("id")
	uid := r.URL.Query().Get("uid")
	if id != "" && (!batchID.MatchString(id) || len(id) != 32) || name != "" && strings.TrimSpace(uid) == "" {
		return kube.E(400, "Specify the installation identity")
	}
	db := e.server.Activity.db
	rows, err := readApplications(db, scope, name, id)
	if err != nil {
		return storeError(err)
	}
	if id == "" && name == "" {
		out := client.ApplicationOperations{Items: []client.ApplicationOperation{}}
		for _, row := range rows {
			out.Items = append(out.Items, row.inventoryOperation())
		}
		if e.server.Modules.ApplicationCatalogMounted() {
			e.server.Modules.ApplicationDiscovery().PresentInstallations(out.Items)
		}
		output(w, 200, out)
		return nil
	}
	if len(rows) != 1 {
		return kube.E(404, "Installation record unavailable")
	}
	rec := rows[0]
	if id != "" && rec.Operation.State == "superseded" {
		output(w, 200, rec.Operation)
		return nil
	}
	if name != "" && rec.Operation.UID != uid {
		return kube.E(409, "Release identity changed")
	}
	next, err := observeApplication(r.Context(), k, rec)
	if err != nil {
		return err
	}
	if next.Progress != rec.Progress || next.Operation != rec.Operation || !maps.Equal(next.UIDs, rec.UIDs) {
		if err := saveApplicationObservation(db, rec, next); err != nil {
			return storeError(err)
		}
	}
	if name != "" && (next.Operation.State == "investigate" || next.Operation.State == "unknown") {
		return kube.E(409, "Release identity unavailable")
	}
	// Never persist a connection hint or expose one from a historical list.
	if next.observedService != "" && next.Operation.State == "endpointsReady" {
		if id != "" && r.URL.Query().Get("checkNetworkPolicy") == "true" && next.observedBackend != nil {
			checkWebPolicy(r.Context(), k, scope.Namespace, next.observedPods, next.observedBackend, next.Operation)
		}
		next.Operation.WebBackend = next.observedBackend
		next.Operation.PrivateService = next.observedService
		next.Operation.PrivatePort = &next.HTTPPort
	}
	output(w, 200, next.Operation)
	return nil
}
