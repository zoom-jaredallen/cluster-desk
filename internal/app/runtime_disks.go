package app

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	v1 "k8s.io/api/core/v1"
	storage "k8s.io/api/storage/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	virt "kubevirt.io/api/core/v1"
	cdi "kubevirt.io/containerized-data-importer-api/pkg/apis/core/v1beta1"
)

func (q *runtimeReview) disks(ctx context.Context, in client.HotplugRequest) error {
	if q.instance.Spec.Domain.Devices.DisableHotplug || q.vm.Spec.Template.Spec.Domain.Devices.DisableHotplug {
		return kube.E(409, "Disk hotplug is disabled on this VM.")
	}
	choices, err := q.liveDisks(ctx, in)
	if err != nil {
		return err
	}
	var denied []string
	for _, op := range []struct{ action, sub string }{{"attach", "addvolume"}, {"detach", "removevolume"}} {
		if in.Action != "" && in.Action != op.action {
			continue
		}
		if !slices.ContainsFunc(choices, func(d client.LiveDisk) bool { return d.Action == op.action }) {
			continue
		}
		if err := q.allowed(ctx, op.sub); err != nil {
			if in.Action != "" {
				return err
			}
			denied = append(denied, runtimeReason(err))
			continue
		}
		for _, d := range choices {
			if d.Action != op.action {
				continue
			}
			if in.Action == d.Action && in.Disk == d.Name && in.DiskUID == d.UID && in.ClaimUID == d.ClaimUID {
				return nil
			}
			q.Disks = append(q.Disks, d)
		}
	}
	if in.Action != "" {
		return kube.E(409, "This disk or its claim changed, is in use or is ineligible. Refresh live operations.")
	}
	if len(denied) > 0 {
		return kube.E(403, strings.Join(denied, " "))
	}
	if len(q.Disks) == 0 {
		return kube.E(409, "No unused ready DataVolume or removable hotplug disk was found. Boot disks and VM-owned volumes stay attached.")
	}
	return nil
}

func (q *runtimeReview) liveDisks(ctx context.Context, in client.HotplugRequest) ([]client.LiveDisk, error) {
	importer, err := kube.CDI(q.base, q.http)
	if err != nil {
		return nil, err
	}
	hasDisk := func(spec *virt.VirtualMachineInstanceSpec) bool {
		return slices.ContainsFunc(spec.Domain.Devices.Disks, func(d virt.Disk) bool { return d.Disk != nil })
	}
	if !hasDisk(&q.vm.Spec.Template.Spec) || !hasDisk(&q.instance.Spec) {
		return nil, kube.E(409, "Live attachment requires an existing hard disk. Use stopped storage settings for the first disk.")
	}
	byName := map[string]*v1.PersistentVolumeClaim{}
	if err := corePages(ctx, q, "/api/v1/namespaces/"+q.ns+"/persistentvolumeclaims", func(p *v1.PersistentVolumeClaim) { byName[p.Name] = p }); err != nil {
		return nil, err
	}
	used, err := q.diskConsumers(ctx)
	if err != nil {
		return nil, err
	}
	var choices []client.LiveDisk
	err = runtimePages(ctx, func(opts meta.ListOptions) (string, error) {
		volumes, err := importer.DataVolumes(q.ns).List(ctx, opts)
		if err != nil {
			return "", err
		}
		if volumes.Items == nil || int64(len(volumes.Items)) > opts.Limit {
			return "", kube.E(502, "Incomplete DataVolume inventory")
		}
		for i := range volumes.Items {
			dv := &volumes.Items[i]
			p := byName[dv.Name]
			if !readyDataDisk(dv, p) {
				continue
			}
			d := client.LiveDisk{Name: dv.Name, UID: string(dv.UID), ClaimUID: string(p.UID)}
			template, instance := &q.vm.Spec.Template.Spec, &q.instance.Spec
			if !used[d.Name] && !referencesDisk(template, d.Name) && !referencesDisk(instance, d.Name) {
				if in.Action == "attach" && in.Disk == dv.Name {
					if err := q.checkPlacement(ctx, p); err != nil {
						return "", err
					}
				}
				d.Action = "attach"
			} else if removableDisk(template, d.Name) && removableDisk(instance, d.Name) {
				for _, v := range q.instance.Status.VolumeStatus {
					if v.Name == d.Name && v.Phase == virt.VolumeReady && v.HotplugVolume != nil && v.Target != "" {
						d.Action = "detach"
						d.Target = v.Target
					}
				}
			}
			if d.Action != "" && !slices.ContainsFunc(q.vm.Spec.DataVolumeTemplates, func(t virt.DataVolumeTemplateSpec) bool { return t.Name == d.Name }) {
				choices = append(choices, d)
			}
		}
		return volumes.Continue, nil
	})
	if err != nil {
		return nil, err
	}
	return choices, nil
}

