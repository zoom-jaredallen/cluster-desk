package app

import (
	"context"
	"fmt"
	"maps"
	"net/http"

	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	batch "k8s.io/api/batch/v1"
	v1 "k8s.io/api/core/v1"
	m "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
)

type lbWorkload struct {
	m.ObjectMeta
	selector *m.LabelSelector
	template map[string]string
	desired  int32
}

type lbPodTemplate struct {
	m.ObjectMeta
	kind   string
	labels map[string]string
}

func lbWorkloadKind(kind string) bool {
	return kind == "Deployment" || kind == "StatefulSet"
}

func lbGuestKind(kind string) bool {
	return kind == "VirtualMachine" || kind == "VirtualMachineInstance" || kind == "VirtualMachinePool"
}

func (s *Server) lbInventoryFor(ctx context.Context, h *http.Client, ns, kind string) (*lbInventory, error) {
	switch {
	case lbWorkloadKind(kind):
		return s.enabledWorkloadInventory(ctx, h, ns)
	case lbGuestKind(kind):
		if s.Modules.Enabled("vms") {
			return s.lbInventory(ctx, h, ns)
		}
	default:
		return nil, kube.E(409, "Choose a Deployment, StatefulSet, VM or pool.")
	}
	return nil, kube.E(404, "Target feature disabled.")
}

func (s *Server) enabledWorkloadInventory(ctx context.Context, h *http.Client, ns string) (*lbInventory, error) {
	if !s.Modules.Enabled("workloads") {
		return nil, kube.E(404, "Target feature disabled.")
	}
	return s.lbWorkloadInventory(ctx, h, ns)
}

func (s *Server) lbWorkloadInventory(ctx context.Context, h *http.Client, ns string) (*lbInventory, error) {
	c := kube.NewClients(s.Cluster.Base, h)
	app, err := c.AppsV1()
	if err != nil {
		return nil, err
	}
	core, err := c.CoreV1()
	if err != nil {
		return nil, err
	}
	b, err := kube.Batch(s.Cluster.Base, h)
	if err != nil {
		return nil, err
	}
	a := &lbInventory{
		namespace:    ns,
		deployments:  map[string]lbWorkload{},
		statefulSets: map[string]lbWorkload{},
		replicaSets:  map[string]m.ObjectMeta{},
	}
	add := func(to map[string]lbWorkload, kind string, meta m.ObjectMeta, selector *m.LabelSelector, template map[string]string, desired *int32) {
		replicas := int32(1)
		if desired != nil {
			replicas = *desired
		}
		to[meta.Name] = lbWorkload{meta, selector, template, replicas}
		a.templates = append(a.templates, lbPodTemplate{meta, kind, template})
	}
	if err = networkPages(ctx, ns, func(o m.ListOptions) ([]apps.Deployment, string, error) {
		l, err := app.Deployments(ns).List(ctx, o)
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.Continue, nil
	}, func(d *apps.Deployment) {
		add(a.deployments, "Deployment", d.ObjectMeta, d.Spec.Selector, d.Spec.Template.Labels, d.Spec.Replicas)
	}); err != nil {
		return a, err
	}
	if err = networkPages(ctx, ns, func(o m.ListOptions) ([]apps.StatefulSet, string, error) {
		l, err := app.StatefulSets(ns).List(ctx, o)
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.Continue, nil
	}, func(d *apps.StatefulSet) {
		add(a.statefulSets, "StatefulSet", d.ObjectMeta, d.Spec.Selector, d.Spec.Template.Labels, d.Spec.Replicas)
	}); err != nil {
		return a, err
	}
	if err = networkPages(ctx, ns, func(o m.ListOptions) ([]apps.ReplicaSet, string, error) {
		l, err := app.ReplicaSets(ns).List(ctx, o)
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.Continue, nil
	}, func(rs *apps.ReplicaSet) {
		a.replicaSets[rs.Name] = rs.ObjectMeta
		a.templates = append(a.templates, lbPodTemplate{rs.ObjectMeta, "ReplicaSet", rs.Spec.Template.Labels})
	}); err != nil {
		return a, err
	}
	if err = networkPages(ctx, ns, func(o m.ListOptions) ([]apps.DaemonSet, string, error) {
		l, err := app.DaemonSets(ns).List(ctx, o)
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.Continue, nil
	}, func(d *apps.DaemonSet) {
		a.templates = append(a.templates, lbPodTemplate{d.ObjectMeta, "DaemonSet", d.Spec.Template.Labels})
	}); err != nil {
		return a, err
	}
	if err = networkPages(ctx, ns, func(o m.ListOptions) ([]v1.ReplicationController, string, error) {
		l, err := core.ReplicationControllers(ns).List(ctx, o)
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.Continue, nil
	}, func(r *v1.ReplicationController) {
		if r.Spec.Template != nil {
			a.templates = append(a.templates, lbPodTemplate{r.ObjectMeta, "ReplicationController", r.Spec.Template.Labels})
		}
	}); err != nil {
		return a, err
	}
	if err = networkPages(ctx, ns, func(o m.ListOptions) ([]batch.Job, string, error) {
		l, err := b.Jobs(ns).List(ctx, o)
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.Continue, nil
	}, func(j *batch.Job) {
		a.templates = append(a.templates, lbPodTemplate{j.ObjectMeta, "Job", j.Spec.Template.Labels})
	}); err != nil {
		return a, err
	}
	if err = networkPages(ctx, ns, func(o m.ListOptions) ([]batch.CronJob, string, error) {
		l, err := b.CronJobs(ns).List(ctx, o)
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.Continue, nil
	}, func(j *batch.CronJob) {
		a.templates = append(a.templates, lbPodTemplate{j.ObjectMeta, "CronJob", j.Spec.JobTemplate.Spec.Template.Labels})
	}); err != nil {
		return a, err
	}
	err = networkPages(ctx, ns, func(o m.ListOptions) ([]v1.Pod, string, error) {
		l, err := core.Pods(ns).List(ctx, o)
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.Continue, nil
	}, func(p *v1.Pod) {
		if p.Status.Phase != v1.PodSucceeded && p.Status.Phase != v1.PodFailed {
			a.pods = append(a.pods, v1.Pod{ObjectMeta: p.ObjectMeta})
		}
	})
	return a, err
}

