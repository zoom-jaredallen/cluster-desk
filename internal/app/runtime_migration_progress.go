package app

import (
	"context"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	v1 "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	virt "kubevirt.io/api/core/v1"
)

func (q *runtimeReview) latestMigration(ctx context.Context) (*virt.VirtualMachineInstanceMigration, error) {
	var latest *virt.VirtualMachineInstanceMigration
	opts := meta.ListOptions{
		Limit:         diagnosticPageSize,
		LabelSelector: labels.Set{virt.MigrationSelectorLabel: q.name}.AsSelector().String(),
	}
	seen := map[string]bool{}
	for range diagnosticPages {
		page, err := q.core.VirtualMachineInstanceMigrations(q.ns).List(ctx, opts)
		if err != nil {
			return latest, diagnosticReadError(err, "Migration requests are unavailable. Check permission to list migrations in this namespace.")
		}
		if page.Items == nil || len(page.Items) > diagnosticPageSize || seen[page.Continue] {
			break
		}
		for j := range page.Items {
			m := &page.Items[j]
			if m.Spec.VMIName != q.name || m.Namespace != "" && m.Namespace != q.ns {
				continue
			}
			instance := q.instance
			owner := meta.GetControllerOf(m)
			matches := m.UID != "" && instance.Status.MigrationState != nil && m.UID == instance.Status.MigrationState.MigrationUID
			if owner != nil && owner.Kind == "VirtualMachineInstance" && owner.UID != instance.UID ||
				!matches && m.CreationTimestamp.Before(&instance.CreationTimestamp) {
				continue
			}
			if latest == nil || latest.IsFinal() && !m.IsFinal() ||
				latest.IsFinal() == m.IsFinal() && (latest.CreationTimestamp.Before(&m.CreationTimestamp) ||
					latest.CreationTimestamp.Equal(&m.CreationTimestamp) && m.Name > latest.Name) {
				latest = m
			}
		}
		if page.Continue == "" {
			return latest, nil
		}
		opts.Continue = page.Continue
		seen[opts.Continue] = true
	}
	return latest, kube.E(409, "Migration history is incomplete. Refresh and check for a pending transfer before retrying.")
}

func (q *runtimeReview) observeMigration(ctx context.Context, latest *virt.VirtualMachineInstanceMigration, state *virt.VirtualMachineInstanceMigrationState) {
	if latest == nil && state == nil {
		return
	}
	p := &client.MigrationProgress{Phase: "Running", CancelReason: "The matching migration request is unavailable."}
	if preferInstanceMigration(state, latest) {
		latest = nil
	}
	if latest == nil && state != nil {
		p.UID = string(state.MigrationUID)
	}
	if latest != nil {
		p.Name, p.UID, p.ResourceVersion = latest.Name, string(latest.UID), latest.ResourceVersion
		p.Phase = migrationPhase(latest.Status.Phase)
		p.RequestedHost = migrationNodeName(latest.Spec.AddedNodeSelector[v1.LabelHostname])
		if state == nil || state.MigrationUID != latest.UID || latest.UID == "" {
			state = latest.Status.MigrationState
			p.CancelReason = "Waiting for a matching migration on this instance."
		} else {
			p.CancelReason = cancelReason(q.instance, latest, state)
		}
		if finished := migrationFinished(latest); !finished.IsZero() {
			p.Finished = finished.UTC().Format(time.RFC3339)
		}
	}
	if state != nil {
		p.Source, p.Target = migrationNodeName(state.SourceNode), migrationNodeName(state.TargetNode)
		if state.Mode == virt.MigrationPreCopy || state.Mode == virt.MigrationPostCopy || state.Mode == virt.MigrationPaused {
			p.Mode = string(state.Mode)
		}
		if state.StartTimestamp != nil {
			p.Started = state.StartTimestamp.UTC().Format(time.RFC3339)
		}
		if state.EndTimestamp != nil && !state.EndTimestamp.IsZero() {
			p.Finished = state.EndTimestamp.UTC().Format(time.RFC3339)
		}
		switch {
		case state.AbortStatus == virt.MigrationAbortSucceeded:
			p.Phase = "Cancelled"
		case state.Failed:
			p.Phase = "Failed"
		case latest == nil && state.Completed:
			p.Phase = "Succeeded"
		}
	}
	p.Active = p.Phase != "Failed" && p.Phase != "Succeeded" && p.Phase != "Cancelled"
	if !p.Active {
		p.CancelReason = "Cancellation requires an active running transfer."
	}
	if p.Source == "" && p.Active {
		p.Source = q.Node
	}
	migrationStage(p, state)
	if latest != nil && p.Active && p.UID != "" {
		evidenceCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if api, err := kube.NewClients(q.base, q.http).CoreV1(); err == nil {
			pod := q.migrationLauncher(evidenceCtx, api, p.UID)
			observeMigrationLauncher(p, pod)
		}
	}
	q.Migration = p
	q.MigrationStatus = p.Phase
	if p.Source != "" && p.Target != "" {
		q.MigrationStatus += " · " + p.Source + " → " + p.Target
	}
}

func migrationNodeName(name string) string {
	if kube.Name(name) {
		return name
	}
	return ""
}

