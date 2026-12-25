package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"slices"
	"sync"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
)

const (
	lhChangeRoute             = "POST /api/v1/storage/longhorn-ops/{collection}"
	longhornGroup             = "longhorn.io"
	longhornVersion           = "v1beta2"
	longhornPageSize          = 100
	longhornMaxPages          = 20
	longhornDriver            = "driver.longhorn.io"
	longhornVolumeLabel       = "longhornvolume"
	longhornBackupVolumeLabel = "backup-volume"
	longhornBackupTargetLabel = "backup-target"
)

var longhornGV = schema.GroupVersion{Group: longhornGroup, Version: longhornVersion}

type longhornResource struct{ plural, kind string }

var (
	longhornVolumes  = longhornResource{"volumes", "Volume"}
	longhornNodes    = longhornResource{"nodes", "Node"}
	longhornReplicas = longhornResource{"replicas", "Replica"}
	longhornBackups  = longhornResource{"backups", "Backup"}
)

func (s *Server) registerStorageProvider(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	const base = "GET /api/v1/storage/longhorn"
	metrics := newLonghornMetrics(os.Getenv("CLUSTERDESK_STORAGE_PROMETHEUS"))
	route(base, false, s.longhornInventory)
	route("GET /api/v1/storage/longhorn-ops/{collection}", false, s.lhCollection)
	route(lhChangeRoute, true, s.lhChange)
	route(base+"/{name}", false, s.longhornDetail)
	route(base+"/{name}/metrics", false, s.longhornHistory(metrics))
}

type longhornRequest struct {
	ctx               context.Context
	c                 *kube.Clients
	providerNamespace string
	scope             string
	scopedManaged     bool
}

func (s *Server) longhornRequest(w http.ResponseWriter, r *http.Request, h *http.Client) (longhornRequest, error) {
	w.Header().Set("Cache-Control", "no-store")
	q := longhornRequest{ctx: r.Context(), scope: r.URL.Query().Get("namespace")}
	if s.Mode == "proxy-viewer" || s.Mode == "managed" && s.Managed == nil {
		return q, kube.E(403, "Longhorn access is unavailable for this session.")
	}
	if q.scope != "" && !kube.Label(q.scope) {
		return q, kube.E(400, "Invalid namespace.")
	}
	q.scopedManaged = s.Mode == "managed" && !s.allNamespaceAdmin(r)
	if q.scopedManaged && q.scope != "" && !s.managesNamespace(r, q.scope) {
		return q, kube.E(403, "This namespace is outside the managed scope.")
	}
	q.providerNamespace = os.Getenv("CLUSTERDESK_LONGHORN_NAMESPACE")
	if q.providerNamespace == "" {
		q.providerNamespace = "longhorn-system"
	}
	if !kube.Label(q.providerNamespace) {
		return q, kube.E(503, "The Longhorn namespace configuration is invalid.")
	}
	q.c = kube.NewClients(s.Cluster.Base, h)
	return q, nil
}

func (q longhornRequest) resource(res longhornResource, verb string) (dynamic.ResourceInterface, error) {
	list, err := q.c.Discover(q.ctx, longhornGV)
	if err != nil {
		if longhornHTTPCode(err) == http.StatusNotFound {
			return nil, q.unsupportedVersion()
		}
		return nil, err
	}
	for _, entry := range list.APIResources {
		if entry.Name != res.plural {
			continue
		}
		if !entry.Namespaced || entry.Kind != res.kind || !slices.Contains(entry.Verbs, verb) {
			return nil, kube.E(422, "Longhorn resource shape or operation is unsupported.")
		}
		api, err := q.c.Dynamic()
		if err != nil {
			return nil, err
		}
		return api.Resource(longhornGV.WithResource(res.plural)).Namespace(q.providerNamespace), nil
	}
	return nil, kube.E(404, "The Longhorn resource is not served.")
}