func lbAppsOwner(obj m.Object, kind string, parent m.Object) bool {
	ref := m.GetControllerOf(obj)
	return ref != nil && ref.APIVersion == "apps/v1" && ref.Kind == kind && ref.Name == parent.GetName() && ref.UID != "" &&
		ref.UID == parent.GetUID() && obj.GetNamespace() == parent.GetNamespace()
}

func (a *lbInventory) workloadBinding(b lbBinding, release string) lbBinding {
	kind, name := b.target.Kind, b.target.Name
	w, ok := a.deployments[name]
	if kind == "StatefulSet" {
		w, ok = a.statefulSets[name]
	}
	fail := func(reason string) lbBinding { b.target.Reason = reason; return b }
	if !ok || w.Namespace != a.namespace || w.UID == "" || w.ResourceVersion == "" {
		return fail("Workload unavailable. Check its identity and list permission.")
	}
	b.target.UID, b.target.Version = string(w.UID), w.ResourceVersion
	if release != "" {
		if !applicationHelmOwner(w.ObjectMeta, release) {
			return fail("The Helm release owner changed.")
		}
	} else if externallyManaged(w.ObjectMeta) || len(w.OwnerReferences) > 0 {
		return fail("Workload is being deleted or is managed at its source.")
	}
	if w.selector == nil || len(w.selector.MatchLabels) == 0 || len(w.selector.MatchExpressions) != 0 {
		return fail("Choose a workload with a nonempty matchLabels selector and no match expressions.")
	}
	selector, err := m.LabelSelectorAsSelector(w.selector)
	if err != nil || !selector.Matches(labels.Set(w.template)) {
		return fail("The workload selector must match its pod template labels.")
	}
	b.owner = m.OwnerReference{APIVersion: "apps/v1", Kind: kind, Name: name, UID: w.UID}
	b.selector = maps.Clone(w.selector.MatchLabels)
	for _, t := range a.templates {
		sameTarget := t.kind == kind && t.Name == w.Name && t.UID == w.UID
		if t.Namespace != w.Namespace || sameTarget || !selector.Matches(labels.Set(t.labels)) {
			continue
		}
		if kind == "Deployment" && t.kind == "ReplicaSet" && lbAppsOwner(&t.ObjectMeta, kind, &w) {
			continue
		}
		return fail("Selector also matches the pod template of " + t.kind + " " + t.Name + ".")
	}
	for j := range a.pods {
		pod := &a.pods[j]
		if pod.Namespace != w.Namespace {
			continue
		}
		member := pod.UID != "" && lbAppsOwner(pod, kind, &w)
		parent := &w.ObjectMeta
		if kind == "Deployment" {
			member = false
			if ref := m.GetControllerOf(pod); ref != nil {
				if rs, ok := a.replicaSets[ref.Name]; ok {
					member = pod.UID != "" && lbAppsOwner(pod, "ReplicaSet", &rs) && lbAppsOwner(&rs, kind, &w)
					parent = &rs
				}
			}
		}
		match := selector.Matches(labels.Set(pod.Labels))
		if match && !member {
			return fail("Unexpected matching pod " + pod.Name + ". Review its labels and owners.")
		}
		if member && !match && pod.DeletionTimestamp == nil {
			return fail("The workload selector does not match pod " + pod.Name + ".")
		}
		if match {
			b.members = append(b.members, lbMember{Pod: pod.Name, PodUID: pod.UID, Owner: parent.Name, OwnerUID: parent.UID})
		}
	}
	b.sortMembers()
	b.target.Summary = fmt.Sprintf("%d desired · %d matching pods", w.desired, len(b.members))
	b.scaledToZero = w.desired == 0
	return b
}
