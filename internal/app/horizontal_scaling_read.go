package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	auth "k8s.io/api/authorization/v1"
	auto "k8s.io/api/autoscaling/v2"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/labels"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
)

type horizontalReport struct {
	Target            client.CapacityTarget `json:"target"`
	Replicas          int32                 `json:"replicas"`
	Policies          []horizontalPolicy    `json:"policies"`
	MetricsState      string                `json:"metricsState"`
	EventsState       string                `json:"eventsState"`
	Actions           []string              `json:"actions"`
	Warnings          []string              `json:"warnings"`
	ObservedAt        string                `json:"observedAt"`
	ReviewToken       string                `json:"reviewToken,omitempty"`
	EstimatedReplicas *int                  `json:"estimatedReplicas,omitempty"`
	SourceURL         string                `json:"sourceURL,omitempty"`
	Previous          *horizontalPolicy     `json:"previous,omitempty"`
}

type horizontalPolicy struct {
	Identity        client.CapacityTarget `json:"identity"`
	MinReplicas     int32                 `json:"minReplicas"`
	MaxReplicas     int32                 `json:"maxReplicas"`
	TargetCPU       *int32                `json:"targetCPU,omitempty"`
	CurrentCPU      *int32                `json:"currentCPU,omitempty"`
	CurrentReplicas int32                 `json:"currentReplicas"`
	DesiredReplicas int32                 `json:"desiredReplicas"`
	Metrics         []string              `json:"metrics"`
	Conditions      []string              `json:"conditions"`
	Events          []string              `json:"events"`
	LastScaleTime   string                `json:"lastScaleTime,omitempty"`
}

func horizontalRead(ctx context.Context, c *kube.Clients, ns, name string, metrics bool) (horizontalScalingEvidence, error) {
	e := horizontalScalingEvidence{namespace: ns, metricsState: "unchecked"}
	api, err := c.AppsV1()
	if err != nil {
		return e, err
	}
	d, err := api.Deployments(ns).Get(ctx, name, meta.GetOptions{})
	if err != nil {
		return e, diagnosticReadError(err, "Cannot read the selected Deployment. Check access and refresh.")
	}
	if !diagnosticIdentity(d, ns, name) || d.DeletionTimestamp != nil || d.Spec.Replicas == nil {
		return e, kube.E(409, "The Deployment identity or replica count is unavailable. Refresh and review again.")
	}
	e.deployment = d
	e.target = horizontalTarget("Deployment", d)
	e.policies = horizontalInventory(ctx, c, ns)
	if e.policies.state != "available" {
		_, err = e.owner()
		return e, err
	}
	if metrics {
		api, err := c.CoreV1()
		if err != nil {
			return e, err
		}
		e.collectMetrics(ctx, api)
	}
	return e, nil
}

// Match the controller selector, including Pods belonging to older ReplicaSets.
// Keep only the live request data needed for the coverage checks.
func (e *horizontalScalingEvidence) collectMetrics(ctx context.Context, api coreclient.CoreV1Interface) {
	selector, err := meta.LabelSelectorAsSelector(e.deployment.Spec.Selector)
	if err != nil || e.deployment.Spec.Selector == nil || selector.Empty() || !selector.Matches(labels.Set(e.deployment.Spec.Template.Labels)) {
		e.metricsState = "unavailable"
		return
	}
	e.pods = diagnosticRead(ctx, []string{e.namespace}, meta.ListOptions{LabelSelector: selector.String()}, func(ns string, opts meta.ListOptions) ([]core.Pod, string, error) {
		page, err := api.Pods(ns).List(ctx, opts)
		if err != nil {
			return nil, "", err
		}
		if page.Items == nil || len(page.Items) > diagnosticPageSize {
			return nil, "", kube.E(502, "Unexpected Pod inventory.")
		}
		pods := []core.Pod{}
		for i := range page.Items {
			p := &page.Items[i]
			if !diagnosticIdentity(p, ns, "") || !selector.Matches(labels.Set(p.Labels)) {
				return nil, "", kube.E(502, "Unexpected Pod selector or identity.")
			}
			if p.DeletionTimestamp != nil || p.Status.Phase == core.PodSucceeded || p.Status.Phase == core.PodFailed {
				continue
			}
			slim := core.Pod{ObjectMeta: meta.ObjectMeta{Name: p.Name, Namespace: ns, UID: p.UID, ResourceVersion: p.ResourceVersion, CreationTimestamp: p.CreationTimestamp}}
			slim.Status.Phase = p.Status.Phase
			for _, container := range p.Spec.Containers {
				slim.Spec.Containers = append(slim.Spec.Containers, core.Container{Name: container.Name, Resources: container.Resources})
			}
			for _, container := range p.Spec.InitContainers {
				if container.RestartPolicy != nil && *container.RestartPolicy == core.ContainerRestartPolicyAlways {
					slim.Spec.InitContainers = append(slim.Spec.InitContainers, core.Container{Name: container.Name, Resources: container.Resources, RestartPolicy: container.RestartPolicy})
				}
			}
			pods = append(pods, slim)
		}
		return pods, page.Continue, nil
	})
	if e.pods.state != "available" {
		e.metricsState = e.pods.state
		return
	}
	if len(e.pods.items) == 0 {
		e.metricsState = "empty"
		return
	}
	// Metrics Server may ignore pagination. An incomplete or oversized
	// response cannot authorize a policy change.
	const limit = diagnosticPages * diagnosticPageSize
	data, err := api.RESTClient().Get().AbsPath("/apis/metrics.k8s.io/v1beta1/namespaces/"+e.namespace+"/pods").
		Param("labelSelector", selector.String()).Param("limit", strconv.Itoa(limit)).DoRaw(ctx)
	if err != nil {
		e.metricsState = storageReadState(err, false)
		return
	}
	var page struct {
		meta.TypeMeta `json:",inline"`
		meta.ListMeta `json:"metadata"`
		Items         []historyUsage `json:"items"`
	}
	if json.Unmarshal(data, &page) != nil || page.APIVersion != "metrics.k8s.io/v1beta1" || page.Kind != "PodMetricsList" || page.Items == nil {
		e.metricsState = "unavailable"
		return
	}
	if page.Continue != "" || len(page.Items) > limit {
		e.metricsState = "partial"
		return
	}
	e.metricsState = horizontalCoverage(e.pods.items, page.Items, time.Now())
}

