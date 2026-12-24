package app

import (
	"context"
	"errors"
	"net/http"
	"path"
	"slices"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	v1 "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	virt "kubevirt.io/api/core/v1"
)

func (s *Server) registerAdministration(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	const vm = "/api/v1/namespaces/{ns}/vms/{name}/"
	route("GET "+vm+"administration", false, s.administration)
	route("PATCH "+vm+"administration", true, s.administration)
	route("DELETE "+vm+"administration", true, s.administration)
	for _, action := range []string{"restart", "pause", "resume"} {
		route("POST "+vm+action, true, s.administration)
	}
}

type adminReview struct {
	q      runtimeReview
	report client.VMAdministration
}

func (s *Server) administration(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	a := adminReview{}
	q := &a.q
	q.base, q.ns, q.name, q.uid, q.http = s.Cluster.Base, r.PathValue("ns"), r.PathValue("name"), r.Header.Get("X-ClusterDesk-VM-UID"), c
	if q.uid == "" {
		return kube.E(400, "Select a VM with a known UID")
	}
	core, err := kube.Core(q.base, c)
	if err != nil {
		return err
	}
	q.core = core
	ctx := r.Context()
	switch r.Method {
	case http.MethodGet:
		if err := a.read(ctx); err != nil {
			return err
		}
		if a.report.DeleteReason == "" {
			if err := a.storage(ctx); err != nil {
				a.report.DeleteReason = runtimeReason(err)
			}
		}
		output(w, http.StatusOK, a.report)
	case http.MethodPatch:
		var change administrationChange
		if err := decode(w, r, &change); err != nil {
			return err
		}
		if err := a.read(ctx); err != nil {
			return err
		}
		if err := a.edit(ctx, change); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
	case http.MethodDelete:
		var change client.VMDeleteRequest
		if err := decode(w, r, &change); err != nil {
			return err
		}
		if err := a.remove(ctx, change); err != nil {
			return err
		}
		w.WriteHeader(http.StatusAccepted)
	case http.MethodPost:
		var change client.VMActionRequest
		if err := decode(w, r, &change); err != nil {
			return err
		}
		if err := a.power(ctx, path.Base(r.URL.Path), change); err != nil {
			return err
		}
		w.WriteHeader(http.StatusAccepted)
	}
	return nil
}

func (a *adminReview) read(ctx context.Context) error {
	q := &a.q
	vm, err := q.core.VirtualMachines(q.ns).Get(ctx, q.name, meta.GetOptions{})
	if err != nil {
		return kube.SDKError(err)
	}
	if string(vm.UID) != q.uid || vm.ResourceVersion == "" {
		return kube.E(409, "The VM changed. Reopen it and review again.")
	}
	instance, err := q.core.VirtualMachineInstances(q.ns).Get(ctx, q.name, meta.GetOptions{})
	if err != nil {
		var problem *kube.Error
		if !errors.As(kube.SDKError(err), &problem) || problem.Code != 404 {
			return kube.SDKError(err)
		}
		instance = nil
	}
	q.vm, q.instance = vm, instance
	strategy, err := vm.RunStrategy()
	if err != nil {
		return kube.E(409, "Resolve conflicting VM run settings before making changes.")
	}
	report := client.VMAdministration{
		ResourceVersion: vm.ResourceVersion, RunStrategy: string(strategy),
		Labels: editableMetadata(vm.Labels, false), Annotations: editableMetadata(vm.Annotations, true),
		Actions: []string{}, OwnedDisks: []string{}, RetainedDisks: []string{},
	}
	if vm.Spec.Template != nil {
		report.PriorityClassName = vm.Spec.Template.Spec.PriorityClassName
	}
	status := vm.Status
	switch {
	case vm.DeletionTimestamp != nil || vm.Spec.Template == nil:
		report.EditReason = "Wait for a complete VM that is not being deleted."
	case meta.GetControllerOf(vm) != nil:
		report.EditReason = "Manage this VM through its owning controller."
	case len(status.StateChangeRequests)+len(status.VolumeRequests) > 0 || status.SnapshotInProgress != nil || status.RestoreInProgress != nil:
		report.EditReason = "Wait for pending VM changes to finish."
	case instance != nil:
		report.EditReason = "Stop the VM and wait for its instance to disappear before editing or deleting."
		report.InstanceUID, report.InstanceVersion = string(instance.UID), instance.ResourceVersion
		report.Actions = availablePower(vm, instance)
	case !a.stopped():
		report.EditReason = "Wait until the VM is stopped."
	case strategy != virt.RunStrategyManual && strategy != virt.RunStrategyHalted && strategy != virt.RunStrategyOnce && strategy != virt.RunStrategyRerunOnFailure:
		report.EditReason = "Select a stopped VM with a supported run strategy."
	}
	ownership := kube.VMMetadata{Labels: vm.Labels, Annotations: vm.Annotations, OwnerReferences: vm.OwnerReferences}
	if reason := ownership.EditRestriction(); reason != "" {
		report.EditReason = reason
	}
	report.DeleteReason = report.EditReason
	if owner := fluxOwner(vm.Labels); owner != "" {
		report.EditReason = "Flux manages this VM through " + owner + ". Change its declaration in Git."
		report.DeleteReason = report.EditReason
	}
	a.report = report
	return nil
}

