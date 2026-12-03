package app

import (
	"net/http"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	clone "kubevirt.io/api/clone/v1beta1"
	virt "kubevirt.io/api/core/v1"
	snapshot "kubevirt.io/api/snapshot/v1beta1"
)

// Review uses the same reads on submission. Kubernetes can condition deletion
// on the exact snapshot. Restore references resolve by name in the controller.
func (s *Server) snapshotReview(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	ctx := r.Context()
	name := r.PathValue("snapshot")
	a := adminReview{}
	q := &a.q
	q.base, q.http, q.ns, q.name, q.uid = s.Cluster.Base, c, r.PathValue("ns"), r.PathValue("name"), r.Header.Get("X-ClusterDesk-VM-UID")
	if !kube.Name(name) || q.uid == "" {
		return kube.E(400, "Select the VM and a named snapshot.")
	}
	core, err := kube.Core(q.base, c)
	if err != nil {
		return err
	}
	q.core = core
	if err = a.read(ctx); err != nil {
		return err
	}
	sc, err := kube.Snapshots(q.base, c)
	if err != nil {
		return err
	}
	cc, err := kube.Clones(q.base, c)
	if err != nil {
		return err
	}
	snaps, restores := sc.VirtualMachineSnapshots(q.ns), sc.VirtualMachineRestores(q.ns)
	snap, err := snaps.Get(ctx, name, meta.GetOptions{})
	if err != nil {
		return kube.SDKError(err)
	}
	if !snapshotBelongsTo(snap, q.name, q.uid) || snap.UID == "" || snap.ResourceVersion == "" || snap.DeletionTimestamp != nil {
		return kube.E(409, "Snapshot identity changed. Refresh the VM.")
	}
	v := client.SnapshotReview{VmVersion: q.vm.ResourceVersion, SnapshotUID: string(snap.UID), SnapshotVersion: snap.ResourceVersion, Policy: "Delete", Restores: []string{}, CurrentDisks: []string{}, RollbackReason: a.report.EditReason}
	if snap.Spec.DeletionPolicy != nil {
		v.Policy = string(*snap.Spec.DeletionPolicy)
	}
	if len(snap.OwnerReferences) > 0 || snap.Status == nil || snap.Status.SourceUID == nil || string(*snap.Status.SourceUID) != q.uid || (snap.Status.Phase != snapshot.Succeeded && snap.Status.Phase != snapshot.Failed) {
		v.DeleteReason = "Only finished, independently owned snapshots with a verified source can be removed."
	}
	if err = runtimePages(func(o meta.ListOptions) (string, error) {
		page, e := restores.List(ctx, o)
		if e != nil {
			return "", e
		}
		if page.Items == nil {
			return "", kube.E(502, "Incomplete restore inventory")
		}
		for i := range page.Items {
			item := &page.Items[i]
			same := item.Spec.VirtualMachineSnapshotName == name
			target := item.Spec.Target.Name == q.name
			if !same && !target {
				continue
			}
			done := item.Status != nil && item.Status.Complete != nil && *item.Status.Complete
			state := "Pending"
			if item.Status != nil {
				for _, cond := range item.Status.Conditions {
					if cond.Status == "True" {
						state = strings.TrimSpace(cond.Reason + " " + cond.Message)
					}
				}
			}
			if done {
				state = "Complete"
			} else {
				if same {
					v.DeleteReason = "A restore still references this snapshot. Wait for completion."
				}
				if target {
					v.RollbackReason = "Another restore targets this VM. Resolve it first."
				}
			}
			if same {
				v.Restores = append(v.Restores, item.Name+" → "+item.Spec.Target.Name+" · "+state)
			}
		}
		return page.Continue, nil
	}); err != nil {
		return err
	}
	if err = runtimePages(func(o meta.ListOptions) (string, error) {
		page, e := cc.VirtualMachineClones(q.ns).List(ctx, o)
		if e != nil {
			return "", e
		}
		if page.Items == nil {
			return "", kube.E(502, "Incomplete clone inventory")
		}
		for i := range page.Items {
			cl := &page.Items[i]
			src := cl.Spec.Source
			if src != nil && src.Kind == "VirtualMachineSnapshot" && src.Name == name && cl.Status.Phase != clone.Succeeded {
				v.DeleteReason = "A clone still depends on this snapshot. Resolve the copy first."
			}
		}
		return page.Continue, nil
	}); err != nil {
		return err
	}
	if v.RollbackReason == "" {
		v.RollbackReason = rollbackCoverage(q, snap, &v)
		if v.RollbackReason == "" && len(v.CurrentDisks) > 0 {
			v.RollbackReason = verifySnapshotClaims(r, q, snap)
			used, e := q.diskConsumersExcept(ctx, q.uid)
			if e != nil {
				v.RollbackReason = "Cannot verify disk consumers. Restore to a new VM instead."
			} else {
				for _, disk := range v.CurrentDisks {
					if used[disk] {
						v.RollbackReason = "A disk is shared with another workload. Restore to a new VM instead."
					}
				}
			}
		}
	}
	if r.Method == "GET" {
		output(w, 200, v)
		return nil
	}
	var req client.SnapshotDecision
	if err = decode(w, r, &req); err != nil {
		return err
	}
	confirm := q.name
	if r.Method == "DELETE" {
		confirm = name
	}
	if !req.Acknowledge || req.ConfirmName != confirm || req.VmVersion != v.VmVersion || req.SnapshotUID != v.SnapshotUID || req.SnapshotVersion != v.SnapshotVersion {
		return kube.E(409, "Confirm the exact name and review the current VM and snapshot revisions.")
	}
	if r.Method == "DELETE" {
		if v.DeleteReason != "" {
			return kube.E(409, v.DeleteReason)
		}
		err = snaps.Delete(ctx, name, meta.DeleteOptions{Preconditions: &meta.Preconditions{UID: &snap.UID, ResourceVersion: &snap.ResourceVersion}})
	} else {
		if v.RollbackReason != "" {
			return kube.E(409, v.RollbackReason)
		}
		if err = a.read(ctx); err != nil {
			return err
		}
		if a.report.EditReason != "" || q.vm.ResourceVersion != v.VmVersion {
			return kube.E(409, "The VM changed during review. Refresh before restoring.")
		}
		latest, e := snaps.Get(ctx, name, meta.GetOptions{})
		if e != nil {
			return kube.SDKError(e)
		}
		if latest.UID != snap.UID || latest.ResourceVersion != snap.ResourceVersion || !restorable(latest, q.name, q.uid) {
			return kube.E(409, "The snapshot changed during review. Refresh before restoring.")
		}
		readiness, volumes := snapshot.VirtualMachineRestoreFailImmediate, snapshot.VolumeRestorePolicyRandomizeNames
		_, err = restores.Create(ctx, &snapshot.VirtualMachineRestore{ObjectMeta: meta.ObjectMeta{GenerateName: "desk-restore-", Namespace: q.ns, Annotations: map[string]string{sourceVMUID: q.uid, "clusterdesk.local/source-snapshot-uid": v.SnapshotUID}}, Spec: snapshot.VirtualMachineRestoreSpec{Target: recoveryRef("kubevirt.io", "VirtualMachine", q.name), VirtualMachineSnapshotName: name, TargetReadinessPolicy: &readiness, VolumeRestorePolicy: &volumes}}, meta.CreateOptions{})
	}
	if err != nil {
		return kube.SDKError(err)
	}
	w.WriteHeader(http.StatusAccepted)
	return nil
}