func horizontalCoverage(pods []core.Pod, samples []historyUsage, now time.Time) string {
	byName := make(map[string]*historyUsage, len(samples))
	for i := range samples {
		sample := &samples[i]
		if byName[sample.Name] != nil {
			return "partial"
		}
		byName[sample.Name] = sample
	}
	for i := range pods {
		pod := &pods[i]
		sample := byName[pod.Name]
		if sample == nil || sample.Namespace != pod.Namespace || !historyValidReading(*sample, now) ||
			!historyMatchesReading(*sample, historyIdentity{uid: string(pod.UID), created: pod.CreationTimestamp.Time}) {
			return "partial"
		}
		delete(byName, pod.Name)
		if now.Sub(sample.Timestamp.Time) > 2*time.Minute {
			return "stale"
		}
		covered := map[string]bool{}
		for _, c := range sample.Containers {
			if !kube.Name(c.Name) || covered[c.Name] || historyAmount(c.Usage, core.ResourceCPU) == nil {
				return "partial"
			}
			covered[c.Name] = true
		}
		for _, containers := range [][]core.Container{pod.Spec.Containers, pod.Spec.InitContainers} {
			for _, c := range containers {
				if !covered[c.Name] {
					return "partial"
				}
			}
		}
	}
	return "available"
}

