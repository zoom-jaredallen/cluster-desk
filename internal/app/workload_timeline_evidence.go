package app

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	networking "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const timelineRollouts = "ReplicaSets"

func (t *timelineRead) revisions(history rolloutHistory) {
	ordered := make([]apps.ReplicaSet, 0, len(history.sets))
	for _, set := range history.sets {
		if timelineValid(&set, t.query.ns, "") {
			ordered = append(ordered, set)
		}
	}
	slices.SortFunc(ordered, func(a, b apps.ReplicaSet) int {
		return strings.Compare(a.Name, b.Name)
	})
	slices.SortStableFunc(ordered, func(a, b apps.ReplicaSet) int {
		return cmp.Compare(rolloutNumber(a.Annotations[deploymentRevision]), rolloutNumber(b.Annotations[deploymentRevision]))
	})
	if history.err != nil {
		t.sourceError(timelineRollouts, history.err, len(ordered) > 0)
	} else {
		t.coverage(timelineRollouts, "complete", "Only retained revisions are available.")
	}
	rollback := timelineLink("rollout", t.result.Target)
	for i := range ordered {
		set := &ordered[i]
		ref := timelineRef(set, "apps/v1", "ReplicaSet")
		t.refs[set.UID] = ref
		revision := rolloutNumber(set.Annotations[deploymentRevision])
		var changes []client.TimelineChange
		at := set.CreationTimestamp.Time
		summary := "ReplicaSet retained"
		if revision > 0 && history.err == nil {
			summary = fmt.Sprintf("Deployment revision %d retained", revision)
			// A rollback can reuse an old ReplicaSet and update its revision
			// annotation in place. Creation time proves when the set was
			// created, not when a new rollout last selected it.
			if i > 0 {
				previous := &ordered[i-1]
				if rolloutNumber(previous.Annotations[deploymentRevision])+1 == revision &&
					!previous.CreationTimestamp.IsZero() && previous.CreationTimestamp.Before(&set.CreationTimestamp) {
					changes = timelineTemplateChanges(&previous.Spec.Template.Spec, &set.Spec.Template.Spec)
				} else if !previous.CreationTimestamp.Before(&set.CreationTimestamp) {
					at = time.Time{}
				}
			}
		}
		t.observed(timelineRollouts, ref.UID, "change", summary, ref, at, changes, rollback)
	}
}

func (t *timelineRead) graph(root *traceObject, history rolloutHistory) *traceGraph {
	if root.Spec.Replicas == nil {
		one := int32(1)
		root.Spec.Replicas = &one
	}
	graph := &traceGraph{ctx: t.ctx, clients: t.clients, ns: t.query.ns, budget: 14,
		cache: map[string]*traceInventory{}, indices: map[string]int{}, linked: map[client.ApplicationTraceEdge]bool{},
		expanded: map[string]bool{}, report: client.ApplicationTrace{State: "complete", Root: root.id()}}
	graph.cache["Deployment"] = &traceInventory{objects: []*traceObject{root}, names: map[string]*traceObject{root.Name: root}}
	graph.cache["ReplicaSet"] = &traceInventory{names: map[string]*traceObject{}}
	// Delivery and certificate links are loaded explicitly, only when an
	// associated resource exists and the corresponding module is available.
	graph.cache["Kustomization"], graph.cache["HelmRelease"] = nil, nil
	for _, set := range history.sets {
		raw, err := json.Marshal(&set)
		if err == nil {
			if o, err := decodeTraceObject(raw, "ReplicaSet", t.query.ns, ""); err == nil {
				graph.cache["ReplicaSet"].names[set.Name] = o
			}
		}
	}
	graph.add(nil, root, "")
	return graph
}

func (t *timelineRead) pods(graph *traceGraph, history rolloutHistory) {
	items := graph.list("Pod")
	if items == nil {
		t.graphSource("Pods", graph)
		return
	}
	if history.err != nil {
		t.coverage("Pods", "partial", "Some Pod owners may be missing from the retained revision list.")
	} else {
		t.coverage("Pods", "complete", "")
	}
	for _, pod := range items.objects {
		ref := traceOwner(pod)
		if ref == nil || ref.Kind != "ReplicaSet" || ref.APIVersion != "apps/v1" || pod.Namespace != t.query.ns {
			continue
		}
		owner, ok := history.owners[ref.UID]
		if !ok || owner.name != ref.Name || !timelineValid(pod, t.query.ns, "") {
			continue
		}
		target := timelineRef(pod, "v1", "Pod")
		t.refs[pod.UID] = target
		links := []client.TimelineLink{}
		if t.logs {
			links = append(links, timelineLink("logs", target))
		}
		t.observed("Pods", target.UID+":created", "change", "Pod created", target, pod.CreationTimestamp.Time, nil, links...)
		graph.claims(pod)
	}
	for _, node := range graph.report.Nodes {
		if node.Kind == "PersistentVolumeClaim" {
			t.result.Links = append(t.result.Links, timelineLink("storage", timelineNodeRef(node)))
		}
	}
}

