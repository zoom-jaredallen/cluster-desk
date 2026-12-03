package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	auth "k8s.io/api/authorization/v1"
	v1 "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	virt "kubevirt.io/api/core/v1"
	sdk "kubevirt.io/client-go/kubevirt/typed/core/v1"
)

type runtimeReview struct {
	client.VMRuntime
	base, ns, name, uid string
	http                *http.Client
	core                *sdk.KubevirtV1Client
	vm                  *virt.VirtualMachine
	instance            *virt.VirtualMachineInstance
}

func runtimeReason(err error) string {
	if err == nil {
		return ""
	}
	var problem *kube.Error
	if errors.As(err, &problem) {
		return problem.Message
	}
	return "The cluster check failed. Refresh to try again."
}

func (s *Server) vmRuntime(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	ctx := r.Context()
	q := runtimeReview{base: s.Cluster.Base, ns: r.PathValue("ns"), name: r.PathValue("name"), uid: r.Header.Get("X-ClusterDesk-VM-UID"), http: c}
	if q.uid == "" {
		return kube.E(400, "Select a VM with a known UID")
	}
	var err error
	q.core, err = kube.Core(q.base, c)
	if err != nil {
		return err
	}
	var move client.MigrationRequest
	var disk client.HotplugRequest
	action := path.Base(r.URL.Path)
	switch action {
	case "migrate":
		if err := decode(w, r, &move); err != nil {
			return err
		}
		if !kube.Name(move.Node) || move.NodeUID == "" {
			return kube.E(400, "Choose a reviewed destination node")
		}
		q.ResourceVersion, q.InstanceUID, q.InstanceVersion = move.ResourceVersion, move.InstanceUID, move.InstanceVersion
	case "hotplug":
		if err := decode(w, r, &disk); err != nil {
			return err
		}
		if !kube.Label(disk.Disk) || disk.DiskUID == "" || disk.ClaimUID == "" || (disk.Action != "attach" && disk.Action != "detach") {
			return kube.E(400, "Choose a reviewed disk and action")
		}
		if disk.Action == "detach" && (disk.Unmounted == nil || !*disk.Unmounted) {
			return kube.E(400, "Stop guest I/O and confirm the disk is unmounted before detaching")
		}
		q.ResourceVersion, q.InstanceUID, q.InstanceVersion = disk.ResourceVersion, disk.InstanceUID, disk.InstanceVersion
	}
	if action != "runtime" && (q.ResourceVersion == "" || q.InstanceUID == "" || q.InstanceVersion == "") {
		return kube.E(400, "Review the VM and running instance before making changes")
	}
	if err := q.read(ctx); err != nil {
		return err
	}
	q.Targets = []client.MigrationTarget{}
	q.Disks = []client.LiveDisk{}
	q.VolumeStatus = []string{}
	for _, v := range q.instance.Status.VolumeStatus {
		if v.HotplugVolume != nil {
			q.VolumeStatus = append(q.VolumeStatus, strings.TrimSpace(fmt.Sprintf("%s %s %s %s %s", v.Name, v.Target, v.Phase, v.Reason, v.Message)))
		}
	}
	blocked := q.busy(ctx)
	if action != "runtime" && blocked != nil {
		return blocked
	}
	switch action {
	case "runtime":
		if blocked != nil {
			q.MigrationReason = runtimeReason(blocked)
			q.DiskReason = q.MigrationReason
		} else {
			_, err = q.targets(ctx, move)
			q.MigrationReason = runtimeReason(err)
			if s.Modules.Enabled("disks") {
				q.DiskReason = runtimeReason(q.disks(ctx, disk))
			} else {
				q.DiskReason = "The disks module is disabled."
			}
		}
		output(w, 200, q.VMRuntime)
		return nil
	case "migrate":
		selector, err := q.targets(ctx, move)
		if err != nil {
			return err
		}
		// KubeVirt subresources address the VM by name and have no UID precondition.
		// Re-read both revisions after inventory and permission checks to narrow the race.
		if err := q.read(ctx); err != nil {
			return err
		}
		if err := q.core.VirtualMachines(q.ns).Migrate(ctx, q.name, &virt.MigrateOptions{AddedNodeSelector: selector}); err != nil {
			return kube.SDKError(err)
		}
	case "hotplug":
		if err := q.disks(ctx, disk); err != nil {
			return err
		}
		if err := q.read(ctx); err != nil {
			return err
		}
		vms := q.core.VirtualMachines(q.ns)
		if disk.Action == "attach" {
			err = vms.AddVolume(ctx, q.name, &virt.AddVolumeOptions{
				Name:         disk.Disk,
				Disk:         &virt.Disk{Name: disk.Disk, Serial: disk.Disk, DiskDevice: virt.DiskDevice{Disk: &virt.DiskTarget{Bus: virt.DiskBusSCSI}}},
				VolumeSource: &virt.HotplugVolumeSource{DataVolume: &virt.DataVolumeSource{Name: disk.Disk, Hotpluggable: true}},
			})
		} else {
			err = vms.RemoveVolume(ctx, q.name, &virt.RemoveVolumeOptions{Name: disk.Disk})
		}
		if err != nil {
			return kube.SDKError(err)
		}
	}
	w.WriteHeader(http.StatusAccepted)
	return nil
}

