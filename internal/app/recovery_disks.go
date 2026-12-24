package app

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	csi "github.com/kubernetes-csi/external-snapshotter/client/v8/clientset/versioned/typed/volumesnapshot/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	virt "kubevirt.io/api/core/v1"
	snapshot "kubevirt.io/api/snapshot/v1beta1"
	snapshotclient "kubevirt.io/client-go/kubevirt/typed/snapshot/v1beta1"
)

const (
	recoveryDiskBudget            = 7 * time.Second
	recoveryDiskLimit             = 32
	recoveryRestorePage           = 50
	recoveryRestoreMaxPages       = 4
	recoveryRestoreLimit          = 32
	recoverySnapshotUIDAnnotation = "clusterdesk.local/source-snapshot-uid"
)

func (s *Server) recoveryDisks(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	ns, vm, name := r.PathValue("ns"), r.PathValue("name"), r.PathValue("snapshot")
	uid, snapshotUID := r.Header.Get("X-ClusterDesk-VM-UID"), r.URL.Query().Get("snapshotUID")
	if !kube.Label(ns) || !kube.Name(vm) || !storageValidName(name) || uid == "" || snapshotUID == "" {
		return kube.E(400, "Select a VM and snapshot with known identities.")
	}

	ctx, cancel := context.WithTimeout(r.Context(), recoveryDiskBudget)
	defer cancel()
	core, err := kube.Core(s.Cluster.Base, c)
	if err != nil {
		return recoveryError(err, "The VM could not be read.")
	}
	current, err := core.VirtualMachines(ns).Get(ctx, vm, meta.GetOptions{})
	if err != nil {
		return recoveryError(err, "The VM could not be read. Check its name and namespace access.")
	}
	if !recoveryIdentity(current.ObjectMeta, ns, vm) || string(current.UID) != uid || current.DeletionTimestamp != nil {
		return kube.E(409, "The selected VM changed. Refresh inventory.")
	}

	sc, err := kube.Snapshots(s.Cluster.Base, c)
	if err != nil {
		return recoveryError(err, "The KubeVirt snapshot could not be read.")
	}
	snap, err := sc.VirtualMachineSnapshots(ns).Get(ctx, name, meta.GetOptions{})
	if err != nil {
		return recoveryError(err, "The KubeVirt snapshot or its API could not be read. Check namespace access and refresh.")
	}
	if !recoveryIdentity(snap.ObjectMeta, ns, name) || string(snap.UID) != snapshotUID || snap.DeletionTimestamp != nil ||
		snap.Status == nil || snap.Status.SourceUID == nil || *snap.Status.SourceUID != current.UID || !snapshotBelongsTo(snap, vm, uid) {
		return kube.E(409, "KubeVirt has not verified this snapshot for the selected VM. Refresh to check its identity.")
	}

	inspection := inspectRecoveryDisks(ctx, s.Cluster.Base, c, sc, ns, snap)
	if err := r.Context().Err(); err != nil {
		return err
	}
	inspection.addRestores(ctx, sc.VirtualMachineRestores(ns), ns, snap)
	if err := r.Context().Err(); err != nil {
		return err
	}
	inspection.report.ObservedAt = time.Now().UTC().Format(time.RFC3339)
	output(w, http.StatusOK, inspection.report)
	return nil
}

type recoveryDiskInspection struct {
	report  client.VMRecoveryDisks
	backups map[string]snapshot.VolumeBackup
}

