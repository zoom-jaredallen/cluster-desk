package app

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sort"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	storage "k8s.io/api/storage/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
	storageclient "k8s.io/client-go/kubernetes/typed/storage/v1"
)

const (
	storageManagedLabel = "clusterdesk.local/storage-managed"
	storageFieldManager = "cluster-desk-storage"
	storageListLimit    = 100
	storageListPages    = 20
	storageLocalPath    = "rancher.io/local-path"
	storageLonghorn     = "driver.longhorn.io"
)

func (s *Server) registerStorage(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	const root = "/api/v1/storage/"
	const scoped = "/api/v1/namespaces/{ns}/storage/"
	route("GET "+root+"capacity", false, s.storageCapacity)
	route("GET "+root+"claims", false, s.storageClaims)
	route("GET "+root+"volumes", false, s.storageVolumes)
	route("GET "+root+"classes", false, s.storageClassDirectory)
	route("GET "+root+"volumes/{name}", false, s.storageVolumeDetail)
	route("GET "+root+"classes/{name}", false, s.storageClassDetail)
	route("GET "+scoped+"claims/{name}", false, s.storageClaimDetail)
	route("POST "+scoped+"claims/change", true, s.storageChange("claim"))
	route("POST "+root+"classes/change", true, s.storageChange("class"))
	route("POST "+root+"volumes/change", true, s.storageChange("volume"))
}

type storageAPI struct {
	base   string
	caller *http.Client
	core   coreclient.CoreV1Interface
	driver storageclient.StorageV1Interface
}

func openStorage(base string, caller *http.Client) (storageAPI, error) {
	k, err := kube.NewClients(base, caller).CoreV1()
	if err != nil {
		return storageAPI{}, err
	}
	api, err := kube.Storage(base, caller)
	return storageAPI{base, caller, k, api}, err
}

func storageError(err error, message string) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	var upstream *kube.Error
	if errors.As(kube.SDKError(err), &upstream) {
		return kube.E(upstream.Code, message)
	}
	return kube.E(http.StatusBadGateway, message)
}

func storageReadState(err error, partial bool) string {
	if err == nil {
		return "available"
	}
	if partial {
		return "partial"
	}
	var status *kube.Error
	if errors.As(kube.SDKError(err), &status) {
		switch status.Code {
		case http.StatusUnauthorized, http.StatusForbidden:
			return "denied"
		case http.StatusNotFound:
			return "missing"
		}
	}
	return "unavailable"
}

func storageScope(r *http.Request) (string, error) {
	ns := r.URL.Query().Get("namespace")
	if ns != "" && !kube.Label(ns) {
		return "", kube.E(http.StatusBadRequest, "Invalid namespace.")
	}
	return ns, nil
}

func storageIdentity(obj meta.Object, ns, name string) bool {
	return storageValidName(obj.GetName()) && obj.GetNamespace() == ns &&
		(name == "" || obj.GetName() == name) && obj.GetUID() != "" && obj.GetResourceVersion() != ""
}

func storageList[T any](opts meta.ListOptions, read func(meta.ListOptions) ([]T, string, error)) ([]T, error) {
	items := []T{}
	seen := map[string]bool{}
	opts.Limit = storageListLimit
	for range storageListPages {
		page, next, err := read(opts)
		if err != nil {
			return items, err
		}
		if page == nil || len(page) > storageListLimit {
			return items, kube.E(http.StatusBadGateway, "Incomplete storage inventory.")
		}
		items = append(items, page...)
		if next == "" {
			return items, nil
		}
		if seen[next] {
			break
		}
		seen[next], opts.Continue = true, next
	}
	return items, kube.E(http.StatusServiceUnavailable, "Storage inventory exceeded the request limit.")
}

func (a storageAPI) claims(ctx context.Context, ns string) ([]core.PersistentVolumeClaim, error) {
	return storageList(meta.ListOptions{}, func(opts meta.ListOptions) ([]core.PersistentVolumeClaim, string, error) {
		v, err := a.core.PersistentVolumeClaims(ns).List(ctx, opts)
		if err == nil {
			for i := range v.Items {
				nsGot := v.Items[i].Namespace
				if !kube.Label(nsGot) || ns != "" && nsGot != ns || !storageIdentity(&v.Items[i], nsGot, "") {
					return nil, "", kube.E(http.StatusBadGateway, "Unexpected claim identity.")
				}
			}
		}
		return v.Items, v.Continue, err
	})
}

