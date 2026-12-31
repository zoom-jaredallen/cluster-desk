package app

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
)

const (
	diagnosticPageSize = 100
	diagnosticPages    = 20
)

func (s *Server) registerDiagnostics(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	const root = "GET /api/v1/operations/"
	route(root+"nodes", false, s.diagnosticNodes)
	route(root+"nodes/{name}", false, s.diagnosticNode)
	route(root+"pods", false, s.diagnosticPods)
	route(root+"pods/{name}", false, s.diagnosticPod)
	route(root+"events", false, s.diagnosticEvents)
}

type diagnosticAccess struct {
	scopes   []string
	coverage string
}

func (s *Server) operationsAccess(r *http.Request, namespace string) (diagnosticAccess, error) {
	if namespace != "" && !kube.Label(namespace) {
		return diagnosticAccess{}, kube.E(400, "Invalid namespace.")
	}
	if s.Mode == "proxy-viewer" || s.Mode == "managed" && s.Managed == nil {
		return diagnosticAccess{}, kube.E(403, "Cluster operations are unavailable for this session.")
	}
	scopes := []string{namespace}
	coverage := "cluster"
	if s.Mode == "managed" && !s.allNamespaceAdmin(r) {
		coverage = "managed-namespaces"
		if namespace == "" {
			scopes = slices.Clone(s.Managed.namespaces)
			slices.Sort(scopes)
			scopes = slices.Compact(scopes)
		} else if !s.managesNamespace(r, namespace) {
			return diagnosticAccess{}, kube.E(403, "This namespace is outside the managed scope.")
		}
	}
	return diagnosticAccess{scopes, coverage}, nil
}

func diagnosticReadError(err error, message string) error {
	return operationError(err, message)
}

type diagnosticList[T any] struct {
	items []T
	state string
}

type diagnosticPage[T any] func(scope string, options meta.ListOptions) ([]T, string, error)

// Apply the same page budget across the selected scopes. Successful pages can
// be shown even when subsequent pages or another scope are unavailable.
func diagnosticRead[T any](ctx context.Context, scopes []string, options meta.ListOptions, read diagnosticPage[T]) diagnosticList[T] {
	result := diagnosticList[T]{items: []T{}, state: "available"}
	options.Limit = diagnosticPageSize
	pagesLeft, successful := diagnosticPages, false
	setFailure := func(state string) {
		switch {
		case successful:
			result.state = "partial"
		case result.state == "available":
			result.state = state
		case result.state != state:
			result.state = "unavailable"
		}
	}
	if len(scopes) == 0 {
		result.state = "denied"
	}
	for _, scope := range scopes {
		options.Continue = ""
		cursors := map[string]bool{}
		for {
			if ctx.Err() != nil || pagesLeft == 0 {
				setFailure("unavailable")
				return result
			}
			pagesLeft--
			items, next, err := read(scope, options)
			if err != nil {
				setFailure(storageReadState(err, false))
				break
			}
			if items == nil || len(items) > diagnosticPageSize || next != "" && cursors[next] {
				setFailure("unavailable")
				break
			}
			result.items = append(result.items, items...)
			successful = true
			if result.state != "available" {
				result.state = "partial"
			}
			if next == "" {
				break
			}
			cursors[next], options.Continue = true, next
		}
	}
	return result
}

func diagnosticIdentity(obj meta.Object, ns, name string) bool {
	return storageValidName(obj.GetName()) && obj.GetNamespace() == ns &&
		(name == "" || obj.GetName() == name) && obj.GetUID() != "" && obj.GetResourceVersion() != ""
}

func diagnosticNodeList(ctx context.Context, api coreclient.CoreV1Interface) diagnosticList[core.Node] {
	return diagnosticRead(ctx, []string{""}, meta.ListOptions{}, func(_ string, opts meta.ListOptions) ([]core.Node, string, error) {
		page, err := api.Nodes().List(ctx, opts)
		for i := range page.Items {
			if !diagnosticIdentity(&page.Items[i], "", "") {
				return nil, "", kube.E(502, "Unexpected node identity.")
			}
			n := &page.Items[i]
			n.ManagedFields = nil
			n.Annotations = nil
			n.Status.Images = nil
			n.Status.VolumesAttached = nil
			n.Status.VolumesInUse = nil
		}
		return page.Items, page.Continue, err
	})
}

// Project each page before retaining it. Full Pod templates may include large
// environment values and unrelated sensitive configuration.
func diagnosticPodList[T any](ctx context.Context, api coreclient.CoreV1Interface, access diagnosticAccess, selector fields.Selector, filter func(*core.Pod) bool, project func([]core.Pod) []T) diagnosticList[T] {
	return diagnosticRead(ctx, access.scopes, meta.ListOptions{FieldSelector: selector.String()}, func(ns string, opts meta.ListOptions) ([]T, string, error) {
		page, err := api.Pods(ns).List(ctx, opts)
		if err != nil {
			return nil, "", err
		}
		if page.Items == nil || len(page.Items) > diagnosticPageSize {
			return nil, "", kube.E(502, "Invalid pod inventory page.")
		}
		for i := range page.Items {
			p := &page.Items[i]
			if !kube.Label(p.Namespace) || ns != "" && ns != p.Namespace || !diagnosticIdentity(p, p.Namespace, "") || !filter(p) {
				return nil, "", kube.E(502, "Unexpected pod identity or scope.")
			}
		}
		return project(page.Items), page.Continue, nil
	})
}

