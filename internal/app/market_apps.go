package app

import (
	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"time"

	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"
)

//go:embed charts/*.tgz
var marketFiles embed.FS

const marketLabel = "clusterdesk.local/application"
const marketPrior = "clusterdesk.local/previous"
const marketSource = "https://raw.githubusercontent.com/zoom-jaredallen/cluster-desk/v1.5.0-rc.43/internal/app/charts/"

func marketValid(in client.ManagedChange) bool {
	d := in.Data
	if !kube.Label(in.Name) || !strings.HasPrefix(in.Name, "desk-") || len(in.Name) > 45 || !slices.Contains([]string{"1.0.0", "1.1.0"}, in.Version) || !slices.Contains([]string{"small", "standard"}, d["size"]) {
		return false
	}
	if d["service"] != "ClusterIP" && !(in.Chart == "nginx" && d["service"] == "LoadBalancer") {
		return false
	}
	switch in.Chart {
	case "nginx":
		return len(d) == 2
	case "pihole":
		return len(d) == 4 && kube.Name(d["claim"]) && kube.Name(d["secret"])
	case "home-assistant":
		return len(d) == 3 && kube.Name(d["claim"]) && d["size"] == "standard"
	}
	return false
}
func marketRevision(in client.ManagedChange) string {
	b, _ := json.Marshal([]any{in.Chart, in.Version, in.Data})
	return fmt.Sprintf("%x", sha256.Sum256(b))[:16]
}
func marketSpec(ns string, in client.ManagedChange, local bool) object {
	v := object{"revision": marketRevision(in)}
	for k, x := range in.Data {
		v[k] = x
	}
	if local {
		chart, err := marketFiles.ReadFile("charts/" + in.Chart + "-" + in.Version + ".tgz")
		if err != nil {
			return nil
		}
		raw, _ := json.Marshal(v)
		return object{"chartContent": base64.StdEncoding.EncodeToString(chart), "targetNamespace": ns, "failurePolicy": "abort", "valuesContent": string(raw)}
	}
	in.Source = "flux-system/cluster-desk-apps"
	f, _ := helmFields(ns, in, nil)
	spec := f["spec"].(object)
	spec["values"] = v
	return spec
}
func marketRecord(in client.ManagedChange) string {
	b, _ := json.Marshal(client.ManagedChange{Name: in.Name, Chart: in.Chart, Version: in.Version, Data: in.Data})
	return string(b)
}
func marketRead(o *u.Unstructured, local bool) (client.ManagedChange, bool) {
	var in client.ManagedChange
	if protectedWorkload(o) != "" || o.GetLabels()[ownerKey] != "true" || json.Unmarshal([]byte(o.GetAnnotations()[marketLabel]), &in) != nil || !marketValid(in) || in.Name != o.GetName() || in.Chart != o.GetLabels()[marketLabel] || marketRecord(in) != o.GetAnnotations()[marketLabel] {
		return in, false
	}
	spec, _, _ := u.NestedMap(o.Object, "spec")
	if local && spec["driver"] == "secret" {
		delete(spec, "driver")
	}
	expected := marketSpec(o.GetNamespace(), in, local)
	if !local {
		if field(spec, "chart", "spec", "reconcileStrategy") == "ChartVersion" {
			u.RemoveNestedField(spec, "chart", "spec", "reconcileStrategy")
		}
		if field(spec, "uninstall", "deletionPropagation") == "background" {
			u.RemoveNestedField(spec, "uninstall", "deletionPropagation")
		}
	}
	return in, expected != nil && reflect.DeepEqual(spec, expected)
}
func marketPrevious(o *u.Unstructured, in client.ManagedChange) (prev client.ManagedChange, ok bool) {
	raw := o.GetAnnotations()[marketPrior]
	return prev, json.Unmarshal([]byte(raw), &prev) == nil && marketValid(prev) && marketRecord(prev) == raw && prev.Chart == in.Chart && prev.Name == in.Name && prev.Data["claim"] == in.Data["claim"]
}
func marketReady(o *u.Unstructured) bool {
	if o == nil || o.GetDeletionTimestamp() != nil {
		return false
	}
	gen, _, _ := u.NestedInt64(o.Object, "status", "observedGeneration")
	return gen > 0 && gen == o.GetGeneration()
}
func marketSourceReady(ctx context.Context, d dynamic.Interface) bool {
	list, err := d.Resource(schema.GroupVersionResource{Group: "source.toolkit.fluxcd.io", Version: "v1", Resource: "helmrepositories"}).Namespace("flux-system").List(ctx, meta.ListOptions{FieldSelector: "metadata.name=cluster-desk-apps", Limit: 2})
	if err != nil || list.GetContinue() != "" || len(list.Items) != 1 {
		return false
	}
	o := &list.Items[0]
	if o.GetNamespace() != "flux-system" || o.GetName() != "cluster-desk-apps" || !marketReady(o) || field(o.Object, "spec", "url") != marketSource {
		return false
	}
	rows, _, _ := u.NestedSlice(o.Object, "status", "conditions")
	ready := false
	for _, row := range rows {
		m, ok := row.(object)
		if !ok || field(m, "type") == "" {
			return false
		}
		if field(m, "type") == "Ready" {
			if ready || field(m, "status") != "True" {
				return false
			}
			ready = true
		}
	}
	return ready
}
func marketStatus(ctx context.Context, d dynamic.Interface, o *u.Unstructured, in client.ManagedChange, local bool) string {
	if !local {
		v := client.ManagedItem{}
		helmSummary(o, &v, false)
		return v.Status
	}
	dep, e := d.Resource(schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "deployments"}).Namespace(o.GetNamespace()).Get(ctx, in.Name, meta.GetOptions{})
	if e != nil || !marketReady(dep) || field(dep.Object, "spec", "template", "metadata", "labels", "desk-revision") != marketRevision(in) {
		return "Reconciling"
	}
	for _, k := range []string{"updatedReplicas", "availableReplicas", "replicas"} {
		n, _, _ := u.NestedInt64(dep.Object, "status", k)
		if n != 1 {
			return "Waiting for pod"
		}
	}
	return "Ready"
}
func (s *Server) marketApps(w http.ResponseWriter, r *http.Request, d dynamic.Interface, ns string, c *http.Client) error {
	ctx := r.Context()
	local := s.accountsEnabled()
	if !kube.Label(ns) || (reservedNamespace(ns) && ns != "cluster-desk-lab") {
		return kube.E(403, "Choose an application namespace.")
	}
	gvr := schema.GroupVersionResource{Group: helmGroup, Version: "v2", Resource: "helmreleases"}
	manager, kind := "Flux", "HelmRelease"
	if local {
		gvr = schema.GroupVersionResource{Group: "helm.cattle.io", Version: "v1", Resource: "helmcharts"}
		manager, kind = "K3s", "HelmChart"
	}
	api := d.Resource(gvr).Namespace(ns)
	ready := local || marketSourceReady(ctx, d)
	if r.Method == "GET" {
		name, uid := r.URL.Query().Get("name"), r.URL.Query().Get("uid")
		var list *u.UnstructuredList
		var e error
		if name != "" || uid != "" {
			if !kube.Label(name) || uid == "" {
				return kube.E(400, "Specify an application and its release identity.")
			}
			o, err := api.Get(ctx, name, meta.GetOptions{})
			if err != nil {
				return workErr(err)
			}
			if string(o.GetUID()) != uid {
				return kube.E(409, "This release has been replaced. Open it again from Applications.")
			}
			list = &u.UnstructuredList{Items: []u.Unstructured{*o}}
		} else {
			list, e = api.List(ctx, meta.ListOptions{LabelSelector: marketLabel})
		}
		if e != nil {
			return workErr(e)
		}
		out := client.ManagedList{Items: []client.ManagedItem{}, Sources: []string{manager}, CanCreate: ready}
		for i := range list.Items {
			o := &list.Items[i]
			in, ok := marketRead(o, local)
			if !ok {
				continue
			}
			item := client.ManagedItem{Name: in.Name, UID: string(o.GetUID()), ResourceVersion: o.GetResourceVersion(), Chart: in.Chart, Version: in.Version, Data: in.Data, Status: marketStatus(ctx, d, o, in, local), Actions: []string{"delete"}}
			if ready {
				item.Actions = append(item.Actions, "update")
				if prev, ok := marketPrevious(o, in); ok {
					item.Actions = append(item.Actions, "rollback")
					item.History = []string{prev.Version}
					item.Values = marketRecord(prev)
				}
			}
			if name != "" {
				clients := kube.NewClients(s.Cluster.Base, c)
				item.Runtime = marketRuntime(ctx, clients, ns, in)
				marketRoute(ctx, clients, ns, &item)
			}
			out.Items = append(out.Items, item)
		}
		output(w, 200, out)
		return nil
	}
	var in client.ManagedChange
	if e := decode(w, r, &in); e != nil {
		return e
	}
	if !marketValid(in) || in.ConfirmName != in.Name || !slices.Contains([]string{"create", "update", "rollback", "delete"}, in.Action) || in.Source != "" || in.Values != "" || in.Description != "" || in.AcknowledgeOwnership != nil {
		return kube.E(400, "Check the application, version, name and settings.")
	}
	if !ready && in.Action != "delete" {
		return kube.E(409, "The approved Flux chart source is unavailable.")
	}
	if in.Action != "create" {
		if err := checkProtection(ctx, kube.NewClients(s.Cluster.Base, c), ns, in.Name); err != nil {
			return err
		}
	}
	if in.Action == "create" || in.Action == "delete" {
		if err := marketRouteGuard(ctx, kube.NewClients(s.Cluster.Base, c), ns, in.Name); err != nil {
			return err
		}
	}
	prior := ""
	if in.Action != "create" {
		o, e := api.Get(ctx, in.Name, meta.GetOptions{})
		if e != nil {
			return workErr(e)
		}
		current, ok := marketRead(o, local)
		if !ok || in.UID != string(o.GetUID()) || in.ResourceVersion != o.GetResourceVersion() || in.Chart != current.Chart || in.Data["claim"] != current.Data["claim"] {
			return kube.E(409, "Ownership or configuration changed. Refresh the release.")
		}
		prior = marketRecord(current)
		if in.Action == "rollback" {
			prev, ok := marketPrevious(o, current)
			if !ok || marketRecord(prev) != marketRecord(in) {
				return kube.E(409, "Review the previous settings again.")
			}
		}
		if in.Action == "delete" && marketRecord(in) != prior {
			return kube.E(409, "Review the current settings before removal.")
		}
		if in.Action == "update" && marketRecord(in) == prior {
			return kube.E(400, "Change the version or settings first.")
		}
	} else if in.UID != "" || in.ResourceVersion != "" {
		return kube.E(400, "Choose a new release name.")
	}
	refs := []string{}
	if in.Action != "delete" && in.Chart != "nginx" {
		pvc, e := d.Resource(schema.GroupVersionResource{Version: "v1", Resource: "persistentvolumeclaims"}).Namespace(ns).Get(ctx, in.Data["claim"], meta.GetOptions{})
		if e != nil || pvc.GetDeletionTimestamp() != nil || field(pvc.Object, "spec", "volumeMode") == "Block" || !slices.Contains([]string{"Pending", "Bound"}, field(pvc.Object, "status", "phase")) {
			return kube.E(409, "Choose an existing filesystem claim in this namespace.")
		}
		refs = append(refs, string(pvc.GetUID()))
		if in.Chart == "pihole" {
			items, _, e := secretMetadata(r, c, s.Cluster.Base, ns, in.Data["secret"], "")
			if e != nil || len(items) != 1 {
				return kube.E(409, "Choose an existing password Secret.")
			}
			refs = append(refs, string(items[0].GetUID()))
		}
	}
	token := in.ReviewToken
	in.ReviewToken = ""
	signed := func(bucket int64) string {
		return signReview([]any{"marketapps", s.principal(r).actor, s.Cluster.Base, ns, manager, in, refs, bucket})
	}
	bucket := time.Now().Unix() / 300
	dry := []string{meta.DryRunAll}
	if token != "" {
		if token != signed(bucket) && token != signed(bucket-1) {
			return kube.E(409, "Review expired or settings changed. Review again.")
		}
		dry = nil
		created(w, in.Name)
		if rec, ok := w.(*activityWriter); ok {
			rec.action = in.Action
		}
	}
	spec := marketSpec(ns, in, local)
	if spec == nil {
		return kube.E(409, "Missing chart.")
	}
	annotations := object{marketLabel: marketRecord(in), marketPrior: prior}
	var err error
	switch in.Action {
	case "create":
		o := &u.Unstructured{Object: object{"apiVersion": gvr.GroupVersion().String(), "kind": kind, "metadata": object{"name": in.Name, "namespace": ns, "labels": object{marketLabel: in.Chart, ownerKey: "true"}, "annotations": annotations}, "spec": spec}}
		result, e := api.Create(ctx, o, meta.CreateOptions{DryRun: dry})
		err = e
		if e == nil && token != "" {
			in.UID = string(result.GetUID())
		}
	case "delete":
		uid := types.UID(in.UID)
		err = api.Delete(ctx, in.Name, meta.DeleteOptions{DryRun: dry, Preconditions: &meta.Preconditions{UID: &uid, ResourceVersion: &in.ResourceVersion}})
	default:
		body, _ := json.Marshal([]object{{"op": "test", "path": "/metadata/uid", "value": in.UID}, {"op": "test", "path": "/metadata/resourceVersion", "value": in.ResourceVersion}, {"op": "replace", "path": "/spec", "value": spec}, {"op": "add", "path": "/metadata/annotations/clusterdesk.local~1application", "value": marketRecord(in)}, {"op": "add", "path": "/metadata/annotations/clusterdesk.local~1previous", "value": prior}})
		_, err = api.Patch(ctx, in.Name, types.JSONPatchType, body, meta.PatchOptions{DryRun: dry})
	}
	if err != nil {
		return workErr(err)
	}
	result := client.WorkloadResult{Name: in.Name, UID: in.UID}
	if token == "" {
		result.ReviewToken = signed(bucket)
	}
	output(w, 202, result)
	return nil
}