func (q longhornRequest) unsupportedVersion() error {
	core, err := q.c.CoreV1()
	if err != nil {
		return err
	}
	data, err := core.RESTClient().Get().AbsPath("/apis/" + longhornGroup).DoRaw(q.ctx)
	if err != nil {
		return kube.SDKError(err)
	}
	var group meta.APIGroup
	if err := json.Unmarshal(data, &group); err != nil || group.Name != longhornGroup || len(group.Versions) == 0 {
		return kube.E(502, "Longhorn discovery was incomplete.")
	}
	return kube.E(422, "The Longhorn API version is unsupported.")
}

func (q longhornRequest) expected(item *unstructured.Unstructured, res longhornResource) bool {
	return item.GetAPIVersion() == longhornGV.String() && item.GetKind() == res.kind &&
		item.GetNamespace() == q.providerNamespace && lhValidName(res.plural, item.GetName()) && item.GetUID() != ""
}

func longhornPages[T any](ctx context.Context, selector string, list func(context.Context, meta.ListOptions) ([]T, string, error), visit func(*T) error) error {
	budget := pageBudget{size: longhornPageSize, pages: longhornMaxPages, rows: longhornPageSize * longhornMaxPages}
	err := walkPages(ctx, budget, func(opts meta.ListOptions) ([]T, string, error) {
		opts.LabelSelector = selector
		items, next, err := list(ctx, opts)
		if err != nil {
			return nil, "", kube.SDKError(err)
		}
		if items == nil {
			return nil, "", kube.E(502, "Longhorn inventory page was incomplete.")
		}
		if len(items) > longhornPageSize {
			return nil, "", kube.E(502, "Longhorn inventory page exceeded its limit.")
		}
		return items, next, nil
	}, func(items []T) error {
		for i := range items {
			if err := visit(&items[i]); err != nil {
				return err
			}
		}
		return nil
	})
	if err == errBadPage || err == errReadBudget {
		return kube.E(503, "Longhorn inventory exceeded its request limit.")
	}
	return err
}

func longhornPage(ctx context.Context, api dynamic.ResourceInterface, res longhornResource, options meta.ListOptions) ([]unstructured.Unstructured, string, error) {
	page, err := api.List(ctx, options)
	if err != nil {
		return nil, "", kube.SDKError(err)
	}
	if page.GetAPIVersion() != longhornGV.String() || page.GetKind() != res.kind+"List" || page.Items == nil || int64(len(page.Items)) > options.Limit {
		return nil, "", kube.E(502, "Longhorn returned an incomplete inventory page.")
	}
	return page.Items, page.GetContinue(), nil
}

func (q longhornRequest) list(res longhornResource, selector string, visit func(*unstructured.Unstructured) error) error {
	api, err := q.resource(res, "list")
	if err != nil {
		return err
	}
	return longhornPages(q.ctx, selector, func(ctx context.Context, options meta.ListOptions) ([]unstructured.Unstructured, string, error) {
		return longhornPage(ctx, api, res, options)
	}, func(item *unstructured.Unstructured) error {
		if !q.expected(item, res) {
			return kube.E(502, "Longhorn returned an unexpected object identity.")
		}
		return visit(item)
	})
}

func (q longhornRequest) volume(name string) (*unstructured.Unstructured, error) {
	if !kube.Name(name) {
		return nil, kube.E(400, "Invalid Longhorn volume name.")
	}
	res := longhornVolumes
	api, err := q.resource(res, "get")
	if err != nil {
		return nil, longhornReadError(err)
	}
	item, err := api.Get(q.ctx, name, meta.GetOptions{})
	if err != nil {
		return nil, longhornReadError(err)
	}
	if !q.expected(item, res) || item.GetName() != name {
		return nil, kube.E(502, "Longhorn returned an unexpected volume identity.")
	}
	return item, nil
}

func longhornHTTPCode(err error) int {
	var upstream *kube.Error
	if errors.As(kube.SDKError(err), &upstream) {
		return upstream.Code
	}
	return http.StatusBadGateway
}

func longhornReadError(err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	_, message := longhornReadState(err, false)
	return kube.E(longhornHTTPCode(err), message)
}

