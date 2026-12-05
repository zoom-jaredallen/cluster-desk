package app

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	v1 "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/labels"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
	nodeaffinity "k8s.io/component-helpers/scheduling/corev1/nodeaffinity"
	virt "kubevirt.io/api/core/v1"
)

func migrationCheck(name, state, detail string) client.MigrationCheck {
	return client.MigrationCheck{Name: name, State: state, Detail: detail}
}

func (q *runtimeReview) migrationLauncher(ctx context.Context, api coreclient.CoreV1Interface, migrationUID string) *v1.Pod {
	selector := labels.Set{virt.CreatedByLabel: q.InstanceUID}
	if migrationUID != "" {
		selector[virt.MigrationJobLabel] = migrationUID
	}
	page, err := api.Pods(q.ns).List(ctx, meta.ListOptions{Limit: 32, LabelSelector: selector.AsSelector().String()})
	if err != nil || page.Continue != "" || len(page.Items) > 32 {
		return nil
	}
	var found *v1.Pod
	for i := range page.Items {
		p := &page.Items[i]
		owner := meta.GetControllerOf(p)
		if p.Namespace != q.ns || !kube.Name(p.Name) || p.UID == "" || p.Labels[virt.AppLabel] != "virt-launcher" ||
			!selector.AsSelector().Matches(labels.Set(p.Labels)) || owner == nil ||
			owner.Kind != "VirtualMachineInstance" || owner.Name != q.name || owner.UID != q.instance.UID {
			continue
		}
		if migrationUID == "" {
			if p.Spec.NodeName != q.Node || p.Status.Phase != v1.PodRunning || p.DeletionTimestamp != nil {
				continue
			}
			if active := q.instance.Status.ActivePods; len(active) > 0 && active[p.UID] != q.Node {
				continue
			}
		}
		if found != nil {
			return nil
		}
		found = p
	}
	return found
}

func (q *runtimeReview) migrationHardware(source *v1.Node, launcher *v1.Pod) (map[string]string, []client.MigrationCheck) {
	checks := []client.MigrationCheck{}
	required := map[string]string{}
	cpu := q.instance.Spec.Domain.CPU
	if cpu != nil && cpu.DedicatedCPUPlacement {
		checks = append(checks, migrationCheck("Dedicated CPU", "review", "The destination needs CPU Manager and enough exclusive CPUs. A node label does not show free CPU sets or NUMA alignment."))
	}
	if devices := q.instance.Spec.Domain.Devices; len(devices.HostDevices)+len(devices.GPUs) > 0 {
		checks = append(checks, migrationCheck("Attached hardware", "review", "Verify equivalent devices and driver support on the destination. Resource requests do not show live migration compatibility."))
	}
	vendors := []string{}
	for k, value := range source.Labels {
		if strings.HasPrefix(k, virt.CPUModelVendorLabel) && value == "true" {
			vendors = append(vendors, k)
		}
	}
	if len(vendors) == 1 {
		required[vendors[0]] = "true"
	}
	if cpu == nil || cpu.Model != virt.CPUModeHostModel {
		if len(required) == 0 || cpu != nil && cpu.Model == virt.CPUModeHostPassthrough {
			checks = append(checks, migrationCheck("CPU and KVM", "unknown", "Host CPU compatibility is only partially advertised. Verify CPU topology and KVM support on both hosts."))
		}
		return required, checks
	}
	// KubeVirt preserves its generated host-model requirements from a prior
	// target pod. Otherwise it derives them from the current source node.
	if launcher == nil {
		checks = append(checks, migrationCheck("CPU host model", "unknown", "The running launcher is unavailable. Its effective host model requirements could not be verified."))
		return required, checks
	}
	fromLauncher := false
	for k, v := range launcher.Spec.NodeSelector {
		if strings.HasPrefix(k, virt.CPUFeatureLabel) || strings.HasPrefix(k, virt.SupportedHostModelMigrationCPU) {
			required[k], fromLauncher = v, true
		}
	}
	if fromLauncher {
		checks = append(checks, migrationCheck("CPU host model", "observed", "The running launcher retains CPU requirements used for migration."))
		return required, checks
	}
	models := []string{}
	for k, v := range source.Labels {
		if after, ok := strings.CutPrefix(k, virt.HostModelCPULabel); ok && after != "" && v == "true" {
			models = append(models, after)
		}
	}
	if len(models) != 1 {
		checks = append(checks, migrationCheck("CPU host model", "unknown", "The source does not advertise one unambiguous host CPU model. Review the KubeVirt node labeller."))
		return required, checks
	}
	required[virt.SupportedHostModelMigrationCPU+models[0]] = "true"
	for k, value := range source.Labels {
		if feature, ok := strings.CutPrefix(k, virt.HostModelRequiredFeaturesLabel); ok && feature != "" {
			required[virt.CPUFeatureLabel+feature] = value
		}
	}
	checks = append(checks, migrationCheck("CPU host model", "observed", "The source advertises "+models[0]+" and its required CPU features."))
	return required, checks
}