// KubeVirt hotplug addresses disks by name. Recheck both identities after
// the consumer scan and permission review to narrow the replacement race.
// Name-filtered lists reuse the caller's inventory permissions.
func (q *runtimeReview) recheckHotplugDisk(ctx context.Context, in client.HotplugRequest) error {
	importer, err := kube.CDI(q.base, q.http)
	if err != nil {
		return err
	}
	opts := meta.ListOptions{FieldSelector: fields.OneTermEqualSelector("metadata.name", in.Disk).String(), Limit: 2}
	disks, err := importer.DataVolumes(q.ns).List(ctx, opts)
	if err != nil {
		return kube.SDKError(err)
	}
	stale := kube.E(409, "The disk or claim changed during review. Refresh live operations and review again.")
	if disks.Continue != "" || len(disks.Items) != 1 ||
		!storageIdentity(&disks.Items[0], q.ns, in.Disk) || string(disks.Items[0].UID) != in.DiskUID {
		return stale
	}
	core, err := kube.NewClients(q.base, q.http).CoreV1()
	if err != nil {
		return err
	}
	claims, err := core.PersistentVolumeClaims(q.ns).List(ctx, opts)
	if err != nil {
		return kube.SDKError(err)
	}
	if claims.Continue != "" || len(claims.Items) != 1 ||
		!storageIdentity(&claims.Items[0], q.ns, in.Disk) || string(claims.Items[0].UID) != in.ClaimUID {
		return stale
	}
	if !readyDataDisk(&disks.Items[0], &claims.Items[0]) {
		return stale
	}
	return nil
}

func readyDataDisk(d *cdi.DataVolume, p *v1.PersistentVolumeClaim) bool {
	if !kube.Label(d.Name) || d.UID == "" || d.DeletionTimestamp != nil || d.Status.Phase != cdi.Succeeded || d.Status.ClaimName != "" && d.Status.ClaimName != d.Name || d.Spec.ContentType == cdi.DataVolumeArchive || strings.EqualFold(d.Annotations["clusterdesk.local/format"], "ISO") {
		return false
	}
	for _, o := range d.OwnerReferences {
		if o.Kind == "VirtualMachine" {
			return false
		}
	}
	if p == nil || p.UID == "" || p.DeletionTimestamp != nil || p.Status.Phase != v1.ClaimBound || p.Spec.VolumeName == "" || !meta.IsControlledBy(p, d) {
		return false
	}
	return slices.ContainsFunc(p.Spec.AccessModes, func(m v1.PersistentVolumeAccessMode) bool {
		return m == v1.ReadWriteOnce || m == v1.ReadWriteMany || m == v1.ReadWriteOncePod
	})
}

// Include inactive VM templates and pending requests. An unmounted claim can
// still be reserved by a stopped guest or an asynchronous attachment.
func (q *runtimeReview) diskConsumers(ctx context.Context) (map[string]bool, error) {
	return q.diskConsumersExcept(ctx, "")
}

func (q *runtimeReview) diskConsumersExcept(ctx context.Context, excludedVMUID string) (map[string]bool, error) {
	return q.scanDiskConsumers(ctx, excludedVMUID, nil)
}

