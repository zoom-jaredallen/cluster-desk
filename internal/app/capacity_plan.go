package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
	"k8s.io/component-helpers/scheduling/corev1/nodeaffinity"
)

func (s *Server) registerCapacity(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	route("GET /api/v1/operations/capacity", false, s.capacityPlan)
	route("POST /api/v1/namespaces/{ns}/operations/capacity/preview", false, s.capacityPlan)
}

type capacityQuery struct {
	limit   int
	cursor  string
	metrics bool
}

func parseCapacityQuery(r *http.Request) (capacityQuery, error) {
	q := capacityQuery{limit: 50}
	params, err := url.ParseQuery(r.URL.RawQuery)
	bad := kube.E(400, "Choose 1 to 100 nodes and a valid capacity cursor.")
	if err != nil || r.Method == http.MethodPost && len(params) > 0 {
		return q, bad
	}
	for k, v := range params {
		if len(v) != 1 {
			return q, bad
		}
		switch k {
		case "limit":
			q.limit, err = strconv.Atoi(v[0])
			if err != nil || q.limit < 1 || q.limit > 100 {
				return q, bad
			}
		case "metrics":
			if v[0] != "true" && v[0] != "false" {
				return q, bad
			}
			q.metrics = v[0] == "true"
		case "continue":
			q.cursor = v[0]
			if len(q.cursor) > 80 {
				return q, bad
			}
		default:
			return q, bad
		}
	}
	return q, nil
}

func (s *Server) capacityPlan(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	ns := r.PathValue("ns")
	access, err := s.operationsAccess(r, ns)
	if err != nil {
		return err
	}
	query, err := parseCapacityQuery(r)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	var draft *client.CapacityDraft
	if r.Method == http.MethodPost {
		draft = &client.CapacityDraft{}
		if err := decodeLimit(w, r, draft, 16<<10); err != nil {
			return err
		}
	}
	out, err := s.capacitySnapshot(ctx, r, kube.NewClients(s.Cluster.Base, h), access, query, draft)
	if err != nil {
		return err
	}
	return diagnosticOutput(ctx, w, out)
}