func migrationLauncherPlacement(node *v1.Node, pod *v1.Pod) *client.MigrationCheck {
	if pod == nil {
		return nil
	}
	// These selectors describe the current pod. An earlier migration can
	// have added its own destination selector, so only flag review here.
	matches, err := nodeaffinity.GetRequiredNodeAffinity(pod).Match(node)
	if err != nil || !matches {
		check := migrationCheck("Launcher scheduling", "review", "The destination differs from the observed launcher selectors or node affinity. Review the target pod's scheduling constraints.")
		return &check
	}
	return nil
}

func migrationCapacity(ctx context.Context, api coreclient.CoreV1Interface, n *v1.Node, pod *v1.Pod, readUsage bool) []client.MigrationCheck {
	if pod == nil {
		return []client.MigrationCheck{migrationCheck("Launcher capacity", "unknown", "The running launcher is unavailable. Its resource requests and destination headroom could not be compared.")}
	}
	requests := diagnosticRequests(pod)
	var used v1.ResourceList
	if readUsage {
		read := diagnosticPodList(ctx, api, diagnosticAccess{scopes: []string{""}}, fields.OneTermEqualSelector("spec.nodeName", n.Name),
			func(p *v1.Pod) bool { return p.Spec.NodeName == n.Name },
			func(pods []v1.Pod) []map[string]v1.ResourceList {
				return []map[string]v1.ResourceList{diagnosticUsage(pods)}
			})
		if read.state == "available" {
			total := map[string]v1.ResourceList{n.Name: {}}
			for _, page := range read.items {
				mergeUsage(total, page)
			}
			used = total[n.Name]
		}
	}
	out := []client.MigrationCheck{}
	for _, name := range slices.Sorted(maps.Keys(requests)) {
		want := requests[name]
		if want.Sign() <= 0 {
			continue
		}
		available, reported := n.Status.Allocatable[name]
		if !reported {
			out = append(out, migrationCheck("Capacity · "+string(name), "unknown", "The node does not advertise allocatable capacity for this resource requested by the running launcher."))
			continue
		}
		if want.Cmp(available) > 0 {
			out = append(out, migrationCheck("Capacity · "+string(name), "review", fmt.Sprintf("The running launcher requests %s and this node reports %s allocatable.", want.String(), available.String())))
			continue
		}
		if used == nil {
			continue
		}
		remaining := available.DeepCopy()
		remaining.Sub(used[name])
		if want.Cmp(remaining) > 0 {
			out = append(out, migrationCheck("Capacity · "+string(name), "review", fmt.Sprintf("The running launcher requests %s. The node has %s headroom from observed pod requests.", want.String(), remaining.String())))
		}
	}
	if used == nil {
		out = append(out, migrationCheck("Requested capacity", "unknown", "Requests on the destination are unavailable. Verify spare CPU, memory and pod slots before moving."))
	} else if len(out) == 0 {
		out = append(out, migrationCheck("Requested capacity", "observed", "Observed requests leave headroom for a pod like the running launcher. The target may request different resources or exclusive CPUs."))
	}
	return out
}