func longhornReadState(err error, partial bool) (string, string) {
	if err == nil {
		return "available", ""
	}
	if partial {
		return "partial", "Showing the results read before the request stopped."
	}
	switch longhornHTTPCode(err) {
	case 401, 403:
		return "denied", "Kubernetes denied access to the Longhorn data or its claim binding."
	case 404:
		return "missing", "The Longhorn API or resource is unavailable."
	case 422:
		return "unsupported", "This Longhorn API does not support the requested operation."
	default:
		return "unavailable", "Longhorn data could not be read. Refresh to retry."
	}
}

func (s *Server) longhornInventory(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	q, err := s.longhornRequest(w, r, h)
	if err != nil {
		return err
	}
	report := client.LonghornInventory{State: "available", Items: []client.LonghornVolume{}}
	if q.scopedManaged && q.scope == "" {
		if len(s.Managed.namespaces) != 1 {
			report.State, report.Message = "scopeRequired", "Select a managed namespace to see its Longhorn volumes."
			output(w, 200, report)
			return nil
		}
		q.scope = s.Managed.namespaces[0]
	}
	var work sync.WaitGroup
	if q.scope == "" {
		work.Go(func() { report.Capacity = q.capacity() })
	}
	err = q.inventory(&report)
	work.Wait()
	if q.ctx.Err() != nil {
		return q.ctx.Err()
	}
	report.State, report.Message = longhornReadState(err, len(report.Items) > 0)
	output(w, 200, report)
	return nil
}

func (q longhornRequest) inventory(report *client.LonghornInventory) error {
	var bindings map[string]client.LonghornVolume
	if q.scope != "" {
		// Establish provider availability before starting a core API join.
		api, err := q.resource(longhornVolumes, "list")
		if err != nil {
			return err
		}
		bindings, err = q.bindings()
		if err != nil {
			return err
		}
		if len(bindings) == 0 {
			// Discovery alone cannot prove list access. One valid page is
			// enough when no provider volume could have a scoped binding.
			items, _, err := longhornPage(q.ctx, api, longhornVolumes, meta.ListOptions{Limit: 1})
			if err != nil {
				return err
			}
			if len(items) == 1 && !q.expected(&items[0], longhornVolumes) {
				return kube.E(502, "Longhorn returned an unexpected object identity.")
			}
			return nil
		}
	}
	return q.list(longhornVolumes, "", func(item *unstructured.Unstructured) error {
		volume := projectLonghornVolume(item)
		if bindings != nil {
			binding, ok := bindings[volume.Name]
			if !ok {
				return nil
			}
			// A provider can still be reconciling after a claim was replaced.
			// Never present a volume whose reported binding conflicts with the live one.
			if volume.Claim != binding.Claim || volume.Namespace != binding.Namespace || volume.Pv != binding.Pv {
				return nil
			}
			volume.Namespace, volume.Claim, volume.Pv = binding.Namespace, binding.Claim, binding.Pv
		}
		report.Items = append(report.Items, volume)
		return nil
	})
}