func rollbackCoverage(q *runtimeReview, snap *snapshot.VirtualMachineSnapshot, v *client.SnapshotReview) string {
	if !restorable(snap, q.name, q.uid) {
		return "Wait for a ready snapshot of this VM."
	}
	volumes := snap.Status.SnapshotVolumes
	if volumes != nil && len(volumes.ExcludedVolumes) > 0 {
		return "The snapshot excludes volumes. Review a separate copy instead."
	}
	if q.vm.Spec.Template == nil {
		return "Missing guest template."
	}
	strategy, err := q.vm.RunStrategy()
	if err != nil || (strategy != virt.RunStrategyHalted && strategy != virt.RunStrategyManual) {
		return "Set the stopped VM to Halted or Manual before rollback."
	}
	for _, vol := range q.vm.Spec.Template.Spec.Volumes {
		var claim string
		switch {
		case vol.PersistentVolumeClaim != nil:
			claim = vol.PersistentVolumeClaim.ClaimName
		case vol.DataVolume != nil:
			claim = vol.DataVolume.Name
		case vol.MemoryDump != nil || vol.Ephemeral != nil:
			return "Review special volumes in a separate copy."
		default:
			continue
		}
		v.CurrentDisks = append(v.CurrentDisks, claim)
		if claim == "" || volumes == nil || !slices.Contains(volumes.IncludedVolumes, vol.Name) {
			return "Snapshot coverage is incomplete for the current disks. Restore to a new VM instead."
		}
	}
	for _, t := range q.vm.Spec.DataVolumeTemplates {
		if !slices.Contains(v.CurrentDisks, t.Name) {
			return "A detached disk template may be lost. Restore to a new VM instead."
		}
	}
	return ""
}

// Volume aliases can be reused. Verify the actual claim captured behind
// each alias, including its UID, before replacing the guest configuration.
func verifySnapshotClaims(r *http.Request, q *runtimeReview, snap *snapshot.VirtualMachineSnapshot) string {
	const blocked = "Cannot match every current disk to its captured claim identity. Check snapshot content permissions or restore to a new VM."
	ref := snap.Status.VirtualMachineSnapshotContentName
	if ref == nil || !kube.Name(*ref) {
		return blocked
	}
	var content struct {
		Spec struct {
			VirtualMachineSnapshotName string
			VolumeBackups              []struct {
				VolumeName            string
				PersistentVolumeClaim struct{ Metadata meta.ObjectMeta }
			}
		}
	}
	if kube.JSON(r.Context(), q.http, "GET", q.base+"/apis/snapshot.kubevirt.io/v1beta1/namespaces/"+q.ns+"/virtualmachinesnapshotcontents/"+*ref, "", nil, &content) != nil || content.Spec.VirtualMachineSnapshotName != snap.Name {
		return blocked
	}
	captured := map[string]meta.ObjectMeta{}
	for _, backup := range content.Spec.VolumeBackups {
		if _, duplicate := captured[backup.VolumeName]; duplicate {
			return blocked
		}
		captured[backup.VolumeName] = backup.PersistentVolumeClaim.Metadata
	}
	for _, vol := range q.vm.Spec.Template.Spec.Volumes {
		var name string
		if vol.DataVolume != nil {
			name = vol.DataVolume.Name
		} else if vol.PersistentVolumeClaim != nil {
			name = vol.PersistentVolumeClaim.ClaimName
		} else {
			continue
		}
		old := captured[vol.Name]
		if !kube.Name(name) || old.Name != name || old.UID == "" {
			return blocked
		}
		var current struct{ Metadata meta.ObjectMeta }
		if kube.JSON(r.Context(), q.http, "GET", q.base+"/api/v1/namespaces/"+q.ns+"/persistentvolumeclaims/"+name, "", nil, &current) != nil || current.Metadata.UID != old.UID || current.Metadata.DeletionTimestamp != nil {
			return blocked
		}
	}
	return ""
}