func (s *Server) capacitySnapshot(ctx context.Context, r *http.Request, clients *kube.Clients, access diagnosticAccess, query capacityQuery, draft *client.CapacityDraft) (client.CapacityReport, error) {
	ns := r.PathValue("ns")
	var out client.CapacityReport
	api, err := clients.CoreV1()
	if err != nil {
		return out, diagnosticReadError(err, "Could not open the capacity inventory.")
	}
	out = client.CapacityReport{
		Coverage: access.coverage, Outcome: "snapshot", MetricsState: "disabled",
		QuotaState: "unchecked", DefaultsState: "unchecked", VolumeState: "unchecked",
		Nodes: []client.CapacityNode{}, Architectures: []client.CapacityTotals{},
		Findings: []client.OperationFinding{},
	}
	var plan *placementPlan
	if draft != nil {
		plan, err = preparePlacement(ctx, clients, ns, *draft, &out)
		if err != nil {
			return out, err
		}
		query.metrics = draft.Metrics != nil && *draft.Metrics
		query.limit = 100
	}
	// A namespace selects policy and target reads only. Accounting always
	// spans the full cluster when the caller has that scope.
	if access.coverage == "cluster" {
		access.scopes = []string{""}
	}
	var nodes diagnosticList[core.Node]
	var pods diagnosticList[capacityPodDemand]
	var reads sync.WaitGroup
	reads.Go(func() { nodes = diagnosticNodeList(ctx, api) })
	reads.Go(func() { pods = assignedPodPages(ctx, api, access, capacityDemand) })
	if plan != nil {
		reads.Go(func() { plan.checkPolicy(ctx, api, ns, &out) })
		reads.Go(func() { plan.checkVolumes(ctx, api, ns, access.coverage == "cluster", &out) })
	}
	reads.Wait()
	if ctx.Err() != nil {
		return out, ctx.Err()
	}
	slices.SortFunc(nodes.items, func(a, b core.Node) int { return strings.Compare(a.Name, b.Name) })
	out.NodesState, out.PodsState = nodes.state, pods.state
	for i := range nodes.items {
		if len(nodes.items[i].UID) > 128 || i > 0 && nodes.items[i-1].Name == nodes.items[i].Name {
			return out, kube.E(502, "Unexpected node inventory identity.")
		}
	}
	if plan != nil && len(nodes.items) > query.limit {
		out.NodesState = "partial"
		nodes.items = nodes.items[:query.limit]
	}
	start := 0
	if query.cursor != "" || len(nodes.items) > query.limit {
		actor := s.principal(r)
		hash := sha256.New()
		fmt.Fprintf(hash, "%q %q %q %q %q %d %t", actor.actor, actor.role, s.Cluster.Base, access.coverage, access.scopes, query.limit, query.metrics)
		for i := range nodes.items {
			fmt.Fprintf(hash, " %q %q", nodes.items[i].Name, nodes.items[i].UID)
		}
		stamp := fmt.Sprintf("%x.", hash.Sum(nil))
		if query.cursor != "" {
			start, err = strconv.Atoi(strings.TrimPrefix(query.cursor, stamp))
			if err != nil || !strings.HasPrefix(query.cursor, stamp) || start < 1 || start >= len(nodes.items) || start%query.limit != 0 {
				return out, kube.E(409, "Capacity inventory or scope changed. Refresh to start again.")
			}
		}
		if start+query.limit < len(nodes.items) {
			out.Next = stamp + strconv.Itoa(start+query.limit)
		}
	}
	out.ObservedAt = diagnosticStamp(time.Now())
	used, contributors := capacityUsage(pods.items, &out)
	complete := out.PodsState == "available" && access.coverage == "cluster"
	perArch := map[string]*architectureUsage{}
	for i := range nodes.items {
		n := &nodes.items[i]
		summary := diagnosticNodeSummary(n)
		arch := perArch[summary.Architecture]
		if arch == nil {
			arch = &architectureUsage{alloc: core.ResourceList{}, used: core.ResourceList{}, projected: core.ResourceList{}}
			perArch[summary.Architecture] = arch
		}
		arch.count++
		addDemand(arch.alloc, n.Status.Allocatable)
		addDemand(arch.used, used[n.Name])
		if i < start || i >= start+query.limit {
			continue
		}
		row := client.CapacityNode{
			Name: n.Name, UID: summary.UID, Architecture: summary.Architecture, Ready: summary.Ready,
			Allocatable: capacityAmounts(n.Status.Allocatable, false), Requested: capacityAmounts(used[n.Name], true),
			Findings: []client.OperationFinding{}, Contributors: topContributors(contributors[n.Name]),
		}
		if out.PodsState != "available" && out.PodsState != "partial" {
			row.Requested = map[string]string{}
		}
		projected := used[n.Name].DeepCopy()
		if projected == nil {
			projected = core.ResourceList{}
		}
		if plan != nil {
			plan.place(n, projected, complete, &row, &out)
		}
		if complete {
			row.Remaining = capacityRemaining(n.Status.Allocatable, projected)
		}
		addDemand(arch.projected, projected)
		out.Nodes = append(out.Nodes, row)
	}
	for _, key := range slices.Sorted(maps.Keys(perArch)) {
		a := perArch[key]
		row := client.CapacityTotals{Architecture: key, Nodes: a.count, Allocatable: capacityAmounts(a.alloc, false), Requested: capacityAmounts(a.used, true)}
		if out.PodsState != "available" && out.PodsState != "partial" {
			row.Requested = map[string]string{}
		}
		if complete && out.NodesState == "available" {
			if plan == nil {
				a.projected = a.used
			}
			row.Remaining = capacityRemaining(a.alloc, a.projected)
		}
		out.Architectures = append(out.Architectures, row)
	}
	if plan != nil {
		plan.finish(&out, complete)
	}
	if query.metrics {
		if access.coverage == "cluster" {
			out.MetricsState = capacityMetrics(ctx, api, nodes.items[start:start+len(out.Nodes)], out.Nodes)
		} else {
			out.MetricsState = "denied"
		}
	}
	// An unusually large set of extended resources can generate many
	// distinct findings. Keep the response bounded even on such clusters.
	if data, err := json.Marshal(out); err != nil || len(data) >= 512<<10 {
		return out, kube.E(502, "The capacity report exceeds the display limit. Narrow the inventory or simplify the workload constraints.")
	}
	return out, nil
}

