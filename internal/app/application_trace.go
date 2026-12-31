package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	discovery "k8s.io/api/discovery/v1"
	networking "k8s.io/api/networking/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	strict "sigs.k8s.io/json"
)

func (s *Server) registerApplicationTrace(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	route("GET /api/v1/namespaces/{ns}/operations/application-trace", false, s.applicationTrace)
}

var traceRoots = map[string]schema.GroupVersionResource{
	"Ingress":     networking.SchemeGroupVersion.WithResource("ingresses"),
	"Service":     core.SchemeGroupVersion.WithResource("services"),
	"Pod":         core.SchemeGroupVersion.WithResource("pods"),
	"ReplicaSet":  {Group: "apps", Version: "v1", Resource: "replicasets"},
	"Deployment":  {Group: "apps", Version: "v1", Resource: "deployments"},
	"DaemonSet":   {Group: "apps", Version: "v1", Resource: "daemonsets"},
	"StatefulSet": {Group: "apps", Version: "v1", Resource: "statefulsets"},
	"Job":         {Group: "batch", Version: "v1", Resource: "jobs"},
	"CronJob":     {Group: "batch", Version: "v1", Resource: "cronjobs"},
}

func traceResource(kind string) schema.GroupVersionResource {
	switch kind {
	case "NetworkPolicy":
		return networking.SchemeGroupVersion.WithResource("networkpolicies")
	case "EndpointSlice":
		return discovery.SchemeGroupVersion.WithResource("endpointslices")
	case "PersistentVolumeClaim":
		return core.SchemeGroupVersion.WithResource("persistentvolumeclaims")
	case "Certificate":
		return schema.GroupVersionResource{Group: "cert-manager.io", Version: "v1", Resource: "certificates"}
	case "Kustomization", "HelmRelease":
		k, _ := deliveryKindFor(kind)
		return k.resource
	}
	return traceRoots[kind]
}

// Decode only join keys and health evidence. Never carry pod environments,
// arbitrary controller messages or Helm values into the graph.
type traceObject struct {
	meta.TypeMeta   `json:"-"`
	meta.ObjectMeta `json:"metadata"`
	Spec            struct {
		networking.IngressSpec
		SecretName string `json:"secretName"`
		Replicas   *int32 `json:"replicas"`
		Paused     bool   `json:"paused"`
		Template   struct {
			Metadata struct {
				Labels map[string]string `json:"labels"`
			} `json:"metadata"`
		} `json:"template"`
		Volumes []struct {
			PersistentVolumeClaim *core.PersistentVolumeClaimVolumeSource `json:"persistentVolumeClaim"`
		} `json:"volumes"`
		Containers []struct {
			Ports          []core.ContainerPort `json:"ports"`
			ReadinessProbe *struct{}            `json:"readinessProbe"`
		} `json:"containers"`
	} `json:"spec"`
	Service   core.ServiceSpec         `json:"-"`
	Ports     []discovery.EndpointPort `json:"ports"`
	Endpoints []discovery.Endpoint     `json:"endpoints"`
	Status    struct {
		LoadBalancer       core.LoadBalancerStatus `json:"loadBalancer"`
		Phase              string                  `json:"phase"`
		PodIP              string                  `json:"podIP"`
		PodIPs             []core.PodIP            `json:"podIPs"`
		ReadyReplicas      *int32                  `json:"readyReplicas"`
		ObservedGeneration int64                   `json:"observedGeneration"`
		LastScheduleTime   *meta.Time              `json:"lastScheduleTime"`
		Conditions         []struct {
			Type               string `json:"type"`
			Status             string `json:"status"`
			Reason             string `json:"reason"`
			ObservedGeneration int64  `json:"observedGeneration"`
		} `json:"conditions"`
	} `json:"status"`
}

func (o *traceObject) id() string { return o.Kind + "/" + string(o.UID) }

