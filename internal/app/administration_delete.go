package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"slices"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	v1 "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	cdi "kubevirt.io/containerized-data-importer-api/pkg/apis/core/v1beta1"
)

// Bind storage review to identities and owners, without sending entire disk
// objects, credentials or changing progress counters to the browser.
type reviewedObject struct {
	UID    types.UID
	Owners []meta.OwnerReference
	Ready  bool
}
type reviewedDisk struct{ Volume, Claim reviewedObject }

func belongsTo(owners []meta.OwnerReference, uid types.UID) bool {
	return uid != "" && slices.ContainsFunc(owners, func(o meta.OwnerReference) bool { return o.UID == uid })
}

func exclusiveOwner(owners []meta.OwnerReference, apiVersion, kind, name string, uid types.UID) bool {
	if len(owners) != 1 {
		return false
	}
	o := owners[0]
	return uid != "" && o.UID == uid && o.APIVersion == apiVersion && o.Name == name && o.Kind == kind && o.Controller != nil && *o.Controller
}

func (a *adminReview) storage(ctx context.Context) error {
	q, v := &a.q, &a.report
	vm := q.vm
	templates, referenced := map[string]bool{}, map[string]bool{}
	for _, d := range vm.Spec.DataVolumeTemplates {
		templates[d.Name] = true
	}
	for _, volume := range vm.Spec.Template.Spec.Volumes {
		switch {
		case volume.DataVolume != nil:
			referenced[volume.DataVolume.Name] = true
		case volume.PersistentVolumeClaim != nil:
			referenced[volume.PersistentVolumeClaim.ClaimName] = true
		case volume.MemoryDump != nil:
			referenced[volume.MemoryDump.ClaimName] = true
		case volume.Ephemeral != nil && volume.Ephemeral.PersistentVolumeClaim != nil:
			referenced[volume.Ephemeral.PersistentVolumeClaim.ClaimName] = true
		}
	}
	names := maps.Clone(referenced)
	maps.Copy(names, templates)
	// Include detached VM dependents too. Listing only template references could
	// hide a disk that Kubernetes would garbage collect.
	pending := map[string]bool{}
	volumes := map[string]reviewedObject{}
	claims := map[string]reviewedObject{}
	importer, err := kube.CDI(q.base, q.http)
	if err != nil {
		return err
	}
	err = runtimePages(ctx, func(opts meta.ListOptions) (string, error) {
		list, err := importer.DataVolumes(q.ns).List(ctx, opts)
		if err != nil {
			return "", err
		}
		if list.Items == nil || int64(len(list.Items)) > opts.Limit {
			return "", kube.E(502, "Incomplete DataVolume inventory")
		}
		for i := range list.Items {
			d := &list.Items[i]
			if name := pendingVolumeSource(d, q.ns); name != "" {
				pending[name] = true
			}
			volumes[d.Name] = reviewedObject{UID: d.UID, Owners: d.OwnerReferences, Ready: d.DeletionTimestamp == nil && d.Status.Phase == cdi.Succeeded && d.Status.ClaimName == d.Name}
			if belongsTo(d.OwnerReferences, vm.UID) {
				names[d.Name] = true
			}
		}
		return list.Continue, nil
	})
	if err != nil {
		return err
	}
	err = corePages(ctx, q, "/api/v1/namespaces/"+q.ns+"/persistentvolumeclaims", func(p *v1.PersistentVolumeClaim) {
		for _, name := range pendingClaimSources(p, q.ns) {
			if name != "" {
				pending[name] = true
			}
		}
		claims[p.Name] = reviewedObject{UID: p.UID, Owners: p.OwnerReferences, Ready: p.DeletionTimestamp == nil && p.Status.Phase == v1.ClaimBound && p.Spec.VolumeName != ""}
		if belongsTo(p.OwnerReferences, vm.UID) {
			names[p.Name] = true
		}
	})
	if err != nil {
		return err
	}

	review := map[string]reviewedDisk{}
	owned := map[types.UID]string{}
	for _, name := range slices.Sorted(maps.Keys(names)) {
		d, p := volumes[name], claims[name]
		disk := reviewedDisk{Volume: d, Claim: p}
		review[name] = disk
		if !belongsTo(disk.Volume.Owners, vm.UID) && !belongsTo(disk.Claim.Owners, vm.UID) {
			v.RetainedDisks = append(v.RetainedDisks, name)
			continue
		}
		v.OwnedDisks = append(v.OwnedDisks, name)
		if pending[name] {
			v.CascadeReason = "A copy still depends on an owned disk. Wait for it to finish or keep the disks."
			continue
		}
		if !templates[name] || !referenced[name] || d.UID == "" || p.UID == "" || !d.Ready || !p.Ready ||
			!exclusiveOwner(d.Owners, "kubevirt.io/v1", "VirtualMachine", vm.Name, vm.UID) ||
			!exclusiveOwner(p.Owners, "cdi.kubevirt.io/v1beta1", "DataVolume", name, d.UID) {
			v.CascadeReason = "Only attached, ready template disks with exclusive VM and DataVolume ownership can be deleted."
			continue
		}
		owned[d.UID] = name
		owned[p.UID] = name
	}
	if len(v.OwnedDisks) == 0 {
		v.CascadeReason = "This VM owns no persistent disks."
	}
	if v.CascadeReason == "" {
		// A second dependent under a reviewed disk would also be collected.
		for _, d := range volumes {
			for _, o := range d.Owners {
				if owned[o.UID] != "" {
					v.CascadeReason = "A reviewed disk has additional dependents."
				}
			}
		}
		for name, p := range claims {
			for _, o := range p.Owners {
				if parent := owned[o.UID]; parent != "" && parent != name {
					v.CascadeReason = "A reviewed disk has additional dependents."
				}
			}
		}
	}
	if v.CascadeReason == "" {
		used, err := q.diskConsumersExcept(ctx, q.uid)
		if err != nil {
			v.CascadeReason = "Cannot verify that the owned disks are unused. Keep the disks."
		}
		for _, name := range v.OwnedDisks {
			if used[name] {
				v.CascadeReason = "Another VM, instance or pod references an owned disk. Keep the disks."
			}
		}
	}
	encoded, err := json.Marshal(review)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(encoded)
	v.DeleteReview = hex.EncodeToString(digest[:])
	return nil
}

