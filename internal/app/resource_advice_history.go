package app

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
	promv1 "github.com/prometheus/client_golang/api/prometheus/v1"
	"github.com/prometheus/common/model"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
)

func (s adviceSelection) interval(now time.Time) promv1.Range {
	days, step := 7, 30*time.Minute
	if s.window == "30d" {
		days, step = 30, 2*time.Hour
	}
	end := now.UTC().Truncate(step)
	return promv1.Range{Start: end.Add(-time.Duration(days) * 24 * time.Hour), End: end, Step: step}
}

func (a *adviceService) read(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	s, err := readAdviceSelection(r)
	if err != nil {
		return err
	}
	if _, err := a.server.operationsAccess(r, s.namespace); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), historyRequestTimeout)
	defer cancel()
	k := kube.NewClients(a.server.Cluster.Base, h)
	if err := s.resolveName(ctx, k); err != nil {
		return err
	}
	initial, err := s.target(ctx, k)
	if err != nil {
		return err
	}
	report := a.assess(ctx, r, k, s, initial, true)
	current, err := s.target(ctx, k)
	if err != nil {
		return err
	}
	if current.ResourceVersion != initial.ResourceVersion {
		return kube.E(409, "The Deployment revision changed while reading resource advice. Refresh the readings.")
	}
	if report.NamespaceUID != "" {
		uid, err := adviceNamespace(ctx, k, s.namespace)
		if err != nil || uid != report.NamespaceUID {
			return kube.E(409, "The namespace changed while reading resource advice. Reopen the workload.")
		}
	}
	return diagnosticOutput(ctx, w, report)
}

func adviceNamespace(ctx context.Context, k *kube.Clients, ns string) (string, error) {
	api, err := k.CoreV1()
	if err != nil {
		return "", diagnosticReadError(err, "Could not open the namespace inventory.")
	}
	n, err := api.Namespaces().Get(ctx, ns, meta.GetOptions{})
	if err != nil {
		return "", diagnosticReadError(err, "Could not confirm the namespace identity.")
	}
	if !diagnosticIdentity(n, "", ns) || !historyUID.MatchString(string(n.UID)) || n.DeletionTimestamp != nil || n.Status.Phase != core.NamespaceActive {
		return "", kube.E(409, "The namespace is unavailable or terminating.")
	}
	return string(n.UID), nil
}

func (a *adviceService) assess(ctx context.Context, r *http.Request, k *kube.Clients, s adviceSelection, d *apps.Deployment, claims bool) resourceAdviceReport {
	now := time.Now().UTC()
	window := s.interval(now)
	out := resourceAdviceReport{
		Namespace: s.namespace, Target: horizontalTarget("Deployment", d), Window: s.window, Policy: advicePolicy,
		ObservedAt: historyTime(now), Start: historyTime(window.Start), End: historyTime(window.End), StepSeconds: int(window.Step.Seconds()),
		Owner: adviceOwner(d), Replicas: int(*d.Spec.Replicas), ReadyReplicas: int(d.Status.ReadyReplicas), Rollout: adviceRollout(d),
		Containers: []resourceAdvice{}, Reasons: []string{}, Claims: []adviceClaim{},
	}
	var work sync.WaitGroup
	work.Go(func() { out.NamespaceUID, _ = adviceNamespace(ctx, k, s.namespace) })
	state := a.provider.state
	if !a.server.sharedObservability(r) {
		state = "denied"
	} else if a.provider.api != nil {
		state = "available"
	}
	if claims {
		work.Go(func() {
			out.Claims = a.claimHistory(ctx, k, s, &d.Spec.Template.Spec, window.End.Sub(window.Start), now, state)
		})
	}
	out.State = state
	var pods []*core.Pod
	if state == "available" {
		pods, out.State = advicePods(ctx, k, d)
	}
	if out.State == "available" {
		out.Containers, out.State = a.provider.containerHistory(ctx, s, d, pods, window)
	} else {
		for _, c := range d.Spec.Template.Spec.Containers {
			in := adviceContainer(c, out.Replicas)
			out.Containers = append(out.Containers, resourceAdvice{
				Name: c.Name, CPU: adviceStats(nil, in.cpuRequest, in.cpuLimit, 0, out.Replicas),
				Memory: adviceStats(nil, in.memoryRequest, in.memoryLimit, 0, out.Replicas), Reasons: []string{},
			})
		}
	}
	work.Wait()
	switch out.State {
	case "disabled":
		out.Reasons = append(out.Reasons, "Prometheus history is disabled. Current requests are shown.")
	case "denied":
		out.Reasons = append(out.Reasons, "This session cannot read the shared history or the required rollout inventory.")
	case "missing":
		out.Reasons = append(out.Reasons, "The required inventory API is unavailable on this cluster.")
	case "unavailable":
		out.Reasons = append(out.Reasons, "The history provider or rollout inventory could not be read.")
	case "partial":
		out.Reasons = append(out.Reasons, "Some evidence is incomplete. Only comparable, covered readings can support advice.")
	case "noSamples":
		out.Reasons = append(out.Reasons, "No historical samples are available for the current container lifetimes.")
	case "incomparable":
		out.Reasons = append(out.Reasons, "Wait for one stable rollout with comparable container lifetimes.")
	}
	if out.NamespaceUID == "" {
		out.Reasons = append(out.Reasons, "The namespace identity could not be verified.")
	}
	if out.Owner != "direct" {
		out.Reasons = append(out.Reasons, "Export the request diff and review it through the workload owner.")
	}
	out.CanReview = a.writeEnabled(r) && out.NamespaceUID != "" && out.Owner == "direct" && out.Rollout == "ready" &&
		slices.ContainsFunc(out.Containers, func(c resourceAdvice) bool { return c.CPU.Proposed != "" || c.Memory.Proposed != "" })
	return out
}

