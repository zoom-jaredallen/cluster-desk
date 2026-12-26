package app

import (
	"slices"

	"clusterdesk.local/clusterdesk/api/client"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
)

func (o *traceObject) health() (string, string) {
	if o.DeletionTimestamp != nil {
		return "unknown", "Deletion in progress"
	}
	if o.Kind == "Pod" {
		switch o.Status.Phase {
		case "Succeeded":
			return "observed", "Pod completed successfully"
		case "Failed":
			return "failed", "Pod failed"
		}
	}
	switch o.Kind {
	case "Pod", "Certificate", "Kustomization", "HelmRelease":
		for _, c := range o.Status.Conditions {
			if c.Type != "Ready" {
				continue
			}
			if o.Kind != "Pod" && o.Generation > 0 && c.ObservedGeneration != o.Generation {
				return "unknown", "Waiting for the current generation"
			}
			if c.Status == "True" {
				return "ready", "Ready condition is true"
			}
			if c.Status == "False" {
				for _, container := range o.Spec.Containers {
					if container.ReadinessProbe != nil {
						return "failed", "Pod readiness is false. Check the configured readiness probe."
					}
				}
				return "failed", o.Kind + " is not ready"
			}
		}
		return "unknown", "No current readiness condition"
	case "PersistentVolumeClaim":
		if o.Status.Phase == "Bound" {
			return "ready", "Bound"
		}
		if o.Status.Phase == "Lost" {
			return "failed", "Volume lost"
		}
		return "unknown", "Binding unconfirmed"
	case "Job":
		for _, c := range o.Status.Conditions {
			if c.Status != "True" {
				continue
			}
			switch c.Type {
			case "Failed", "FailureTarget":
				return "failed", "Job failed"
			case "Complete":
				return "observed", "Job completed successfully"
			}
		}
		return "unknown", "Job completion unconfirmed"
	case "Deployment", "StatefulSet", "ReplicaSet":
		if o.Kind == "Deployment" && !o.Spec.Paused && o.Generation > 0 && o.Status.ObservedGeneration == o.Generation {
			// Ready replicas may all belong to the previous ReplicaSet.
			var deployment apps.Deployment
			for _, c := range o.Status.Conditions {
				deployment.Status.Conditions = append(deployment.Status.Conditions, apps.DeploymentCondition{
					Type: apps.DeploymentConditionType(c.Type), Status: core.ConditionStatus(c.Status), Reason: c.Reason,
				})
			}
			if failure := rolloutDeploymentFailure(&deployment); failure != "" {
				return "failed", failure
			}
		}
		if o.Spec.Replicas != nil {
			if *o.Spec.Replicas == 0 {
				return "scaledDown", "Scaled to zero"
			}
			if o.Status.ObservedGeneration == o.Generation && o.Status.ReadyReplicas != nil && *o.Status.ReadyReplicas >= *o.Spec.Replicas {
				return "ready", "Requested replicas ready"
			}
		}
		return "unknown", "Replica readiness unconfirmed"
	case "Ingress":
		return "observed", "External DNS and reachability unverified"
	}
	return "observed", o.Kind + " observed"
}

func (g *traceGraph) add(parent, o *traceObject, evidence string) bool {
	if g.ctx.Err() != nil {
		return false
	}
	id := o.id()
	if parent != nil {
		if _, ok := g.indices[parent.id()]; !ok {
			return false
		}
		if id == parent.id() || id == g.report.Root {
			g.warn("A cyclic reference was omitted.")
			return false
		}
		e := client.ApplicationTraceEdge{From: parent.id(), To: id, Evidence: evidence}
		if g.linked[e] {
			return false
		}
		if len(g.linked) >= 1200 {
			g.warn("The relationship limit was reached. Some branches are omitted.")
			return false
		}
		g.linked[e] = true
		g.report.Edges = append(g.report.Edges, e)
	}
	if _, ok := g.indices[id]; ok {
		return false
	}
	health, reason := o.health()
	g.indices[id] = len(g.report.Nodes)
	g.report.Nodes = append(g.report.Nodes, client.ApplicationTraceNode{Id: id, Kind: o.Kind, ApiVersion: o.APIVersion, Namespace: o.Namespace, Name: o.Name, UID: string(o.UID), ResourceVersion: o.ResourceVersion, Health: health, Reason: reason})
	g.delivery(o)
	return true
}