func (a storageAPI) volumes(ctx context.Context) ([]core.PersistentVolume, error) {
	return storageList(meta.ListOptions{}, func(opts meta.ListOptions) ([]core.PersistentVolume, string, error) {
		v, err := a.core.PersistentVolumes().List(ctx, opts)
		if err == nil {
			for i := range v.Items {
				if !storageIdentity(&v.Items[i], "", "") {
					return nil, "", kube.E(http.StatusBadGateway, "Unexpected volume identity.")
				}
			}
		}
		return v.Items, v.Continue, err
	})
}

func (a storageAPI) classes(ctx context.Context) ([]storage.StorageClass, error) {
	return storageList(meta.ListOptions{}, func(opts meta.ListOptions) ([]storage.StorageClass, string, error) {
		v, err := a.driver.StorageClasses().List(ctx, opts)
		if err == nil {
			for i := range v.Items {
				if !storageIdentity(&v.Items[i], "", "") {
					return nil, "", kube.E(http.StatusBadGateway, "Unexpected StorageClass identity.")
				}
			}
		}
		return v.Items, v.Continue, err
	})
}

func (a storageAPI) claim(ctx context.Context, ns, name string) (*core.PersistentVolumeClaim, error) {
	v, err := a.core.PersistentVolumeClaims(ns).Get(ctx, name, meta.GetOptions{})
	if err == nil && !storageIdentity(v, ns, name) {
		err = kube.E(http.StatusBadGateway, "Unexpected claim identity.")
	}
	return v, err
}

func (a storageAPI) volume(ctx context.Context, name string) (*core.PersistentVolume, error) {
	v, err := a.core.PersistentVolumes().Get(ctx, name, meta.GetOptions{})
	if err == nil && !storageIdentity(v, "", name) {
		err = kube.E(http.StatusBadGateway, "Unexpected volume identity.")
	}
	return v, err
}

func (a storageAPI) class(ctx context.Context, name string) (*storage.StorageClass, error) {
	v, err := a.driver.StorageClasses().Get(ctx, name, meta.GetOptions{})
	if err == nil && !storageIdentity(v, "", name) {
		err = kube.E(http.StatusBadGateway, "Unexpected StorageClass identity.")
	}
	return v, err
}

func storageClassName(v *core.PersistentVolumeClaim) string {
	if v.Spec.StorageClassName != nil {
		return storageName(*v.Spec.StorageClassName)
	}
	return storageName(v.Annotations[core.BetaStorageClassAnnotation])
}

func storageValidName(s string) bool {
	return len(validation.IsDNS1123Subdomain(s)) == 0
}

func storageName(s string) string {
	if storageValidName(s) {
		return s
	}
	return ""
}

func storageDriverName(s string) string {
	if len(validation.IsQualifiedName(s)) == 0 && len(s) <= 253 {
		return s
	}
	return ""
}

func storagePhase(meta meta.ObjectMeta, phase string, known ...string) string {
	if meta.DeletionTimestamp != nil {
		return "Deleting"
	}
	if slices.Contains(known, phase) {
		return phase
	}
	return "Unknown"
}

func storageModes(modes []core.PersistentVolumeAccessMode) []string {
	out := []string{}
	for _, mode := range modes {
		switch mode {
		case core.ReadWriteOnce, core.ReadOnlyMany, core.ReadWriteMany, core.ReadWriteOncePod:
			out = append(out, string(mode))
		}
	}
	return out
}

func storageVolumeMode(mode *core.PersistentVolumeMode) string {
	if mode == nil || *mode == core.PersistentVolumeFilesystem {
		return string(core.PersistentVolumeFilesystem)
	}
	if *mode == core.PersistentVolumeBlock {
		return string(core.PersistentVolumeBlock)
	}
	return "Unknown"
}

func storageQuantity(values core.ResourceList) string {
	if q, ok := values[core.ResourceStorage]; ok && q.Sign() > 0 {
		return q.String()
	}
	return ""
}

func storageClaimSummary(v *core.PersistentVolumeClaim) client.StorageClaim {
	return client.StorageClaim{
		Name: v.Name, Namespace: v.Namespace, UID: string(v.UID),
		Phase:        storagePhase(v.ObjectMeta, string(v.Status.Phase), "Pending", "Bound", "Lost"),
		StorageClass: storageClassName(v), VolumeName: storageName(v.Spec.VolumeName),
		Requested: storageQuantity(v.Spec.Resources.Requests), Capacity: storageQuantity(v.Status.Capacity),
		AccessModes: storageModes(v.Spec.AccessModes), VolumeMode: storageVolumeMode(v.Spec.VolumeMode),
		Managed: storageOwned(v.ObjectMeta),
	}
}

