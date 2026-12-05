package app

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
	podresource "k8s.io/component-helpers/resource"
)

const (
	historyRequestTimeout = 9 * time.Second
	historyInventoryLimit = 200
)

var historyUID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)

type historySelection struct {
	scope, namespace, name, uid, window string
	duration, step                      time.Duration
}

func (s *Server) registerResourceHistory(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	provider := newHistoryProvider(os.Getenv("CLUSTERDESK_PROMETHEUS_URL"))
	route("GET /api/v1/operations/resource-history", false, func(w http.ResponseWriter, r *http.Request, h *http.Client) error {
		return s.resourceHistory(w, r, h, provider)
	})
}

func readHistorySelection(raw string) (historySelection, error) {
	selection := historySelection{}
	params, err := url.ParseQuery(raw)
	if err != nil {
		return selection, kube.E(400, "Invalid resource history parameters.")
	}
	for key, values := range params {
		switch key {
		case "namespace", "pod", "node", "uid", "window":
			if len(values) == 1 && values[0] != "" {
				continue
			}
		}
		return selection, kube.E(400, "Invalid resource history parameters.")
	}
	ns, pod, node, uid := params.Get("namespace"), params.Get("pod"), params.Get("node"), params.Get("uid")
	switch {
	case (ns != "" && !kube.Label(ns)) || (pod != "" && !kube.Name(pod)) || (node != "" && !kube.Name(node)):
		return selection, kube.E(400, "Invalid resource history identity.")
	case (pod != "" && (node != "" || ns == "" || uid == "")) ||
		(node != "" && ns != "") || (uid != "" && ((pod == "" && node == "") || !historyUID.MatchString(uid))):
		return selection, kube.E(400, "Select a valid resource history identity.")
	case pod != "":
		selection.scope, selection.name = "pod", pod
	case node != "":
		selection.scope, selection.name = "node", node
	case ns != "":
		selection.scope, selection.name = "namespace", ns
	default:
		selection.scope = "cluster"
	}
	selection.namespace, selection.uid, selection.window = ns, uid, params.Get("window")
	switch selection.window {
	case "", "1h":
		selection.window, selection.duration, selection.step = "1h", time.Hour, 30*time.Second
	case "6h":
		selection.duration, selection.step = 6*time.Hour, time.Minute
	case "24h":
		selection.duration, selection.step = 24*time.Hour, 5*time.Minute
	case "7d":
		selection.duration, selection.step = 7*24*time.Hour, 30*time.Minute
	default:
		return selection, kube.E(400, "Choose a valid resource history window.")
	}
	return selection, nil
}

type historyTarget struct {
	identity  meta.Object
	recheck   func(context.Context) (meta.Object, error)
	nodes     map[string]historyIdentity
	truncated bool
	capacity  *client.ResourceHistoryCapacity
}

type historyIdentity struct {
	uid     string
	created time.Time
}

func (s *Server) resourceHistory(w http.ResponseWriter, r *http.Request, h *http.Client, provider historyProvider) error {
	w.Header().Set("Cache-Control", "no-store")
	selection, err := readHistorySelection(r.URL.RawQuery)
	if err != nil {
		return err
	}
	access, err := s.operationsAccess(r, selection.namespace)
	if err != nil {
		return err
	}
	if selection.scope == "cluster" && access.coverage != "cluster" {
		return kube.E(403, "Select a namespace to see the readings available in your scope.")
	}
	api, err := kube.NewClients(s.Cluster.Base, h).CoreV1()
	if err != nil {
		return diagnosticReadError(err, "Could not open the resource inventory.")
	}
	ctx, cancel := context.WithTimeout(r.Context(), historyRequestTimeout)
	defer cancel()
	target, err := selection.resolve(ctx, api)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	end := now.Truncate(30 * time.Second)
	start := end.Add(-selection.duration)
	report := client.ResourceHistory{
		Scope: selection.scope, Name: selection.name, Namespace: selection.namespace,
		State: "denied", Window: selection.window, Start: historyTime(start), End: historyTime(end),
		StepSeconds: int(selection.step.Seconds()), GeneratedAt: historyTime(now),
		Capacity: target.capacity, Series: []client.ResourceHistorySeries{},
	}
	if target.identity != nil {
		report.UID = string(target.identity.GetUID())
	}
	var current *client.ResourceHistoryCurrent
	var currentState string
	var work sync.WaitGroup
	work.Go(func() {
		current, currentState = selection.current(ctx, api.RESTClient(), target, now)
	})
	if s.sharedObservability(r) {
		provider.read(ctx, selection, target, start, end, &report)
	}
	work.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if target.recheck != nil {
		if err := selection.confirm(ctx, target); err != nil {
			return err
		}
	}
	report.Current, report.CurrentState = current, currentState
	return diagnosticOutput(ctx, w, report)
}

