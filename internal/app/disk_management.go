package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/storage"
	v1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	cdi "kubevirt.io/containerized-data-importer-api/pkg/apis/core/v1beta1"
)

func (s *Server) importDisk(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	var in client.DiskImport
	if err := decode(w, r, &in); err != nil {
		return err
	}
	ns := r.PathValue("ns")
	uid, err := storage.ImportImage(r.Context(), c, s.Cluster.Base, ns, in)
	if err != nil {
		return err
	}
	created(w, in.Name)
	output(w, 201, client.UploadResource{Name: in.Name, Namespace: ns, UID: uid})
	return nil
}

type diskReview struct {
	client.DiskManagement
	q    runtimeReview
	disk *cdi.DataVolume
}

func (d *diskReview) block(reason string) {
	d.CopyReason = reason
	d.ExpandReason = reason
	d.DeleteReason = reason
}

func (d *diskReview) matches(uid, version, claim, claimVersion string) bool {
	return uid != "" && version != "" && claim != "" && claimVersion != "" &&
		d.UID == uid && d.ResourceVersion == version && d.ClaimUid == claim && d.ClaimVersion == claimVersion
}

func (s *Server) manageDisk(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	ctx := r.Context()
	ns, name := r.PathValue("ns"), r.PathValue("name")
	var copyIn client.DiskCopy
	var grow client.DiskExpansion
	var remove client.DiskRemoval
	uid, version, claim, claimVersion := r.URL.Query().Get("uid"), "", "", ""
	switch r.Method {
	case http.MethodPost:
		if err := decode(w, r, &copyIn); err != nil {
			return err
		}
		uid, version, claim, claimVersion = copyIn.UID, copyIn.ResourceVersion, copyIn.ClaimUid, copyIn.ClaimVersion
	case http.MethodPatch:
		if err := decode(w, r, &grow); err != nil {
			return err
		}
		uid, version, claim, claimVersion = grow.UID, grow.ResourceVersion, grow.ClaimUid, grow.ClaimVersion
	case http.MethodDelete:
		if err := decode(w, r, &remove); err != nil {
			return err
		}
		uid, version, claim, claimVersion = remove.UID, remove.ResourceVersion, remove.ClaimUid, remove.ClaimVersion
	}
	if uid == "" {
		return kube.E(400, "Select a disk with a known identity.")
	}
	d := diskReview{q: runtimeReview{ns: ns, name: name, uid: uid, http: c, base: s.Cluster.Base}}
	if err := d.read(ctx, r.Method != http.MethodPost && s.storageClusterAdmin(r)); err != nil {
		return err
	}
	if d.DeleteReason == "" && (r.Method == http.MethodGet || r.Method == http.MethodDelete) {
		d.DeleteReason = d.templateRestriction(ctx)
	}
	if r.Method == http.MethodGet {
		output(w, 200, d.DiskManagement)
		return nil
	}
	if !d.matches(uid, version, claim, claimVersion) {
		return kube.E(409, "The disk or claim changed. Refresh and review it again.")
	}
	if err := d.checkRevisions(ctx); err != nil {
		return err
	}
	switch r.Method {
	case http.MethodPost:
		if d.CopyReason != "" {
			return kube.E(409, d.CopyReason)
		}
		if copyIn.Name == name || copyIn.CapacityGiB < d.RequestedGiB {
			return kube.E(409, "Choose a new name and enough capacity for the source claim.")
		}
		target, err := storage.CopyImage(ctx, c, s.Cluster.Base, ns, name, d.disk.Annotations["clusterdesk.local/format"], copyIn)
		if err != nil {
			return err
		}
		output(w, 201, client.UploadResource{UID: target, Name: copyIn.Name, Namespace: ns})
		return nil
	case http.MethodPatch:
		if d.ExpandReason != "" {
			return kube.E(409, d.ExpandReason)
		}
		if grow.CapacityGiB < 1 || grow.CapacityGiB > 65536 || grow.CapacityGiB < d.MinimumExpansionGiB {
			return kube.E(409, "Request a larger claim, up to 65536 GiB.")
		}
		patch := []map[string]string{
			{"op": "test", "path": "/metadata/uid", "value": claim},
			{"op": "test", "path": "/metadata/resourceVersion", "value": claimVersion},
			{"op": "replace", "path": "/spec/resources/requests/storage", "value": fmt.Sprintf("%dGi", grow.CapacityGiB)},
		}
		if err := kube.JSON(ctx, c, "PATCH", d.claimPath(), string(types.JSONPatchType), patch, nil); err != nil {
			return err
		}
	case http.MethodDelete:
		if d.DeleteReason != "" {
			return kube.E(409, d.DeleteReason)
		}
		if remove.ConfirmName != name {
			return kube.E(409, "Confirm the exact disk name.")
		}
		importer, err := kube.CDI(s.Cluster.Base, c)
		if err != nil {
			return err
		}
		policy := meta.DeletePropagationForeground
		opts := meta.DeleteOptions{PropagationPolicy: &policy, Preconditions: &meta.Preconditions{UID: &d.disk.UID, ResourceVersion: &d.disk.ResourceVersion}}
		if err = importer.DataVolumes(ns).Delete(ctx, name, opts); err != nil {
			return kube.SDKError(err)
		}
	}
	w.WriteHeader(http.StatusAccepted)
	return nil
}