func storageReclaim(policy core.PersistentVolumeReclaimPolicy) string {
	switch policy {
	case core.PersistentVolumeReclaimDelete, core.PersistentVolumeReclaimRetain, core.PersistentVolumeReclaimRecycle:
		return string(policy)
	default:
		return "Unknown"
	}
}

func storageVolumeSummary(v *core.PersistentVolume) client.StorageVolume {
	driver := ""
	if v.Spec.CSI != nil {
		driver = storageDriverName(v.Spec.CSI.Driver)
	} else {
		driver = storageDriverName(v.Annotations["pv.kubernetes.io/provisioned-by"])
	}
	return client.StorageVolume{
		Name: v.Name, UID: string(v.UID),
		Phase:        storagePhase(v.ObjectMeta, string(v.Status.Phase), "Pending", "Available", "Bound", "Released", "Failed"),
		StorageClass: storageName(v.Spec.StorageClassName), Capacity: storageQuantity(v.Spec.Capacity),
		ReclaimPolicy: storageReclaim(v.Spec.PersistentVolumeReclaimPolicy), Driver: driver,
		AccessModes: storageModes(v.Spec.AccessModes), VolumeMode: storageVolumeMode(v.Spec.VolumeMode),
	}
}

func storageDefault(v *storage.StorageClass) bool {
	return v.Annotations["storageclass.kubernetes.io/is-default-class"] == "true" ||
		v.Annotations["storageclass.beta.kubernetes.io/is-default-class"] == "true"
}

func storageClassSummary(v *storage.StorageClass) client.StorageClassSummary {
	reclaim, binding := "Delete", "Immediate"
	if v.ReclaimPolicy != nil {
		reclaim = storageReclaim(*v.ReclaimPolicy)
	}
	if v.VolumeBindingMode != nil {
		switch *v.VolumeBindingMode {
		case storage.VolumeBindingImmediate, storage.VolumeBindingWaitForFirstConsumer:
			binding = string(*v.VolumeBindingMode)
		default:
			binding = "Unknown"
		}
	}
	return client.StorageClassSummary{
		Name: v.Name, UID: string(v.UID), Provisioner: storageDriverName(v.Provisioner), ReclaimPolicy: reclaim,
		BindingMode: binding, IsDefault: storageDefault(v), Managed: storageOwned(v.ObjectMeta) && !storageDefault(v),
		AllowExpansion: v.AllowVolumeExpansion != nil && *v.AllowVolumeExpansion,
	}
}

func (s *Server) storageClaims(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	ns, err := storageScope(r)
	if err != nil {
		return err
	}
	a, err := openStorage(s.Cluster.Base, h)
	if err != nil {
		return err
	}
	claims, err := a.claims(r.Context(), ns)
	out := client.StorageClaimList{State: storageReadState(err, len(claims) > 0), Items: []client.StorageClaim{}}
	for i := range claims {
		out.Items = append(out.Items, storageClaimSummary(&claims[i]))
	}
	storageOutput(w, http.StatusOK, out)
	return nil
}

func (s *Server) storageVolumes(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	a, err := openStorage(s.Cluster.Base, h)
	if err != nil {
		return err
	}
	volumes, err := a.volumes(r.Context())
	out := client.StorageVolumeList{State: storageReadState(err, len(volumes) > 0), Items: []client.StorageVolume{}}
	for i := range volumes {
		out.Items = append(out.Items, storageVolumeSummary(&volumes[i]))
	}
	storageOutput(w, http.StatusOK, out)
	return nil
}

func (s *Server) storageClassDirectory(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	a, err := openStorage(s.Cluster.Base, h)
	if err != nil {
		return err
	}
	classes, err := a.classes(r.Context())
	out := client.StorageClassDirectory{State: storageReadState(err, len(classes) > 0), Items: []client.StorageClassSummary{}}
	for i := range classes {
		out.Items = append(out.Items, storageClassSummary(&classes[i]))
	}
	storageOutput(w, http.StatusOK, out)
	return nil
}

