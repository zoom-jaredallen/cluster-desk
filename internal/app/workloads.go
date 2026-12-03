package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/storage"
	auth "k8s.io/api/authorization/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"
)

type object = map[string]any
type workloadType struct{ group, kind string }

var workloadTypes = map[string]workloadType{
	"pods":         {"", "Pod"},
	"deployments":  {"apps", "Deployment"},
	"statefulsets": {"apps", "StatefulSet"},
	"daemonsets":   {"apps", "DaemonSet"},
	"jobs":         {"batch", "Job"},
	"cronjobs":     {"batch", "CronJob"},
}
var workloadImage = regexp.MustCompile(`^([a-z0-9][a-z0-9.-]*(:[0-9]{1,5})?/)?([a-z0-9][a-z0-9._-]*/)*[a-z0-9][a-z0-9._-]*(:[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127})?(@sha256:[a-f0-9]{64})?$`)

func validWorkImage(image string) bool { return len(image) <= 512 && workloadImage.MatchString(image) }
func validSchedule(s string) bool {
	return len(s) <= 128 && len(strings.Fields(s)) == 5 && !strings.ContainsAny(s, "\r\n")
}
func validReplicas(n *int) bool { return n != nil && *n >= 0 && *n <= 1000 }
func workErr(err error) error {
	if err == nil {
		return nil
	}
	var status *kube.Error
	if errors.As(err, &status) {
		switch status.Code {
		case 401, 403:
			return kube.E(status.Code, "Kubernetes denied this workload operation.")
		case 404:
			return kube.E(404, "Workload or API no longer available.")
		case 409:
			return kube.E(409, "The workload changed or the name is in use. Refresh and review again.")
		case 400, 422:
			return kube.E(status.Code, "Kubernetes rejected the change. Refresh and check the workload settings and admission policy.")
		}
	}
	return kube.E(502, "Kubernetes could not complete the workload operation. Refresh before retrying.")
}

type workloadRequest struct {
	ctx                context.Context
	clients            *kube.Clients
	dynamic            dynamic.Interface
	ns, resource, name string
	typ                workloadType
}

