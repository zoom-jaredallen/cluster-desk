package app

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/selection"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/validation"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
	virt "kubevirt.io/api/core/v1"
	pool "kubevirt.io/api/pool/v1beta1"
)

type poolMemberRead struct {
	items                            []client.PoolPlacementMember
	vmState, instanceState, podState string
}

func observePoolMembers(ctx context.Context, base string, c *http.Client, coreAPI coreclient.CoreV1Interface, p *pool.VirtualMachinePool) poolMemberRead {
	out := poolMemberRead{items: []client.PoolPlacementMember{}, vmState: "unavailable", instanceState: "not-needed", podState: "not-needed"}
	api, err := kube.Core(base, c)
	if err != nil {
		out.vmState = storageReadState(err, false)
		return out
	}
	ns := p.Namespace
	// A pool can retain ownership after its labels drift. Namespace-scoped
	// lists have no owner UID selector, so keep only UID-linked projections.
	vms := diagnosticRead(ctx, []string{ns}, meta.ListOptions{}, func(_ string, opts meta.ListOptions) ([]client.PoolPlacementMember, string, error) {
		page, err := api.VirtualMachines(ns).List(ctx, opts)
		if err != nil {
			return nil, "", err
		}
		if page.Items == nil || len(page.Items) > diagnosticPageSize {
			return nil, "", kube.E(502, "Incomplete VM list")
		}
		rows := []client.PoolPlacementMember{}
		for i := range page.Items {
			vm := &page.Items[i]
			if !diagnosticIdentity(vm, ns, "") {
				return nil, "", kube.E(502, "Unexpected VM identity")
			}
			if poolControllerMatches(vm, pool.SchemeGroupVersion.Group, "VirtualMachinePool", p.Name, p.UID) {
				rows = append(rows, poolVMObservation(vm))
			}
		}
		return rows, page.Continue, nil
	})
	out.items, out.vmState = vms.items, vms.state
	slices.SortFunc(out.items, func(a, b client.PoolPlacementMember) int { return strings.Compare(a.Name, b.Name) })
	if len(out.items) == 0 {
		return out
	}
	byName := make(map[string]*client.PoolPlacementMember, len(out.items))
	for i := range out.items {
		byName[out.items[i].Name] = &out.items[i]
	}
	instances := diagnosticRead(ctx, []string{ns}, meta.ListOptions{}, func(_ string, opts meta.ListOptions) ([]client.PoolPlacementMember, string, error) {
		page, err := api.VirtualMachineInstances(ns).List(ctx, opts)
		if err != nil {
			return nil, "", err
		}
		if page.Items == nil || len(page.Items) > diagnosticPageSize {
			return nil, "", kube.E(502, "Incomplete VM instance list")
		}
		rows := []client.PoolPlacementMember{}
		for i := range page.Items {
			vmi := &page.Items[i]
			if !diagnosticIdentity(vmi, ns, "") {
				return nil, "", kube.E(502, "Unexpected VM instance identity")
			}
			row := byName[vmi.Name]
			if row != nil && poolControllerMatches(vmi, virt.GroupVersion.Group, "VirtualMachine", row.Name, types.UID(row.UID)) {
				rows = append(rows, poolInstanceObservation(vmi, *row))
			}
		}
		return rows, page.Continue, nil
	})
	out.instanceState = instances.state
	byInstance := make(map[string]*client.PoolPlacementMember, len(instances.items))
	for _, observed := range instances.items {
		row := byName[observed.Name]
		*row = observed
		byInstance[row.InstanceUID] = row
	}
	if out.instanceState == "available" {
		for i := range out.items {
			row := &out.items[i]
			if row.InstanceUID == "" {
				row.Readiness = "not-ready"
				row.Issues = append(row.Issues, "No instance owned by this VM is present.")
			}
		}
	}
	out.podState = observePoolLaunchers(ctx, coreAPI, ns, byInstance)
	return out
}

func poolVMObservation(vm *virt.VirtualMachine) client.PoolPlacementMember {
	row := client.PoolPlacementMember{Name: vm.Name, UID: string(vm.UID), Phase: "Unknown", Readiness: "unknown", Issues: []string{}}
	if vm.Status.Ready {
		row.Readiness = "ready"
	}
	for _, condition := range vm.Status.Conditions {
		switch {
		case condition.Type == virt.VirtualMachineReady:
			row.Readiness = poolReadyStatus(condition.Status)
		case condition.Type == virt.VirtualMachineFailure && condition.Status == core.ConditionTrue:
			row.Issues = append(row.Issues, "KubeVirt reports an instance reconciliation failure. Inspect guest events and namespace quota.")
		}
	}
	switch vm.Status.PrintableStatus {
	case virt.VirtualMachineStatusStopped, virt.VirtualMachineStatusProvisioning, virt.VirtualMachineStatusStarting,
		virt.VirtualMachineStatusRunning, virt.VirtualMachineStatusPaused, virt.VirtualMachineStatusStopping,
		virt.VirtualMachineStatusTerminating, virt.VirtualMachineStatusMigrating:
		row.Phase = string(vm.Status.PrintableStatus)
	case virt.VirtualMachineStatusUnschedulable:
		row.Issues = append(row.Issues, "KubeVirt reports that scheduling is blocked. Check placement and node headroom.")
	case virt.VirtualMachineStatusErrImagePull, virt.VirtualMachineStatusImagePullBackOff:
		row.Issues = append(row.Issues, "KubeVirt reports an image pull failure. Check the disk image and registry access.")
	case virt.VirtualMachineStatusPvcNotFound, virt.VirtualMachineStatusDataVolumeError, virt.VirtualMachineStatusWaitingForVolumeBinding:
		row.Issues = append(row.Issues, "KubeVirt reports a storage blocker. Check the claim and DataVolume status.")
	case virt.VirtualMachineStatusCrashLoopBackOff:
		row.Issues = append(row.Issues, "The guest stopped repeatedly. Inspect its console and events before retrying.")
	}
	return row
}

