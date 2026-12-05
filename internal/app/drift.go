package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
)

// Never discover arbitrary endpoints from inventory IDs or uploaded YAML.
// In particular, this workspace never reads Secrets or Helm storage records.
var driftResources = map[string]schema.GroupVersionResource{
	"Deployment":            {Group: "apps", Version: "v1", Resource: "deployments"},
	"DaemonSet":             {Group: "apps", Version: "v1", Resource: "daemonsets"},
	"StatefulSet":           {Group: "apps", Version: "v1", Resource: "statefulsets"},
	"Service":               {Group: "", Version: "v1", Resource: "services"},
	"PersistentVolumeClaim": {Group: "", Version: "v1", Resource: "persistentvolumeclaims"},
	"Kustomization":         {Group: "kustomize.toolkit.fluxcd.io", Version: "v1", Resource: "kustomizations"},
	"HelmRelease":           {Group: "helm.toolkit.fluxcd.io", Version: "v2", Resource: "helmreleases"},
	"GitRepository":         {Group: "source.toolkit.fluxcd.io", Version: "v1", Resource: "gitrepositories"},
	"HelmRepository":        {Group: "source.toolkit.fluxcd.io", Version: "v1", Resource: "helmrepositories"},
	"OCIRepository":         {Group: "source.toolkit.fluxcd.io", Version: "v1", Resource: "ocirepositories"},
	"HelmChart":             {Group: "source.toolkit.fluxcd.io", Version: "v1", Resource: "helmcharts"},
}

const driftPage = 32

func (s *Server) registerDrift(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	slots := make(chan struct{}, 4)
	bounded := func(fn func(http.ResponseWriter, *http.Request, *http.Client) error) func(http.ResponseWriter, *http.Request, *http.Client) error {
		return func(w http.ResponseWriter, r *http.Request, h *http.Client) error {
			w.Header().Set("Cache-Control", "no-store")
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			default:
				return kube.E(429, "Too many active comparisons. Try again shortly.")
			}
			return fn(w, r, h)
		}
	}
	route("GET /api/v1/drift/inventory", false, bounded(s.driftInventory))
	route("POST /api/v1/drift/compare", false, bounded(s.compareDrift))
}

func driftRead(ctx context.Context, api dynamic.Interface, kind, ns, name, uid string) (*u.Unstructured, error) {
	g, ok := driftResources[kind]
	if !ok || !kube.Label(ns) || !storageValidName(name) {
		return nil, kube.E(400, "Choose a supported namespaced resource.")
	}
	o, err := api.Resource(g).Namespace(ns).Get(ctx, name, meta.GetOptions{})
	if err != nil {
		return nil, storageError(err, "Could not read the live object. Check its identity, API and permissions.")
	}
	if !storageIdentity(o, ns, name) || o.GetKind() != kind || o.GetAPIVersion() != g.GroupVersion().String() {
		return nil, kube.E(502, "Unexpected resource identity.")
	}
	if uid != "" && uid != string(o.GetUID()) {
		return nil, kube.E(409, "The object was replaced. Reopen it before comparing.")
	}
	return o, nil
}

func (s *Server) driftInventory(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	q := r.URL.Query()
	ns, name := q.Get("namespace"), q.Get("name")
	if !kube.Label(ns) || !storageValidName(name) {
		return kube.E(400, "Select a Kustomization in GitOps.")
	}
	if _, err := s.operationsAccess(r, ns); err != nil {
		return err
	}
	offset := 0
	if q.Has("offset") {
		v, e := strconv.Atoi(q.Get("offset"))
		if e != nil || v < 0 || v%driftPage != 0 {
			return kube.E(400, "Invalid inventory page.")
		}
		offset = v
	}
	api, err := kube.NewClients(s.Cluster.Base, h).Dynamic()
	if err != nil {
		return kube.E(502, "The Kubernetes client is unavailable.")
	}
	owner, err := driftRead(r.Context(), api, "Kustomization", ns, name, q.Get("uid"))
	if err != nil {
		return err
	}
	if _, remote, _ := u.NestedFieldNoCopy(owner.Object, "spec", "kubeConfig"); remote {
		return kube.E(409, "This Kustomization targets a remote cluster. Inspect its inventory there.")
	}
	entries, found, err := u.NestedSlice(owner.Object, "status", "inventory", "entries")
	if err != nil || !found {
		return kube.E(409, "Flux has no readable inventory yet. Check the last reconciliation.")
	}
	if offset > len(entries) {
		return kube.E(409, "The inventory changed. Return to its first page.")
	}
	revision := field(owner.Object, "status", "lastAppliedRevision")
	if !driftDisplay.MatchString(revision) {
		revision = ""
	}
	report := client.DriftInventory{Namespace: ns, Name: name, UID: string(owner.GetUID()), Revision: revision, Total: len(entries), Offset: offset, Items: []client.DriftItem{}}
	// Serial, page-bounded reads keep API pressure low on small K3s servers.
	for _, entry := range entries[offset:min(offset+driftPage, len(entries))] {
		if err := r.Context().Err(); err != nil {
			return err
		}
		m, _ := entry.(map[string]any)
		report.Items = append(report.Items, s.inventoryItem(r, api, owner, field(m, "id"), field(m, "v")))
	}
	output(w, 200, report)
	return nil
}

func (s *Server) inventoryItem(r *http.Request, api dynamic.Interface, owner *u.Unstructured, id, version string) client.DriftItem {
	row := client.DriftItem{State: "unsupported"}
	parts := strings.Split(id, "_")
	if len(parts) != 4 || !storageValidName(parts[1]) || !driftKind.MatchString(parts[3]) {
		return row
	}
	ns, name, group, kind := parts[0], parts[1], parts[2], parts[3]
	if ns != "" && !kube.Label(ns) {
		return row
	}
	row.Namespace, row.Name, row.Kind = ns, name, kind
	if ns == "" {
		return row
	}
	if _, err := s.operationsAccess(r, ns); err != nil {
		return client.DriftItem{State: "out-of-scope"}
	}
	g, ok := driftResources[kind]
	if !ok || g.Group != group || g.Version != version {
		return row
	}
	obj, err := driftRead(r.Context(), api, kind, ns, name, "")
	if err != nil {
		row.State = storageReadState(err, false)
		return row
	}
	row.UID = string(obj.GetUID())
	labels := obj.GetLabels()
	switch {
	case obj.GetDeletionTimestamp() != nil:
		row.State = "terminating"
	case labels["kustomize.toolkit.fluxcd.io/name"] != owner.GetName() || labels["kustomize.toolkit.fluxcd.io/namespace"] != owner.GetNamespace():
		row.State = "owner-changed"
	default:
		row.State = "owned"
	}
	fields, _, err := driftProjection(obj.Object)
	if err == nil && len(fields) > 0 {
		data, _ := json.Marshal(fields)
		sum := sha256.Sum256(data)
		row.Fingerprint = hex.EncodeToString(sum[:])
	}
	return row
}
