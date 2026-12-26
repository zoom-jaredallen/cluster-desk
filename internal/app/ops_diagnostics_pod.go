package app

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
	scheduling "k8s.io/component-helpers/scheduling/corev1"
	"k8s.io/component-helpers/scheduling/corev1/nodeaffinity"
	"k8s.io/klog/v2"
)

func (s *Server) diagnosticPod(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	ns := r.URL.Query().Get("namespace")
	if ns == "" {
		return kube.E(400, "Select the pod's namespace.")
	}
	access, err := s.operationsAccess(r, ns)
	if err != nil {
		return err
	}
	name, uid, err := diagnosticSelection(r)
	if err != nil {
		return err
	}
	api, err := kube.NewClients(s.Cluster.Base, h).CoreV1()
	if err != nil {
		return diagnosticReadError(err, "Could not open the pod inventory.")
	}
	ctx := r.Context()
	p, err := api.Pods(ns).Get(ctx, name, meta.GetOptions{})
	if err != nil {
		return diagnosticReadError(err, "Could not read the pod.")
	}
	if !diagnosticIdentity(p, ns, name) {
		return kube.E(502, "Unexpected pod identity.")
	}
	if uid != "" && uid != string(p.UID) {
		return kube.E(409, "The pod was replaced. Reopen it from the directory.")
	}
	requests := diagnosticRequests(p)
	out := client.OperationPodDetail{
		Pod: diagnosticPodSummary(p), Conditions: diagnosticPodConditions(p), Requests: diagnosticCapacity(nil, requests, true),
		PodCoverage: access.coverage, NodesState: "available", CapacityState: "available", Candidates: []client.OperationCandidate{},
		Findings: diagnosticPodFindings(p),
	}
	var wait sync.WaitGroup
	wait.Go(func() {
		events := diagnosticEventList(ctx, api, access, p)
		out.EventsState, out.Events = events.state, events.items
	})
	if diagnosticCheckPlacement(p) {
		wait.Go(func() {
			nodes := diagnosticNodeList(ctx, api)
			out.NodesState = nodes.state
			usage := map[string]core.ResourceList{}
			out.CapacityState = "unavailable"
			if access.coverage == "cluster" && len(nodes.items) > 0 {
				pods := assignedPodPages(ctx, api, diagnosticAccess{scopes: []string{""}, coverage: access.coverage}, func(page []core.Pod) []map[string]core.ResourceList {
					return []map[string]core.ResourceList{diagnosticUsage(page)}
				})
				out.CapacityState = pods.state
				for _, page := range pods.items {
					mergeUsage(usage, page)
				}
			}
			for i := range nodes.items {
				node := &nodes.items[i]
				out.Candidates = append(out.Candidates, diagnosticCandidate(p, node, requests, usage[node.Name]))
			}
			slices.SortFunc(out.Candidates, func(a, b client.OperationCandidate) int { return strings.Compare(a.Node, b.Node) })
		})
	}
	wait.Wait()
	return diagnosticOutput(ctx, w, out)
}

func diagnosticPodConditions(p *core.Pod) []client.OperationCondition {
	out := []client.OperationCondition{}
	for _, c := range p.Status.Conditions {
		switch c.Type {
		case core.PodScheduled, core.PodReady, core.ContainersReady, core.PodInitialized, core.PodReadyToStartContainers, core.DisruptionTarget, core.PodResizePending, core.PodResizeInProgress:
			out = append(out, diagnosticCondition(string(c.Type), c.Status, c.LastTransitionTime))
		}
	}
	return out
}

func diagnosticCheckPlacement(p *core.Pod) bool {
	return p.Spec.NodeName == "" && p.DeletionTimestamp == nil && !diagnosticTerminal(p) &&
		(p.Spec.SchedulerName == "" || p.Spec.SchedulerName == core.DefaultSchedulerName)
}