func inspectRecoveryDisks(ctx context.Context, base string, c *http.Client, sc snapshotclient.SnapshotV1beta1Interface, ns string, snap *snapshot.VirtualMachineSnapshot) recoveryDiskInspection {
	result := recoveryDiskInspection{
		report:  client.VMRecoveryDisks{Snapshot: snap.Name, SnapshotUID: string(snap.UID), Coverage: "unknown", Volumes: []client.VMRecoveryDisk{}},
		backups: map[string]snapshot.VolumeBackup{},
	}
	volumes := map[string]client.VMRecoveryDisk{}
	truncated := false
	record := func(name, state, message string) {
		if _, ok := volumes[name]; !ok && len(volumes) >= recoveryDiskLimit {
			truncated = true
			return
		}
		if kube.Label(name) {
			volumes[name] = client.VMRecoveryDisk{Name: name, State: state, Message: message}
		} else {
			truncated = true
		}
	}
	if reported := snap.Status.SnapshotVolumes; reported != nil {
		for _, name := range reported.IncludedVolumes {
			record(name, "unknown", "KubeVirt recorded this volume. Its backing snapshot needs verification.")
		}
		for _, name := range reported.ExcludedVolumes {
			record(name, "omitted", "KubeVirt did not capture this volume. Check the source storage and any separate backup.")
		}
	}

	content, message, blocked := recoveryVMContent(ctx, sc, ns, snap)
	result.report.Message = message
	if blocked {
		result.report.CopyBlockReason = message
	}
	if content != nil {
		result.report.Content = content.Name
		captured := make(map[string]virt.VolumeSource, recoveryDiskLimit)
		template := content.Spec.Source.VirtualMachine.Spec.Template
		if template == nil {
			result.report.Message = "The captured guest template is unavailable. Coverage is incomplete."
		} else {
			if message == "" {
				result.report.Coverage = "complete"
			}
			for _, vol := range template.Spec.Volumes {
				current, exists := volumes[vol.Name]
				if recoveryConfigurationVolume(vol.VolumeSource) {
					record(vol.Name, "configuration", "Uses captured configuration or an external reference. Verify dependencies before starting the copy.")
				} else if !exists || current.State == "omitted" {
					record(vol.Name, "omitted", "Volume data was not captured. Check the source storage and any separate backup.")
				}
				if _, reviewed := volumes[vol.Name]; reviewed {
					captured[vol.Name] = vol.VolumeSource
				}
			}
		}
		var api csi.SnapshotV1Interface
		if typed, err := kube.CSISnapshots(base, c); err == nil {
			api = typed
		}
		seenBackups := make(map[string]bool, recoveryDiskLimit)
		for _, backup := range content.Spec.VolumeBackups {
			if _, ok := volumes[backup.VolumeName]; !ok {
				record(backup.VolumeName, "unknown", "The captured volume could not be verified.")
			}
			row, ok := volumes[backup.VolumeName]
			if !ok {
				continue
			}
			duplicate := seenBackups[row.Name]
			seenBackups[row.Name] = true
			reported := snap.Status.SnapshotVolumes
			omitted := reported != nil && slices.Contains(reported.ExcludedVolumes, row.Name)
			source := captured[row.Name]
			claim := recoveryCaptureClaimName(source)
			if duplicate || omitted || recoveryConfigurationVolume(source) ||
				claim != "" && claim != backup.PersistentVolumeClaim.Name || !recoveryCapturedClaim(backup, ns) {
				delete(result.backups, row.Name)
				row.State, row.Message = "unknown", "KubeVirt returned inconsistent captured volume references."
				result.report.CopyBlockReason = row.Message
			} else {
				result.backups[row.Name] = backup
				var mismatch bool
				row, mismatch = inspectRecoveryCSI(ctx, api, content, backup)
				if source.MemoryDump != nil {
					row.State, row.Message = "omitted", "KubeVirt saves the memory dump but skips it during VM restore."
				}
				if row.State == "pending" || row.State == "error" || row.State == "deleting" || mismatch {
					result.report.CopyBlockReason = "A captured disk is unavailable for restore. Check its CSI snapshot and refresh."
				}
			}
			volumes[row.Name] = row
		}
	}
	if truncated {
		result.report.Coverage, result.report.Message = "unknown", "The volume review limit was reached. Coverage could not be verified for every volume."
	}
	for _, row := range volumes {
		result.report.Volumes = append(result.report.Volumes, row)
		switch row.State {
		case "omitted":
			result.report.Coverage = "partial"
		case "ready", "configuration":
		default:
			if result.report.Coverage == "complete" {
				result.report.Coverage = "unknown"
			}
		}
	}
	sort.Slice(result.report.Volumes, func(i, j int) bool { return result.report.Volumes[i].Name < result.report.Volumes[j].Name })
	return result
}

func recoveryConfigurationVolume(v virt.VolumeSource) bool {
	return v.CloudInitNoCloud != nil || v.CloudInitConfigDrive != nil || v.ContainerDisk != nil ||
		v.ConfigMap != nil || v.Secret != nil || v.DownwardAPI != nil || v.ServiceAccount != nil ||
		v.Sysprep != nil || v.DownwardMetrics != nil
}