func (s historySelection) resolve(ctx context.Context, api coreclient.CoreV1Interface) (historyTarget, error) {
	var target historyTarget
	switch s.scope {
	case "cluster":
		nodes, err := api.Nodes().List(ctx, meta.ListOptions{Limit: historyInventoryLimit})
		if err != nil {
			return target, diagnosticReadError(err, "Could not read the cluster node inventory.")
		}
		if len(nodes.Items) > historyInventoryLimit {
			return target, kube.E(502, "The node inventory exceeded the reading limit.")
		}
		target.nodes = make(map[string]historyIdentity, len(nodes.Items))
		target.truncated = nodes.Continue != ""
		total := core.ResourceList{}
		coverage := make(map[core.ResourceName]int)
		for i := range nodes.Items {
			n := &nodes.Items[i]
			_, duplicate := target.nodes[n.Name]
			if duplicate || !diagnosticIdentity(n, "", "") {
				return target, kube.E(502, "Unexpected node inventory identity.")
			}
			target.nodes[n.Name] = historyIdentity{uid: string(n.UID), created: n.CreationTimestamp.Time}
			for _, name := range []core.ResourceName{core.ResourceCPU, core.ResourceMemory, core.ResourceEphemeralStorage} {
				if quantity, ok := n.Status.Allocatable[name]; ok && quantity.Sign() >= 0 {
					sum := total[name]
					sum.Add(quantity)
					total[name] = sum
					coverage[name]++
				}
			}
		}
		if nodes.Continue == "" && len(nodes.Items) > 0 {
			for name := range total {
				if coverage[name] != len(nodes.Items) {
					delete(total, name)
				}
			}
			target.capacity = historyNodeCapacity(total)
		}
		return target, nil
	case "node":
		node, err := api.Nodes().Get(ctx, s.name, meta.GetOptions{})
		if err != nil {
			return target, diagnosticReadError(err, "Could not read the selected node.")
		}
		target.identity, target.capacity = node, historyNodeCapacity(node.Status.Allocatable)
		target.recheck = func(ctx context.Context) (meta.Object, error) {
			return api.Nodes().Get(ctx, s.name, meta.GetOptions{})
		}
	case "namespace":
		ns, err := api.Namespaces().Get(ctx, s.namespace, meta.GetOptions{})
		if err != nil {
			return target, diagnosticReadError(err, "Could not read the selected namespace.")
		}
		target.identity = ns
		target.recheck = func(ctx context.Context) (meta.Object, error) {
			return api.Namespaces().Get(ctx, s.namespace, meta.GetOptions{})
		}
	case "pod":
		pod, err := api.Pods(s.namespace).Get(ctx, s.name, meta.GetOptions{})
		if err != nil {
			return target, diagnosticReadError(err, "Could not read the selected pod.")
		}
		target.identity, target.capacity = pod, historyPodCapacity(pod)
		target.recheck = func(ctx context.Context) (meta.Object, error) {
			return api.Pods(s.namespace).Get(ctx, s.name, meta.GetOptions{})
		}
	}
	if !s.validIdentity(target.identity) {
		return target, kube.E(502, "Unexpected resource history identity.")
	}
	if target.identity.GetDeletionTimestamp() != nil || s.uid != "" && string(target.identity.GetUID()) != s.uid {
		return target, kube.E(409, "The resource identity changed. Reopen it from the inventory.")
	}
	return target, nil
}

func (s historySelection) validIdentity(object meta.Object) bool {
	namespace := s.namespace
	if s.scope == "namespace" {
		namespace = ""
	}
	return diagnosticIdentity(object, namespace, s.name) && historyUID.MatchString(string(object.GetUID()))
}

func (s historySelection) confirm(ctx context.Context, target historyTarget) error {
	current, err := target.recheck(ctx)
	if err != nil {
		var status *kube.Error
		if errors.As(kube.SDKError(err), &status) && status.Code == http.StatusNotFound {
			return kube.E(409, "The resource identity changed. Reopen it from the inventory.")
		}
		return diagnosticReadError(err, "Could not recheck the selected resource.")
	}
	if !s.validIdentity(current) || current.GetUID() != target.identity.GetUID() ||
		!current.GetCreationTimestamp().Time.Equal(target.identity.GetCreationTimestamp().Time) || current.GetDeletionTimestamp() != nil {
		return kube.E(409, "The resource identity changed. Reopen it from the inventory.")
	}
	return nil
}

func historyNodeCapacity(resources core.ResourceList) *client.ResourceHistoryCapacity {
	cpu := historyAmount(resources, core.ResourceCPU)
	memory := historyAmount(resources, core.ResourceMemory)
	storage := historyAmount(resources, core.ResourceEphemeralStorage)
	if cpu == nil && memory == nil && storage == nil {
		return nil
	}
	return &client.ResourceHistoryCapacity{Basis: "nodeAllocatable", CPU: cpu, Memory: memory, EphemeralStorage: storage}
}

func historyPodCapacity(pod *core.Pod) *client.ResourceHistoryCapacity {
	requests := diagnosticRequests(pod)
	limits := podresource.PodLimits(pod, podresource.PodResourcesOptions{})
	cpuLimit := historyAmount(limits, core.ResourceCPU)
	memoryLimit := historyAmount(limits, core.ResourceMemory)
	// Adding container limits does not bound a pod if a running container
	// omits that limit. A pod-level limit, where set, covers all containers.
	var podLimits core.ResourceList
	if pod.Spec.Resources != nil {
		podLimits = pod.Spec.Resources.Limits
	}
	check := func(c core.Container) {
		if historyAmount(c.Resources.Limits, core.ResourceCPU) == nil && historyAmount(podLimits, core.ResourceCPU) == nil {
			cpuLimit = nil
		}
		if historyAmount(c.Resources.Limits, core.ResourceMemory) == nil && historyAmount(podLimits, core.ResourceMemory) == nil {
			memoryLimit = nil
		}
	}
	for _, c := range pod.Spec.Containers {
		check(c)
	}
	for _, c := range pod.Spec.InitContainers {
		if c.RestartPolicy != nil && *c.RestartPolicy == core.ContainerRestartPolicyAlways {
			check(c)
		}
	}
	return &client.ResourceHistoryCapacity{
		Basis: "podResources", CPURequest: historyAmount(requests, core.ResourceCPU),
		MemoryRequest: historyAmount(requests, core.ResourceMemory), CPULimit: cpuLimit, MemoryLimit: memoryLimit,
	}
}

func historyTime(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }
