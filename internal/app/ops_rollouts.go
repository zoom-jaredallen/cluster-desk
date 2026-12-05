package app

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	appsclient "k8s.io/client-go/kubernetes/typed/apps/v1"
)

const (
	rolloutsRoot       = "/api/v1/operations/rollouts"
	rolloutChangeRoute = "POST /api/v1/namespaces/{ns}/operations/rollouts/{kind}/{name}"
	rolloutPageSize    = 100
	rolloutMaxPages    = 20
	deploymentRevision = "deployment.kubernetes.io/revision"
)

type rolloutKind struct{ kind, resource string }

var rolloutKinds = []rolloutKind{
	{"Deployment", "deployments"},
	{"StatefulSet", "statefulsets"},
	{"DaemonSet", "daemonsets"},
}

func (s *Server) registerRollouts(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	route("GET "+rolloutsRoot, false, s.rolloutDirectory)
	route("GET "+rolloutsRoot+"/{ns}/{kind}/{name}", false, s.rolloutDetail)
	route(rolloutChangeRoute, true, s.rolloutChange)
}

type rolloutRequest struct {
	kind     rolloutKind
	ns, name string
	apps     *appsclient.AppsV1Client
	clients  *kube.Clients
}

func (s *Server) openRollout(r *http.Request, h *http.Client) (rolloutRequest, error) {
	ns, kind, name := r.PathValue("ns"), r.PathValue("kind"), r.PathValue("name")
	i := slices.IndexFunc(rolloutKinds, func(k rolloutKind) bool { return k.kind == kind })
	if !kube.Label(ns) || !kube.Name(name) || i < 0 {
		return rolloutRequest{}, kube.E(400, "Choose a Deployment, StatefulSet or DaemonSet and a valid namespace and name.")
	}
	clients := kube.NewClients(s.Cluster.Base, h)
	apps, err := clients.AppsV1()
	return rolloutRequest{rolloutKinds[i], ns, name, apps, clients}, err
}

func (q rolloutRequest) fetch(ctx context.Context, kind rolloutKind, name string) (*u.Unstructured, error) {
	data, err := q.apps.RESTClient().Get().Namespace(q.ns).Resource(kind.resource).Name(name).DoRaw(ctx)
	if err != nil {
		return nil, rolloutReadError(err, "Could not read the selected "+kind.kind+".")
	}
	var resource u.Unstructured
	if err := resource.UnmarshalJSON(data); err != nil || resource.GetAPIVersion() != "apps/v1" ||
		resource.GetKind() != kind.kind || !rolloutIdentity(&resource, q.ns, name) {
		return nil, kube.E(502, "Kubernetes returned an incomplete rollout identity.")
	}
	return &resource, nil
}

func rolloutReadError(err error, message string) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	var upstream *kube.Error
	if errors.As(kube.SDKError(err), &upstream) {
		return kube.E(upstream.Code, message)
	}
	return kube.E(502, message)
}

func rolloutIdentity(o meta.Object, ns, name string) bool {
	return kube.Name(o.GetName()) && kube.Label(o.GetNamespace()) &&
		(ns == "" || o.GetNamespace() == ns) && (name == "" || o.GetName() == name) &&
		o.GetUID() != "" && o.GetResourceVersion() != ""
}

// Inventory is deliberately bounded across collections and namespaces.
func rolloutList[T any](ctx context.Context, budget *int, options meta.ListOptions, read func(meta.ListOptions) ([]T, string, error), project func(*T) error) error {
	options.Limit = rolloutPageSize
	seen := map[string]bool{}
	for range rolloutMaxPages {
		if err := ctx.Err(); err != nil {
			return err
		}
		if *budget == 0 {
			break
		}
		*budget = *budget - 1
		items, next, err := read(options)
		if err != nil {
			return err
		}
		if items == nil || len(items) > rolloutPageSize {
			return kube.E(502, "Kubernetes returned an incomplete rollout inventory.")
		}
		for i := range items {
			if err := project(&items[i]); err != nil {
				return err
			}
		}
		if next == "" {
			return nil
		}
		if seen[next] {
			break
		}
		seen[next], options.Continue = true, next
	}
	return kube.E(503, "The rollout inventory exceeded the request limit.")
}

func rolloutReadState(err error, partial bool) string {
	if err == nil {
		return "available"
	}
	if partial {
		return "partial"
	}
	var upstream *kube.Error
	if errors.As(kube.SDKError(err), &upstream) {
		switch upstream.Code {
		case 401, 403:
			return "denied"
		case 404:
			return "missing"
		}
	}
	return "unavailable"
}

func (s *Server) rolloutDirectory(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	ns := r.URL.Query().Get("namespace")
	if ns != "" && !kube.Label(ns) {
		return kube.E(400, "Choose a valid namespace.")
	}
	scopes := []string{ns}
	// Match the existing Workloads inventory: scoped managed users use
	// configured namespaces for the default view and upstream RBAC for reads.
	if ns == "" && s.Mode == "managed" && !s.allNamespaceAdmin(r) {
		scopes = s.Managed.namespaces
	}
	a, err := kube.NewClients(s.Cluster.Base, h).AppsV1()
	if err != nil {
		return rolloutReadError(err, "Could not open the rollout inventory.")
	}
	out := client.RolloutDirectory{State: "available", Items: []client.RolloutWorkload{}, Sources: []client.RolloutSource{}}
	budget := 3 * rolloutMaxPages
	ctx := r.Context()
scopeLoop:
	for _, ns := range scopes {
		for _, k := range rolloutKinds {
			if budget == 0 {
				out.Sources = append(out.Sources, client.RolloutSource{Kind: k.kind, Namespace: ns, State: "unavailable"})
				break scopeLoop
			}
			before := len(out.Items)
			project := func(m meta.Object, state client.RolloutWorkload) error {
				if !rolloutIdentity(m, ns, "") {
					return kube.E(502, "Kubernetes returned an incomplete rollout identity.")
				}
				out.Items = append(out.Items, state)
				return nil
			}
			var err error
			switch k.kind {
			case "Deployment":
				err = rolloutList(ctx, &budget, meta.ListOptions{}, func(opts meta.ListOptions) ([]apps.Deployment, string, error) {
					l, err := a.Deployments(ns).List(ctx, opts)
					if err != nil {
						return nil, "", err
					}
					return l.Items, l.Continue, nil
				}, func(o *apps.Deployment) error { return project(o, rolloutDeployment(o)) })
			case "StatefulSet":
				err = rolloutList(ctx, &budget, meta.ListOptions{}, func(opts meta.ListOptions) ([]apps.StatefulSet, string, error) {
					l, err := a.StatefulSets(ns).List(ctx, opts)
					if err != nil {
						return nil, "", err
					}
					return l.Items, l.Continue, nil
				}, func(o *apps.StatefulSet) error { return project(o, rolloutStatefulSet(o)) })
			case "DaemonSet":
				err = rolloutList(ctx, &budget, meta.ListOptions{}, func(opts meta.ListOptions) ([]apps.DaemonSet, string, error) {
					l, err := a.DaemonSets(ns).List(ctx, opts)
					if err != nil {
						return nil, "", err
					}
					return l.Items, l.Continue, nil
				}, func(o *apps.DaemonSet) error { return project(o, rolloutDaemonSet(o)) })
			}
			out.Sources = append(out.Sources, client.RolloutSource{Kind: k.kind, Namespace: ns, State: rolloutReadState(err, len(out.Items) > before)})
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	count := map[string]int{}
	for _, source := range out.Sources {
		count[source.State]++
	}
	switch n := len(out.Sources); {
	case n == 0:
		out.State = "denied"
	case count["available"] == n:
	case count["denied"] == n:
		out.State = "denied"
	case count["missing"] == n:
		out.State = "missing"
	case count["available"]+count["partial"] > 0:
		out.State = "partial"
	default:
		out.State = "unavailable"
	}
	slices.SortFunc(out.Items, func(a, b client.RolloutWorkload) int {
		return strings.Compare(a.Namespace+"/"+a.Kind+"/"+a.Name, b.Namespace+"/"+b.Kind+"/"+b.Name)
	})
	w.Header().Set("Cache-Control", "no-store")
	output(w, 200, out)
	return nil
}

func rolloutWorkload(m meta.Object, kind, strategy string, observed int64, desired, updated, ready, available int32) client.RolloutWorkload {
	return client.RolloutWorkload{
		Kind: kind, Name: m.GetName(), Namespace: m.GetNamespace(), UID: string(m.GetUID()),
		Generation: int(m.GetGeneration()), ObservedGeneration: int(observed),
		Strategy: strategy, Desired: int(desired), Updated: int(updated), Ready: int(ready), Available: int(available),
		Health: "Progressing",
	}
}

func rolloutDeployment(o *apps.Deployment) client.RolloutWorkload {
	st := o.Status
	desired := int32(1)
	if o.Spec.Replicas != nil {
		desired = *o.Spec.Replicas
	}
	strategy := o.Spec.Strategy.Type
	if strategy == "" {
		strategy = apps.RollingUpdateDeploymentStrategyType
	}
	v := rolloutWorkload(o, "Deployment", string(strategy), st.ObservedGeneration, desired, st.UpdatedReplicas, st.ReadyReplicas, st.AvailableReplicas)
	switch {
	case o.DeletionTimestamp != nil:
		v.Health = "Terminating"
	case o.Spec.Paused:
		v.Health = "Paused"
	case st.ObservedGeneration < o.Generation || st.ObservedGeneration == 0:
		v.Health = "Unknown"
	case rolloutDeploymentFailure(o) != "":
		v.Health = "Failed"
	case desired == 0 && st.Replicas == 0:
		v.Health = "Scaled down"
	case st.UpdatedReplicas == desired && st.Replicas == desired && st.AvailableReplicas == desired:
		v.Health = "Ready"
	}
	return v
}

func rolloutDeploymentFailure(o *apps.Deployment) string {
	for _, c := range o.Status.Conditions {
		if c.Type == apps.DeploymentProgressing && c.Status == "False" && c.Reason == "ProgressDeadlineExceeded" {
			return "Progress deadline exceeded"
		}
		if c.Type == apps.DeploymentReplicaFailure && c.Status == "True" {
			return "Replica creation or removal failed"
		}
	}
	return ""
}

func rolloutStatefulSet(o *apps.StatefulSet) client.RolloutWorkload {
	st := o.Status
	desired := int32(1)
	if o.Spec.Replicas != nil {
		desired = *o.Spec.Replicas
	}
	strategy := o.Spec.UpdateStrategy.Type
	if strategy == "" {
		strategy = apps.RollingUpdateStatefulSetStrategyType
	}
	v := rolloutWorkload(o, "StatefulSet", string(strategy), st.ObservedGeneration, desired, st.UpdatedReplicas, st.ReadyReplicas, st.AvailableReplicas)
	partitioned := o.Spec.UpdateStrategy.RollingUpdate != nil &&
		o.Spec.UpdateStrategy.RollingUpdate.Partition != nil && *o.Spec.UpdateStrategy.RollingUpdate.Partition > 0
	switch {
	case o.DeletionTimestamp != nil:
		v.Health = "Terminating"
	case st.ObservedGeneration < o.Generation || st.ObservedGeneration == 0:
		v.Health = "Unknown"
	case desired == 0 && st.Replicas == 0:
		v.Health = "Scaled down"
	case strategy == apps.OnDeleteStatefulSetStrategyType && st.UpdatedReplicas < desired:
		v.Health = "Manual update"
	case st.UpdatedReplicas == desired && st.AvailableReplicas == desired && st.Replicas == desired:
		v.Health = "Ready"
	case partitioned && st.AvailableReplicas == desired:
		v.Health = "Partitioned"
	}
	return v
}

func rolloutDaemonSet(o *apps.DaemonSet) client.RolloutWorkload {
	st := o.Status
	strategy := o.Spec.UpdateStrategy.Type
	if strategy == "" {
		strategy = apps.RollingUpdateDaemonSetStrategyType
	}
	v := rolloutWorkload(o, "DaemonSet", string(strategy), st.ObservedGeneration, st.DesiredNumberScheduled, st.UpdatedNumberScheduled, st.NumberReady, st.NumberAvailable)
	switch {
	case o.DeletionTimestamp != nil:
		v.Health = "Terminating"
	case st.ObservedGeneration < o.Generation || st.ObservedGeneration == 0:
		v.Health = "Unknown"
	case strategy == apps.OnDeleteDaemonSetStrategyType && st.UpdatedNumberScheduled < st.DesiredNumberScheduled:
		v.Health = "Manual update"
	case st.DesiredNumberScheduled == 0:
		v.Health = "Unknown"
	case st.UpdatedNumberScheduled == st.DesiredNumberScheduled && st.NumberAvailable == st.DesiredNumberScheduled && st.NumberMisscheduled == 0:
		v.Health = "Ready"
	}
	return v
}