func (q longhornRequest) bindings() (map[string]client.LonghornVolume, error) {
	api, err := q.c.CoreV1()
	if err != nil {
		return nil, err
	}
	pvcs := make(map[string]core.PersistentVolumeClaim)
	err = longhornPages(q.ctx, "", func(ctx context.Context, opts meta.ListOptions) ([]core.PersistentVolumeClaim, string, error) {
		page, err := api.PersistentVolumeClaims(q.scope).List(ctx, opts)
		if err != nil {
			return nil, "", err
		}
		return page.Items, page.Continue, nil
	}, func(pvc *core.PersistentVolumeClaim) error {
		if pvc.Namespace == q.scope && kube.Name(pvc.Name) && pvc.UID != "" && pvc.Status.Phase == core.ClaimBound && pvc.DeletionTimestamp == nil {
			pvcs[pvc.Name] = *pvc
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	bindings := make(map[string]client.LonghornVolume)
	if len(pvcs) == 0 {
		return bindings, nil
	}
	ambiguous := make(map[string]bool)
	err = longhornPages(q.ctx, "", func(ctx context.Context, opts meta.ListOptions) ([]core.PersistentVolume, string, error) {
		page, err := api.PersistentVolumes().List(ctx, opts)
		if err != nil {
			return nil, "", err
		}
		return page.Items, page.Continue, nil
	}, func(pv *core.PersistentVolume) error {
		if pv.Spec.ClaimRef == nil || pv.Spec.CSI == nil || !kube.Name(pv.Spec.CSI.VolumeHandle) {
			return nil
		}
		pvc, exists := pvcs[pv.Spec.ClaimRef.Name]
		handle := pv.Spec.CSI.VolumeHandle
		if exists && longhornBinding(&pvc, pv, handle) {
			if _, duplicate := bindings[handle]; duplicate {
				delete(bindings, handle)
				ambiguous[handle] = true
			}
			if !ambiguous[handle] {
				bindings[handle] = client.LonghornVolume{Namespace: pvc.Namespace, Claim: pvc.Name, Pv: pv.Name}
			}
		}
		return nil
	})
	return bindings, err
}

func longhornBinding(pvc *core.PersistentVolumeClaim, pv *core.PersistentVolume, handle string) bool {
	ref, csi := pv.Spec.ClaimRef, pv.Spec.CSI
	return pvc.UID != "" && pv.UID != "" && kube.Name(pv.Name) && pv.Namespace == "" &&
		pvc.DeletionTimestamp == nil && pv.DeletionTimestamp == nil &&
		pvc.Status.Phase == core.ClaimBound && pv.Status.Phase == core.VolumeBound &&
		pvc.Spec.VolumeName == pv.Name && ref != nil && ref.UID == pvc.UID && ref.Name == pvc.Name && ref.Namespace == pvc.Namespace &&
		csi != nil && csi.Driver == longhornDriver && csi.VolumeHandle == handle
}

func (q longhornRequest) liveBinding(volume client.LonghornVolume) (*core.PersistentVolumeClaim, *core.PersistentVolume, error) {
	if volume.Claim == "" || volume.Namespace == "" || volume.Pv == "" {
		return nil, nil, nil
	}
	api, err := q.c.CoreV1()
	if err != nil {
		return nil, nil, err
	}
	pvc, err := api.PersistentVolumeClaims(volume.Namespace).Get(q.ctx, volume.Claim, meta.GetOptions{})
	if err != nil {
		return nil, nil, kube.SDKError(err)
	}
	if pvc.Name != volume.Claim || pvc.Namespace != volume.Namespace || pvc.Spec.VolumeName != volume.Pv {
		return nil, nil, nil
	}
	pv, err := api.PersistentVolumes().Get(q.ctx, volume.Pv, meta.GetOptions{})
	if err != nil {
		return nil, nil, kube.SDKError(err)
	}
	if pv.Name != volume.Pv || !longhornBinding(pvc, pv, volume.Name) {
		return nil, nil, nil
	}
	return pvc, pv, nil
}

func (s *Server) longhornMetricsAllowed(r *http.Request) bool {
	return s.Mode == "local" || s.allNamespaceAdmin(r)
}

func (s *Server) longhornDetail(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	q, err := s.longhornRequest(w, r, h)
	if err != nil {
		return err
	}
	item, err := q.volume(r.PathValue("name"))
	if err != nil {
		return err
	}
	volume := projectLonghornVolume(item)
	mustBind := q.scope != "" || q.scopedManaged
	if q.scope != "" && volume.Namespace != q.scope ||
		q.scopedManaged && !s.managesNamespace(r, volume.Namespace) {
		return kube.E(404, "The Longhorn volume is unavailable in this namespace.")
	}
	claim, _, err := q.liveBinding(volume)
	if mustBind && err != nil && longhornHTTPCode(err) != 404 {
		return longhornReadError(err)
	}
	if mustBind && claim == nil {
		return kube.E(404, "No current claim binding was found for this Longhorn volume in this namespace.")
	}
	report := client.LonghornDetail{
		Volume: volume, BindingState: "unverified",
		MetricsAllowed: s.longhornMetricsAllowed(r),
	}
	if claim != nil {
		report.BindingState = "bound"
	}
	var work sync.WaitGroup
	work.Go(func() { report.Replicas, report.ReplicaState = q.replicas(item) })
	work.Go(func() { report.Backups, report.BackupState = q.backups(item) })
	work.Wait()
	if q.ctx.Err() != nil {
		return q.ctx.Err()
	}
	output(w, 200, report)
	return nil
}