func (q workloadRequest) collection(group, resource string) dynamic.ResourceInterface {
	return q.dynamic.Resource(schema.GroupVersionResource{Group: group, Version: "v1", Resource: resource}).Namespace(q.ns)
}
func (q workloadRequest) allowed(group, resource, verb, name string) (bool, error) {
	return q.clients.Review(q.ctx, auth.ResourceAttributes{Namespace: q.ns, Group: group, Version: "v1", Resource: resource, Verb: verb, Name: name})
}
func (q workloadRequest) requestFor(action string) (string, string, string, string) {
	switch action {
	case "create":
		return q.typ.group, q.resource, "create", ""
	case "run":
		return "batch", "jobs", "create", ""
	case "delete":
		return q.typ.group, q.resource, "delete", q.name
	default:
		return q.typ.group, q.resource, "patch", q.name
	}
}
func (s *Server) workloads(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	resource := r.PathValue("kind")
	typ, ok := workloadTypes[resource]
	if !ok {
		return kube.E(404, "Unknown workload kind")
	}
	clients := kube.NewClients(s.Cluster.Base, c)
	dyn, err := clients.Dynamic()
	if err != nil {
		return err
	}
	q := workloadRequest{r.Context(), clients, dyn, r.PathValue("ns"), resource, r.PathValue("name"), typ}
	review := client.WorkloadReview{Kind: typ.kind, Name: q.name, Actions: []string{}, Containers: []client.WorkloadContainer{}, Revisions: []client.WorkloadRevision{}}
	actions := []string{"create"}
	var current *u.Unstructured
	if q.name != "" {
		current, err = q.collection(typ.group, resource).Get(q.ctx, q.name, meta.GetOptions{})
		if err != nil {
			return workErr(err)
		}
		if current.GetNamespace() != q.ns || current.GetName() != q.name || current.GetUID() == "" || current.GetResourceVersion() == "" || current.GetKind() != typ.kind {
			return kube.E(409, "Incomplete workload identity. Refresh inventory.")
		}
		review.UID = string(current.GetUID())
		review.ResourceVersion = current.GetResourceVersion()
		actions = q.describe(current, &review)
	}
	if !s.permitWrite(r, "POST /api/v1/namespaces/{ns}/workloads/{kind}") {
		review.Reason = "Administration is unavailable for this role or namespace."
	}
	if review.Reason == "" {
		type grant struct{ group, res, verb, name string }
		checked := map[grant]bool{}
		for _, a := range actions {
			g, res, verb, name := q.requestFor(a)
			key := grant{g, res, verb, name}
			allowed, found := checked[key]
			if !found {
				allowed, err = q.allowed(g, res, verb, name)
				if err != nil {
					return workErr(err)
				}
				checked[key] = allowed
			}
			if allowed {
				review.Actions = append(review.Actions, a)
			}
		}
		if len(review.Actions) == 0 {
			review.Reason = "Kubernetes denied the available changes."
		}
	}
	if r.Method == http.MethodGet {
		if slices.Contains(review.Actions, "rollback") {
			revisions, err := q.revisions(current)
			if err == nil {
				for _, v := range revisions {
					review.Revisions = append(review.Revisions, v.summary)
				}
			}
			if len(review.Revisions) == 0 {
				review.Actions = slices.DeleteFunc(review.Actions, func(a string) bool { return a == "rollback" })
			}
		}
		output(w, 200, review)
		return nil
	}
	var result *u.Unstructured
	code := 202
	if current == nil {
		if !slices.Contains(review.Actions, "create") {
			return kube.E(403, "Workload creation denied.")
		}
		var in client.WorkloadCreate
		if err := decode(w, r, &in); err != nil {
			return err
		}
		created(w, in.Name)
		obj, err := q.build(in)
		if err != nil {
			return err
		}
		if v := in.Placement; v != nil {
			if in.Architecture == "" || v.Architecture != in.Architecture {
				return kube.E(400, "Choose the reviewed architecture.")
			}
			placement := storage.Placement{Node: v.Node, ExpectedNodeUID: v.ExpectedNodeUID, Architecture: v.Architecture, Tolerations: []storage.Toleration{}}
			for _, tol := range v.Tolerations {
				placement.Tolerations = append(placement.Tolerations, storage.Toleration(tol))
			}
			affinity, tolerations, err := placement.WorkloadScheduling(q.ctx, c, s.Cluster.Base)
			if err != nil {
				return err
			}
			for key, val := range map[string]any{"affinity": affinity, "tolerations": tolerations} {
				raw, err := json.Marshal(val)
				if err != nil {
					return err
				}
				var field any
				if err = json.Unmarshal(raw, &field); err != nil {
					return err
				}
				if err = u.SetNestedField(obj.Object, field, append(podPath(resource), "spec", key)...); err != nil {
					return err
				}
			}
		}
		result, err = q.collection(typ.group, resource).Create(q.ctx, obj, meta.CreateOptions{FieldManager: "cluster-desk"})
		if err != nil {
			return workErr(err)
		}
		code = 201
	} else {
		var in client.WorkloadChange
		if err := decode(w, r, &in); err != nil {
			return err
		}
		if in.ConfirmName != q.name {
			return kube.E(400, "Confirm the exact workload name.")
		}
		if in.UID != review.UID || in.ResourceVersion != review.ResourceVersion {
			return kube.E(409, "Workload changed. Refresh and review again.")
		}
		if !slices.Contains(actions, in.Action) || protectedWorkload(current) != "" {
			return kube.E(409, "This action is unavailable for the current workload.")
		}
		if !slices.Contains(review.Actions, in.Action) {
			return kube.E(403, "Workload action denied.")
		}
		if recorder, ok := w.(*activityWriter); ok {
			recorder.action = in.Action
		}
		result, err = q.change(current, in)
		if err != nil {
			return err
		}
	}
	if result == nil || result.GetUID() == "" {
		return kube.E(502, "Missing workload identity. Refresh inventory before retrying.")
	}
	output(w, code, client.WorkloadResult{Name: result.GetName(), UID: string(result.GetUID())})
	return nil
}
func (q workloadRequest) build(in client.WorkloadCreate) (*u.Unstructured, error) {
	if !kube.Label(in.Name) || (q.resource == "cronjobs" && len(in.Name) > 52) || !validWorkImage(in.Image) {
		return nil, kube.E(400, "Check the workload name and container image.")
	}
	labels := object{"app.kubernetes.io/name": in.Name, "clusterdesk.local/workload": strings.ToLower(q.typ.kind) + "-" + in.Name}
	if len(labels["clusterdesk.local/workload"].(string)) > 63 {
		return nil, kube.E(400, "Use a shorter workload name.")
	}
	container := object{"name": "main", "image": in.Image, "securityContext": object{"allowPrivilegeEscalation": false, "seccompProfile": object{"type": "RuntimeDefault"}}}
	pod := object{"containers": []any{container}, "automountServiceAccountToken": false}
	if len(in.Args) > 0 {
		args := []any{}
		for _, v := range in.Args {
			args = append(args, v)
		}
		container["args"] = args
	}
	if in.Architecture != "" {
		if in.Architecture != "arm64" && in.Architecture != "amd64" {
			return nil, kube.E(400, "Invalid node architecture.")
		}
		pod["nodeSelector"] = object{"kubernetes.io/arch": in.Architecture}
	}
	if in.Port != nil {
		if *in.Port < 1 || *in.Port > 65535 {
			return nil, kube.E(400, "Invalid container port.")
		}
		container["ports"] = []any{object{"containerPort": int64(*in.Port)}}
	}
	limits := object{}
	if in.CPUMilli != nil {
		if *in.CPUMilli < 1 || *in.CPUMilli > 128000 {
			return nil, kube.E(400, "Invalid CPU limit.")
		}
		limits["cpu"] = fmt.Sprintf("%dm", *in.CPUMilli)
	}
	if in.MemoryMiB != nil {
		if *in.MemoryMiB < 1 || *in.MemoryMiB > 1048576 {
			return nil, kube.E(400, "Invalid memory limit.")
		}
		limits["memory"] = fmt.Sprintf("%dMi", *in.MemoryMiB)
	}
	if len(limits) > 0 {
		container["resources"] = object{"limits": limits}
	}
	if in.Advanced != "" {
		if err := configurePod(pod, "main", in.Advanced); err != nil {
			return nil, err
		}
	}
	template := object{"metadata": object{"labels": labels}, "spec": pod}
	spec := object{"template": template}
	switch q.resource {
	case "pods":
		spec = pod
	case "jobs", "cronjobs":
		pod["restartPolicy"] = "Never"
		spec["backoffLimit"] = int64(2)
		if q.resource == "cronjobs" {
			if !validSchedule(in.Schedule) {
				return nil, kube.E(400, "Enter a five-field cron schedule.")
			}
			spec = object{"schedule": in.Schedule, "concurrencyPolicy": "Forbid", "jobTemplate": object{"spec": spec}}
		}
	default:
		spec["selector"] = object{"matchLabels": object{"clusterdesk.local/workload": labels["clusterdesk.local/workload"]}}
		if q.resource != "daemonsets" {
			if !validReplicas(in.Replicas) {
				return nil, kube.E(400, "Choose 0–1000 replicas.")
			}
			spec["replicas"] = int64(*in.Replicas)
		}
		if q.resource == "statefulsets" {
			if !kube.Label(in.ServiceName) {
				return nil, kube.E(400, "Supply the governing Service name.")
			}
			spec["serviceName"] = in.ServiceName
		}
	}
	version := "v1"
	if q.typ.group != "" {
		version = q.typ.group + "/v1"
	}
	return &u.Unstructured{Object: object{"apiVersion": version, "kind": q.typ.kind, "metadata": object{"name": in.Name, "namespace": q.ns, "labels": labels}, "spec": spec}}, nil
}
func protectedWorkload(o *u.Unstructured) string {
	if o.GetDeletionTimestamp() != nil {
		return "Deletion is already in progress."
	}
	if len(o.GetOwnerReferences()) != 0 {
		return "Managed by a parent resource. Make changes on the owner."
	}
	for _, m := range []map[string]string{o.GetLabels(), o.GetAnnotations()} {
		for key, value := range m {
			if strings.Contains(key, "toolkit.fluxcd.io/") || strings.HasPrefix(key, "argocd.argoproj.io/") || strings.HasPrefix(key, "meta.helm.sh/") || key == "app.kubernetes.io/managed-by" && strings.EqualFold(value, "Helm") {
				return "Managed by GitOps or Helm. Change the source release."
			}
		}
	}
	return ""
}
func podPath(kind string) []string {
	switch kind {
	case "pods":
		return nil
	case "cronjobs":
		return []string{"spec", "jobTemplate", "spec", "template"}
	}
	return []string{"spec", "template"}
}
func podSpec(o *u.Unstructured, kind string) object {
	spec, _, _ := u.NestedMap(o.Object, append(podPath(kind), "spec")...)
	return spec
}
func containers(spec object) []client.WorkloadContainer {
	items, _, _ := u.NestedSlice(spec, "containers")
	out := []client.WorkloadContainer{}
	for _, item := range items {
		m, _ := item.(object)
		name, _ := m["name"].(string)
		image, _ := m["image"].(string)
		out = append(out, client.WorkloadContainer{Name: name, Image: image})
	}
	return out
}
func (q workloadRequest) describe(o *u.Unstructured, r *client.WorkloadReview) []string {
	spec := podSpec(o, q.resource)
	r.Containers = containers(spec)
	r.Architecture, _, _ = u.NestedString(spec, "nodeSelector", "kubernetes.io/arch")
	count, _, _ := u.NestedInt64(o.Object, "spec", "replicas")
	r.Replicas = int(count)
	r.Schedule, _, _ = u.NestedString(o.Object, "spec", "schedule")
	r.Reason = protectedWorkload(o)
	a := []string{"delete"}
	switch q.resource {
	case "deployments", "statefulsets", "daemonsets":
		a = append(a, "image", "restart", "configure")
		if q.resource != "daemonsets" {
			a = append(a, "scale")
		}
		if q.resource == "deployments" {
			paused, _, _ := u.NestedBool(o.Object, "spec", "paused")
			if paused {
				a = append(a, "resume")
			} else {
				a = append(a, "pause", "rollback")
			}
		}
	case "jobs", "cronjobs":
		suspended, _, _ := u.NestedBool(o.Object, "spec", "suspend")
		if suspended {
			a = append(a, "resume")
		} else {
			a = append(a, "suspend")
		}
		if q.resource == "cronjobs" {
			a = append(a, "schedule", "run", "image", "configure")
		}
	}
	return a
}