func (s *Server) storageClassDetail(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	a, err := openStorage(s.Cluster.Base, h)
	if err != nil {
		return err
	}
	v, err := a.class(r.Context(), r.PathValue("name"))
	if err != nil {
		return storageError(err, "Could not read the StorageClass.")
	}
	storageOutput(w, http.StatusOK, storageClassSummary(v))
	return nil
}

func storageOutput(w http.ResponseWriter, status int, model any) {
	w.Header().Set("Cache-Control", "no-store")
	output(w, status, model)
}

func storageBinding(pvc *core.PersistentVolumeClaim, pv *core.PersistentVolume) bool {
	ref := pv.Spec.ClaimRef
	return ref != nil && (ref.Kind == "" || ref.Kind == "PersistentVolumeClaim") &&
		(ref.APIVersion == "" || ref.APIVersion == "v1") &&
		pvc.UID != "" && ref.UID == pvc.UID && ref.Name == pvc.Name && ref.Namespace == pvc.Namespace &&
		pvc.Spec.VolumeName == pv.Name &&
		pvc.Status.Phase == core.ClaimBound && pv.Status.Phase == core.VolumeBound
}

type storageTally struct {
	class                             string
	requested, provisioned, available resource.Quantity
	claims, volumes, pending          int
}

func (t *storageTally) result() client.StorageCapacityLine {
	return client.StorageCapacityLine{
		StorageClass: t.class, Requested: t.requested.String(), Provisioned: t.provisioned.String(), Available: t.available.String(),
		Claims: t.claims, Volumes: t.volumes, PendingClaims: t.pending,
	}
}

func (s *Server) storageCapacity(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	ns, err := storageScope(r)
	if err != nil {
		return err
	}
	a, err := openStorage(s.Cluster.Base, h)
	if err != nil {
		return err
	}
	ctx := r.Context()
	type claimObservation struct {
		items []core.PersistentVolumeClaim
		err   error
	}
	claimDone := make(chan claimObservation, 1)
	go func() {
		items, err := a.claims(ctx, ns)
		claimDone <- claimObservation{items, err}
	}()
	volumes, vErr := a.volumes(ctx)
	claims := <-claimDone
	out := client.StorageCapacity{
		ClaimsState:  storageReadState(claims.err, len(claims.items) > 0),
		VolumesState: storageReadState(vErr, len(volumes) > 0),
		Classes:      []client.StorageCapacityLine{},
	}
	totals := &storageTally{}
	byClass := map[string]*storageTally{}
	byClaim := map[string]*core.PersistentVolumeClaim{}
	forClass := func(name string) *storageTally {
		if byClass[name] == nil {
			byClass[name] = &storageTally{class: name}
		}
		return byClass[name]
	}
	for i := range claims.items {
		v := &claims.items[i]
		byClaim[v.Namespace+"/"+v.Name] = v
		for _, t := range []*storageTally{totals, forClass(storageClassName(v))} {
			t.claims++
			t.requested.Add(v.Spec.Resources.Requests[core.ResourceStorage])
			if v.Status.Phase == core.ClaimPending && v.DeletionTimestamp == nil {
				t.pending++
			}
		}
	}
	for i := range volumes {
		v := &volumes[i]
		if v.DeletionTimestamp != nil {
			continue
		}
		provisioned := ns == ""
		available := v.Status.Phase == core.VolumeAvailable && v.Spec.ClaimRef == nil
		if ref := v.Spec.ClaimRef; ns != "" && ref != nil && ref.Namespace == ns {
			pvc := byClaim[ref.Namespace+"/"+ref.Name]
			provisioned = pvc != nil && storageBinding(pvc, v)
		}
		if !provisioned && !available {
			continue
		}
		for _, t := range []*storageTally{totals, forClass(storageName(v.Spec.StorageClassName))} {
			if provisioned {
				t.volumes++
				t.provisioned.Add(v.Spec.Capacity[core.ResourceStorage])
			}
			if available {
				t.available.Add(v.Spec.Capacity[core.ResourceStorage])
			}
		}
	}
	out.Totals = totals.result()
	for _, t := range byClass {
		out.Classes = append(out.Classes, t.result())
	}
	sort.Slice(out.Classes, func(i, j int) bool {
		return strings.Compare(out.Classes[i].StorageClass, out.Classes[j].StorageClass) < 0
	})
	storageOutput(w, http.StatusOK, out)
	return nil
}