func (q *runtimeReview) read(ctx context.Context) error {
	vm, err := q.core.VirtualMachines(q.ns).Get(ctx, q.name, meta.GetOptions{})
	if err != nil {
		return kube.SDKError(err)
	}
	i, err := q.core.VirtualMachineInstances(q.ns).Get(ctx, q.name, meta.GetOptions{})
	if err != nil {
		return kube.SDKError(err)
	}
	owner := meta.GetControllerOf(i)
	if string(vm.UID) != q.uid || vm.ResourceVersion == "" || i.UID == "" || i.ResourceVersion == "" || owner == nil || owner.Kind != "VirtualMachine" || owner.Name != q.name || owner.UID != vm.UID || q.ResourceVersion != "" && (q.ResourceVersion != vm.ResourceVersion || q.InstanceUID != string(i.UID) || q.InstanceVersion != i.ResourceVersion) {
		return kube.E(409, "The VM or its instance changed. Refresh live operations and review again.")
	}
	if vm.Spec.Template == nil || vm.DeletionTimestamp != nil || i.DeletionTimestamp != nil || i.Status.Phase != virt.Running || i.Status.NodeName == "" {
		return kube.E(409, "Select a running VM with an assigned host")
	}
	q.vm, q.instance = vm, i
	q.ResourceVersion, q.InstanceUID, q.InstanceVersion = vm.ResourceVersion, string(i.UID), i.ResourceVersion
	q.Node, q.Architecture = i.Status.NodeName, i.Spec.Architecture
	return nil
}

func (q *runtimeReview) busy(ctx context.Context) error {
	state := q.instance.Status.MigrationState
	active := state != nil && !state.Completed && !state.Failed
	if state != nil {
		phase, detail := "In progress", ""
		if state.Completed {
			phase = "Succeeded"
		}
		if state.Failed {
			phase = "Failed"
			detail = "Review Last migration in Diagnostics before retrying."
		}
		if state.AbortStatus == virt.MigrationAbortSucceeded {
			phase, detail = "Cancelled", ""
		}
		q.MigrationStatus = strings.TrimSpace(fmt.Sprintf("%s · %s → %s %s", phase, state.SourceNode, state.TargetNode, detail))
	}
	// A scheduling failure may finish before the VMI records a migration.
	// Prefer the current request, then the newest result from this instance.
	var latest *virt.VirtualMachineInstanceMigration
	err := runtimePages(func(opts meta.ListOptions) (string, error) {
		list, err := q.core.VirtualMachineInstanceMigrations(q.ns).List(ctx, opts)
		if err != nil {
			return "", err
		}
		for i := range list.Items {
			m := &list.Items[i]
			if m.Spec.VMIName != q.name {
				continue
			}
			if !m.IsFinal() {
				latest = m
				active = true
				return "", nil
			}
			if m.CreationTimestamp.Before(&q.instance.CreationTimestamp) {
				continue
			}
			if latest == nil || latest.CreationTimestamp.Before(&m.CreationTimestamp) {
				latest = m
			}
		}
		return list.Continue, nil
	})
	if err != nil {
		return err
	}
	if latest != nil {
		q.Migration = migrationProgress(q.instance, latest)
	}
	if latest != nil && (!latest.IsFinal() || !active && (state == nil || latest.UID != state.MigrationUID)) {
		phase := string(latest.Status.Phase)
		if phase == "" {
			phase = "Requested"
		}
		q.MigrationStatus = strings.TrimSpace(latest.Name + " " + phase)
		if result := latest.Status.MigrationState; result != nil && result.FailureReason != "" {
			q.MigrationStatus += " · " + result.FailureReason
		}
		for _, c := range latest.Status.Conditions {
			if c.Status == v1.ConditionTrue {
				q.MigrationStatus += " · " + strings.TrimSpace(c.Reason+" "+c.Message)
			}
		}
	}
	if active || q.vm.Status.PrintableStatus == virt.VirtualMachineStatusMigrating {
		return kube.E(409, "Wait for the current migration to finish.")
	}
	if q.vm.Status.PrintableStatus != virt.VirtualMachineStatusRunning || len(q.vm.Status.StateChangeRequests) > 0 || len(q.vm.Status.VolumeRequests) > 0 {
		return kube.E(409, "Wait for the VM to be running with no pending power or disk changes.")
	}
	for _, c := range q.instance.Status.Conditions {
		if c.Status == v1.ConditionTrue && (c.Type == virt.VirtualMachineInstancePaused || c.Type == virt.VirtualMachineInstanceVolumesChange) {
			return kube.E(409, "Wait for the instance to resume and volume changes to finish.")
		}
	}
	for _, v := range q.instance.Status.VolumeStatus {
		if v.HotplugVolume != nil && v.Phase != virt.VolumeReady {
			return kube.E(409, "Wait for the current disk change to finish.")
		}
	}
	return nil
}

func (q *runtimeReview) allowed(ctx context.Context, sub string) error {
	review := auth.SelfSubjectAccessReview{
		TypeMeta: meta.TypeMeta{APIVersion: "authorization.k8s.io/v1", Kind: "SelfSubjectAccessReview"},
		Spec: auth.SelfSubjectAccessReviewSpec{ResourceAttributes: &auth.ResourceAttributes{
			Namespace: q.ns, Verb: "update", Group: "subresources.kubevirt.io", Version: "v1",
			Resource: "virtualmachines", Subresource: sub, Name: q.name,
		}},
	}
	var result auth.SelfSubjectAccessReview
	if err := kube.JSON(ctx, q.http, "POST", q.base+"/apis/authorization.k8s.io/v1/selfsubjectaccessreviews", "application/json", review, &result); err != nil {
		return err
	}
	if !result.Status.Allowed || result.Status.Denied {
		return kube.E(403, "You need update permission on virtualmachines/"+sub+" for this VM.")
	}
	return nil
}