func recoveryCaptureClaimName(source virt.VolumeSource) string {
	switch {
	case source.PersistentVolumeClaim != nil:
		return source.PersistentVolumeClaim.ClaimName
	case source.DataVolume != nil:
		return source.DataVolume.Name
	case source.MemoryDump != nil:
		return source.MemoryDump.ClaimName
	default:
		return ""
	}
}

func recoveryVMContent(ctx context.Context, sc snapshotclient.SnapshotV1beta1Interface, ns string, snap *snapshot.VirtualMachineSnapshot) (*snapshot.VirtualMachineSnapshotContent, string, bool) {
	ref := snap.Status.VirtualMachineSnapshotContentName
	if ref == nil || !storageValidName(*ref) {
		return nil, "KubeVirt has not reported a valid snapshot content reference.", false
	}
	item, err := sc.VirtualMachineSnapshotContents(ns).Get(ctx, *ref, meta.GetOptions{})
	if err != nil {
		return nil, recoveryEvidenceIssue(err, "KubeVirt snapshot content"), false
	}
	const kind = "VirtualMachineSnapshot"
	source := item.Spec.Source.VirtualMachine
	owner := meta.GetControllerOf(item)
	// KubeVirt 1.9.1 derives the unowned content name from the snapshot UID.
	bound := *ref == "vmsnapshot-content-"+string(snap.UID)
	if owner != nil {
		bound = owner.Kind == kind && owner.APIVersion == snapshot.SchemeGroupVersion.String() && owner.Name == snap.Name && owner.UID == snap.UID
	}
	if !recoveryIdentity(item.ObjectMeta, ns, *ref) || !bound || item.DeletionTimestamp != nil ||
		item.Spec.VirtualMachineSnapshotName == nil || *item.Spec.VirtualMachineSnapshotName != snap.Name ||
		source == nil || source.Namespace != ns || source.Name != snap.Spec.Source.Name || source.UID != *snap.Status.SourceUID {
		return nil, "KubeVirt snapshot content does not match this VM and snapshot. Refresh and check the recovery point.", true
	}
	if item.Status != nil && item.Status.Error != nil {
		return item, "KubeVirt reported a snapshot content failure. Inspect the controller before restoring.", true
	}
	if item.Status == nil || item.Status.ReadyToUse == nil {
		return item, "KubeVirt has not reported snapshot content readiness. Refresh before restoring.", false
	}
	if !*item.Status.ReadyToUse {
		return item, "KubeVirt snapshot content is not ready. Wait for the controller before restoring.", true
	}
	return item, "", false
}

func recoveryCapturedClaim(backup snapshot.VolumeBackup, ns string) bool {
	pvc := backup.PersistentVolumeClaim
	return storageValidName(pvc.Name) && pvc.Namespace == ns && pvc.UID != "" &&
		backup.VolumeSnapshotName != nil && storageValidName(*backup.VolumeSnapshotName)
}

func recoveryEvidenceIssue(err error, resource string) string {
	switch recoveryCode(err) {
	case 401, 403:
		return "Access denied for " + resource + ". Check the caller's read permissions."
	case 404:
		return resource + " or its API is missing. Check the snapshot controller."
	default:
		return resource + " could not be verified. Refresh to retry."
	}
}