type priorTemplate struct {
	summary  client.WorkloadRevision
	template object
}

func (q workloadRequest) revisions(o *u.Unstructured) ([]priorTemplate, error) {
	opts := meta.ListOptions{Limit: 50}
	// Narrow the list on busy clusters. Owner UID remains authoritative.
	if selector, ok, _ := u.NestedMap(o.Object, "spec", "selector"); ok {
		var labels meta.LabelSelector
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(selector, &labels); err != nil {
			return nil, err
		}
		match, err := meta.LabelSelectorAsSelector(&labels)
		if err != nil {
			return nil, err
		}
		opts.LabelSelector = match.String()
	}
	var out []priorTemplate
	const revision = "deployment.kubernetes.io/revision"
	for {
		sets, err := q.collection("apps", "replicasets").List(q.ctx, opts)
		if err != nil {
			return nil, workErr(err)
		}
		for i := range sets.Items {
			rs := &sets.Items[i]
			owner := meta.GetControllerOf(rs)
			number := rs.GetAnnotations()[revision]
			if owner == nil || owner.UID != o.GetUID() || owner.Kind != "Deployment" || number == "" || number == o.GetAnnotations()[revision] || rs.GetUID() == "" {
				continue
			}
			template, ok, _ := u.NestedMap(rs.Object, "spec", "template")
			if !ok {
				continue
			}
			u.RemoveNestedField(template, "metadata", "labels", "pod-template-hash")
			var images []string
			for _, c := range containers(podSpec(rs, "deployments")) {
				images = append(images, c.Image)
			}
			out = append(out, priorTemplate{client.WorkloadRevision{UID: string(rs.GetUID()) + "@" + rs.GetResourceVersion(), Revision: number, Images: strings.Join(images, ", ")}, template})
		}
		opts.Continue = sets.GetContinue()
		if opts.Continue == "" {
			return out, nil
		}
	}
}
func (q workloadRequest) change(o *u.Unstructured, in client.WorkloadChange) (*u.Unstructured, error) {
	api := q.collection(q.typ.group, q.resource)
	ops := []object{{"op": "test", "path": "/metadata/uid", "value": in.UID}, {"op": "test", "path": "/metadata/resourceVersion", "value": in.ResourceVersion}}
	add := func(path string, value any) { ops = append(ops, object{"op": "add", "path": path, "value": value}) }
	switch in.Action {
	case "delete":
		uid := types.UID(in.UID)
		policy := meta.DeletePropagationBackground
		err := api.Delete(q.ctx, q.name, meta.DeleteOptions{Preconditions: &meta.Preconditions{UID: &uid, ResourceVersion: &in.ResourceVersion}, PropagationPolicy: &policy})
		return o, workErr(err)
	case "configure":
		path, spec, err := configureTemplate(o.Object, append(podPath(q.resource), "spec"), in.Container, in.Advanced)
		if err != nil {
			return nil, err
		}
		add(path, spec)
	case "scale":
		if !validReplicas(in.Replicas) {
			return nil, kube.E(400, "Choose 0–1000 replicas.")
		}
		add("/spec/replicas", *in.Replicas)
	case "restart":
		annotations, _, _ := u.NestedStringMap(o.Object, "spec", "template", "metadata", "annotations")
		if annotations == nil {
			annotations = map[string]string{}
		}
		annotations["kubectl.kubernetes.io/restartedAt"] = time.Now().UTC().Format(time.RFC3339Nano)
		if _, ok, _ := u.NestedMap(o.Object, "spec", "template", "metadata"); !ok {
			add("/spec/template/metadata", object{})
		}
		add("/spec/template/metadata/annotations", annotations)
	case "pause", "resume", "suspend":
		field := "suspend"
		if q.resource == "deployments" {
			field = "paused"
		}
		add("/spec/"+field, in.Action != "resume")
	case "schedule":
		if !validSchedule(in.Schedule) {
			return nil, kube.E(400, "Enter a five-field cron schedule.")
		}
		add("/spec/schedule", in.Schedule)
	case "image":
		if !validWorkImage(in.Image) {
			return nil, kube.E(400, "Invalid container image.")
		}
		idx := slices.IndexFunc(containers(podSpec(o, q.resource)), func(c client.WorkloadContainer) bool { return c.Name == in.Container && c.Name != "" })
		if idx < 0 {
			return nil, kube.E(409, "Select a current container.")
		}
		add("/"+strings.Join(podPath(q.resource), "/")+fmt.Sprintf("/spec/containers/%d/image", idx), in.Image)
	case "rollback":
		revs, err := q.revisions(o)
		if err != nil {
			return nil, err
		}
		i := slices.IndexFunc(revs, func(v priorTemplate) bool { return v.summary.UID == in.RevisionUID })
		if i < 0 {
			return nil, kube.E(409, "Revision changed or is no longer available.")
		}
		add("/spec/template", revs[i].template)
	case "run":
		spec, ok, _ := u.NestedMap(o.Object, "spec", "jobTemplate", "spec")
		if !ok {
			return nil, kube.E(409, "Job template unavailable.")
		}
		job := &u.Unstructured{Object: object{"apiVersion": "batch/v1", "kind": "Job", "metadata": object{"generateName": q.name + "-", "namespace": q.ns}, "spec": spec}}
		for _, field := range []string{"labels", "annotations"} {
			if values, ok, _ := u.NestedMap(o.Object, "spec", "jobTemplate", "metadata", field); ok {
				u.SetNestedMap(job.Object, values, "metadata", field)
			}
		}
		result, err := q.collection("batch", "jobs").Create(q.ctx, job, meta.CreateOptions{FieldManager: "cluster-desk"})
		return result, workErr(err)
	default:
		return nil, kube.E(400, "Unsupported action.")
	}
	patch, err := json.Marshal(ops)
	if err != nil {
		return nil, err
	}
	result, err := api.Patch(q.ctx, q.name, types.JSONPatchType, patch, meta.PatchOptions{FieldManager: "cluster-desk"})
	// API servers return Invalid for a failed JSON Patch test. Distinguish
	// concurrent status updates from invalid input without replaying the write.
	var status *kube.Error
	if errors.As(err, &status) && status.Code == 422 {
		latest, readErr := api.Get(q.ctx, q.name, meta.GetOptions{})
		if readErr == nil && (string(latest.GetUID()) != in.UID || latest.GetResourceVersion() != in.ResourceVersion) {
			return nil, kube.E(409, "Workload changed. Refresh and review again.")
		}
	}
	return result, workErr(err)
}
