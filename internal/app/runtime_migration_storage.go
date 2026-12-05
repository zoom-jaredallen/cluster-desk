package app

import (
	"context"
	"slices"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	v1 "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
	nodeaffinity "k8s.io/component-helpers/scheduling/corev1/nodeaffinity"
	virt "kubevirt.io/api/core/v1"
)

type migrationVolume struct {
	name string
	pv   *v1.PersistentVolume
}

func (q *runtimeReview) migrationVolumes(ctx context.Context, api coreclient.CoreV1Interface) ([]migrationVolume, []client.MigrationCheck) {
	var volumes []migrationVolume
	var checks []client.MigrationCheck
	domain := q.instance.Spec.Domain
	if tpm := domain.Devices.TPM; tpm != nil && (tpm.Enabled == nil || *tpm.Enabled) && tpm.Persistent != nil && *tpm.Persistent {
		checks = append(checks, migrationCheck("Persistent TPM state", "unknown", "Check whether KubeVirt can move the backend storage claim for TPM state."))
	}
	if f := domain.Firmware; f != nil && f.Bootloader != nil && f.Bootloader.EFI != nil &&
		f.Bootloader.EFI.Persistent != nil && *f.Bootloader.EFI.Persistent {
		checks = append(checks, migrationCheck("Persistent EFI state", "unknown", "Check whether KubeVirt can move the backend storage claim for EFI variables."))
	}
	seen := map[string]bool{}
	claimStatus := map[string]*virt.PersistentVolumeClaimInfo{}
	for _, status := range q.instance.Status.VolumeStatus {
		if status.PersistentVolumeClaimInfo != nil {
			claimStatus[status.Name] = status.PersistentVolumeClaimInfo
		}
	}
	for _, v := range q.instance.Spec.Volumes {
		var claim string
		sharedClaimRequired := true
		switch {
		case v.PersistentVolumeClaim != nil:
			claim = v.PersistentVolumeClaim.ClaimName
		case v.DataVolume != nil:
			claim = v.DataVolume.Name
		case v.Ephemeral != nil && v.Ephemeral.PersistentVolumeClaim != nil:
			claim = v.Ephemeral.PersistentVolumeClaim.ClaimName
			sharedClaimRequired = false
			checks = append(checks, migrationCheck("Ephemeral backing claim", "review", "KubeVirt can copy the ephemeral disk overlay. Check that the destination can access its backing claim."))
		case v.MemoryDump != nil:
			checks = append(checks, migrationCheck("Volume "+v.Name, "unknown", "Check the memory dump claim and any active dump before moving."))
		case v.HostDisk != nil:
			if info := claimStatus[v.Name]; info != nil {
				claim = info.ClaimName
				if claim == "" {
					checks = append(checks, migrationCheck("Volume "+v.Name, "unknown", "KubeVirt reports a PVC-backed host disk without a claim name. Check the disk's binding."))
				}
			} else if v.HostDisk.Shared == nil || !*v.HostDisk.Shared {
				checks = append(checks, migrationCheck("Volume "+v.Name, "blocked", "This host disk requires shared storage for live migration. Use a supported storage migration or plan a stopped move."))
			} else {
				checks = append(checks, migrationCheck("Volume "+v.Name, "unknown", "The host disk is declared shared. Verify the same storage is mounted on the destination."))
			}
		}
		checkedShared, checked := seen[claim]
		if claim == "" || checked && (checkedShared || !sharedClaimRequired) {
			continue
		}
		if !checked && len(seen) >= 32 {
			checks = append(checks, migrationCheck("Storage coverage", "unknown", "Only the first 32 claim references could be checked."))
			break
		}
		seen[claim] = sharedClaimRequired
		name := "Claim " + claim
		if slices.ContainsFunc(q.instance.Status.MigratedVolumes, func(m virt.StorageMigratedVolumeInfo) bool {
			return m.VolumeName == v.Name && m.SourcePVCInfo != nil && m.DestinationPVCInfo != nil &&
				(m.SourcePVCInfo.ClaimName == claim || m.DestinationPVCInfo.ClaimName == claim)
		}) {
			checks = append(checks, migrationCheck(name, "unknown", "KubeVirt records a volume migration for this disk. Verify its source and destination claims before making another change."))
			continue
		}
		if !kube.Name(claim) {
			checks = append(checks, migrationCheck("Volume "+v.Name, "unknown", "The claim reference could not be verified."))
			continue
		}
		p, err := api.PersistentVolumeClaims(q.ns).Get(ctx, claim, meta.GetOptions{})
		if err != nil || p.Name != claim || p.Namespace != q.ns || p.UID == "" {
			checks = append(checks, migrationCheck(name, "unknown", "Claim unavailable. Check read access and the current volume binding."))
			continue
		}
		if p.DeletionTimestamp != nil || p.Status.Phase != v1.ClaimBound || !kube.Name(p.Spec.VolumeName) {
			checks = append(checks, migrationCheck(name, "blocked", "The claim is not bound to an available volume. Check the disk before retrying."))
			continue
		}
		if len(p.Spec.AccessModes) == 0 {
			checks = append(checks, migrationCheck(name, "unknown", "The claim's access modes are unavailable. Verify shared storage before moving."))
		} else if sharedClaimRequired && !slices.Contains(p.Spec.AccessModes, v1.ReadWriteMany) {
			checks = append(checks, migrationCheck(name, "blocked", "The claim lacks ReadWriteMany access for a shared-disk transfer. Use a supported storage migration or plan a stopped move."))
			continue
		}
		pv, err := api.PersistentVolumes().Get(ctx, p.Spec.VolumeName, meta.GetOptions{})
		if err != nil || pv.Name != p.Spec.VolumeName || pv.UID == "" {
			checks = append(checks, migrationCheck(name, "unknown", "Backing volume unavailable. Check PV read access, storage topology and CSI driver registration."))
			continue
		}
		ref := pv.Spec.ClaimRef
		if pv.DeletionTimestamp != nil || ref == nil || ref.UID != p.UID || ref.Name != p.Name || ref.Namespace != p.Namespace {
			checks = append(checks, migrationCheck(name, "blocked", "The claim's backing volume binding changed. Refresh and verify the disk before retrying."))
			continue
		}
		if pv.Spec.Local != nil || pv.Spec.HostPath != nil {
			checks = append(checks, migrationCheck(name, "blocked", "The backing volume is local to its storage host. Use shared storage or a supported disk migration."))
			continue
		}
		volumes = append(volumes, migrationVolume{name, pv})
	}
	if len(checks)+len(volumes) == 0 {
		checks = append(checks, migrationCheck("Persistent storage", "observed", "The instance volume list has no PVC or host-disk reference. KubeVirt reports whether any guest disks need copying."))
	}
	for _, vol := range volumes {
		checks = append(checks, migrationCheck(vol.name, "observed", "The claim is bound to the observed backing volume. Review destination topology and storage access."))
	}
	return volumes, checks
}