func adviceContainer(c core.Container, replicas int) usageWindow {
	return usageWindow{replicas: replicas,
		cpuRequest: adviceQuantity(c.Resources.Requests, core.ResourceCPU), memoryRequest: adviceQuantity(c.Resources.Requests, core.ResourceMemory),
		cpuLimit: adviceQuantity(c.Resources.Limits, core.ResourceCPU), memoryLimit: adviceQuantity(c.Resources.Limits, core.ResourceMemory)}
}

func advicePods(ctx context.Context, k *kube.Clients, d *apps.Deployment) ([]*core.Pod, string) {
	if *d.Spec.Replicas < 1 || *d.Spec.Replicas > adviceMaxPods || len(d.Spec.Template.Spec.Containers) > adviceMaxContainers || adviceRollout(d) != "ready" {
		return nil, "incomparable"
	}
	selector, err := meta.LabelSelectorAsSelector(d.Spec.Selector)
	if err != nil || selector.Empty() || !selector.Matches(labels.Set(d.Spec.Template.Labels)) {
		return nil, "incomparable"
	}
	appsAPI, err := k.AppsV1()
	if err != nil {
		return nil, "unavailable"
	}
	coreAPI, err := k.CoreV1()
	if err != nil {
		return nil, "unavailable"
	}
	const limit = 100
	opts := meta.ListOptions{LabelSelector: selector.String(), Limit: limit}
	sets, err := appsAPI.ReplicaSets(d.Namespace).List(ctx, opts)
	if err != nil {
		return nil, storageReadState(err, false)
	}
	if sets.Items == nil || sets.Continue != "" || len(sets.Items) > limit {
		return nil, "partial"
	}
	owned := map[string]*apps.ReplicaSet{}
	var current *apps.ReplicaSet
	for i := range sets.Items {
		rs := &sets.Items[i]
		if !diagnosticIdentity(rs, d.Namespace, "") || !selector.Matches(labels.Set(rs.Labels)) {
			return nil, "unavailable"
		}
		ref := meta.GetControllerOfNoCopy(rs)
		if ref == nil || ref.APIVersion != "apps/v1" || ref.Kind != "Deployment" || ref.Name != d.Name || ref.UID != d.UID {
			continue
		}
		if owned[rs.Name] != nil {
			return nil, "unavailable"
		}
		owned[rs.Name] = rs
		if rs.DeletionTimestamp == nil && rolloutSameTemplate(rs.Spec.Template, d.Spec.Template) {
			if current != nil {
				return nil, "incomparable"
			}
			current = rs
		}
	}
	if current == nil {
		return nil, "incomparable"
	}
	list, err := coreAPI.Pods(d.Namespace).List(ctx, opts)
	if err != nil {
		return nil, storageReadState(err, false)
	}
	if list.Items == nil || list.Continue != "" || len(list.Items) > limit {
		return nil, "partial"
	}
	pods := []*core.Pod{}
	names, uids := map[string]bool{}, map[string]bool{}
	images := map[string]string{}
	for i := range list.Items {
		p := &list.Items[i]
		uid := string(p.UID)
		if !diagnosticIdentity(p, d.Namespace, "") || !historyUID.MatchString(uid) || !selector.Matches(labels.Set(p.Labels)) ||
			names[p.Name] || uids[uid] {
			return nil, "unavailable"
		}
		names[p.Name], uids[uid] = true, true
		parent := meta.GetControllerOfNoCopy(p)
		if parent == nil || parent.APIVersion != "apps/v1" || parent.Kind != "ReplicaSet" || owned[parent.Name] == nil {
			continue
		}
		if diagnosticTerminal(p) {
			continue
		}
		if parent.Name != current.Name || parent.UID != current.UID || p.DeletionTimestamp != nil || p.CreationTimestamp.IsZero() || p.Status.Phase != core.PodRunning ||
			!adviceSameContainers(p, d, images) {
			return nil, "incomparable"
		}
		pods = append(pods, p)
	}
	if len(pods) != int(*d.Spec.Replicas) {
		return nil, "incomparable"
	}
	return pods, "available"
}