func poolInstanceObservation(vmi *virt.VirtualMachineInstance, row client.PoolPlacementMember) client.PoolPlacementMember {
	row.InstanceUID = string(vmi.UID)
	if kube.Name(vmi.Status.NodeName) {
		row.Node = vmi.Status.NodeName
	}
	row.Readiness = "unknown"
	switch vmi.Status.Phase {
	case virt.Pending, virt.Scheduling, virt.Scheduled, virt.Running, virt.Succeeded, virt.Failed:
		row.Phase = string(vmi.Status.Phase)
	}
	for _, condition := range vmi.Status.Conditions {
		switch {
		case condition.Type == virt.VirtualMachineInstanceReady:
			row.Readiness = poolReadyStatus(condition.Status)
		case condition.Type == virt.VirtualMachineInstanceSynchronized && condition.Status == core.ConditionFalse:
			row.Issues = append(row.Issues, "KubeVirt cannot synchronize the instance. Inspect its guest events.")
		case condition.Type == virt.VirtualMachineInstanceDataVolumesReady && condition.Status == core.ConditionFalse:
			row.Issues = append(row.Issues, "Instance DataVolumes are not ready. Inspect the associated disks.")
		}
	}
	if vmi.DeletionTimestamp != nil {
		row.Phase = "Terminating"
		row.Readiness = "not-ready"
	} else if vmi.Status.Phase == virt.Failed || vmi.Status.Phase == virt.Succeeded {
		row.Readiness = "not-ready"
		if vmi.Status.Phase == virt.Failed {
			row.Issues = append(row.Issues, "The instance failed. Inspect its console and guest events.")
		}
	}
	return row
}

func poolReadyStatus(status core.ConditionStatus) string {
	switch status {
	case core.ConditionTrue:
		return "ready"
	case core.ConditionFalse:
		return "not-ready"
	default:
		return "unknown"
	}
}

func observePoolLaunchers(ctx context.Context, api coreclient.CoreV1Interface, ns string, members map[string]*client.PoolPlacementMember) string {
	if len(members) == 0 {
		return "not-needed"
	}
	selector := labels.SelectorFromSet(labels.Set{virt.AppLabel: "virt-launcher"})
	// Thousands of IDs can exceed the HTTP request URL limit. Fall back to
	// paging namespace launchers and keep the same exact owner join.
	if len(members) <= 64 {
		var ids []string
		for uid := range members {
			if len(validation.IsValidLabelValue(uid)) == 0 {
				ids = append(ids, uid)
			}
		}
		if len(ids) > 0 {
			req, err := labels.NewRequirement(virt.CreatedByLabel, selection.In, ids)
			if err == nil {
				selector = selector.Add(*req)
			}
		}
	}
	type signal struct {
		uid    string
		issues []string
	}
	read := diagnosticRead(ctx, []string{ns}, meta.ListOptions{LabelSelector: selector.String()}, func(_ string, opts meta.ListOptions) ([]signal, string, error) {
		page, err := api.Pods(ns).List(ctx, opts)
		if err != nil {
			return nil, "", err
		}
		if page.Items == nil || len(page.Items) > diagnosticPageSize {
			return nil, "", kube.E(502, "Incomplete launcher list")
		}
		rows := []signal{}
		for i := range page.Items {
			p := &page.Items[i]
			if !diagnosticIdentity(p, ns, "") {
				return nil, "", kube.E(502, "Unexpected launcher identity")
			}
			uid := p.Labels[virt.CreatedByLabel]
			row := members[uid]
			if row != nil && p.Labels[virt.AppLabel] == "virt-launcher" &&
				poolControllerMatches(p, virt.GroupVersion.Group, "VirtualMachineInstance", row.Name, types.UID(uid)) {
				rows = append(rows, signal{uid, poolLauncherIssues(p)})
			}
		}
		return rows, page.Continue, nil
	})
	for _, observed := range read.items {
		row := members[observed.uid]
		for _, issue := range observed.issues {
			if !slices.Contains(row.Issues, issue) {
				row.Issues = append(row.Issues, issue)
			}
		}
	}
	return read.state
}

func poolLauncherIssues(p *core.Pod) []string {
	issues := []string{}
	if p.DeletionTimestamp != nil {
		return issues
	}
	if p.Status.Phase == core.PodFailed {
		issues = append(issues, "A launcher Pod failed. Inspect its events for the termination cause.")
	}
	for _, c := range p.Status.Conditions {
		if c.Type == core.PodScheduled && c.Status == core.ConditionFalse && c.Reason == core.PodReasonUnschedulable {
			issues = append(issues, "The launcher is unschedulable. Check capacity, taints, affinity and disk topology.")
			break
		}
	}
	for _, statuses := range [][]core.ContainerStatus{p.Status.InitContainerStatuses, p.Status.ContainerStatuses} {
		for _, container := range statuses {
			if waiting := container.State.Waiting; waiting != nil {
				switch waiting.Reason {
				case "ErrImagePull", "ImagePullBackOff", "InvalidImageName":
					issues = append(issues, "A launcher container cannot pull its image. Check image tags, registry access and node connectivity.")
				case "CrashLoopBackOff", "CreateContainerConfigError", "CreateContainerError", "RunContainerError":
					issues = append(issues, "A launcher container cannot start. Inspect its Pod events and configuration.")
				}
			}
		}
	}
	return issues
}
