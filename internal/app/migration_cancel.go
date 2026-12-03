package app

import (
	"net/http"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	v1 "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	virt "kubevirt.io/api/core/v1"
)

func migrationProgress(i *virt.VirtualMachineInstance, m *virt.VirtualMachineInstanceMigration) *client.MigrationProgress {
	p := &client.MigrationProgress{Name: m.Name, UID: string(m.UID), ResourceVersion: m.ResourceVersion, Phase: string(m.Status.Phase), Active: !m.IsFinal()}
	if p.Phase == "" {
		p.Phase = "Requested"
	}
	state := i.Status.MigrationState
	if state == nil || state.MigrationUID != m.UID || m.UID == "" {
		p.CancelReason = "Waiting for a matching migration on this instance."
		return p
	}
	if m.IsFinal() && state.AbortStatus == virt.MigrationAbortSucceeded {
		p.Phase = "Cancelled"
	}
	p.Source, p.Target, p.Mode = state.SourceNode, state.TargetNode, string(state.Mode)
	if state.StartTimestamp != nil {
		p.Started = state.StartTimestamp.UTC().Format(time.RFC3339)
	}
	p.CancelReason = cancelReason(i, m, state)
	return p
}

// A migration can cross into post-copy independently of this request. Limit
// cancellation to matched pre-copy transfers without an enabled transition.
func cancelReason(i *virt.VirtualMachineInstance, m *virt.VirtualMachineInstanceMigration, state *virt.VirtualMachineInstanceMigrationState) string {
	_, evac := m.Annotations[virt.EvacuationMigrationAnnotation]
	_, update := m.Annotations[virt.WorkloadUpdateMigrationAnnotation]
	switch {
	case m.Spec.VMIName != i.Name || m.ResourceVersion == "" || m.Status.Phase != virt.MigrationRunning || state.Completed || state.Failed || state.EndTimestamp != nil:
		return "Cancellation requires an active running transfer."
	case m.DeletionTimestamp != nil || state.AbortRequested || state.AbortStatus != "":
		return "A cancellation has already been requested."
	case evac || update || i.Status.EvacuationNodeName != "" || len(m.OwnerReferences) != 0:
		return "Coordinate this managed migration with the cluster administrator."
	case state.Mode != virt.MigrationPreCopy || state.TargetNodeDomainDetected || state.TargetNodeDomainReadyTimestamp != nil:
		return "Only pre-copy transfers before guest handoff can be cancelled here."
	case state.VMIMConfigurationOptions == nil || state.VMIMConfigurationOptions.AllowPostCopy == nil:
		return "KubeVirt has not confirmed that post-copy is disabled. Monitor the transfer instead."
	case *state.VMIMConfigurationOptions.AllowPostCopy:
		return "This transfer may switch to post-copy. Monitor it through completion."
	}
	for _, c := range m.Status.Conditions {
		if c.Type == virt.VirtualMachineInstanceMigrationAbortRequested && c.Status == v1.ConditionTrue {
			return "KubeVirt is processing cancellation."
		}
	}
	return ""
}

func (s *Server) cancelMigration(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	var in client.CancelMigration
	if err := decode(w, r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	q := runtimeReview{base: s.Cluster.Base, ns: r.PathValue("ns"), name: r.PathValue("name"), uid: r.Header.Get("X-ClusterDesk-VM-UID"), http: c}
	if q.uid == "" || !kube.Name(in.Name) || in.UID == "" || in.ResourceVersion == "" || in.InstanceUID == "" {
		return kube.E(400, "Review the VM, instance and active migration before cancelling.")
	}
	var err error
	q.core, err = kube.Core(q.base, c)
	if err != nil {
		return err
	}
	requests := q.core.VirtualMachineInstanceMigrations(q.ns)
	m, err := requests.Get(ctx, in.Name, meta.GetOptions{})
	if err != nil {
		return kube.SDKError(err)
	}
	if err = q.read(ctx); err != nil {
		return err
	}
	if m.Name != in.Name || string(m.UID) != in.UID || m.ResourceVersion != in.ResourceVersion || q.InstanceUID != in.InstanceUID {
		return kube.E(409, "The migration or instance changed. Review the current transfer.")
	}
	if reason := migrationProgress(q.instance, m).CancelReason; reason != "" {
		return kube.E(409, reason)
	}
	if err := requests.Delete(ctx, m.Name, meta.DeleteOptions{Preconditions: &meta.Preconditions{UID: &m.UID, ResourceVersion: &m.ResourceVersion}}); err != nil {
		return kube.SDKError(err)
	}
	w.WriteHeader(http.StatusAccepted)
	return nil
}
