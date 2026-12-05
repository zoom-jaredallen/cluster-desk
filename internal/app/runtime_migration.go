package app

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	v1 "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	nodeaffinity "k8s.io/component-helpers/scheduling/corev1/nodeaffinity"
	"k8s.io/klog/v2"
	virt "kubevirt.io/api/core/v1"
)

const migrationEvidenceTimeout = 5 * time.Second

func (q *runtimeReview) targets(ctx context.Context, move client.MigrationRequest) (map[string]string, error) {
	isWrite := move.Node != ""
	blocked := migrationEligibility(q.instance)
	if blocked != nil && isWrite {
		return nil, blocked
	}
	permission := q.allowed(ctx, "migrate")
	if permission != nil {
		permission = diagnosticReadError(permission, "Cannot verify permission to update virtualmachines/migrate for this VM.")
	}
	if permission != nil && isWrite {
		return nil, permission
	}
	api, err := kube.NewClients(q.base, q.http).CoreV1()
	if err != nil {
		return nil, diagnosticReadError(err, "Cannot open the Kubernetes node and volume APIs.")
	}

	evidenceCtx, cancel := context.WithTimeout(ctx, migrationEvidenceTimeout)
	defer cancel()
	if blocked != nil {
		_, checks := q.migrationVolumes(evidenceCtx, api)
		q.MigrationChecks = append(q.MigrationChecks, checks...)
		return nil, blocked
	}
	nodes := diagnosticRead(evidenceCtx, []string{""}, meta.ListOptions{}, func(_ string, opts meta.ListOptions) ([]v1.Node, string, error) {
		p, err := api.Nodes().List(evidenceCtx, opts)
		if err != nil {
			return nil, "", err
		}
		for j := range p.Items {
			p.Items[j].Status.Images = nil
			p.Items[j].ManagedFields = nil
			p.Items[j].Annotations = nil
		}
		return p.Items, p.Continue, nil
	})
	if nodes.state == "denied" {
		return nil, kube.E(http.StatusForbidden, "Node inventory requires permission to list nodes.")
	}
	if nodes.state != "available" {
		return nil, kube.E(http.StatusConflict, "Complete node inventory is unavailable. Refresh before choosing a destination.")
	}
	hosts := map[string]int{}
	var source *v1.Node
	seenNodes := map[string]bool{}
	for j := range nodes.items {
		n := &nodes.items[j]
		if !kube.Name(n.Name) || n.UID == "" || seenNodes[n.Name] {
			return nil, kube.E(409, "Cannot verify node identities. Refresh before choosing a destination.")
		}
		seenNodes[n.Name] = true
		hosts[n.Labels[v1.LabelHostname]]++
		if n.Name == q.Node {
			source = n
		}
	}
	if source == nil || source.DeletionTimestamp != nil || !sameArchitecture(source, q.Architecture) {
		return nil, kube.E(409, "Cannot verify a matching Linux guest and source host architecture.")
	}
	volumes, checks := q.migrationVolumes(evidenceCtx, api)
	q.MigrationChecks = append(q.MigrationChecks, checks...)
	for _, check := range checks {
		if check.State == "blocked" {
			blocked = kube.E(409, check.Detail)
			if isWrite {
				return nil, blocked
			}
			break
		}
	}
	launcher := q.migrationLauncher(evidenceCtx, api, "")
	hardware, hardwareCheck := q.migrationHardware(source, launcher)
	q.MigrationChecks = append(q.MigrationChecks, hardwareCheck...)
	slices.SortFunc(nodes.items, func(a, b v1.Node) int { return strings.Compare(a.Name, b.Name) })
	destinationReads := 0
	for j := range nodes.items {
		n := &nodes.items[j]
		if n.Name == q.Node || isWrite && (n.Name != move.Node || string(n.UID) != move.NodeUID) {
			continue
		}
		hostname := n.Labels[v1.LabelHostname]
		target := client.MigrationTarget{Name: n.Name, UID: string(n.UID), Architecture: n.Status.NodeInfo.Architecture}
		target.Reason = q.targetReason(n, hostname != "" && hosts[hostname] == 1, hardware)
		useExtraReads := destinationReads < 8
		if target.Reason == "" {
			destinationReads++
			target.Checks = q.migrationStorageOn(evidenceCtx, n, volumes, useExtraReads)
			for _, check := range target.Checks {
				if check.State == "blocked" && target.Reason == "" {
					target.Reason = check.Detail
				}
			}
		}
		if target.Reason == "" && blocked != nil {
			target.Reason = runtimeReason(blocked)
		}
		if target.Reason == "" {
			if targetCheck := migrationLauncherPlacement(n, launcher); targetCheck != nil {
				target.Checks = append(target.Checks, *targetCheck)
			}
			if !isWrite {
				// Capacity is based on the running launcher. A target template,
				// allocations and device topology can change before admission.
				useCapacity := q.migrationClusterCapacity && useExtraReads
				target.Checks = append(target.Checks, migrationCapacity(evidenceCtx, api, n, launcher, useCapacity)...)
			}
		}
		if isWrite {
			if target.Reason != "" {
				return nil, kube.E(409, target.Reason)
			}
			return map[string]string{v1.LabelHostname: hostname, v1.LabelArchStable: q.Architecture}, nil
		}
		if p := q.Migration; p != nil && p.Phase == "Failed" && p.Target == n.Name {
			target.Warnings = append(target.Warnings, "The last recorded migration for this instance failed on a move to this node name. Check the migration result and guest diagnostics before retrying.")
		}
		if kernel := n.Status.NodeInfo.KernelVersion; kernel != "" && source.Status.NodeInfo.KernelVersion != "" && kernel != source.Status.NodeInfo.KernelVersion {
			target.Warnings = append(target.Warnings, "The source runs kernel "+source.Status.NodeInfo.KernelVersion+" and the destination runs "+kernel+". Verify guest CPU and KVM compatibility.")
		}
		q.Targets = append(q.Targets, target)
	}
	if isWrite {
		return nil, kube.E(409, "The destination changed. Review the available nodes again.")
	}
	if permission != nil {
		return nil, permission
	}
	if !slices.ContainsFunc(q.Targets, func(t client.MigrationTarget) bool { return t.Reason == "" }) {
		return nil, kube.E(409, "No other node passed the migration checks.")
	}
	return nil, nil
}