// Offline copies and expansion may reference a stopped template. Running guests,
// pending attachments and active pods must still block changes.
func (q *runtimeReview) scanDiskConsumers(ctx context.Context, excludedVMUID string, stopped map[string]bool) (map[string]bool, error) {
	used := map[string]bool{}
	mark := func(used map[string]bool, spec *virt.VirtualMachineInstanceSpec) {
		for _, v := range spec.Volumes {
			if v.DataVolume != nil {
				used[v.DataVolume.Name] = true
			}
			if v.PersistentVolumeClaim != nil {
				used[v.PersistentVolumeClaim.ClaimName] = true
			}
			if v.MemoryDump != nil {
				used[v.MemoryDump.ClaimName] = true
			}
			if v.Ephemeral != nil && v.Ephemeral.PersistentVolumeClaim != nil {
				used[v.Ephemeral.PersistentVolumeClaim.ClaimName] = true
			}
		}
	}
	// During migration the source or destination can still be in use even
	// after it disappears from spec.volumes.
	markMigration := func(volumes []virt.StorageMigratedVolumeInfo) {
		for _, v := range volumes {
			if v.SourcePVCInfo != nil {
				used[v.SourcePVCInfo.ClaimName] = true
			}
			if v.DestinationPVCInfo != nil {
				used[v.DestinationPVCInfo.ClaimName] = true
			}
		}
	}
	err := runtimePages(ctx, func(opts meta.ListOptions) (string, error) {
		vms, err := q.core.VirtualMachines(q.ns).List(ctx, opts)
		if err != nil {
			return "", err
		}
		if vms.Items == nil || int64(len(vms.Items)) > opts.Limit {
			return "", kube.E(502, "Incomplete VM inventory")
		}
		for i := range vms.Items {
			vm := &vms.Items[i]
			if excludedVMUID != "" && string(vm.UID) == excludedVMUID {
				continue
			}
			target := used
			if stopped != nil && vm.Status.PrintableStatus == "Stopped" && !vm.Status.Created && !vm.Status.Ready && len(vm.Status.StateChangeRequests) == 0 && len(vm.Status.VolumeRequests) == 0 && vm.Status.SnapshotInProgress == nil && vm.Status.RestoreInProgress == nil {
				target = stopped
			}
			if vm.Spec.Template != nil {
				mark(target, &vm.Spec.Template.Spec)
			}
			for _, t := range vm.Spec.DataVolumeTemplates {
				target[t.Name] = true
				if src := t.Spec.Source; src != nil && src.PVC != nil && (src.PVC.Namespace == "" || src.PVC.Namespace == q.ns) {
					used[src.PVC.Name] = true
				}
			}
			if dump := vm.Status.MemoryDumpRequest; dump != nil {
				used[dump.ClaimName] = true
			}
			if update := vm.Status.VolumeUpdateState; update != nil && update.VolumeMigrationState != nil {
				markMigration(update.VolumeMigrationState.MigratedVolumes)
			}
			for _, r := range vm.Status.VolumeRequests {
				if a := r.AddVolumeOptions; a != nil && a.VolumeSource != nil {
					if v := a.VolumeSource.DataVolume; v != nil {
						used[v.Name] = true
					}
					if p := a.VolumeSource.PersistentVolumeClaim; p != nil {
						used[p.ClaimName] = true
					}
				}
			}
		}
		return vms.Continue, nil
	})
	if err != nil {
		return nil, err
	}
	err = runtimePages(ctx, func(opts meta.ListOptions) (string, error) {
		instances, err := q.core.VirtualMachineInstances(q.ns).List(ctx, opts)
		if err != nil {
			return "", err
		}
		if instances.Items == nil || int64(len(instances.Items)) > opts.Limit {
			return "", kube.E(502, "Incomplete instance inventory")
		}
		for i := range instances.Items {
			instance := &instances.Items[i]
			mark(used, &instance.Spec)
			markMigration(instance.Status.MigratedVolumes)
			for _, status := range instance.Status.VolumeStatus {
				if info := status.PersistentVolumeClaimInfo; info != nil {
					used[info.ClaimName] = true
				}
			}
		}
		return instances.Continue, nil
	})
	if err != nil {
		return nil, err
	}
	err = corePages(ctx, q, "/api/v1/namespaces/"+q.ns+"/pods", func(pod *v1.Pod) {
		if pod.Status.Phase == v1.PodSucceeded || pod.Status.Phase == v1.PodFailed {
			return
		}
		for _, v := range pod.Spec.Volumes {
			if v.PersistentVolumeClaim != nil {
				used[v.PersistentVolumeClaim.ClaimName] = true
			}
			if v.Ephemeral != nil && v.Ephemeral.VolumeClaimTemplate != nil {
				for _, source := range claimSources(&v.Ephemeral.VolumeClaimTemplate.Spec, q.ns) {
					if source != "" {
						used[source] = true
					}
				}
			}
		}
	})
	return used, err
}