// Only a fixed vocabulary leaves the server. Condition messages, event
// messages and external metric identifiers can contain confidential values.
func horizontalSummary(h *auto.HorizontalPodAutoscaler, fresh bool) horizontalPolicy {
	p := horizontalPolicy{Identity: horizontalTarget("HorizontalPodAutoscaler", h), MinReplicas: 1, MaxReplicas: h.Spec.MaxReplicas,
		CurrentReplicas: h.Status.CurrentReplicas, DesiredReplicas: h.Status.DesiredReplicas, Metrics: []string{}, Conditions: []string{}, Events: []string{}}
	if h.Spec.MinReplicas != nil {
		p.MinReplicas = *h.Spec.MinReplicas
	}
	if h.Status.LastScaleTime != nil {
		p.LastScaleTime = diagnosticStamp(h.Status.LastScaleTime.Time)
	}
	for _, m := range h.Spec.Metrics {
		name := "Other"
		switch m.Type {
		case auto.ResourceMetricSourceType:
			name = "Resource"
			if m.Resource != nil {
				switch m.Resource.Name {
				case core.ResourceCPU:
					name = "CPU"
					if m.Resource.Target.Type == auto.UtilizationMetricType {
						p.TargetCPU = m.Resource.Target.AverageUtilization
					}
				case core.ResourceMemory:
					name = "Memory"
				}
			}
		case auto.ContainerResourceMetricSourceType, auto.ExternalMetricSourceType, auto.ObjectMetricSourceType, auto.PodsMetricSourceType:
			name = string(m.Type)
		}
		p.Metrics = append(p.Metrics, name)
		if len(p.Metrics) == 16 {
			break
		}
	}
	if h.Status.ObservedGeneration != nil && *h.Status.ObservedGeneration != h.Generation {
		p.Conditions = append(p.Conditions, "Waiting for the controller to observe this policy revision.")
		fresh = false
	}
	for _, condition := range h.Status.Conditions {
		if condition.Type != auto.AbleToScale && condition.Type != auto.ScalingActive && condition.Type != auto.ScalingLimited {
			continue
		}
		if condition.Status != core.ConditionTrue && condition.Status != core.ConditionFalse && condition.Status != core.ConditionUnknown {
			continue
		}
		line := string(condition.Type) + " " + string(condition.Status)
		switch condition.Reason {
		case "TooManyReplicas", "TooFewReplicas", "ScaleUpLimit", "ScaleDownLimit", "DesiredWithinRange", "FailedGetResourceMetric", "FailedComputeMetricsReplicas", "ValidMetricFound", "ReadyForNewScale", "ScaleDownStabilized", "ScaleUpStabilized", "ScalingDisabled", "FailedGetScale", "FailedUpdateScale", "SucceededRescale":
			line += " · " + condition.Reason
		}
		if condition.Type == auto.ScalingActive && condition.Status != core.ConditionTrue {
			fresh = false
		}
		if !condition.LastTransitionTime.IsZero() {
			line += " · " + diagnosticStamp(condition.LastTransitionTime.Time)
		}
		p.Conditions = append(p.Conditions, line)
		if len(p.Conditions) >= 8 {
			break
		}
	}
	if fresh {
		for _, m := range h.Status.CurrentMetrics {
			if m.Type == auto.ResourceMetricSourceType && m.Resource != nil && m.Resource.Name == core.ResourceCPU {
				p.CurrentCPU = m.Resource.Current.AverageUtilization
				break
			}
		}
	}
	return p
}

func horizontalEvents(ctx context.Context, c *kube.Clients, h *auto.HorizontalPodAutoscaler) ([]string, string) {
	out := []string{}
	api, err := c.CoreV1()
	if err != nil {
		return out, "unavailable"
	}
	page, err := api.Events(h.Namespace).List(ctx, meta.ListOptions{FieldSelector: fields.OneTermEqualSelector("involvedObject.uid", string(h.UID)).String(), Limit: diagnosticPageSize})
	if err != nil {
		return out, storageReadState(err, false)
	}
	if page.Items == nil || len(page.Items) > diagnosticPageSize {
		return out, "unavailable"
	}
	state := "available"
	if page.Continue != "" {
		state = "partial"
	}
	slices.SortFunc(page.Items, func(a, b core.Event) int {
		at, _ := diagnosticEventTime(&a)
		bt, _ := diagnosticEventTime(&b)
		return bt.Compare(at)
	})
	for i := range page.Items {
		ev := &page.Items[i]
		ref := ev.InvolvedObject
		if !diagnosticIdentity(ev, h.Namespace, "") || ref.Kind != "HorizontalPodAutoscaler" || ref.Namespace != h.Namespace || ref.Name != h.Name || ref.UID != h.UID {
			continue
		}
		switch ev.Reason {
		case "SuccessfulRescale", "FailedRescale", "FailedGetResourceMetric", "FailedComputeMetricsReplicas", "FailedGetScale", "FailedUpdateScale", "FailedGetPodsMetric", "FailedGetExternalMetric", "FailedGetObjectMetric":
		default:
			continue
		}
		at, count := diagnosticEventTime(ev)
		out = append(out, fmt.Sprintf("%s · %s ×%d", diagnosticStamp(at), ev.Reason, count))
		if len(out) == 10 {
			break
		}
	}
	return out, state
}

func horizontalPermission(ctx context.Context, c *kube.Clients, ns, action, name string) error {
	verb := map[string]string{"create": "create", "edit": "patch", "remove": "delete"}[action]
	if action == "create" {
		name = ""
	}
	allowed, err := c.Review(ctx, auth.ResourceAttributes{Group: auto.GroupName, Version: "v2", Resource: kube.AutoscalerResource.Resource, Namespace: ns, Verb: verb, Name: name})
	if err != nil {
		return diagnosticReadError(err, "Could not verify autoscaler permissions.")
	}
	if !allowed {
		return kube.E(403, "Kubernetes denied permission to "+action+" this autoscaler.")
	}
	return nil
}