func (s *Server) diagnosticNodes(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	if _, err := s.operationsAccess(r, ""); err != nil {
		return err
	}
	api, err := kube.NewClients(s.Cluster.Base, h).CoreV1()
	if err != nil {
		return diagnosticReadError(err, "Could not open the node inventory.")
	}
	ctx := r.Context()
	read := diagnosticNodeList(ctx, api)
	out := client.OperationNodeList{State: read.state, Items: []client.OperationNode{}}
	for i := range read.items {
		out.Items = append(out.Items, diagnosticNodeSummary(&read.items[i]))
	}
	slices.SortFunc(out.Items, func(a, b client.OperationNode) int { return strings.Compare(a.Name, b.Name) })
	return diagnosticOutput(ctx, w, out)
}

func (s *Server) diagnosticPods(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	access, api, err := s.diagnosticInventory(r, h, "Could not open the pending pod inventory.")
	if err != nil {
		return err
	}
	ctx := r.Context()
	read := diagnosticPodList(ctx, api, access, fields.OneTermEqualSelector("status.phase", string(core.PodPending)), func(p *core.Pod) bool {
		return p.Status.Phase == core.PodPending
	}, func(pods []core.Pod) []client.OperationPod {
		items := make([]client.OperationPod, 0, len(pods))
		for i := range pods {
			items = append(items, diagnosticPodSummary(&pods[i]))
		}
		return items
	})
	out := client.OperationPodList{State: read.state, Items: read.items}
	slices.SortFunc(out.Items, diagnosticComparePods)
	return diagnosticOutput(ctx, w, out)
}

func diagnosticOutput(ctx context.Context, w http.ResponseWriter, out any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	output(w, http.StatusOK, out)
	return nil
}

func diagnosticSelection(r *http.Request) (string, string, error) {
	name, uid := r.PathValue("name"), r.URL.Query().Get("uid")
	if !storageValidName(name) || len(uid) > 128 {
		return "", "", kube.E(400, "Invalid diagnostic selection.")
	}
	return name, uid, nil
}

func diagnosticNodeSummary(n *core.Node) client.OperationNode {
	arch := n.Status.NodeInfo.Architecture
	if arch == "" {
		arch = n.Labels[core.LabelArchStable]
	}
	if !slices.Contains([]string{"amd64", "arm64", "arm", "386", "ppc64le", "s390x", "riscv64"}, arch) {
		arch = "unknown"
	}
	ready := "Unknown"
	for _, c := range n.Status.Conditions {
		if c.Type == core.NodeReady && c.Status == core.ConditionTrue {
			ready = "Ready"
		}
		if c.Type == core.NodeReady && c.Status == core.ConditionFalse {
			ready = "Not ready"
		}
	}
	return client.OperationNode{Name: n.Name, UID: string(n.UID), Architecture: arch, Ready: ready, Unschedulable: n.Spec.Unschedulable}
}

func diagnosticPodSummary(p *core.Pod) client.OperationPod {
	phase := "Unknown"
	switch p.Status.Phase {
	case core.PodPending, core.PodRunning, core.PodSucceeded, core.PodFailed:
		phase = string(p.Status.Phase)
	}
	scheduling := "Waiting for scheduler"
	switch {
	case p.Spec.NodeName != "":
		scheduling = "Assigned"
	case p.DeletionTimestamp != nil:
		scheduling = "Deleting"
	case diagnosticTerminal(p):
		scheduling = phase
	case len(p.Spec.SchedulingGates) > 0:
		scheduling = "Scheduling gated"
	case diagnosticPodCondition(p, core.PodScheduled) == core.ConditionFalse:
		scheduling = "Unschedulable"
	}
	return client.OperationPod{
		Name: p.Name, Namespace: p.Namespace, UID: string(p.UID), Phase: phase,
		Node: storageName(p.Spec.NodeName), Scheduling: scheduling, CreatedAt: diagnosticStamp(p.CreationTimestamp.Time),
	}
}

func diagnosticComparePods(a, b client.OperationPod) int {
	if c := strings.Compare(a.Namespace, b.Namespace); c != 0 {
		return c
	}
	return strings.Compare(a.Name, b.Name)
}

func diagnosticPodCondition(p *core.Pod, kind core.PodConditionType) core.ConditionStatus {
	for _, condition := range p.Status.Conditions {
		if condition.Type == kind {
			return condition.Status
		}
	}
	return core.ConditionUnknown
}

func diagnosticTerminal(p *core.Pod) bool {
	return p.Status.Phase == core.PodSucceeded || p.Status.Phase == core.PodFailed
}

func diagnosticCondition(kind string, status core.ConditionStatus, at meta.Time) client.OperationCondition {
	safe := "Unknown"
	if status == core.ConditionTrue || status == core.ConditionFalse {
		safe = string(status)
	}
	return client.OperationCondition{Type: kind, Status: safe, ObservedAt: diagnosticStamp(at.Time)}
}

func diagnosticStamp(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return at.UTC().Format(time.RFC3339Nano)
}

func (s *Server) diagnosticInventory(r *http.Request, h *http.Client, message string) (diagnosticAccess, coreclient.CoreV1Interface, error) {
	access, err := s.operationsAccess(r, r.URL.Query().Get("namespace"))
	if err != nil {
		return diagnosticAccess{}, nil, err
	}
	api, err := kube.NewClients(s.Cluster.Base, h).CoreV1()
	if err != nil {
		return diagnosticAccess{}, nil, diagnosticReadError(err, message)
	}
	return access, api, nil
}