func migrationPhase(phase virt.VirtualMachineInstanceMigrationPhase) string {
	switch phase {
	case virt.MigrationPending, virt.MigrationScheduling, virt.MigrationScheduled, virt.MigrationPreparingTarget, virt.MigrationTargetReady,
		virt.MigrationRunning, virt.MigrationFailed, virt.MigrationSucceeded, virt.MigrationWaitingForSync, virt.MigrationSynchronizing:
		return string(phase)
	case "":
		return "Requested"
	default:
		return "Unknown"
	}
}

// A deleted request can leave its outcome on the instance. A different
// terminal request supersedes that state only when its evidence is newer.
func preferInstanceMigration(state *virt.VirtualMachineInstanceMigrationState, m *virt.VirtualMachineInstanceMigration) bool {
	if state == nil || m == nil || !m.IsFinal() || m.UID != "" && m.UID == state.MigrationUID {
		return false
	}
	if !state.Completed && !state.Failed && state.AbortStatus != virt.MigrationAbortSucceeded {
		return true
	}
	recorded := migrationFinished(m)
	if recorded.IsZero() {
		recorded = m.CreationTimestamp.Time
	}
	retained := state.EndTimestamp
	if retained.IsZero() {
		retained = state.StartTimestamp
	}
	return retained.IsZero() || !recorded.After(retained.Time)
}

func migrationFinished(m *virt.VirtualMachineInstanceMigration) time.Time {
	if !m.IsFinal() {
		return time.Time{}
	}
	if state := m.Status.MigrationState; state != nil && !state.EndTimestamp.IsZero() {
		return state.EndTimestamp.Time
	}
	var stamp time.Time
	for _, p := range m.Status.PhaseTransitionTimestamps {
		if p.Phase == m.Status.Phase && p.PhaseTransitionTimestamp.Time.After(stamp) {
			stamp = p.PhaseTransitionTimestamp.Time
		}
	}
	return stamp
}

func migrationStage(p *client.MigrationProgress, state *virt.VirtualMachineInstanceMigrationState) {
	switch p.Phase {
	case "Failed":
		p.Stage = "Transfer failed"
		if state != nil {
			p.Detail = migrationFailure(state.FailureReason)
		}
		if p.Detail == "" {
			p.Detail = "KubeVirt reported a failed transfer."
		}
		p.NextStep = "Verify the current host and guest connectivity. Open Diagnostics and compare source and destination launcher events before retrying."
	case "Succeeded":
		p.Stage = "Transfer completed"
		p.NextStep = "Verify the current host, guest connectivity and workload."
	case "Cancelled":
		p.Stage = "Cancellation confirmed"
		p.NextStep = "Verify the current host and guest workload before requesting another move."
	case "Scheduled", "PreparingTarget":
		p.Stage = "Preparing the destination launcher"
		p.NextStep = "Check destination launcher events if preparation stalls."
	case "TargetReady", "Running", "WaitingForSync", "Synchronizing":
		p.Stage = "Transferring the guest"
		p.NextStep = "Watch for guest handoff and verify the final host."
		if state != nil && (state.TargetNodeDomainDetected || state.TargetNodeDomainReadyTimestamp != nil) {
			p.Stage = "Guest detected on destination"
		}
	default:
		p.Stage = "Waiting for destination scheduling"
		p.NextStep = "Check destination scheduling or quota events if the request stays pending."
	}
	if p.Active && state != nil && (state.AbortRequested || state.AbortStatus == virt.MigrationAbortInProgress) {
		p.Stage = "Cancellation in progress"
		p.NextStep = "Wait for KubeVirt to report the outcome, then verify the current host."
	}
}

func migrationFailure(reason string) string {
	r := strings.ToLower(reason)
	switch {
	case strings.Contains(r, "failed to put registers"), strings.Contains(r, "could not set register"), strings.Contains(r, "demuxed regs"):
		return "KVM could not initialize guest CPU registers. Check the destination kernel and CPU topology."
	case strings.Contains(r, "client socket is closed"):
		return "The migration connection closed. Check both launchers for earlier failures."
	case strings.Contains(r, "unschedulable"), strings.Contains(r, "target unavailable"):
		return "The destination launcher could not be placed. Check the node, quota and scheduling events."
	case strings.Contains(r, "multi-attach"), strings.Contains(r, "mount"), strings.Contains(r, "persistentvolumeclaim"):
		return "The destination reported a possible storage attach or mount issue. Check the claim and CSI events."
	case strings.Contains(r, "timed out"), strings.Contains(r, "timeout"):
		return "The transfer timed out. Check destination preparation, migration network and bandwidth."
	default:
		return "KubeVirt reported a failed transfer."
	}
}

func observeMigrationLauncher(p *client.MigrationProgress, pod *v1.Pod) {
	if pod == nil {
		return
	}
	p.TargetPod = pod.Name
	if p.Target == "" {
		p.Target = migrationNodeName(pod.Spec.NodeName)
	}
	if p.Phase == "Requested" || p.Phase == "Pending" || p.Phase == "Scheduling" {
		for _, c := range pod.Status.Conditions {
			if c.Type == v1.PodScheduled && c.Status == v1.ConditionFalse && c.Reason == v1.PodReasonUnschedulable {
				p.Detail = "The scheduler cannot place the destination launcher yet. Check its events for capacity, affinity, taint or storage constraints."
				return
			}
		}
	}
}