func (g *traceGraph) delivery(o *traceObject) {
	if o.Kind == "HelmRelease" || o.Kind == "Kustomization" {
		return
	}
	for _, kind := range []string{"Kustomization", "HelmRelease"} {
		group := traceResource(kind).Group
		name, ns := o.Labels[group+"/name"], o.Labels[group+"/namespace"]
		if name == "" && kind == "HelmRelease" {
			name, ns = o.Annotations["meta.helm.sh/release-name"], o.Annotations["meta.helm.sh/release-namespace"]
		}
		if name == "" || ns != g.ns {
			continue
		}
		if items := g.list(kind); items != nil {
			if related := items.names[name]; related != nil {
				g.add(o, related, "Delivery name")
			}
		}
	}
}

func (g *traceGraph) claims(pod *traceObject) {
	for _, volume := range pod.Spec.Volumes {
		ref := volume.PersistentVolumeClaim
		if ref == nil {
			continue
		}
		claims := g.list("PersistentVolumeClaim")
		if claims == nil {
			return
		}
		if claim := claims.names[ref.ClaimName]; claim != nil {
			g.add(pod, claim, "Claim name")
		} else {
			g.warn("A referenced volume claim is missing.")
		}
	}
}

func traceOwner(o *traceObject) *meta.OwnerReference {
	ref := meta.GetControllerOf(o)
	if ref == nil {
		return nil
	}
	count := 0
	for _, r := range o.OwnerReferences {
		if r.Controller != nil && *r.Controller {
			count++
		}
	}
	if count != 1 || ref.UID == "" || ref.Name == "" {
		return nil
	}
	return ref
}

func traceOwnedBy(child, parent *traceObject) bool {
	ref := traceOwner(child)
	return ref != nil && child.Namespace == parent.Namespace && ref.APIVersion == parent.APIVersion && ref.Kind == parent.Kind && ref.Name == parent.Name && ref.UID == parent.UID
}

// Follow only standard ownership chains. Labels and same-name replacements
// cannot establish ownership. Never issue a read for a caller-supplied kind.
func (g *traceGraph) ancestors(o *traceObject) {
	for depth := 0; depth < 10; depth++ {
		if g.expanded[o.id()] {
			return
		}
		g.expanded[o.id()] = true
		ref := traceOwner(o)
		if ref == nil {
			if meta.GetControllerOf(o) != nil {
				g.warn("Ambiguous controller identity.")
			}
			return
		}
		valid := o.Kind == "Pod" && slices.Contains([]string{"ReplicaSet", "StatefulSet", "DaemonSet", "Job"}, ref.Kind) ||
			o.Kind == "ReplicaSet" && ref.Kind == "Deployment" || o.Kind == "Job" && ref.Kind == "CronJob"
		if !valid || ref.APIVersion != traceResource(ref.Kind).GroupVersion().String() {
			g.warn("An unsupported or cyclic controller reference was omitted.")
			return
		}
		owners := g.list(ref.Kind)
		if owners == nil {
			return
		}
		owner := owners.names[ref.Name]
		if owner == nil || !traceOwnedBy(o, owner) {
			g.warn("Controller identity changed. Refresh the trace.")
			return
		}
		g.add(o, owner, "Controller UID")
		o = owner
	}
	g.warn("The controller chain reached the depth limit.")
}

