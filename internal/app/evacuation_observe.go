package app

import (
	"slices"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	discovery "k8s.io/api/discovery/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/labels"
)

const evacuationWait = 2 * time.Minute

func evacuationPause(rec *evacuationRecord, f client.OperationFinding) {
	if rec.Run.Status != "stopped" {
		rec.Run.Status = "paused"
	}
	rec.Run.Findings = []client.OperationFinding{f}
	rec.Run.NextAction = f.NextStep
}

func (q *evacuationLive) observe(rec *evacuationRecord) {
	if rec.SourceRetired {
		return
	}
	if !rec.Run.OriginallyCordoned {
		rec.Run.CordonOwned = q.ownsLiveCordon(rec)
	}
	if rec.PendingReturn && !q.source.Spec.Unschedulable && q.source.Annotations[evacuationCordonAnnotation] == "" {
		rec.PendingReturn = false
		rec.Run.Status, rec.Run.NextAction = "returned", "The node accepts new scheduling assignments."
		rec.Run.Findings = []client.OperationFinding{}
		return
	}
	if rec.PendingCordon && rec.Run.CordonOwned {
		rec.PendingCordon = false
	}
	if rec.Run.Status == "returned" || rec.Attempt == nil {
		return
	}
	attempt := rec.Attempt
	move := &rec.Moves[attempt.Index]
	if !q.source.Spec.Unschedulable || !rec.Run.OriginallyCordoned && !rec.Run.CordonOwned {
		rec.wait("paused", "The source cordon changed while the move was in flight.", "cordon-changed", "Inspect the node and current placement before resuming.")
		return
	}
	step := &move.Step
	if err := q.checkNamespace(move); err != nil {
		evacuationPause(rec, evacuationReadFinding("namespace", "Original namespace", err))
		return
	}
	source, err := q.api.Pods(step.Namespace).Get(q.ctx, step.Name, meta.GetOptions{})
	switch {
	case err != nil && storageReadState(err, false) != "missing":
		evacuationPause(rec, evacuationReadFinding("source-pod", "Source pod", err))
		return
	case err == nil && !diagnosticIdentity(source, step.Namespace, step.Name):
		rec.wait("paused", "The source pod response could not be verified.", "source-pod-identity", "Refresh live pod identity before resuming.")
		return
	case err == nil && string(source.UID) == step.UID && source.DeletionTimestamp == nil:
		expired := time.Since(time.Unix(attempt.At, 0)) >= evacuationWait
		if (attempt.Rejected || expired && source.ResourceVersion == attempt.Revision) && source.Spec.NodeName == rec.Run.Node && evacuationReady(source) {
			rec.Attempt = nil
			step.Status, step.Detail = "pending", "The original reviewed pod is still serving. A fresh review is required for another attempt."
			if rec.Run.Status != "stopped" {
				rec.Run.Status = "paused"
			}
			rec.Run.NextAction = "Review resume to retry the original pod."
			return
		}
		rec.wait("submitted", "The same pod still exists and Kubernetes has not confirmed termination.", "eviction-response", "Inspect the original pod and retry observation.")
		return
	}
	pods := q.controllerPods(move)
	if pods.state != "available" {
		evacuationPause(rec, evacuationFinding("replacement-"+pods.state, "Replacement pod inventory is "+pods.state+".", "Restore the original namespace's pod inventory access."))
		return
	}
	var replacements []*core.Pod
	for i := range pods.items {
		p := &pods.items[i]
		if p.DeletionTimestamp != nil || diagnosticTerminal(p) || string(p.UID) == step.UID || slices.Contains(attempt.Before, string(p.UID)) {
			continue
		}
		if move.PodControllerKind == "StatefulSet" && p.Name != step.Name {
			continue
		}
		replacements = append(replacements, p)
	}
	if len(replacements) != 1 {
		rec.wait("waiting-for-replacement", "The source move has not produced one identifiable replacement.", "replacement-pending", "Wait for the original controller to create the replacement.")
		if len(replacements) > 1 {
			rec.wait("paused", "More than one new pod matches the original controller.", "replacement-ambiguous", "Inspect the concurrent rollout or scale change before resuming.")
		}
		return
	}
	p := replacements[0]
	step.Replacement = p.Name
	if p.Spec.NodeName == "" {
		rec.wait("waiting-for-replacement", "The replacement is waiting for the scheduler.", "replacement-scheduling", "Inspect scheduling and storage events for the replacement.")
		return
	}
	if p.Spec.NodeName == rec.Run.Node {
		rec.wait("paused", "The replacement landed on the node under maintenance.", "replacement-source", "Review the replacement's scheduling settings.")
		return
	}
	dst, err := q.api.Nodes().Get(q.ctx, p.Spec.NodeName, meta.GetOptions{})
	if err != nil {
		evacuationPause(rec, evacuationReadFinding("replacement-node", "Replacement node", err))
		return
	}
	if !diagnosticIdentity(dst, "", p.Spec.NodeName) || len(evacuationNodeFindings(q.source, dst)) > 0 || dst.Name == step.Destination && string(dst.UID) != move.DestinationUID {
		rec.wait("paused", "The replacement landed on a node that does not pass current identity and readiness checks.", "replacement-node", "Inspect replacement placement before continuing.")
		return
	}
	evidence := q.s.protectionFor(move.NamespaceUID, move.WorkloadUID, move.WorkloadGeneration, len(move.Volumes))
	for _, v := range move.Volumes {
		if finding := q.verifyAttachment(move, v, p, &evidence); finding.Code != "" {
			rec.wait("waiting-for-storage", finding.Message, finding.Code, finding.NextStep)
			return
		}
	}
	if !evacuationReady(p) {
		rec.wait("waiting-for-replacement", "The replacement is assigned and its known volumes passed attachment checks. Its Ready condition is pending.", "replacement-readiness", "Wait for the replacement pod to become Ready.")
		return
	}
	owner := q.readOwner(p)
	if owner.uid != step.ControllerUid || owner.namespaceUID != move.NamespaceUID || owner.lineage != move.Lineage || owner.generation != move.WorkloadGeneration || len(owner.findings) > 0 {
		rec.wait("waiting-for-replacement", "The replacement is Ready. Its original controller has yet to confirm stable available replicas.", "replacement-controller", "Wait for the same controller to confirm available replicas. Review concurrent changes.")
		return
	}
	if finding := q.endpointFinding(move, p); finding.Code != "" {
		rec.wait("waiting-for-replacement", finding.Message, finding.Code, finding.NextStep)
		return
	}
	step.Status, step.Destination, step.Detail = "completed", dst.Name, "The replacement is Ready on another node. Required volume attachment and Service endpoint checks passed."
	move.DestinationUID = string(dst.UID)
	move.ReplacementUID = string(p.UID)
	rec.Attempt = nil
	rec.Run.Findings = []client.OperationFinding{}
	if rec.Run.Status != "stopped" {
		rec.Run.Status = "paused"
	}
	rec.Run.NextAction = "Review resume to check the remaining workloads."
}