func adviceSameContainers(p *core.Pod, d *apps.Deployment, images map[string]string) bool {
	template := d.Spec.Template.Spec.Containers
	if len(p.Spec.Containers) != len(template) || len(p.Status.ContainerStatuses) != len(template) {
		return false
	}
	for i, c := range template {
		actual := p.Spec.Containers[i]
		status := slices.IndexFunc(p.Status.ContainerStatuses, func(s core.ContainerStatus) bool { return s.Name == c.Name })
		if status < 0 || c.Name != actual.Name || c.Image != actual.Image || !equality.Semantic.DeepEqual(c.Resources, actual.Resources) {
			return false
		}
		s := p.Status.ContainerStatuses[status]
		if s.ImageID == "" || s.State.Running == nil || s.State.Running.StartedAt.IsZero() || (images[c.Name] != "" && images[c.Name] != s.ImageID) {
			return false
		}
		images[c.Name] = s.ImageID
	}
	return true
}

type adviceTraceKey struct{ pod, container string }

func adviceQueries(s adviceSelection, pods []*core.Pod, step time.Duration) []string {
	selectors := make([]string, 0, len(pods))
	for _, p := range pods {
		id := ".*/pod" + regexp.QuoteMeta(string(p.UID)) + "(/.*)?|.*[-/]pod" +
			regexp.QuoteMeta(strings.ReplaceAll(string(p.UID), "-", "_")) + `\.slice(/.*)?`
		selectors = append(selectors, `{job="kubernetes-cadvisor",namespace=`+strconv.Quote(s.namespace)+
			`,pod=`+strconv.Quote(p.Name)+`,id=~`+strconv.Quote(id)+`,container!="",container!="POD"}`)
	}
	bucket := strconv.Itoa(int(step.Seconds())) + "s"
	makeQuery := func(makePart func(string) string) string {
		parts := make([]string, 0, len(selectors))
		for _, sel := range selectors {
			parts = append(parts, makePart(sel))
		}
		return strings.Join(parts, " or ")
	}
	return []string{
		makeQuery(func(match string) string {
			m := "container_cpu_usage_seconds_total" + match
			return fmt.Sprintf("sum by (pod,container) (max by (pod,container,cpu) (rate(%s[5m]) and %s))", m, m)
		}),
		makeQuery(func(match string) string {
			return "max by (pod,container) (container_memory_working_set_bytes" + match + ")"
		}),
		makeQuery(func(match string) string {
			return "max by (pod,container) (max_over_time(container_memory_working_set_bytes" + match + "[" + bucket + "]))"
		}),
		makeQuery(func(match string) string {
			return "max by (pod,container) (max_over_time(container_oom_events_total" + match + "[" + bucket + "]))"
		}),
		makeQuery(func(match string) string {
			return "max by (pod,container) (increase(container_cpu_cfs_throttled_periods_total" + match + "[" + bucket +
				"]) / clamp_min(increase(container_cpu_cfs_periods_total" + match + "[" + bucket + "]), 1))"
		}),
	}
}

type adviceTraces struct {
	state   string
	streams map[adviceTraceKey][]model.SamplePair
}