func (g *traceGraph) workload(root *traceObject) {
	g.ancestors(root)
	pods := []*traceObject{}
	var parents map[string]*traceObject
	if root.Kind == "Pod" {
		pods = append(pods, root)
		g.claims(root)
	} else {
		parents = map[string]*traceObject{root.Name: root}
		if root.Kind == "Deployment" || root.Kind == "CronJob" {
			childKind := "ReplicaSet"
			if root.Kind == "CronJob" {
				childKind = "Job"
			}
			parents = map[string]*traceObject{}
			if children := g.list(childKind); children != nil {
				for _, child := range children.objects {
					if traceOwnedBy(child, root) {
						g.add(root, child, "Controller UID")
						parents[child.Name] = child
					}
				}
			}
		}
		if all := g.list("Pod"); all != nil {
			for _, pod := range all.objects {
				ref := traceOwner(pod)
				if ref == nil {
					continue
				}
				if parent := parents[ref.Name]; parent != nil && traceOwnedBy(pod, parent) {
					g.add(parent, pod, "Controller UID")
					g.claims(pod)
					pods = append(pods, pod)
				}
			}
		}
	}
	// A selector is evidence of a relationship, never of ownership. Retain
	// the actual parent chain even if a second workload shares all labels.
	if services := g.list("Service"); services != nil {
		for _, svc := range services.objects {
			if len(svc.Service.Selector) == 0 {
				continue
			}
			selector := labels.SelectorFromSet(svc.Service.Selector)
			if !selector.Matches(labels.Set(root.Spec.Template.Metadata.Labels)) && !slices.ContainsFunc(pods, func(p *traceObject) bool { return selector.Matches(labels.Set(p.Labels)) }) {
				continue
			}
			g.add(root, svc, "Service selector")
		}
	}
	g.report.Paths = append(g.report.Paths, traceWorkloadPath(root, parents, pods))
}

func traceWorkloadPath(root *traceObject, parents map[string]*traceObject, pods []*traceObject) client.ApplicationTracePath {
	// Retained runs and retry Pods are evidence, but only the latest Job's
	// controller can establish whether this run succeeded or failed.
	current := root
	if root.Kind == "CronJob" && root.DeletionTimestamp == nil {
		current = latestTraceJob(root, parents)
		if current == nil {
			return client.ApplicationTracePath{Label: root.Name, Health: "unknown", Reason: "Latest Job unconfirmed"}
		}
	}
	h, reason := current.health()
	path := client.ApplicationTracePath{Label: root.Name, Health: h, Reason: reason}
	if h == "failed" {
		path.FirstFailure = current.id()
		return path
	}
	if root.Kind == "Job" || root.Kind == "CronJob" {
		return path
	}
	for _, pod := range pods {
		if state, why := pod.health(); state == "failed" {
			path.Health, path.Reason, path.FirstFailure = state, why, pod.id()
			break
		}
	}
	return path
}

func latestTraceJob(root *traceObject, jobs map[string]*traceObject) *traceObject {
	var latest *traceObject
	tied := false
	for _, job := range jobs {
		if job.CreationTimestamp.IsZero() {
			return nil
		}
		if latest == nil || latest.CreationTimestamp.Before(&job.CreationTimestamp) {
			latest, tied = job, false
		} else if latest.CreationTimestamp.Equal(&job.CreationTimestamp) {
			tied = true
		}
	}
	// A retention policy may already have removed the most recent run.
	if tied || latest == nil || root.Status.LastScheduleTime != nil && latest.CreationTimestamp.Before(root.Status.LastScheduleTime) {
		return nil
	}
	return latest
}

// Keep the first failed connection and its ancestors ahead of unrelated
// evidence, including on large inventories where subsequent pages may expire.
func (g *traceGraph) prioritizeFailures() {
	parent := map[string]string{}
	for _, edge := range g.report.Edges {
		if parent[edge.To] == "" {
			parent[edge.To] = edge.From
		}
	}
	ordered := make([]client.ApplicationTraceNode, 0, len(g.report.Nodes))
	seen := map[string]bool{}
	var include func(string)
	include = func(id string) {
		index, ok := g.indices[id]
		if !ok || seen[id] {
			return
		}
		seen[id] = true
		include(parent[id])
		ordered = append(ordered, g.report.Nodes[index])
	}
	for _, path := range g.report.Paths {
		include(path.FirstFailure)
	}
	for _, node := range g.report.Nodes {
		include(node.Id)
	}
	g.report.Nodes = ordered
	for i, node := range ordered {
		g.indices[node.Id] = i
	}
}