func (q *runtimeReview) migrationStorageOn(ctx context.Context, n *v1.Node, volumes []migrationVolume, readCSI bool) []client.MigrationCheck {
	var checks []client.MigrationCheck
	var csiDrivers map[string]bool
	csiRead := false
	for _, vol := range volumes {
		pv := vol.pv
		if a := pv.Spec.NodeAffinity; a != nil && a.Required != nil {
			fits, err := nodeaffinity.NewLazyErrorNodeSelector(a.Required).Match(n)
			if err != nil {
				checks = append(checks, migrationCheck(vol.name, "unknown", "The backing volume's node affinity could not be evaluated."))
				continue
			}
			if !fits {
				checks = append(checks, migrationCheck(vol.name, "blocked", "The backing volume's storage topology excludes this destination. Choose a node permitted by the volume."))
				continue
			}
		}
		if pv.Spec.CSI == nil || pv.Spec.CSI.Driver == "" {
			checks = append(checks, migrationCheck(vol.name, "unknown", "The volume does not report a CSI driver. Verify its storage is reachable from the destination."))
			continue
		}
		if readCSI && !csiRead {
			csiRead, csiDrivers = true, q.migrationCSIDrivers(ctx, n)
		}
		driver := pv.Spec.CSI.Driver
		switch {
		case csiDrivers == nil:
			checks = append(checks, migrationCheck(vol.name, "unknown", "CSI node data is unavailable. Verify the destination registers the storage driver."))
		case !csiDrivers[driver]:
			checks = append(checks, migrationCheck(vol.name, "blocked", "The destination does not register the volume's "+driver+" CSI driver. Choose a node that supports the volume."))
		default:
			checks = append(checks, migrationCheck(vol.name, "observed", "Storage topology allows this node and it advertises the volume's "+driver+" CSI driver."))
		}
	}
	return checks
}

func (q *runtimeReview) migrationCSIDrivers(ctx context.Context, n *v1.Node) map[string]bool {
	api, err := kube.Storage(q.base, q.http)
	if err != nil {
		return nil
	}
	node, err := api.CSINodes().Get(ctx, n.Name, meta.GetOptions{})
	if err != nil || node.Name != n.Name || node.UID == "" || node.DeletionTimestamp != nil ||
		!slices.ContainsFunc(node.OwnerReferences, func(ref meta.OwnerReference) bool {
			return ref.Kind == "Node" && ref.Name == n.Name && ref.UID == n.UID
		}) {
		return nil
	}
	drivers := map[string]bool{}
	for _, d := range node.Spec.Drivers {
		drivers[d.Name] = true
	}
	return drivers
}