// Consumer pagination can take several calls. Narrow the race before mutating.
// The PVC patch and DV delete additionally have atomic server preconditions.
// CDI copies are name-based, so the source must remain stable until completion.
func (d *diskReview) checkRevisions(ctx context.Context) error {
	q := &d.q
	importer, err := kube.CDI(q.base, q.http)
	if err != nil {
		return err
	}
	disk, err := importer.DataVolumes(q.ns).Get(ctx, q.name, meta.GetOptions{})
	if err != nil {
		return kube.SDKError(err)
	}
	var claim meta.PartialObjectMetadata
	if err := kube.JSON(ctx, q.http, "GET", d.claimPath(), "", nil, &claim); err != nil {
		return err
	}
	if !storageIdentity(disk, q.ns, q.name) || !storageIdentity(&claim, q.ns, q.name) ||
		!d.matches(string(disk.UID), disk.ResourceVersion, string(claim.UID), claim.ResourceVersion) {
		return kube.E(409, "The disk or claim changed during review. Refresh before submitting again.")
	}
	return nil
}

func (d *diskReview) claimPath() string {
	return d.q.base + "/api/v1/namespaces/" + d.q.ns + "/persistentvolumeclaims/" + d.q.name
}

func (d *diskReview) read(ctx context.Context, checkAttachments bool) error {
	q := &d.q
	importer, err := kube.CDI(q.base, q.http)
	if err != nil {
		return err
	}
	disk, err := importer.DataVolumes(q.ns).Get(ctx, q.name, meta.GetOptions{})
	if err != nil {
		return kube.SDKError(err)
	}
	if !storageIdentity(disk, q.ns, q.name) || string(disk.UID) != q.uid || disk.DeletionTimestamp != nil {
		return kube.E(409, "This disk changed. Reopen it from Disks.")
	}
	d.disk = disk
	d.UID = q.uid
	d.ResourceVersion = disk.ResourceVersion
	d.Guidance = storage.TransferGuidance(disk)
	if disk.Status.ClaimName != "" && disk.Status.ClaimName != q.name {
		d.block("The backing claim has a different name. Review storage in Kubernetes.")
		return nil
	}
	var p v1.PersistentVolumeClaim
	if err := kube.JSON(ctx, q.http, "GET", d.claimPath(), "", nil, &p); err != nil {
		var k *kube.Error
		if errors.As(err, &k) && k.Code == 404 {
			d.block("Waiting for CDI to create the claim.")
			return nil
		}
		return err
	}
	if !storageIdentity(&p, q.ns, q.name) || p.DeletionTimestamp != nil || !exclusiveOwner(p.OwnerReferences, "cdi.kubevirt.io/v1beta1", "DataVolume", q.name, disk.UID) {
		d.block("Management requires one claim owned exclusively by this DataVolume.")
		return nil
	}
	d.ClaimUid = string(p.UID)
	d.ClaimVersion = p.ResourceVersion
	if p.Spec.StorageClassName != nil {
		d.ClassName = *p.Spec.StorageClassName
	}
	d.VolumeMode = "Filesystem"
	if p.Spec.VolumeMode != nil {
		d.VolumeMode = string(*p.Spec.VolumeMode)
	}
	request, ok := p.Spec.Resources.Requests[v1.ResourceStorage]
	if ok {
		d.Requested = request.String()
	}
	capacity, bound := p.Status.Capacity[v1.ResourceStorage]
	if bound {
		d.Allocated = capacity.String()
	}
	if disk.Status.Phase != cdi.Succeeded && disk.Status.Phase != cdi.Failed {
		d.block("Wait for CDI to finish before managing the disk.")
		return nil
	}
	if disk.Spec.ContentType == cdi.DataVolumeArchive {
		d.block("Archive volumes cannot be managed as VM disks.")
		return nil
	}
	q.core, err = kube.Core(q.base, q.http)
	if err != nil {
		return err
	}
	stopped := map[string]bool{}
	active, err := q.scanDiskConsumers(ctx, "", stopped)
	if err != nil {
		d.block("Cannot verify disk use. Check list access to VMs, instances and pods.")
		return nil
	}
	if active[q.name] {
		d.block("Stop guests and wait for active consumers and pending changes to finish.")
		return nil
	}
	other, err := d.dependents(ctx)
	if err != nil {
		d.block("Cannot verify storage dependents. Check list access to claims and DataVolumes.")
		return nil
	}
	if other {
		d.block("Another disk depends on this claim. Wait for copies to finish and review ownership.")
		return nil
	}
	d.DeleteReason = d.editRestriction(ctx, &p, checkAttachments)
	d.ExpandReason = d.DeleteReason
	if d.DeleteReason == "" && stopped[q.name] {
		d.DeleteReason = "Detach this disk from every VM before deletion."
	}
	if disk.Status.Phase != cdi.Succeeded || p.Status.Phase != v1.ClaimBound || p.Spec.VolumeName == "" || !ok || request.Sign() <= 0 || !bound {
		d.CopyReason = "Copy and expansion require a ready disk with a bound claim."
		d.ExpandReason = d.CopyReason
		return nil
	}
	largest := request
	if capacity.Cmp(request) > 0 {
		largest = capacity
	}
	const gi = int64(1 << 30)
	n := largest.Value()
	if n <= 0 || n > 65536*gi {
		d.CopyReason = "Claim exceeds the supported range."
		d.ExpandReason = d.CopyReason
		return nil
	}
	d.RequestedGiB = int((n + gi - 1) / gi)
	d.MinimumExpansionGiB = d.RequestedGiB
	if n%gi == 0 {
		d.MinimumExpansionGiB++
	}
	resizing := ""
	if capacity.Cmp(request) < 0 {
		resizing = "Waiting for the storage driver to allocate the requested capacity."
	}
	for _, condition := range p.Status.Conditions {
		if condition.Status != v1.ConditionTrue {
			continue
		}
		switch condition.Type {
		case v1.PersistentVolumeClaimResizing:
			resizing = "The storage driver is expanding this claim."
		case v1.PersistentVolumeClaimFileSystemResizePending:
			resizing = "Mount the claim on a compatible node to complete filesystem expansion."
		case v1.PersistentVolumeClaimControllerResizeError, v1.PersistentVolumeClaimNodeResizeError:
			resizing = "Expansion failed. Inspect the claim events and storage driver before retrying."
		}
	}
	if resizing != "" {
		d.Guidance = resizing
		d.block(resizing)
		return nil
	}
	if d.ExpandReason != "" {
		return nil
	}
	var sc storagev1.StorageClass
	switch {
	case d.MinimumExpansionGiB > 65536:
		d.ExpandReason = "The claim reached the expansion limit."
	case !kube.Name(d.ClassName):
		d.ExpandReason = "No storage class is assigned."
	case kube.JSON(ctx, q.http, "GET", q.base+"/apis/storage.k8s.io/v1/storageclasses/"+d.ClassName, "", nil, &sc) != nil:
		d.ExpandReason = "Cannot verify storage class expansion support."
	case sc.AllowVolumeExpansion == nil || !*sc.AllowVolumeExpansion:
		d.ExpandReason = "The storage class disables expansion."
	}
	return nil
}