func timelineNodeRef(node client.ApplicationTraceNode) client.TimelineReference {
	return client.TimelineReference{ApiVersion: node.ApiVersion, Kind: node.Kind, Name: node.Name, Namespace: node.Namespace,
		UID: node.UID, ResourceVersion: node.ResourceVersion}
}

func (t *timelineRead) sourceError(source string, err error, partial bool) {
	state := storageReadState(err, partial)
	switch state {
	case "denied":
		t.coverage(source, "denied", "The caller cannot read this evidence.")
	case "partial", "limited":
		t.coverage(source, "partial", "Only part of this evidence was available.")
	default:
		t.coverage(source, "unavailable", "This evidence could not be read.")
	}
}

func (t *timelineRead) graphSource(source string, graph *traceGraph) {
	for _, warning := range graph.report.Warnings {
		if warning == source+" access denied." || strings.TrimSuffix(source, "s")+" access denied." == warning ||
			source == "Services and endpoints" && slices.Contains([]string{"Service access denied.", "EndpointSlice access denied.", "Pod access denied."}, warning) {
			t.coverage(source, "denied", "The caller cannot read this evidence.")
			return
		}
	}
	t.coverage(source, "partial", "Some resource relationships could not be confirmed.")
}

func (t *timelineRead) events() {
	api, err := t.clients.CoreV1()
	if err != nil {
		t.sourceError("Kubernetes events", err, false)
		return
	}
	before := len(t.result.Observations)
	skew := false
	budget := 6
	err = rolloutList(t.ctx, &budget, meta.ListOptions{}, func(opts meta.ListOptions) ([]core.Event, string, error) {
		list, err := api.Events(t.query.ns).List(t.ctx, opts)
		if err != nil {
			return nil, "", err
		}
		return list.Items, list.Continue, nil
	}, func(e *core.Event) error {
		target, match := t.refs[e.InvolvedObject.UID]
		ref := e.InvolvedObject
		if !match || target.ApiVersion != ref.APIVersion || target.Kind != ref.Kind || target.Name != ref.Name ||
			ref.Namespace != t.query.ns || !timelineValid(e, t.query.ns, "") {
			return nil
		}
		item := client.OperationEvent{ObjectKind: target.Kind}
		diagnosticEventSummary(e, &item)
		at, _ := diagnosticEventTime(e)
		skew = skew || at.After(t.now) || at.IsZero()
		links := []client.TimelineLink{}
		if target.Kind == "Pod" && t.logs {
			links = append(links, timelineLink("logs", target))
		}
		status := "change"
		if e.Type == core.EventTypeWarning {
			status = "failed"
		}
		t.observed("Kubernetes events", string(e.UID), status, item.Summary, target, at, nil, links...)
		return nil
	})
	if err != nil {
		t.sourceError("Kubernetes events", err, before != len(t.result.Observations))
	} else if skew {
		t.coverage("Kubernetes events", "partial", "Unknown or future occurrence times are shown without a time.")
	} else {
		t.coverage("Kubernetes events", "complete", "Events for the current UID chain that Kubernetes still retains.")
	}
}