func diagnosticPodFindings(p *core.Pod) []client.OperationFinding {
	out := []client.OperationFinding{}
	if p.Spec.NodeName != "" {
		if p.Status.Phase == core.PodPending {
			out = append(out, diagnosticFinding("assigned", "unknown", "The pod already has a node assignment.",
				"Check volume setup, image pulls and initialization in recent events."))
		}
		return out
	}
	if len(p.Spec.SchedulingGates) > 0 {
		out = append(out, diagnosticFinding("scheduling-gated", "blocker", "A scheduling gate is holding this pod.",
			"Check the workload or controller responsible for clearing its scheduling gates."))
	}
	if p.Spec.SchedulerName != "" && p.Spec.SchedulerName != core.DefaultSchedulerName {
		out = append(out, diagnosticFinding("custom-scheduler", "unknown", "The pod selects a different scheduler profile.",
			"Check that scheduler's configuration and its recent events."))
	}
	if p.Spec.RuntimeClassName != nil {
		out = append(out, diagnosticFinding("runtime-class", "unknown", "The RuntimeClass handler was not verified.",
			"Check the RuntimeClass and installed container runtime handlers on the intended nodes."))
	}
	if a := p.Spec.Affinity; a != nil && (a.PodAffinity != nil && len(a.PodAffinity.RequiredDuringSchedulingIgnoredDuringExecution) > 0 ||
		a.PodAntiAffinity != nil && len(a.PodAntiAffinity.RequiredDuringSchedulingIgnoredDuringExecution) > 0) {
		out = append(out, diagnosticFinding("pod-affinity", "unknown", "Required pod affinity or anti-affinity was not evaluated.",
			"Check matching pods and topology labels on the intended nodes."))
	}
	// Other pods may also impose anti-affinity against this pod. That and
	// scheduler profile policy remain outside a point-in-time API read.
	for _, c := range p.Spec.TopologySpreadConstraints {
		if c.WhenUnsatisfiable == core.DoNotSchedule {
			out = append(out, diagnosticFinding("topology", "unknown", "Required topology spread was not evaluated.",
				"Check topology labels and how matching replicas are spread across domains."))
			break
		}
	}
	for _, v := range p.Spec.Volumes {
		if v.PersistentVolumeClaim != nil || v.Ephemeral != nil || v.CSI != nil {
			out = append(out, diagnosticFinding("storage", "unknown", "Volume binding and storage topology were not verified.",
				"Check bound claims, StorageClass binding mode and volume node affinity before changing placement."))
			break
		}
	}
	if len(p.Spec.ResourceClaims) > 0 {
		out = append(out, diagnosticFinding("device-claims", "unknown", "Dynamic resource allocation was not evaluated.",
			"Check ResourceClaim allocation and device availability."))
	}
	for _, c := range slices.Concat(p.Spec.Containers, p.Spec.InitContainers) {
		if slices.ContainsFunc(c.Ports, func(port core.ContainerPort) bool { return port.HostPort > 0 }) {
			out = append(out, diagnosticFinding("host-ports", "unknown", "Host port availability was not verified.",
				"Check for another pod requesting the same host port on the intended node."))
			break
		}
	}
	return out
}

func diagnosticFinding(code, state, message, next string) client.OperationFinding {
	return client.OperationFinding{Code: code, State: state, Message: message, NextStep: next}
}

