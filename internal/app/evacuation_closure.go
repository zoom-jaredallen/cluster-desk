package app

import (
	"cmp"
	"slices"

	"clusterdesk.local/clusterdesk/api/client"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Closure evidence authorizes one return-to-service action for a stopped run.
// The original completed steps retain their historical Pod and Node identities.
type evacuationClosureEvidence struct {
	PreviousReplacementUID string
	Pods                   []evacuationClosurePod
}

type evacuationClosurePod struct {
	UID, Revision, NodeUID, NodeRevision string
}

func (q *evacuationLive) completedFinding(rec *evacuationRecord) client.OperationFinding {
	_, f := q.inspectCompleted(rec, false)
	return f
}

func (q *evacuationLive) inspectCompleted(rec *evacuationRecord, allowClosure bool) ([]evacuationClosureEvidence, client.OperationFinding) {
	var evidence []evacuationClosureEvidence
	for i := range rec.Moves {
		m := &rec.Moves[i]
		if m.Step.Status != "completed" {
			continue
		}
		p, err := q.api.Pods(m.Step.Namespace).Get(q.ctx, m.Step.Replacement, meta.GetOptions{})
		gone := err != nil && storageReadState(err, false) == "missing" ||
			err == nil && diagnosticIdentity(p, m.Step.Namespace, m.Step.Replacement) && string(p.UID) != m.ReplacementUID
		if allowClosure && gone {
			proof, f := q.stoppedControllerEvidence(m)
			if f.Code != "" {
				return nil, f
			}
			evidence = append(evidence, proof)
			continue
		}
		if err != nil {
			return nil, evacuationReadFinding("completed-replacement", "Previously verified replacement", err)
		}
		if !diagnosticIdentity(p, m.Step.Namespace, m.Step.Replacement) || p.Spec.NodeName != m.Step.Destination || string(p.UID) != m.ReplacementUID {
			return nil, evacuationCompletedUnready()
		}
		_, f := q.completedPlacement(m, p, q.readOwner(p))
		if f.Code != "" {
			return nil, f
		}
	}
	return evidence, client.OperationFinding{}
}

func evacuationCompletedUnready() client.OperationFinding {
	return evacuationFinding("completed-workload-health", "An earlier replacement or application controller changed or has become unavailable.", "Verify the earlier workload and its live owner before continuing.")
}

func evacuationCompletedOwner(m *evacuationMove, owner evacuationOwner) bool {
	return owner.uid == m.Step.ControllerUid && owner.namespaceUID == m.NamespaceUID && owner.lineage == m.Lineage && owner.generation == m.WorkloadGeneration && len(owner.findings) == 0
}

func (q *evacuationLive) completedPlacement(m *evacuationMove, p *core.Pod, owner evacuationOwner) (evacuationClosurePod, client.OperationFinding) {
	var proof evacuationClosurePod
	if !evacuationReady(p) || !evacuationCompletedOwner(m, owner) {
		return proof, evacuationCompletedUnready()
	}
	dst, err := q.api.Nodes().Get(q.ctx, p.Spec.NodeName, meta.GetOptions{})
	if err != nil {
		return proof, evacuationReadFinding("completed-node", "Previously verified replacement node", err)
	}
	if !diagnosticIdentity(dst, "", p.Spec.NodeName) || dst.Name == m.Step.Destination && string(dst.UID) != m.DestinationUID || dst.Name == q.source.Name || len(evacuationNodeFindings(q.source, dst)) > 0 {
		return proof, evacuationFinding("completed-node-health", "An earlier workload's destination changed or became unavailable.", "Verify the destination node identity and readiness before continuing.")
	}
	evidence := q.s.protectionFor(m.NamespaceUID, m.WorkloadUID, m.WorkloadGeneration, len(m.Volumes))
	for _, v := range m.Volumes {
		if f := q.verifyAttachment(m, v, p, &evidence); f.Code != "" {
			return proof, f
		}
	}
	if f := q.endpointFinding(m, p); f.Code != "" {
		return proof, f
	}
	return evacuationClosurePod{UID: string(p.UID), Revision: p.ResourceVersion, NodeUID: string(dst.UID), NodeRevision: dst.ResourceVersion}, client.OperationFinding{}
}

func (q *evacuationLive) stoppedControllerEvidence(m *evacuationMove) (evacuationClosureEvidence, client.OperationFinding) {
	proof := evacuationClosureEvidence{PreviousReplacementUID: m.ReplacementUID}
	if m.WorkloadGeneration <= 0 || m.Lineage == "" || m.ReplacementUID == "" {
		return proof, evacuationCompletedUnready()
	}
	if err := q.checkNamespace(m); err != nil {
		return proof, evacuationReadFinding("closure-namespace", "Original namespace", err)
	}
	pods := q.controllerPods(m)
	if pods.state != "available" {
		return proof, evacuationFinding("closure-pods-"+pods.state, "The original controller's pod inventory is "+pods.state+".", "Restore complete workload visibility before reviewing return to service.")
	}
	var expected int32
	var active int
	names, uids := map[string]bool{}, map[string]bool{}
	for i := range pods.items {
		p := &pods.items[i]
		if diagnosticTerminal(p) {
			continue
		}
		if !evacuationReady(p) || string(p.UID) == m.ReplacementUID || names[p.Name] || uids[string(p.UID)] {
			return proof, evacuationCompletedUnready()
		}
		names[p.Name], uids[string(p.UID)] = true, true
		owner := q.readOwner(p)
		if !evacuationCompletedOwner(m, owner) {
			return proof, evacuationCompletedUnready()
		}
		expected = owner.replicas
		active++
		// StatefulSet claim and service evidence applies to the same stable
		// ordinal. ReplicaSets have no ordinal, so verify every current peer.
		if m.PodControllerKind == "StatefulSet" && p.Name != m.Step.Replacement {
			continue
		}
		services, f := q.selectedServices(p)
		if f.Code != "" {
			return proof, f
		}
		if !slices.Equal(services, m.Services) || !evacuationClosureClaimsMatch(p, m.Volumes) {
			return proof, evacuationFinding("closure-paths-changed", "The original controller's serving pods use different Service or volume paths from the recorded move.", "Inspect the workload's current Service and storage ownership.")
		}
		checked, f := q.completedPlacement(m, p, owner)
		if f.Code != "" {
			return proof, f
		}
		proof.Pods = append(proof.Pods, checked)
	}
	if expected < 1 || active != int(expected) || len(proof.Pods) == 0 {
		return proof, evacuationFinding("closure-replicas", "The original controller does not have its complete expected set of ready pods.", "Wait for the original controller to restore the workload before reviewing return to service.")
	}
	slices.SortFunc(proof.Pods, func(a, b evacuationClosurePod) int { return cmp.Compare(a.UID, b.UID) })
	return proof, client.OperationFinding{}
}

func evacuationClosureClaimsMatch(p *core.Pod, volumes []evacuationVolume) bool {
	claims := map[string]bool{}
	for _, v := range p.Spec.Volumes {
		switch {
		case v.PersistentVolumeClaim != nil:
			claims[v.PersistentVolumeClaim.ClaimName] = true
		case v.ConfigMap != nil || v.Secret != nil || v.Projected != nil || v.DownwardAPI != nil:
		default:
			return false
		}
	}
	if len(claims) != len(volumes) {
		return false
	}
	for _, v := range volumes {
		if !claims[v.Claim] {
			return false
		}
	}
	return true
}