// Copying a source does not authorize editing it. Scoped callers only have
// namespace consumer evidence. Check CSI attachments as well when cluster
// storage administration is enabled, without expanding the caller's scope.
func (d *diskReview) editRestriction(ctx context.Context, claim *v1.PersistentVolumeClaim, checkAttachments bool) string {
	if len(d.disk.OwnerReferences) > 0 {
		return "Manage this disk through the owning resource."
	}
	if externallyManaged(d.disk.ObjectMeta) || externallyManaged(claim.ObjectMeta) {
		return "The disk or claim is protected or managed externally. Change it through its source."
	}
	if claim.Status.Phase == v1.ClaimBound && !kube.Name(claim.Spec.VolumeName) {
		return "Cannot verify the backing volume of this bound claim."
	}
	if checkAttachments && claim.Spec.VolumeName != "" {
		api, err := openStorage(d.q.base, d.q.http)
		if err != nil {
			return "Cannot open the storage API to check volume attachments."
		}
		attachments, err := api.storageAttachments(ctx, claim.Spec.VolumeName)
		if err != nil {
			return "Cannot verify volume attachments. Check list access and try again."
		}
		if len(attachments.Items) != 0 {
			return "Wait for the storage driver to detach the volume."
		}
	}
	return ""
}

func (d *diskReview) templateRestriction(ctx context.Context) string {
	const incomplete = "Cannot verify workload templates and snapshots. Check namespace list access and try again."
	api, err := openStorage(d.q.base, d.q.http)
	if err != nil {
		return incomplete
	}
	ref := storageReference{namespace: d.q.ns, claim: d.q.name}
	inUse := errors.New("A workload template or snapshot references this disk. Review its dependencies before deletion.")
	scan := consumerScan{stopOnUse: true, visit: ref.visitor(func(client.StorageConsumer) error { return inUse })}
	if err := api.scanTemplates(ctx, ref, &scan); err != nil {
		if errors.Is(err, inUse) {
			return inUse.Error()
		}
		return incomplete
	}
	return ""
}