func (a *adminReview) remove(ctx context.Context, change client.VMDeleteRequest) error {
	q := &a.q
	if change.ConfirmName != q.name || change.ResourceVersion == "" || change.DeleteReview == "" || change.OwnedDisks == nil || change.RetainedDisks == nil {
		return kube.E(400, "Confirm the exact name and include the reviewed revision and disk lists.")
	}
	if err := a.read(ctx); err != nil {
		return err
	}
	if a.report.DeleteReason != "" {
		return kube.E(409, a.report.DeleteReason)
	}
	if err := a.storage(ctx); err != nil {
		return err
	}
	v := a.report
	if change.ResourceVersion != v.ResourceVersion || change.DeleteReview != v.DeleteReview || !slices.Equal(change.OwnedDisks, v.OwnedDisks) || !slices.Equal(change.RetainedDisks, v.RetainedDisks) {
		return kube.E(409, "The VM or its disk ownership changed. Review deletion again.")
	}
	policy := meta.DeletePropagationOrphan
	if change.DeleteOwnedDisks != nil && *change.DeleteOwnedDisks {
		if v.CascadeReason != "" {
			return kube.E(409, v.CascadeReason)
		}
		policy = meta.DeletePropagationForeground
	}
	// Storage scans may take several API calls. Check that no instance appeared,
	// and bind the actual delete to this exact VM and reviewed resourceVersion.
	if err := a.read(ctx); err != nil {
		return err
	}
	if a.report.DeleteReason != "" || a.report.ResourceVersion != v.ResourceVersion {
		return kube.E(409, "The VM changed during disk review. Refresh and try again.")
	}
	uid := types.UID(q.uid)
	opts := meta.DeleteOptions{PropagationPolicy: &policy, Preconditions: &meta.Preconditions{UID: &uid, ResourceVersion: &v.ResourceVersion}}
	return kube.SDKError(q.core.VirtualMachines(q.ns).Delete(ctx, q.name, opts))
}