func decodeTraceObject(raw []byte, kind, ns, name string) (*traceObject, error) {
	var o traceObject
	id := kube.PageResource{GroupVersionResource: traceResource(kind), Kind: kind}
	row := struct {
		kube.ItemType `json:",inline"`
		*traceObject
	}{traceObject: &o}
	issues, err := strict.UnmarshalStrict(raw, &row, strict.DisallowDuplicateFields)
	if err != nil || len(issues) != 0 || !diagnosticIdentity(&o, ns, name) || !deliveryIdentityToken(string(o.UID)) || !deliveryIdentityToken(o.ResourceVersion) ||
		!row.ItemType.Matches(id) || name != "" && (row.ItemKind == "" || row.ItemAPIVersion == "") {
		return nil, errBadPage
	}
	o.Kind, o.APIVersion = id.Kind, id.GroupVersion().String()

	o.ManagedFields = nil
	o.Annotations = map[string]string{"meta.helm.sh/release-name": o.Annotations["meta.helm.sh/release-name"], "meta.helm.sh/release-namespace": o.Annotations["meta.helm.sh/release-namespace"]}
	if kind == "Service" {
		var svc struct {
			Spec core.ServiceSpec `json:"spec"`
		}
		if json.Unmarshal(raw, &svc) != nil {
			return nil, errBadPage
		}
		o.Service = svc.Spec
	}
	return &o, nil
}

type traceInventory struct {
	objects []*traceObject
	names   map[string]*traceObject
}

type traceGraph struct {
	ctx      context.Context
	clients  *kube.Clients
	ns       string
	cache    map[string]*traceInventory
	budget   int
	indices  map[string]int
	linked   map[client.ApplicationTraceEdge]bool
	expanded map[string]bool
	report   client.ApplicationTrace
}

func (g *traceGraph) warn(message string) {
	g.report.State = "partial"
	if !slices.Contains(g.report.Warnings, message) {
		g.report.Warnings = append(g.report.Warnings, message)
	}
}

// Each kind is fetched at most once per request. Discard partial collections
// so a failed continuation cannot masquerade as an empty selector match.
func (g *traceGraph) list(kind string) *traceInventory {
	if v, ok := g.cache[kind]; ok {
		return v
	}
	g.cache[kind] = nil
	inv := &traceInventory{names: map[string]*traceObject{}}
	res := traceResource(kind)
	seen := map[string]bool{}
	err := walkCursors(g.ctx, 100, 10, func(opts meta.ListOptions) (string, error) {
		if g.budget == 0 {
			return "", errReadBudget
		}
		g.budget--
		target := kube.PageResource{GroupVersionResource: res, Kind: kind}
		page, err := kube.ReadResourcePage[json.RawMessage](g.ctx, g.clients, target, g.ns, kube.PageQuery{Continue: opts.Continue, Limit: opts.Limit})
		if err != nil {
			return "", err
		}
		for _, raw := range page.Items {
			o, err := decodeTraceObject(raw, kind, g.ns, "")
			if err != nil || inv.names[o.Name] != nil || seen[o.id()] {
				return "", errBadPage
			}
			inv.names[o.Name] = o
			seen[o.id()] = true
			inv.objects = append(inv.objects, o)
		}
		return page.Continue, nil
	}, nil)
	if err != nil {
		switch {
		case err == errReadBudget:
			g.warn(kind + " inventory reached the read limit.")
		case err == errBadPage:
			g.warn(kind + " inventory is inconsistent. Refresh the trace.")
		case storageReadState(err, false) == "denied":
			g.warn(kind + " access denied.")
		default:
			g.warn(kind + " evidence is unavailable.")
		}
		return nil
	}
	slices.SortFunc(inv.objects, func(a, b *traceObject) int { return strings.Compare(a.Name, b.Name) })
	g.cache[kind] = inv
	return inv
}