func (s *Server) horizontalEstimate(r *http.Request, c *kube.Clients, access diagnosticAccess, out *horizontalReport, maximum int) {
	if maximum < 1 {
		return
	}
	if access.coverage == "cluster" && maximum <= 1000 {
		draft := client.CapacityDraft{Target: &out.Target, Replicas: &maximum}
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		defer cancel()
		snap, err := s.capacitySnapshot(ctx, r, c, access, capacityQuery{}, &draft)
		if err == nil && snap.NodesState == "available" && snap.PodsState == "available" && len(snap.Nodes) > 0 &&
			snap.QuotaState == "available" && snap.DefaultsState == "available" && snap.VolumeState == "available" &&
			snap.Outcome != "unknown" && len(snap.Findings) == 0 {
			estimate := min(maximum, snap.Current+snap.Placed)
			out.EstimatedReplicas = &estimate
			if estimate < maximum {
				out.Warnings = append(out.Warnings, fmt.Sprintf("Estimated capacity is %d replicas. The maximum remains %d.", estimate, maximum))
			}
			return
		}
	}
	out.Warnings = append(out.Warnings, "Placement data is incomplete. Capacity at the maximum is unknown.")
}

func (e horizontalScalingEvidence) report() horizontalReport {
	out := horizontalReport{Target: e.target, Replicas: *e.deployment.Spec.Replicas, Policies: []horizontalPolicy{}, MetricsState: e.metricsState, EventsState: "unchecked", Actions: []string{}, Warnings: []string{}, ObservedAt: diagnosticStamp(time.Now())}
	for i := range e.policies.items {
		h := &e.policies.items[i]
		ref := h.Spec.ScaleTargetRef
		if ref.APIVersion == apps.SchemeGroupVersion.String() && (ref.Kind == "Deployment" || ref.Kind == "deployment") && ref.Name == e.target.Name {
			out.Policies = append(out.Policies, horizontalSummary(h, e.metricsState == "available"))
			if len(out.Policies) == 16 {
				out.Warnings = append(out.Warnings, "Showing the first 16 matching policies.")
				break
			}
		}
	}
	if len(out.Policies) > 0 {
		out.Warnings = append(out.Warnings, "Manual scaling is locked while an autoscaler owns replicas.")
	}
	return out
}

func (s *Server) horizontalInspect(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	ns := r.PathValue("ns")
	access, err := s.operationsAccess(r, ns)
	if err != nil {
		return err
	}
	query := r.URL.Query()
	name := query.Get("deployment")
	if !kube.Label(ns) || !storageValidName(name) || len(query) != 1 || len(query["deployment"]) != 1 {
		return kube.E(400, "Select one Deployment in this namespace.")
	}
	c := kube.NewClients(s.Cluster.Base, h)
	ctx := r.Context()
	e, err := horizontalRead(ctx, c, ns, name, true)
	if err != nil {
		return err
	}
	owner, err := e.owner()
	if err != nil && err != horizontalMultiple {
		return err
	}
	out := e.report()
	if err == horizontalMultiple {
		out.Warnings = append(out.Warnings, err.Error())
		return diagnosticOutput(ctx, w, out)
	}
	var policy *client.CapacityTarget
	action, policyName := "create", name
	if owner != nil {
		policy = &out.Policies[0].Identity
		action, policyName = "edit", owner.Name
		out.Policies[0].Events, out.EventsState = horizontalEvents(ctx, c, owner)
		s.horizontalEstimate(r, c, access, &out, int(owner.Spec.MaxReplicas))
		_, _, out.SourceURL, _ = fluxSourceForObject(ctx, c, owner, s.pkiSourceAccess(r), "autoscaling", "HorizontalPodAutoscaler")
	}
	if owner == nil || pkiOwner(owner) == "Direct" && !k3sManaged(owner.ObjectMeta) {
		_, _, out.SourceURL, _ = fluxSourceForObject(ctx, c, e.deployment, s.pkiSourceAccess(r), "apps", "Deployment")
	}
	canWrite := s.permitWrite(r, "POST "+horizontalBase+"/apply")
	grant := func(action string) {
		if !canWrite {
			return
		}
		if err := horizontalPermission(ctx, c, ns, action, policyName); err != nil {
			out.Warnings = append(out.Warnings, err.Error())
		} else {
			out.Actions = append(out.Actions, action)
		}
	}
	if policy != nil && e.checkCPUPolicy(policy, nil) == nil {
		grant("remove")
	}
	if err := e.checkCPUPolicy(policy, horizontalCPU(name, 1, 1, 70)); err != nil {
		out.Warnings = append(out.Warnings, err.Error())
	} else {
		grant(action)
	}
	return diagnosticOutput(ctx, w, out)
}