// A halted guest may continue reporting Provisioning until its separate
// upload completes. Always check the instance and pending power requests.
func (a *adminReview) stopped() bool {
	vm := a.q.vm
	st := vm.Status
	strategy, err := vm.RunStrategy()
	return err == nil && a.q.instance == nil && !st.Created && !st.Ready && len(st.StateChangeRequests) == 0 && (st.PrintableStatus == "Stopped" || st.PrintableStatus == "Provisioning" && strategy == virt.RunStrategyHalted)
}

// A provisioning stop cancels an unlaunched instance. If it started after
// review, require a fresh shutdown confirmation.
func provisioningStop(a *adminReview, revision, instance, version string) bool {
	vm, i := a.q.vm, a.q.instance
	return (vm.Status.PrintableStatus == "Provisioning" || vm.Status.PrintableStatus == "ErrorUnschedulable") && vm.DeletionTimestamp == nil && meta.GetControllerOf(vm) == nil && fluxOwner(vm.Labels) == "" && revision != "" && vm.ResourceVersion == revision && instance != "" && version != "" && a.report.InstanceUID == instance && a.report.InstanceVersion == version && i != nil && meta.IsControlledBy(i, vm) && i.Status.Phase == virt.Pending && i.Status.NodeName == "" && i.DeletionTimestamp == nil
}

func availablePower(vm *virt.VirtualMachine, i *virt.VirtualMachineInstance) []string {
	none := []string{}
	owner := meta.GetControllerOf(i)
	if owner == nil || owner.UID != vm.UID || owner.Kind != "VirtualMachine" || owner.Name != vm.Name || i.UID == "" || i.ResourceVersion == "" || i.DeletionTimestamp != nil || i.Status.Phase != virt.Running || i.Status.NodeName == "" {
		return none
	}
	if m := i.Status.MigrationState; m != nil && !m.Completed && !m.Failed {
		return none
	}
	paused := false
	for _, condition := range i.Status.Conditions {
		if condition.Status != v1.ConditionTrue {
			continue
		}
		switch condition.Type {
		case virt.VirtualMachineInstancePaused:
			paused = true
		case virt.VirtualMachineInstanceVolumesChange:
			return none
		}
	}
	if paused {
		return []string{"resume"}
	}
	return []string{"restart", "pause"}
}

func (a *adminReview) power(ctx context.Context, action string, change client.VMActionRequest) error {
	if change.ResourceVersion == "" || change.InstanceUID == "" || change.InstanceVersion == "" {
		return kube.E(400, "Review the current VM and instance first.")
	}
	// These KubeVirt subresources accept a name only. Read both objects immediately
	// before submission and leave final admission to the server.
	if err := a.read(ctx); err != nil {
		return err
	}
	v := a.report
	if change.ResourceVersion != v.ResourceVersion || change.InstanceUID != v.InstanceUID || change.InstanceVersion != v.InstanceVersion || !slices.Contains(v.Actions, action) {
		return kube.E(409, "The VM or instance changed, or this action is unavailable. Refresh and review again.")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	q := &a.q
	switch action {
	case "restart":
		return kube.SDKError(q.core.VirtualMachines(q.ns).Restart(ctx, q.name, &virt.RestartOptions{}))
	case "pause":
		return kube.SDKError(q.core.VirtualMachineInstances(q.ns).Pause(ctx, q.name, &virt.PauseOptions{}))
	case "resume":
		return kube.SDKError(q.core.VirtualMachineInstances(q.ns).Unpause(ctx, q.name, &virt.UnpauseOptions{}))
	default:
		return kube.E(400, "Unknown VM action")
	}
}