func (s *Server) applicationTrace(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	ns := r.PathValue("ns")
	if _, err := s.operationsAccess(r, ns); err != nil {
		return err
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || !kube.Label(ns) {
		return kube.E(400, "Invalid trace request.")
	}
	for key, values := range q {
		if len(values) != 1 || !slices.Contains([]string{"kind", "name", "uid", "limit", "continue"}, key) {
			return kube.E(400, "Specify each trace parameter once.")
		}
	}
	kind, name, uid := q.Get("kind"), q.Get("name"), q.Get("uid")
	res, ok := traceRoots[kind]
	limit := 50
	if q.Has("limit") {
		limit, err = strconv.Atoi(q.Get("limit"))
	}
	if !ok || !storageValidName(name) || !deliveryIdentityToken(uid) || err != nil || limit < 1 || limit > 100 || len(q.Get("continue")) > 80 {
		return kube.E(400, "Choose a supported root with a name, UID and a page size of 1 to 100.")
	}
	ctx := r.Context()
	g := &traceGraph{ctx: ctx, clients: kube.NewClients(s.Cluster.Base, h), ns: ns, cache: map[string]*traceInventory{}, budget: 32, indices: map[string]int{}, linked: map[client.ApplicationTraceEdge]bool{}, expanded: map[string]bool{},
		report: client.ApplicationTrace{State: "complete", Edges: []client.ApplicationTraceEdge{}, Paths: []client.ApplicationTracePath{}, Warnings: []string{}}}
	api, err := g.clients.Dynamic()
	if err != nil {
		return diagnosticReadError(err, "Could not open application trace.")
	}
	obj, err := api.Resource(res).Namespace(ns).Get(ctx, name, meta.GetOptions{})
	if err != nil {
		return diagnosticReadError(err, "Could not read the selected trace root.")
	}
	raw, err := obj.MarshalJSON()
	if err != nil {
		return kube.E(502, "Invalid trace root.")
	}
	root, err := decodeTraceObject(raw, kind, ns, name)
	if err != nil {
		return kube.E(502, "The selected object has an incomplete identity.")
	}
	if string(root.UID) != uid {
		return kube.E(409, "This object was replaced. Open the current object to start a new trace.")
	}
	if !s.Modules.Enabled("certificates") {
		g.cache["Certificate"] = nil
	}
	if !s.Modules.Enabled("gitops") {
		g.cache["Kustomization"] = nil
		g.cache["HelmRelease"] = nil
	}
	g.report.Root = root.id()
	g.add(nil, root, "")
	switch kind {
	case "Ingress":
		g.ingress(root)
	case "Service":
		g.service(root)
	default:
		g.workload(root)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	g.prioritizeFailures()
	p := s.principal(r)
	binding := lbToken([]any{"application-trace:v1", s.Cluster.Base, s.Mode, p.actor, p.role, ns, kind, name, uid, limit, g.report})
	return g.page(w, binding, q.Get("continue"), limit)
}

// Append-only pages emit an edge when both endpoints have become visible.
// Recompute the graph before accepting a cursor so changed access, identities
// or revisions cannot splice observations together.
func (g *traceGraph) page(w http.ResponseWriter, binding, cursor string, limit int) error {
	token := func(index int) string { return fmt.Sprintf("%d.%s", index, lbToken([]any{binding, index})) }
	start := 0
	if cursor != "" {
		prefix, _, _ := strings.Cut(cursor, ".")
		i, err := strconv.Atoi(prefix)
		if err != nil || i <= 0 || i >= len(g.report.Nodes) || token(i) != cursor {
			return kube.E(409, "The trace changed or the page expired. Refresh the trace.")
		}
		start = i
	}
	out := g.report
	out.ObservedAt = time.Now().UTC().Format(time.RFC3339)
	end := min(start+limit, len(out.Nodes))
	out.Edges = []client.ApplicationTraceEdge{}
	for _, e := range g.report.Edges {
		index := max(g.indices[e.From], g.indices[e.To])
		if index >= start && index < end {
			out.Edges = append(out.Edges, e)
		}
	}
	out.Nodes = out.Nodes[start:end]
	if end < len(g.report.Nodes) {
		out.Continue = token(end)
	}
	if data, _ := json.Marshal(out); len(data) >= 512<<10 {
		return kube.E(413, "Trace page too large. Choose a smaller page size.")
	}
	return diagnosticOutput(g.ctx, w, out)
}