func (q *evacuationLive) ownsLiveCordon(rec *evacuationRecord) bool { return rec.ownsCordon(q.source) }

func (rec *evacuationRecord) wait(status, detail, code, next string) {
	if rec.Attempt != nil {
		step := &rec.Moves[rec.Attempt.Index].Step
		step.Status, step.Detail = status, detail
	}
	evacuationPause(rec, evacuationFinding(code, detail, next))
}

func (q *evacuationLive) checkNamespace(move *evacuationMove) error {
	ns, err := q.namespace(move.Step.Namespace)
	if err != nil {
		return err
	}
	if string(ns.UID) != move.NamespaceUID {
		return kube.E(409, "The original namespace identity changed.")
	}
	return nil
}

func (q *evacuationLive) controllerPods(move *evacuationMove) diagnosticList[core.Pod] {
	ns := move.Step.Namespace
	return diagnosticPodList(q.ctx, q.api, diagnosticAccess{scopes: []string{ns}}, fields.Everything(), func(*core.Pod) bool { return true }, func(pods []core.Pod) []core.Pod {
		kept := []core.Pod{}
		for _, pod := range evacuationProjectPods(pods) {
			ref := meta.GetControllerOf(&pod)
			if ref != nil && ref.APIVersion == "apps/v1" && ref.Kind == move.PodControllerKind && ref.Name == move.PodControllerName && string(ref.UID) == move.PodControllerUID {
				kept = append(kept, pod)
			}
		}
		return kept
	})
}

