package app

import (
	"context"
	"net/http"
	"slices"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	clone "kubevirt.io/api/clone/v1beta1"
	virt "kubevirt.io/api/core/v1"
	snapshot "kubevirt.io/api/snapshot/v1beta1"
	snapshotclient "kubevirt.io/client-go/kubevirt/typed/snapshot/v1beta1"
)

const managedRollbackReason = "The VM is protected or managed externally. Review its ownership before rolling back."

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
		return recoveryError(err, "The current VM and instance could not be reviewed.")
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
		return recoveryError(err, "The selected snapshot could not be read.")
	}
	if !recoveryIdentity(snap.ObjectMeta, q.ns, name) || !snapshotBelongsTo(snap, q.name, q.uid) || snap.DeletionTimestamp != nil {
		return kube.E(409, "Snapshot identity changed. Refresh the VM.")
	}
	v := client.SnapshotReview{VmVersion: q.vm.ResourceVersion, SnapshotUID: string(snap.UID), SnapshotVersion: snap.ResourceVersion, Policy: "Delete", Restores: []string{}, CurrentDisks: []string{}, RollbackReason: a.report.EditReason}
	if snap.Spec.DeletionPolicy != nil {
		v.Policy = string(*snap.Spec.DeletionPolicy)
	}
	if len(snap.OwnerReferences) > 0 || snap.Status == nil || snap.Status.SourceUID == nil || string(*snap.Status.SourceUID) != q.uid || (snap.Status.Phase != snapshot.Succeeded && snap.Status.Phase != snapshot.Failed) {
		v.DeleteReason = "Only finished, independently owned snapshots with a verified source can be removed."
	}
	if err = recoveryEach(ctx, func(opts meta.ListOptions) ([]snapshot.VirtualMachineRestore, string, error) {
		page, err := restores.List(ctx, opts)
		if err != nil {
			return nil, "", err
		}
		return page.Items, page.Continue, nil
	}, func(item snapshot.VirtualMachineRestore) error {
		same := item.Spec.VirtualMachineSnapshotName == name
		target := item.Spec.Target.Name == q.name
		if !same && !target {
			return nil
		}
		done := item.Status != nil && item.Status.Complete != nil && *item.Status.Complete
		state := "Pending"
		if item.Status != nil {
			switch recoveryRestoreState(&item) {
			case "complete":
				state = "Complete"
			case "failed":
				state = "Failed"
			case "deleting":
				state = "Deleting"
			}
		}
		if !done {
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
		return nil
	}); err != nil {
		return recoveryError(err, "The restore inventory could not be verified. Check access and refresh.")
	}
	if err = recoveryEach(ctx, func(opts meta.ListOptions) ([]clone.VirtualMachineClone, string, error) {
		page, err := cc.VirtualMachineClones(q.ns).List(ctx, opts)
		if err != nil {
			return nil, "", err
		}
		return page.Items, page.Continue, nil
	}, func(cl clone.VirtualMachineClone) error {
		src := cl.Spec.Source
		if src != nil && src.Kind == "VirtualMachineSnapshot" && src.Name == name && cl.Status.Phase != clone.Succeeded {
			v.DeleteReason = "A clone still depends on this snapshot. Resolve the copy first."
		}
		return nil
	}); err != nil {
		return recoveryError(err, "The clone inventory could not be verified. Check access and refresh.")
	}
	if externallyManaged(snap.ObjectMeta) {
		v.DeleteReason = "The snapshot is protected or managed externally. Review its ownership before removing it."
	}
	if v.RollbackReason == "" {
		v.RollbackReason = rollbackCoverage(q, snap, &v)
		if v.RollbackReason == "" && len(v.CurrentDisks) > 0 {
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
		if v.RollbackReason == "" {
			v.RollbackReason = verifySnapshotClaims(ctx, q, sc, snap, v.CurrentDisks)
		}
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
		// CSI and claim reads can take seconds. Recheck both names afterward
		// because the restore controller resolves its references by name.
		if reason := verifySnapshotClaims(ctx, q, sc, snap, v.CurrentDisks); reason != "" {
			return kube.E(409, reason)
		}
		if err = a.read(ctx); err != nil {
			return recoveryError(err, "The current VM and instance could not be rechecked.")
		}
		if externallyManaged(q.vm.ObjectMeta) {
			return kube.E(409, managedRollbackReason)
		}
		if a.report.EditReason != "" || q.vm.ResourceVersion != v.VmVersion {
			return kube.E(409, "The VM changed during review. Refresh before restoring.")
		}
		latest, e := snaps.Get(ctx, name, meta.GetOptions{})
		if e != nil {
			return recoveryError(e, "The selected snapshot could not be rechecked.")
		}
		if !recoveryIdentity(latest.ObjectMeta, q.ns, name) || latest.UID != snap.UID || latest.ResourceVersion != snap.ResourceVersion || !restorable(latest, q.name, q.uid) {
			return kube.E(409, "The snapshot changed during review. Refresh before restoring.")
		}
		readiness, volumes := snapshot.VirtualMachineRestoreFailImmediate, snapshot.VolumeRestorePolicyRandomizeNames
		_, err = restores.Create(ctx, &snapshot.VirtualMachineRestore{ObjectMeta: meta.ObjectMeta{GenerateName: "desk-restore-", Namespace: q.ns, Annotations: map[string]string{sourceVMUID: q.uid, recoverySnapshotUIDAnnotation: v.SnapshotUID}}, Spec: snapshot.VirtualMachineRestoreSpec{Target: recoveryRef("kubevirt.io", "VirtualMachine", q.name), VirtualMachineSnapshotName: name, TargetReadinessPolicy: &readiness, VolumeRestorePolicy: &volumes}}, meta.CreateOptions{})
	}
	if err != nil {
		return recoveryError(err, "KubeVirt did not confirm the snapshot change. Refresh its status before retrying.")
	}
	w.WriteHeader(http.StatusAccepted)
	return nil
}

func rollbackCoverage(q *runtimeReview, snap *snapshot.VirtualMachineSnapshot, v *client.SnapshotReview) string {
	if externallyManaged(q.vm.ObjectMeta) {
		return managedRollbackReason
	}
	if !restorable(snap, q.name, q.uid) {
		return "Wait for a ready snapshot of this VM."
	}
	volumes := snap.Status.SnapshotVolumes
	if volumes != nil && len(volumes.ExcludedVolumes) > 0 && snap.Status.VirtualMachineSnapshotContentName == nil {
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
func verifySnapshotClaims(ctx context.Context, q *runtimeReview, sc snapshotclient.SnapshotV1beta1Interface, snap *snapshot.VirtualMachineSnapshot, currentDisks []string) string {
	reported := snap.Status.SnapshotVolumes
	if reported == nil {
		return "KubeVirt has not reported disk coverage. Review a separate copy instead."
	}
	if len(currentDisks) == 0 && len(reported.IncludedVolumes) == 0 && snap.Status.VirtualMachineSnapshotContentName == nil {
		return ""
	}

	ctx, cancel := context.WithTimeout(ctx, recoveryDiskBudget)
	defer cancel()
	inspection := inspectRecoveryDisks(ctx, q.base, q.http, sc, q.ns, snap)
	if inspection.report.Coverage != "complete" || inspection.report.CopyBlockReason != "" {
		return "Every captured disk must have a verified, ready CSI snapshot. Inspect snapshot disks before rolling back."
	}
	if len(currentDisks) == 0 {
		return ""
	}
	core, err := kube.NewClients(q.base, q.http).CoreV1()
	if err != nil {
		return "Cannot read current claim identities. Review a separate copy instead."
	}
	const blocked = "Cannot match every current disk to its captured claim identity. Review a separate copy instead."
	for _, vol := range q.vm.Spec.Template.Spec.Volumes {
		var name string
		if vol.DataVolume != nil {
			name = vol.DataVolume.Name
		} else if vol.PersistentVolumeClaim != nil {
			name = vol.PersistentVolumeClaim.ClaimName
		} else {
			continue
		}
		backup, ok := inspection.backups[vol.Name]
		if !ok || backup.PersistentVolumeClaim.Name != name {
			return blocked
		}
		current, err := core.PersistentVolumeClaims(q.ns).Get(ctx, name, meta.GetOptions{})
		if err != nil || !recoveryIdentity(current.ObjectMeta, q.ns, name) || current.UID != backup.PersistentVolumeClaim.UID || current.DeletionTimestamp != nil {
			return blocked
		}
	}
	return ""
}