func (t *timelineRead) configuration(deployment *apps.Deployment, s *Server) {
	refs := timelineConfigRefs(&deployment.Spec.Template.Spec)
	if len(refs) == 0 {
		t.coverage("Configuration", "complete", "The Deployment has no direct configuration references.")
		return
	}
	api, err := t.clients.CoreV1()
	if err != nil {
		t.sourceError("Configuration", err, false)
		return
	}
	const maxRefs = 6
	count, denied, missing := 0, 0, 0
	for _, ref := range refs[:min(maxRefs, len(refs))] {
		resource := "configmaps"
		if ref.kind == "Secret" {
			resource = "secrets"
		}
		data, err := api.RESTClient().Get().Namespace(t.query.ns).Resource(resource).Name(ref.name).
			SetHeader("Accept", "application/json;as=PartialObjectMetadata;g=meta.k8s.io;v=v1").DoRaw(t.ctx)
		if err != nil {
			if apierrors.IsForbidden(err) || apierrors.IsUnauthorized(err) {
				denied++
			} else if apierrors.IsNotFound(err) {
				missing++
			}
			continue
		}
		var o meta.PartialObjectMetadata
		if json.Unmarshal(data, &o) != nil || o.Kind != "PartialObjectMetadata" || o.APIVersion != "meta.k8s.io/v1" ||
			!timelineValid(&o, t.query.ns, ref.name) {
			continue
		}
		count++
		target := timelineRef(&o, "v1", ref.kind)
		link := timelineLink("configuration", target)
		t.result.Links = append(t.result.Links, link)
		stamp := s.configEditTime(t.query.ns, client.ConfigReference{Kind: target.Kind, Name: target.Name, UID: target.UID, ResourceVersion: target.ResourceVersion, State: "present"})
		if at, err := time.Parse(time.RFC3339Nano, stamp); err == nil {
			t.observed("Configuration", target.UID+":edit:"+target.ResourceVersion, "change", ref.kind+" changed in Cluster Desk", target, at, nil, link)
		}
		t.observed("Configuration", target.UID+":created", "change", "Referenced "+ref.kind+" created", target, o.CreationTimestamp.Time, nil, link)
	}
	switch {
	case denied == len(refs):
		t.coverage("Configuration", "denied", "The caller cannot read referenced metadata.")
	case missing == len(refs):
		t.coverage("Configuration", "partial", "No referenced configuration object was present.")
	case count == 0:
		t.coverage("Configuration", "unavailable", "Referenced metadata could not be verified.")
	case count < len(refs):
		t.coverage("Configuration", "partial", "Some referenced metadata could not be verified or reached the read limit.")
	default:
		t.coverage("Configuration", "partial", "Only confirmed console edits matching the current revision have an edit time. External changes can be missing.")
	}
}

func (t *timelineRead) delivery(root *traceObject, enabled bool) {
	if !enabled {
		t.coverage("Flux", "disabled", "GitOps is disabled.")
		return
	}
	matched := false
	state := "complete"
	for _, kind := range []string{"Kustomization", "HelmRelease"} {
		res := traceResource(kind)
		key := res.Group
		name, ns := root.Labels[key+"/name"], root.Labels[key+"/namespace"]
		if name == "" {
			continue
		}
		matched = true
		if ns != t.query.ns || !storageValidName(name) {
			state = "partial"
			continue
		}
		api, err := t.clients.Dynamic()
		if err != nil {
			state = "partial"
			continue
		}
		o, err := api.Resource(res).Namespace(ns).Get(t.ctx, name, meta.GetOptions{})
		if err != nil || o.GetKind() != kind || o.GetAPIVersion() != res.GroupVersion().String() || !timelineValid(o, ns, name) {
			state = "partial"
			continue
		}
		target := timelineRef(o, o.GetAPIVersion(), kind)
		info := deliveryItem(o)
		link := timelineLink("gitops", target)
		t.result.Links = append(t.result.Links, link)
		health, summary := "unknown", "Related Flux resource observed"
		if info.Health == "ready" {
			health, summary = "healthy", "Related Flux resource reports Ready"
		} else if info.Health == "failed" {
			health, summary = "failed", "Related Flux resource reports a failure"
		}
		if applied := deliveryRevisionValue(o.Object, "status", "lastAppliedRevision"); applied != "" {
			summary += " · Applied revision " + applied
		}
		t.observed("Flux", target.UID+":live", health, summary, target, time.Time{}, nil, link)
	}
	if !matched {
		t.coverage("Flux", "complete", "No corresponding Flux labels were present.")
	} else {
		t.coverage("Flux", state, "Flux labels indicate a relationship. Review the delivery inventory to verify management.")
	}
}