type architectureUsage struct {
	count                  int
	alloc, used, projected core.ResourceList
}

var capacityResources = []core.ResourceName{core.ResourceCPU, core.ResourceMemory, core.ResourcePods, core.ResourceEphemeralStorage}

func capacityAmounts(resources core.ResourceList, includeZero bool) map[string]string {
	out := map[string]string{}
	for _, name := range capacityResources {
		if q, ok := resources[name]; ok || includeZero {
			out[string(name)] = q.String()
		}
	}
	return out
}

func capacityRemaining(alloc, used core.ResourceList) map[string]string {
	free := core.ResourceList{}
	for _, name := range capacityResources {
		if q, ok := alloc[name]; ok {
			q = q.DeepCopy()
			q.Sub(used[name])
			free[name] = q
		}
	}
	return capacityAmounts(free, false)
}

func addDemand(total, part core.ResourceList) {
	for key, value := range part {
		q := total[key]
		q.Add(value)
		total[key] = q
	}
}

type capacityOwner struct{ namespace, kind, name, uid string }
type capacityPodDemand struct {
	node, uid string
	owner     capacityOwner
	requests  core.ResourceList
}

func capacityDemand(page []core.Pod) []capacityPodDemand {
	result := make([]capacityPodDemand, 0, len(page))
	for i := range page {
		p := &page[i]
		owner := capacityOwner{p.Namespace, "Pod", p.Name, string(p.UID)}
		// Report only the direct controller reference on the readable pod.
		// A ReplicaSet name does not prove a Deployment relationship.
		if ref := meta.GetControllerOfNoCopy(p); ref != nil && ref.UID != "" && storageValidName(ref.Name) {
			switch ref.APIVersion + "/" + ref.Kind {
			case "apps/v1/ReplicaSet", "apps/v1/StatefulSet", "apps/v1/DaemonSet", "batch/v1/Job", "v1/ReplicationController":
				owner = capacityOwner{p.Namespace, ref.Kind, ref.Name, string(ref.UID)}
			}
		}
		result = append(result, capacityPodDemand{p.Spec.NodeName, string(p.UID), owner, diagnosticRequests(p)})
	}
	return result
}

type capacityGroups map[capacityOwner]core.ResourceList

func capacityUsage(pods []capacityPodDemand, out *client.CapacityReport) (map[string]core.ResourceList, map[string]capacityGroups) {
	used := map[string]core.ResourceList{}
	groups := map[string]capacityGroups{}
	seen := map[string]bool{}
	for _, p := range pods {
		if seen[p.uid] {
			out.PodsState = "partial"
			continue
		}
		seen[p.uid] = true
		if used[p.node] == nil {
			used[p.node] = core.ResourceList{}
			groups[p.node] = capacityGroups{}
		}
		if groups[p.node][p.owner] == nil {
			groups[p.node][p.owner] = core.ResourceList{}
		}
		addDemand(used[p.node], p.requests)
		addDemand(groups[p.node][p.owner], p.requests)
	}
	return used, groups
}

func topContributors(groups capacityGroups) []client.CapacityContributor {
	keys := slices.SortedFunc(maps.Keys(groups), func(a, b capacityOwner) int {
		for _, name := range []core.ResourceName{core.ResourceCPU, core.ResourceMemory} {
			q := groups[b][name]
			if cmp := q.Cmp(groups[a][name]); cmp != 0 {
				return cmp
			}
		}
		return strings.Compare(a.namespace+"/"+a.kind+"/"+a.name+"/"+a.uid, b.namespace+"/"+b.kind+"/"+b.name+"/"+b.uid)
	})
	result := []client.CapacityContributor{}
	for _, o := range keys[:min(3, len(keys))] {
		result = append(result, client.CapacityContributor{Namespace: o.namespace, Kind: o.kind, Name: o.name, Requests: capacityAmounts(groups[o], true)})
	}
	return result
}