// A completed clone is independent. Hold the source while CDI or a native PVC
// clone still needs it. Reject additional storage dependents of either object.
func (d *diskReview) dependents(ctx context.Context) (bool, error) {
	q := &d.q
	blocked := false
	err := corePages(ctx, q, "/apis/cdi.kubevirt.io/v1beta1/namespaces/"+q.ns+"/datavolumes", func(v *cdi.DataVolume) {
		if !storageIdentity(v, q.ns, "") || v.Name == q.name && (v.UID != d.disk.UID || v.ResourceVersion != d.ResourceVersion) {
			blocked = true
			return
		}
		if belongsTo(v.OwnerReferences, d.disk.UID) || belongsTo(v.OwnerReferences, types.UID(d.ClaimUid)) {
			blocked = true
		}
		if pendingVolumeSource(v, q.ns) == q.name {
			blocked = true
		}
	})
	if err != nil {
		return false, err
	}
	err = corePages(ctx, q, "/api/v1/namespaces/"+q.ns+"/persistentvolumeclaims", func(p *v1.PersistentVolumeClaim) {
		if !storageIdentity(p, q.ns, "") {
			blocked = true
			return
		}
		if p.Name == q.name || string(p.UID) == d.ClaimUid {
			if p.Name != q.name || string(p.UID) != d.ClaimUid || p.ResourceVersion != d.ClaimVersion {
				blocked = true
			}
			return
		}
		if belongsTo(p.OwnerReferences, d.disk.UID) || belongsTo(p.OwnerReferences, types.UID(d.ClaimUid)) {
			blocked = true
		}
		for _, source := range pendingClaimSources(p, q.ns) {
			if source == q.name {
				blocked = true
			}
		}
	})
	return blocked, err
}

func pendingVolumeSource(v *cdi.DataVolume, ns string) string {
	if s := v.Spec.Source; s != nil && s.PVC != nil && (s.PVC.Namespace == "" || s.PVC.Namespace == ns) && v.Status.Phase != cdi.Succeeded {
		return s.PVC.Name
	}
	return ""
}

func pendingClaimSources(p *v1.PersistentVolumeClaim, ns string) (sources [2]string) {
	if p.Status.Phase == v1.ClaimBound {
		return
	}
	if s := p.Spec.DataSource; s != nil && s.Kind == "PersistentVolumeClaim" {
		sources[0] = s.Name
	}
	if s := p.Spec.DataSourceRef; s != nil && s.Kind == "PersistentVolumeClaim" && (s.Namespace == nil || *s.Namespace == "" || *s.Namespace == ns) {
		sources[1] = s.Name
	}
	return
}