func diagnosticCandidate(p *core.Pod, n *core.Node, requests, used core.ResourceList) client.OperationCandidate {
	summary := diagnosticNodeSummary(n)
	out := client.OperationCandidate{Node: n.Name, UID: string(n.UID), Architecture: summary.Architecture, Findings: []client.OperationFinding{}}
	archMismatch, otherMismatch := false, false
	for key, value := range p.Spec.NodeSelector {
		got, exists := n.Labels[key]
		if !exists || got != value {
			if key == core.LabelArchStable || key == "beta.kubernetes.io/arch" {
				archMismatch = true
			} else {
				otherMismatch = true
			}
		}
	}
	if archMismatch {
		out.Findings = append(out.Findings, diagnosticFinding("architecture", "blocker", "The node's architecture label does not match the pod selector.",
			"Check the workload's architecture selector and confirm its image supports the intended node architecture."))
	}
	if otherMismatch {
		out.Findings = append(out.Findings, diagnosticFinding("node-selector", "blocker", "One or more required node labels do not match.",
			"Check the workload's node selector against the intended nodes' labels."))
	}
	if a := p.Spec.Affinity; a != nil && a.NodeAffinity != nil && a.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution != nil {
		selector := nodeaffinity.NewLazyErrorNodeSelector(a.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution)
		match, err := selector.Match(n)
		switch {
		case err != nil:
			out.Findings = append(out.Findings, diagnosticFinding("node-affinity", "unknown", "Required node affinity could not be evaluated.",
				"Check the workload's node affinity rules."))
		case !match:
			out.Findings = append(out.Findings, diagnosticFinding("node-affinity", "blocker", "No required node affinity term matched.",
				"Check the rules against the intended nodes' labels and names."))
		}
	}
	unschedulable := core.Taint{Key: core.TaintNodeUnschedulable, Effect: core.TaintEffectNoSchedule}
	if n.Spec.Unschedulable && !scheduling.TolerationsTolerateTaint(klog.Background(), p.Spec.Tolerations, &unschedulable, false) {
		out.Findings = append(out.Findings, diagnosticFinding("cordoned", "blocker", "The node is cordoned.",
			"Confirm the host is ready for new workloads before uncordoning it."))
	}
	if _, blocked := scheduling.FindMatchingUntoleratedTaint(klog.Background(), n.Spec.Taints, p.Spec.Tolerations, func(t *core.Taint) bool {
		return t.Effect == core.TaintEffectNoSchedule || t.Effect == core.TaintEffectNoExecute
	}, false); blocked {
		out.Findings = append(out.Findings, diagnosticFinding("taint", "blocker", "A hard taint has no matching toleration.",
			"Inspect the node's taints. Add a toleration only if the workload should run on that node."))
	}
	if summary.Ready != "Ready" {
		out.Findings = append(out.Findings, diagnosticFinding("node-readiness", "unknown", "The node has no current Ready status.",
			"Check node conditions and taints."))
	}
	out.Findings = append(out.Findings, diagnosticResourceFindings(n, requests, used)...)
	return out
}

func diagnosticResourceFindings(n *core.Node, requests, used core.ResourceList) []client.OperationFinding {
	out := []client.OperationFinding{}
	unknown := false
	for _, name := range slices.Sorted(maps.Keys(requests)) {
		want := requests[name]
		if want.Sign() <= 0 {
			continue
		}
		available, observed := n.Status.Allocatable[name]
		if !observed {
			unknown = true
			continue
		}
		want = want.DeepCopy()
		want.Add(used[name])
		if want.Cmp(diagnosticSchedulerQuantity(name, available)) <= 0 {
			continue
		}
		code, resource := "insufficient-resource", string(name)
		switch name {
		case core.ResourceCPU:
			code, resource = "insufficient-cpu", "CPU"
		case core.ResourceMemory:
			code, resource = "insufficient-memory", "memory"
		case core.ResourceEphemeralStorage:
			code, resource = "insufficient-ephemeral-storage", "ephemeral storage"
		case core.ResourcePods:
			code, resource = "pod-slots", "pod slots"
		}
		state := "blocker"
		if code == "insufficient-resource" && strings.Contains(string(name), "/") {
			state = "unknown" // Resource routing can depend on the scheduler profile or DRA.
		}
		out = append(out, diagnosticFinding(code, state, "The pod needs more "+resource+" than remains allocatable for the requests observed.",
			"Check the workload's requests and compare available capacity on eligible nodes."))
	}
	if unknown {
		out = append(out, diagnosticFinding("unreported-capacity", "unknown", "The node does not report allocatable values for all requested resources.",
			"Check whether the intended node advertises those resources."))
	}
	return out
}

// assignedPodPages keeps pending-pod checks and change previews on the same
// definition of scheduler demand. Project each page before reading the next.
func assignedPodPages[T any](ctx context.Context, api coreclient.CoreV1Interface, access diagnosticAccess, project func([]core.Pod) []T) diagnosticList[T] {
	selector := fields.AndSelectors(fields.OneTermNotEqualSelector("spec.nodeName", ""),
		fields.OneTermNotEqualSelector("status.phase", string(core.PodSucceeded)),
		fields.OneTermNotEqualSelector("status.phase", string(core.PodFailed)))
	return diagnosticPodList(ctx, api, access, selector, func(p *core.Pod) bool { return p.Spec.NodeName != "" && !diagnosticTerminal(p) }, project)
}