// Check static predicates once. Only the resource balance changes while
// placing identical replicas. A greedy shortfall is an estimate.
func (p *placementPlan) place(n *core.Node, used core.ResourceList, complete bool, row *client.CapacityNode, out *client.CapacityReport) {
	row.Findings = diagnosticCandidate(&p.pod, n, p.requests, used).Findings
	for _, volume := range p.volumes {
		match, err := nodeaffinity.NewLazyErrorNodeSelector(volume).Match(n)
		if err != nil {
			row.Findings = append(row.Findings, diagnosticFinding("volume-topology", "unknown", "Volume topology could not be evaluated.", "Check volume node affinity."))
			break
		}
		if !match {
			row.Findings = append(row.Findings, diagnosticFinding("volume-topology", "blocker", "The volume requires a different node topology.", "Check the bound volume's node affinity."))
			break
		}
	}
	if !complete || len(row.Findings) > 0 || hasPlacementBlocker(out.Findings) {
		return
	}
	for out.Placed < out.Additional {
		addDemand(used, p.requests)
		row.Placed++
		out.Placed++
		if out.Placed == out.Additional {
			break
		}
		if findings := diagnosticResourceFindings(n, p.requests, used); len(findings) > 0 {
			row.Findings = findings
			break
		}
	}
}

func hasPlacementBlocker(findings []client.OperationFinding) bool {
	return slices.ContainsFunc(findings, func(f client.OperationFinding) bool { return f.State == "blocker" })
}

func (p *placementPlan) finish(out *client.CapacityReport, complete bool) {
	out.Outcome = "estimated"
	unknownNode := slices.ContainsFunc(out.Nodes, func(n client.CapacityNode) bool { return len(n.Findings) > 0 && !hasPlacementBlocker(n.Findings) })
	switch {
	case out.Additional == 0:
		out.Outcome = "no-change"
	case hasPlacementBlocker(out.Findings):
		out.Outcome = "blocked"
	case !complete || out.NodesState != "available" || len(out.Nodes) == 0:
		out.Outcome = "unknown"
	case out.Placed < out.Additional && !unknownNode:
		out.Outcome = "blocked"
	case out.Placed < out.Additional || len(out.Findings) > 0 || out.VolumeState != "available" || out.QuotaState != "available" || out.DefaultsState != "available":
		out.Outcome = "unknown"
	}
}

func capacityMetrics(ctx context.Context, api coreclient.CoreV1Interface, nodes []core.Node, rows []client.CapacityNode) string {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	data, err := api.RESTClient().Get().AbsPath("/apis/metrics.k8s.io/v1beta1/nodes").Param("limit", strconv.Itoa(historyInventoryLimit)).DoRaw(ctx)
	if err != nil {
		return storageReadState(err, false)
	}
	var list struct {
		meta.TypeMeta `json:",inline"`
		meta.ListMeta `json:"metadata"`
		Items         []historyUsage `json:"items"`
	}
	if json.Unmarshal(data, &list) != nil || list.APIVersion != "metrics.k8s.io/v1beta1" || list.Kind != "NodeMetricsList" || list.Items == nil || len(list.Items) > historyInventoryLimit {
		return "unavailable"
	}
	now := time.Now()
	readings := map[string]historyUsage{}
	for _, item := range list.Items {
		if _, duplicate := readings[item.Name]; duplicate {
			return "unavailable"
		}
		readings[item.Name] = item
	}
	state := "available"
	if list.Continue != "" {
		state = "partial"
	}
	for i := range nodes {
		n := &nodes[i]
		item := readings[n.Name]
		if item.Namespace != "" || !historyValidReading(item, now) || !historyMatchesReading(item, historyIdentity{uid: string(n.UID), created: n.CreationTimestamp.Time}) {
			state = "partial"
			continue
		}
		cpu, memory := historyReading(item, false)
		if cpu == nil || memory == nil {
			state = "partial"
			continue
		}
		if now.Sub(item.Timestamp.Time) > 2*time.Minute && state == "available" {
			state = "stale"
		}
		rows[i].Usage = &client.ResourceHistoryCurrent{Timestamp: historyTime(item.Timestamp.Time), CPU: cpu, Memory: memory}
	}
	return state
}
