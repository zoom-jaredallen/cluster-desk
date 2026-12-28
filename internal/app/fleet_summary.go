package app

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/version"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
)

func fleetSummary(ctx context.Context, clients *kube.Clients) (fleetObservation, error) {
	var out fleetObservation
	api, err := clients.CoreV1()
	if err != nil {
		return out, err
	}
	var nodes diagnosticList[core.Node]
	var pods diagnosticList[fleetPodCPU]
	var metrics []client.CapacityNode
	var metricsComplete bool
	var versionErr error
	var reads sync.WaitGroup
	reads.Go(func() { out.Version, versionErr = fleetVersion(ctx, api) })
	reads.Go(func() {
		nodes = diagnosticNodeList(ctx, api)
		if nodes.state == "available" && len(nodes.items) > 0 {
			metrics = make([]client.CapacityNode, len(nodes.items))
			metricsComplete = capacityMetrics(ctx, api, nodes.items, metrics) == "available"
		}
	})
	reads.Go(func() {
		pods = assignedPodPages(ctx, api, diagnosticAccess{scopes: []string{""}, coverage: "cluster"}, fleetPodRequests)
	})
	reads.Wait()
	out.ObservedAt = diagnosticStamp(time.Now())
	out.State = "unknown"
	if nodes.state == "available" && fleetNodeTotals(&out, nodes.items) {
		if *out.Nodes > 0 && *out.ReadyNodes == *out.Nodes {
			out.State = "ready"
		} else {
			out.State = "degraded"
		}
		if metricsComplete {
			out.CPUPercent = fleetCPUUsage(nodes.items, metrics)
		}
		if pods.state == "available" {
			out.FreeMilliCPU = fleetFreeCPU(nodes.items, pods.items)
		}
	} else if versionErr != nil {
		switch nodes.state {
		case "denied":
			return fleetObservation{}, kube.E(403, "Cluster-wide Kubernetes evidence is denied.")
		case "missing":
			return fleetObservation{}, kube.E(404, "The node API is unavailable.")
		}
		return fleetObservation{}, versionErr
	}
	out.Partial = versionErr != nil || out.Nodes == nil || out.CPUPercent == nil || out.FreeMilliCPU == nil || slices.Contains(out.Architectures, "unknown")
	if out.Partial {
		out.Message = "Some health or capacity evidence is unavailable."
	}
	return out, nil
}

func fleetVersion(ctx context.Context, api coreclient.CoreV1Interface) (string, error) {
	// The pinned discovery ServerVersion method uses context.TODO. Use the
	// same caller-bound client-go transport with this request's deadline.
	data, err := api.RESTClient().Get().AbsPath("/version").DoRaw(ctx)
	if err != nil {
		return "", kube.SDKError(err)
	}
	var info version.Info
	if json.Unmarshal(data, &info) != nil || !validFleetVersion(info.GitVersion) {
		return "", kube.E(502, "Invalid Kubernetes version evidence.")
	}
	return info.GitVersion, nil
}

func validFleetVersion(value string) bool {
	const allowed = "v0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ.+-_"
	return len(value) >= 3 && len(value) <= 128 && value[0] == 'v' && !strings.ContainsFunc(value, func(r rune) bool { return !strings.ContainsRune(allowed, r) })
}

func fleetNodeTotals(out *fleetObservation, nodes []core.Node) bool {
	seenNames, seenUIDs, arches := map[string]bool{}, map[string]bool{}, map[string]bool{}
	ready := 0
	for i := range nodes {
		n := &nodes[i]
		id := string(n.UID)
		if !fleetIdentityField(id) || seenNames[n.Name] || seenUIDs[id] {
			return false
		}
		seenNames[n.Name], seenUIDs[id] = true, true
		summary := diagnosticNodeSummary(n)
		arches[summary.Architecture] = true
		if summary.Ready == "Ready" {
			ready++
		}
	}
	for arch := range arches {
		out.Architectures = append(out.Architectures, arch)
	}
	slices.Sort(out.Architectures)
	out.Nodes, out.ReadyNodes = new(len(nodes)), &ready
	return true
}

type fleetPodCPU struct {
	uid, node string
	request   float64
}

func fleetPodRequests(pods []core.Pod) []fleetPodCPU {
	rows := make([]fleetPodCPU, 0, len(pods))
	for i := range pods {
		pod := &pods[i]
		q := diagnosticRequests(pod)[core.ResourceCPU]
		rows = append(rows, fleetPodCPU{string(pod.UID), pod.Spec.NodeName, q.AsApproximateFloat64()})
	}
	return rows
}

func fleetFreeCPU(nodes []core.Node, pods []fleetPodCPU) *int64 {
	seen, assigned := map[string]bool{}, map[string]float64{}
	for _, pod := range pods {
		if !fleetIdentityField(pod.uid) || seen[pod.uid] || !historyFinite(pod.request) {
			return nil
		}
		seen[pod.uid] = true
		assigned[pod.node] += pod.request
	}
	free := 0.0
	for i := range nodes {
		n := &nodes[i]
		requested := assigned[n.Name]
		delete(assigned, n.Name)
		summary := diagnosticNodeSummary(n)
		if summary.Ready != "Ready" || summary.Unschedulable {
			continue
		}
		alloc := historyAmount(n.Status.Allocatable, core.ResourceCPU)
		if alloc == nil {
			return nil
		}
		free += max(0, *alloc-requested)
	}
	if len(assigned) > 0 || !historyFinite(free) || free*1000 >= 1<<53 {
		return nil
	}
	return new(int64(math.Round(free * 1000)))
}

func fleetCPUUsage(nodes []core.Node, metrics []client.CapacityNode) *float64 {
	capacity, usage := 0.0, 0.0
	for i := range nodes {
		cap := historyAmount(nodes[i].Status.Capacity, core.ResourceCPU)
		if cap == nil || metrics[i].Usage == nil || metrics[i].Usage.CPU == nil {
			return nil
		}
		capacity += *cap
		usage += *metrics[i].Usage.CPU
	}
	percentage := 100 * usage / capacity
	if !historyFinite(percentage) || percentage > 100 {
		return nil
	}
	return &percentage
}