func (q *evacuationLive) verifyAttachment(move *evacuationMove, v evacuationVolume, p *core.Pod, evidence *protectionDecision) client.OperationFinding {
	identity := evacuationFinding("storage-identity", "The replacement volume cannot be tied to the reviewed claim and bound volume.", "Inspect PVC identity and binding before continuing.")
	if !slices.ContainsFunc(p.Spec.Volumes, func(m core.Volume) bool {
		return m.PersistentVolumeClaim != nil && m.PersistentVolumeClaim.ClaimName == v.Claim
	}) {
		return identity
	}
	claim, err := q.api.PersistentVolumeClaims(move.Step.Namespace).Get(q.ctx, v.Claim, meta.GetOptions{})
	if err != nil {
		return evacuationReadFinding("claim", "Replacement claim", err)
	}
	if !diagnosticIdentity(claim, move.Step.Namespace, v.Claim) || string(claim.UID) != v.ClaimUID || claim.Spec.VolumeName != v.Volume || claim.Status.Phase != core.ClaimBound || claim.DeletionTimestamp != nil {
		return identity
	}
	pv, err := q.api.PersistentVolumes().Get(q.ctx, v.Volume, meta.GetOptions{})
	if err != nil {
		return evacuationReadFinding("volume", "Replacement volume", err)
	}
	if !diagnosticIdentity(pv, "", v.Volume) || string(pv.UID) != v.VolumeUID || pv.DeletionTimestamp != nil || pv.Status.Phase != core.VolumeBound || pv.Spec.CSI == nil || pv.Spec.CSI.Driver != v.Driver || pv.Spec.CSI.VolumeHandle != v.Handle || pv.Spec.ClaimRef == nil || pv.Spec.ClaimRef.Namespace != move.Step.Namespace || pv.Spec.ClaimRef.Name != v.Claim || string(pv.Spec.ClaimRef.UID) != v.ClaimUID {
		return identity
	}
	if !evidence.verified(q.ctx, v.ClaimUID) {
		return evacuationFinding("restore-evidence", "Verified recovery evidence is no longer available for this claim.", "Recheck the application's tested recovery point.")
	}
	_, attached, finding := q.longhorn(v, p.Spec.NodeName)
	if finding.Code != "" {
		return finding
	}
	csi := q.storageAttached(v, p.Spec.NodeName)
	if q.attachments != nil && q.attachments.state != "available" {
		return evacuationFinding("volume-attachments-"+q.attachments.state, "CSI attachment evidence is "+q.attachments.state+".", "Check visibility of Kubernetes VolumeAttachments.")
	}
	if !attached || !csi {
		return evacuationFinding("storage-pending", "The replacement is waiting for verified storage attachment on its node.", "Wait for CSI attachment and healthy Longhorn status before taking the source offline.")
	}
	return client.OperationFinding{}
}

func (q *evacuationLive) endpointFinding(move *evacuationMove, p *core.Pod) client.OperationFinding {
	if len(move.Services) == 0 {
		return client.OperationFinding{}
	}
	api, err := q.c.DiscoveryV1()
	if err != nil {
		return evacuationReadFinding("endpoints", "EndpointSlice", err)
	}
	for _, path := range move.Services {
		svc, err := q.api.Services(move.Step.Namespace).Get(q.ctx, path.Name, meta.GetOptions{})
		if err != nil {
			return evacuationReadFinding("service", "Application Service", err)
		}
		if !diagnosticIdentity(svc, move.Step.Namespace, path.Name) || string(svc.UID) != path.UID || svc.DeletionTimestamp != nil || len(svc.Spec.Selector) == 0 || !labels.SelectorFromSet(svc.Spec.Selector).Matches(labels.Set(p.Labels)) {
			return evacuationFinding("service-identity", "An application Service has changed since the reviewed move.", "Inspect the Service and current route owner.")
		}
		filter := labels.Set{discovery.LabelServiceName: path.Name}.String()
		list := diagnosticRead(q.ctx, []string{move.Step.Namespace}, meta.ListOptions{LabelSelector: filter}, func(ns string, o meta.ListOptions) ([]discovery.EndpointSlice, string, error) {
			page, err := api.EndpointSlices(ns).List(q.ctx, o)
			if err != nil {
				return nil, "", err
			}
			for i := range page.Items {
				if !diagnosticIdentity(&page.Items[i], ns, "") || page.Items[i].Labels[discovery.LabelServiceName] != path.Name {
					return nil, "", kube.E(502, "Invalid EndpointSlice identity.")
				}
			}
			return page.Items, page.Continue, nil
		})
		if list.state != "available" {
			return evacuationFinding("endpoints-"+list.state, "EndpointSlice evidence is "+list.state+".", "Restore access to the application's endpoint inventory.")
		}
		verified := false
		for _, slice := range list.items {
			ref := meta.GetControllerOf(&slice)
			if ref == nil || ref.APIVersion != "v1" || ref.Kind != "Service" || ref.Name != path.Name || string(ref.UID) != path.UID || slice.DeletionTimestamp != nil {
				continue
			}
			for _, ep := range slice.Endpoints {
				pod := ep.TargetRef
				if pod != nil && pod.Kind == "Pod" && (pod.APIVersion == "v1" || pod.APIVersion == "") && pod.UID == p.UID && pod.Name == p.Name && pod.Namespace == p.Namespace && len(ep.Addresses) > 0 &&
					ep.Conditions.Ready != nil && *ep.Conditions.Ready && (ep.Conditions.Serving == nil || *ep.Conditions.Serving) && (ep.Conditions.Terminating == nil || !*ep.Conditions.Terminating) {
					verified = true
				}
			}
		}
		if !verified {
			return evacuationFinding("endpoint-pending", "A reviewed Service does not yet have a Ready endpoint for this pod.", "Wait for EndpointSlice reconciliation before moving another pod.")
		}
	}
	return client.OperationFinding{}
}