func migrationEligibility(i *virt.VirtualMachineInstance) error {
	for _, c := range i.Status.Conditions {
		if c.Type != virt.VirtualMachineInstanceIsMigratable {
			continue
		}
		if c.Status == v1.ConditionTrue {
			return nil
		}
		reason := "Check guest Diagnostics for storage, network and hardware constraints."
		switch c.Reason {
		case virt.VirtualMachineInstanceReasonDisksNotMigratable, virt.VirtualMachineInstanceReasonHotplugNotMigratable, virt.VirtualMachineInstanceReasonVirtIOFSNotMigratable:
			reason = "Review the guest's storage and active attachments."
		case virt.VirtualMachineInstanceReasonInterfaceNotMigratable:
			reason = "Check whether each guest network binding supports migration."
		case virt.VirtualMachineInstanceReasonHostDeviceNotMigratable, virt.VirtualMachineInstanceReasonCPUModeNotMigratable, virt.VirtualMachineInstanceReasonNoTSCFrequencyMigratable,
			virt.VirtualMachineInstanceReasonSEVNotMigratable, virt.VirtualMachineInstanceReasonTDXNotMigratable:
			reason = "Review the guest's CPU mode, hardware devices and host requirements."
		}
		return kube.E(409, "KubeVirt reports that the running guest cannot migrate. "+reason)
	}
	return kube.E(409, "Waiting for KubeVirt to report LiveMigratable=True.")
}

func sameArchitecture(n *v1.Node, arch string) bool {
	info := n.Status.NodeInfo
	return arch != "" && info.OperatingSystem == "linux" && info.Architecture == arch && n.Labels[v1.LabelArchStable] == arch
}

func (q *runtimeReview) targetReason(n *v1.Node, unique bool, hardware map[string]string) string {
	if !sameArchitecture(n, q.Architecture) {
		return "Host architecture or Linux platform does not match the running guest."
	}
	if !unique {
		return "A unique kubernetes.io/hostname label is required."
	}
	if n.UID == "" || n.DeletionTimestamp != nil || n.Spec.Unschedulable || n.Labels[virt.NodeSchedulable] != "true" || !slices.ContainsFunc(n.Status.Conditions, func(c v1.NodeCondition) bool { return c.Type == v1.NodeReady && c.Status == v1.ConditionTrue }) {
		return "Node is unavailable or unschedulable for KubeVirt."
	}
	spec := &q.instance.Spec
	if cpu := spec.Domain.CPU; cpu != nil {
		if cpu.DedicatedCPUPlacement && n.Labels[virt.CPUManager] != "true" {
			return "Dedicated CPU placement requires the destination to advertise CPU Manager."
		}
		if cpu.Realtime != nil && n.Labels[virt.RealtimeLabel] != "true" {
			return "The destination does not advertise KubeVirt real-time support."
		}
		switch cpu.Model {
		case "", virt.CPUModeHostModel, virt.CPUModeHostPassthrough:
		default:
			if n.Labels[virt.CPUModelLabel+cpu.Model] != "true" {
				return "Node does not advertise CPU model " + cpu.Model + "."
			}
		}
		for _, feature := range cpu.Features {
			if (feature.Policy == "require" || feature.Policy == "") && n.Labels[virt.CPUFeatureLabel+feature.Name] != "true" {
				return "Node does not advertise required CPU feature " + feature.Name + "."
			}
		}
	}
	if !labels.SelectorFromSet(hardware).Matches(labels.Set(n.Labels)) {
		return "The destination does not advertise the source CPU model, vendor or features required for migration."
	}
	pod := &v1.Pod{Spec: v1.PodSpec{NodeSelector: spec.NodeSelector, Affinity: spec.Affinity}}
	matches, err := nodeaffinity.GetRequiredNodeAffinity(pod).Match(n)
	if err != nil || !matches {
		return "The running instance's node selector or required affinity excludes this node."
	}
	for _, t := range n.Spec.Taints {
		if (t.Effect == v1.TaintEffectNoSchedule || t.Effect == v1.TaintEffectNoExecute) && !slices.ContainsFunc(spec.Tolerations, func(tol v1.Toleration) bool { return tol.ToleratesTaint(klog.Background(), &t, false) }) {
			return "The instance does not tolerate the " + t.Key + " taint."
		}
	}
	return ""
}

func requiredAffinityMatches(a *v1.Affinity, n *v1.Node) bool {
	matches, err := nodeaffinity.GetRequiredNodeAffinity(&v1.Pod{Spec: v1.PodSpec{Affinity: a}}).Match(n)
	return err == nil && matches
}