func inspectRecoveryCSI(ctx context.Context, api csi.SnapshotV1Interface, content *snapshot.VirtualMachineSnapshotContent, backup snapshot.VolumeBackup) (client.VMRecoveryDisk, bool) {
	name := *backup.VolumeSnapshotName
	row := client.VMRecoveryDisk{Name: backup.VolumeName, State: "unknown", SourceClaim: backup.PersistentVolumeClaim.Name, CsiSnapshot: name}
	if ctx.Err() != nil || api == nil {
		row.Message = "CSI snapshot verification was unavailable. Refresh to retry."
		return row, false
	}
	item, err := api.VolumeSnapshots(content.Namespace).Get(ctx, name, meta.GetOptions{})
	if err != nil {
		row.Message = recoveryEvidenceIssue(err, "CSI VolumeSnapshot")
		return row, false
	}
	owner := meta.GetControllerOf(item)
	if !recoveryIdentity(item.ObjectMeta, content.Namespace, name) || owner == nil ||
		owner.Kind != "VirtualMachineSnapshotContent" || owner.APIVersion != snapshot.SchemeGroupVersion.String() ||
		owner.Name != content.Name || owner.UID != content.UID || item.Spec.Source.PersistentVolumeClaimName == nil ||
		*item.Spec.Source.PersistentVolumeClaimName != row.SourceClaim {
		row.Message = "The CSI snapshot no longer matches the captured claim and content identity."
		return row, true
	}

	info, _ := recoverySnapshotDetails(ctx, api, item)
	row.CsiContent, row.Driver, row.RestoreSize = info.Content, info.Driver, info.RestoreSize
	// A denied binding read must never erase an observed non-ready state.
	row.Message = info.Message
	if info.Status != "ready" || info.Binding == "verified" {
		row.State = info.Status
		if row.State == "ready" {
			row.Message = ""
		}
	} else if info.Binding == "pending" {
		row.State = "pending"
	}
	return row, info.Binding == "mismatch"
}

func (d *recoveryDiskInspection) addRestores(ctx context.Context, api snapshotclient.VirtualMachineRestoreInterface, ns string, snap *snapshot.VirtualMachineSnapshot) {
	if len(d.backups) == 0 {
		return
	}
	shown := 0
	budget := pageBudget{size: recoveryRestorePage, pages: recoveryRestoreMaxPages, rows: recoveryRestorePage * recoveryRestoreMaxPages}
	err := walkPages(ctx, budget, func(opts meta.ListOptions) ([]snapshot.VirtualMachineRestore, string, error) {
		page, err := api.List(ctx, opts)
		if err != nil {
			return nil, "", err
		}
		return page.Items, page.Continue, nil
	}, func(items []snapshot.VirtualMachineRestore) error {
		if items == nil {
			return errBadPage
		}
		for _, item := range items {
			target := item.Spec.Target
			if item.Spec.VirtualMachineSnapshotName != snap.Name || !recoveryIdentity(item.ObjectMeta, ns, item.Name) ||
				target.APIGroup == nil || *target.APIGroup != virt.GroupVersion.Group || target.Kind != "VirtualMachine" ||
				!kube.Name(target.Name) || item.Status == nil {
				continue
			}
			from := item.Annotations[recoverySnapshotUIDAnnotation]
			if from != "" && from != string(snap.UID) {
				continue
			}
			state := recoveryRestoreState(&item)
			for _, claimed := range item.Status.Restores {
				backup, ok := d.backups[claimed.VolumeName]
				if !ok || claimed.VolumeSnapshotName != *backup.VolumeSnapshotName || !storageValidName(claimed.PersistentVolumeClaimName) {
					continue
				}
				// Native restores reference the snapshot by name. A volume snapshot
				// name derived from its UID binds controller evidence to this capture.
				if from == "" && claimed.VolumeSnapshotName != fmt.Sprintf("vmsnapshot-%s-volume-%s", snap.UID, claimed.VolumeName) {
					continue
				}
				for i := range d.report.Volumes {
					if d.report.Volumes[i].Name != claimed.VolumeName {
						continue
					}
					if shown >= recoveryRestoreLimit {
						return errReadBudget
					}
					row := &d.report.Volumes[i]
					row.Restores = append(row.Restores, client.VMRecoveryDiskRestore{
						Name: item.Name, Target: target.Name, Claim: claimed.PersistentVolumeClaimName, State: state,
					})
					shown++
					break
				}
			}
		}
		return nil
	})
	switch err {
	case nil:
	case errBadPage, errReadBudget:
		d.report.RestoreIssue = "Restore history is incomplete. Check the page limit and refresh."
	default:
		d.report.RestoreIssue = recoveryEvidenceIssue(err, "KubeVirt restore history")
	}
}

func recoveryRestoreState(item *snapshot.VirtualMachineRestore) string {
	switch {
	case item.DeletionTimestamp != nil:
		return "deleting"
	case item.Status.Complete != nil && *item.Status.Complete:
		return "complete"
	case slices.ContainsFunc(item.Status.Conditions, func(condition snapshot.Condition) bool {
		return condition.Type == snapshot.ConditionFailure && condition.Status == core.ConditionTrue
	}):
		return "failed"
	default:
		return "pending"
	}
}