func referencesDisk(spec *virt.VirtualMachineInstanceSpec, name string) bool {
	for _, v := range spec.Volumes {
		if v.Name == name || v.DataVolume != nil && v.DataVolume.Name == name || v.PersistentVolumeClaim != nil && v.PersistentVolumeClaim.ClaimName == name {
			return true
		}
	}
	for _, d := range spec.Domain.Devices.Disks {
		if d.Name == name {
			return true
		}
	}
	for _, f := range spec.Domain.Devices.Filesystems {
		if f.Name == name {
			return true
		}
	}
	return false
}

// Accept only the unambiguous secondary SCSI mapping used by live attach.
// Protect explicit boot entries as well as the implicit first hard disk.
func removableDisk(spec *virt.VirtualMachineInstanceSpec, name string) bool {
	found := false
	for _, v := range spec.Volumes {
		if v.PersistentVolumeClaim != nil && v.PersistentVolumeClaim.ClaimName == name {
			return false
		}
		if v.Name != name && (v.DataVolume == nil || v.DataVolume.Name != name) {
			continue
		}
		if found || v.Name != name || v.DataVolume == nil || v.DataVolume.Name != name || !v.DataVolume.Hotpluggable {
			return false
		}
		found = true
	}
	if !found {
		return false
	}
	for _, f := range spec.Domain.Devices.Filesystems {
		if f.Name == name {
			return false
		}
	}
	priorDisk, matched := false, false
	for _, d := range spec.Domain.Devices.Disks {
		if d.Name != name {
			priorDisk = priorDisk || d.Disk != nil
			continue
		}
		if matched || !priorDisk || d.BootOrder != nil || d.Disk == nil || d.Disk.Bus != virt.DiskBusSCSI {
			return false
		}
		matched = true
	}
	return matched
}

// Cluster-scoped storage metadata is optional for namespace operators. Check
// only the selected claim at submission. KubeVirt and CSI still decide whether
// the attachment succeeds. Never require cluster-wide list access here.
func (q *runtimeReview) checkPlacement(ctx context.Context, p *v1.PersistentVolumeClaim) error {
	read := func(path string, out any) (bool, error) {
		err := kube.JSON(ctx, q.http, "GET", q.base+path, "", nil, out)
		var status *kube.Error
		if errors.As(err, &status) && status.Code == http.StatusForbidden {
			return false, nil
		}
		return err == nil, err
	}
	var pv v1.PersistentVolume
	if ok, err := read("/api/v1/persistentvolumes/"+p.Spec.VolumeName, &pv); !ok {
		return err
	}
	if pv.DeletionTimestamp != nil || pv.Spec.ClaimRef == nil || pv.Spec.ClaimRef.UID != p.UID {
		return kube.E(409, "The backing volume no longer matches the reviewed claim.")
	}
	if a := pv.Spec.NodeAffinity; a != nil && a.Required != nil {
		var node v1.Node
		ok, err := read("/api/v1/nodes/"+q.Node, &node)
		if err != nil {
			return err
		}
		affinity := &v1.Affinity{NodeAffinity: &v1.NodeAffinity{RequiredDuringSchedulingIgnoredDuringExecution: a.Required}}
		if ok && !requiredAffinityMatches(affinity, &node) {
			return kube.E(409, "The volume is restricted to other nodes. Choose storage accessible from this host.")
		}
	}
	if driver := pv.Spec.CSI; driver != nil {
		var node storage.CSINode
		if ok, err := read("/apis/storage.k8s.io/v1/csinodes/"+q.Node, &node); !ok {
			return err
		}
		if !slices.ContainsFunc(node.Spec.Drivers, func(d storage.CSINodeDriver) bool { return d.Name == driver.Driver }) {
			return kube.E(409, "The running host has no registered "+driver.Driver+" CSI driver. Choose a disk supported by this host.")
		}
	}
	return nil
}