func (t *timelineRead) network(graph *traceGraph, root *traceObject, workload rolloutSnapshot, certificates bool) {
	status := workload.workload
	switch status.Health {
	case "Ready":
		t.result.Health, t.result.Reason = "healthy", "The Deployment reports its current replicas available."
	case "Scaled down":
		t.result.Health, t.result.Reason = "scaledDown", "The Deployment is scaled to zero."
	case "Failed":
		t.result.Health, t.result.Reason = "degraded", "The current Deployment rollout reports a failure."
	case "Progressing":
		t.result.Health, t.result.Reason = "unknown", "The current rollout has not yet been verified."
	}
	services := graph.list("Service")
	if services == nil || graph.cache["Pod"] == nil {
		t.graphSource("Services and endpoints", graph)
		t.networkUnknown()
		return
	}
	matched, partial := 0, false
	for _, svc := range services.objects {
		if !timelineServiceRelated(svc, root, graph.cache["Pod"], t.refs) {
			continue
		}
		matched++
		if matched > 8 {
			partial = true
			break
		}
		target := timelineRef(svc, "v1", "Service")
		link := timelineLink("network", target)
		t.result.Links = append(t.result.Links, link)
		for i, port := range svc.Service.Ports {
			if i == 8 {
				partial = true
				break
			}
			path := graph.backend(svc.Name, svc, port)
			observation := "unknown"
			switch path.Health {
			case "failed":
				observation = "failed"
				if t.result.FirstFailure == nil && t.result.Health != "scaledDown" {
					t.result.FirstFailure = &link
					t.result.Health, t.result.Reason = "degraded", "A related Service has a failed endpoint check. Client reachability is separate."
				}
			case "ready":
				observation = "healthy"
			case "scaledDown":
			default:
				partial = true
			}
			t.observed("Services and endpoints", target.UID+":"+strconv.Itoa(int(port.Port))+"/"+string(port.Protocol), observation,
				fmt.Sprintf("%s port %d · %s", svc.Name, port.Port, path.Reason), target, time.Time{}, nil, link)
		}
	}
	if partial {
		t.graphSource("Services and endpoints", graph)
		t.networkUnknown()
	} else {
		t.coverage("Services and endpoints", "complete", "Readiness evidence is separate from client reachability.")
	}
	if matched > 0 {
		t.routeLinks(graph, services, certificates)
	}
}

func (t *timelineRead) networkUnknown() {
	if t.result.Health == "healthy" {
		t.result.Health, t.result.Reason = "unknown", "Deployment replicas are available. Current endpoint evidence is incomplete."
	}
}

func (t *timelineRead) routeLinks(graph *traceGraph, services *traceInventory, certificates bool) {
	related := map[string]bool{}
	for _, link := range t.result.Links {
		if link.View == "network" && link.Target.Kind == "Service" && services.names[link.Target.Name] != nil {
			related[link.Target.Name] = true
		}
	}
	ingresses := graph.list("Ingress")
	if ingresses == nil {
		t.graphSource("Ingress", graph)
		return
	}
	tlsNames := map[string]bool{}
	for _, ingress := range ingresses.objects {
		uses := func(b *networking.IngressBackend) bool {
			return b != nil && b.Service != nil && related[b.Service.Name]
		}
		matches := uses(ingress.Spec.DefaultBackend)
		for _, rule := range ingress.Spec.Rules {
			if rule.HTTP == nil {
				continue
			}
			for _, path := range rule.HTTP.Paths {
				matches = matches || uses(&path.Backend)
			}
		}
		if matches {
			target := timelineRef(ingress, ingress.APIVersion, ingress.Kind)
			t.result.Links = append(t.result.Links, timelineLink("network", target))
			for _, tls := range ingress.Spec.TLS {
				tlsNames[tls.SecretName] = true
			}
		}
		if len(t.result.Links) >= 32 {
			t.coverage("Ingress", "partial", "Some related links were omitted at the response limit.")
			return
		}
	}
	t.coverage("Ingress", "complete", "Observed route references. DNS and TLS are checked separately.")
	if certificates && len(tlsNames) > 0 {
		t.certificateLinks(graph, tlsNames)
	}
}

func (t *timelineRead) certificateLinks(graph *traceGraph, names map[string]bool) {
	certs := graph.list("Certificate")
	if certs == nil {
		t.graphSource("Certificate", graph)
		return
	}
	for _, cert := range certs.objects {
		if !names[cert.Spec.SecretName] || cert.Spec.SecretName == "" {
			continue
		}
		if len(t.result.Links) >= 32 {
			t.coverage("Certificate", "partial", "Some related links were omitted at the response limit.")
			return
		}
		target := timelineRef(cert, cert.APIVersion, cert.Kind)
		link := timelineLink("certificate", target)
		t.result.Links = append(t.result.Links, link)
		health, reason := cert.health()
		state := "unknown"
		switch health {
		case "ready":
			state = "healthy"
		case "failed":
			state = "failed"
		}
		t.observed("Certificate", target.UID+":current", state, reason, target, time.Time{}, nil, link)
	}
	t.coverage("Certificate", "complete", "Matches are based on names of TLS references. Certificate trust is checked separately.")
}