func (p historyProvider) adviceRange(ctx context.Context, query string, window promv1.Range, expected map[adviceTraceKey]bool, key func(model.Metric) adviceTraceKey) adviceTraces {
	out := adviceTraces{state: "unavailable", streams: map[adviceTraceKey][]model.SamplePair{}}
	select {
	case p.slots <- struct{}{}:
		defer func() { <-p.slots }()
	case <-ctx.Done():
		return out
	}
	value, warnings, _, err := p.api.QueryRange(ctx, query, window, promv1.WithTimeout(3*time.Second))
	matrix, ok := value.(model.Matrix)
	if err != nil || !ok || len(matrix) > len(expected) {
		return out
	}
	out.state = "available"
	if len(warnings) > 0 {
		out.state = "partial"
	}
	limit := int(window.End.Sub(window.Start)/window.Step) + 1
	for _, series := range matrix {
		if series == nil || len(series.Histograms) != 0 || len(series.Values) > limit {
			return adviceTraces{state: "unavailable"}
		}
		id := key(series.Metric)
		if !expected[id] || out.streams[id] != nil {
			return adviceTraces{state: "unavailable"}
		}
		points := make([]model.SamplePair, 0, len(series.Values))
		var last time.Time
		for _, point := range series.Values {
			stamp := point.Timestamp.Time().UTC()
			if !stamp.After(last) || stamp.Before(window.Start) || stamp.After(window.End) || stamp.Sub(window.Start)%window.Step != 0 ||
				!historyFinite(float64(point.Value)) {
				out.state = "partial"
				continue
			}
			points = append(points, point)
			last = stamp
		}
		out.streams[id] = points
	}
	return out
}

func (p historyProvider) containerHistory(ctx context.Context, s adviceSelection, d *apps.Deployment, pods []*core.Pod, window promv1.Range) ([]resourceAdvice, string) {
	ctx, cancel := context.WithTimeout(ctx, historyProviderTimeout)
	defer cancel()
	traces := make([]adviceTraces, 5)
	allowed := map[adviceTraceKey]bool{}
	for _, pod := range pods {
		for _, c := range d.Spec.Template.Spec.Containers {
			allowed[adviceTraceKey{pod.Name, c.Name}] = true
		}
	}
	var work sync.WaitGroup
	for i, query := range adviceQueries(s, pods, window.Step) {
		work.Go(func() {
			traces[i] = p.adviceRange(ctx, query, window, allowed, func(m model.Metric) adviceTraceKey {
				return adviceTraceKey{string(m["pod"]), string(m["container"])}
			})
		})
	}
	work.Wait()
	out := []resourceAdvice{}
	state, samples, failed := "available", false, false
	expected := int(window.End.Sub(window.Start)/window.Step) + 1
	for _, c := range d.Spec.Template.Spec.Containers {
		in := adviceContainer(c, len(pods))
		in.expected, in.comparable, in.riskCovered = expected*len(pods), true, true
		for _, pod := range pods {
			id := adviceTraceKey{pod.Name, c.Name}
			index := slices.IndexFunc(pod.Status.ContainerStatuses, func(s core.ContainerStatus) bool { return s.Name == c.Name })
			status := pod.Status.ContainerStatuses[index]
			if term := status.LastTerminationState.Terminated; term != nil && term.Reason == "OOMKilled" && (term.FinishedAt.IsZero() || !term.FinishedAt.Time.Before(window.Start)) {
				in.oom = true
			}
			earliest := maxTime(status.State.Running.StartedAt.Time, pod.CreationTimestamp.Time).Add(window.Step)
			var counts [5]int
			var last [5]time.Time
			for i, trace := range traces {
				if trace.state != "available" {
					failed = true
					if i < 2 {
						in.comparable = false
					} else {
						in.riskCovered = false
					}
				}
				for _, point := range trace.streams[id] {
					if point.Timestamp.Time().Before(earliest) {
						continue
					}
					counts[i]++
					last[i] = point.Timestamp.Time()
					v := float64(point.Value)
					switch i {
					case 0:
						in.cpu = append(in.cpu, v)
					case 1:
						in.memory = append(in.memory, v)
					case 2:
						in.memoryPeak = max(in.memoryPeak, v)
					case 3:
						in.oom = in.oom || v > 0
					case 4:
						in.throttled = in.throttled || v >= 0.2
					}
				}
			}
			// Require coverage for each replica. One long-lived Pod cannot hide a gap on another.
			meetsCoverage := func(i int) bool {
				return counts[i]*10 >= expected*9 && !last[i].Before(window.End.Add(-window.Step))
			}
			in.comparable = in.comparable && meetsCoverage(0) && meetsCoverage(1)
			in.riskCovered = in.riskCovered && meetsCoverage(2) && meetsCoverage(3) && meetsCoverage(4)
			// An observed restart may obscure a peak before the current lifetime.
			if status.RestartCount > 0 {
				in.comparable = in.comparable && !status.State.Running.StartedAt.Time.After(window.Start)
			}
		}
		advice := recommendRequests(in)
		advice.Name = c.Name
		out = append(out, advice)
		samples = samples || len(in.cpu)+len(in.memory) > 0
		if !in.comparable || !in.riskCovered {
			state = "partial"
		}
	}
	if !samples {
		state = "noSamples"
		if failed {
			state = "unavailable"
		}
	}
	return out, state
}

func maxTime(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}
