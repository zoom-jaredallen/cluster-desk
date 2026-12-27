package app

import (
	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	auth "k8s.io/api/authorization/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/validation"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

const ownerKey = "clusterdesk.local/managed"
const descriptionKey = "clusterdesk.local/description"
const helmGroup = "helm.toolkit.fluxcd.io"

var managedKinds = map[string]string{"configmaps": "ConfigMap", "secrets": "Secret", "namespaces": "Namespace", "helmreleases": "HelmRelease"}

func (s *Server) platform(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	ns, k := r.PathValue("ns"), r.PathValue("kind")
	pattern := "POST /api/v1/namespaces/{ns}/management/{kind}"
	if ns == "" {
		k = "namespaces"
		pattern = "POST /api/v1/managed-namespaces"
	} else if k == "namespaces" {
		return kube.E(404, "Unknown resource.")
	}
	kind := managedKinds[k]
	if kind == "" && k != "marketapps" && k != "marketbackups" {
		return kube.E(404, "Unknown resource.")
	}
	if !s.permitWrite(r, pattern) {
		return kube.E(403, "Administration is unavailable for this scope.")
	}
	w.Header().Set("Cache-Control", "no-store")
	ctx := r.Context()
	clients := kube.NewClients(s.Cluster.Base, c)
	dyn, err := clients.Dynamic()
	if err != nil {
		return workErr(err)
	}
	if k == "marketbackups" {
		return s.marketBackups(w, r, clients, ns, c)
	}
	if k == "marketapps" {
		return s.marketApps(w, r, dyn, ns, c)
	}
	gvr := schema.GroupVersionResource{Version: "v1", Resource: k}
	if k == "helmreleases" {
		gvr.Group = helmGroup
		gvr.Version = "v2"
	}
	api := dyn.Resource(gvr).Namespace(ns)
	allow := func(verb, name string) bool {
		ok, err := clients.Review(ctx, auth.ResourceAttributes{Group: gvr.Group, Version: gvr.Version, Resource: k, Namespace: ns, Name: name, Verb: verb})
		return err == nil && ok
	}
	read := func(name string) (*u.Unstructured, error) {
		if k == "secrets" {
			items, _, err := secretMetadata(r, c, s.Cluster.Base, ns, name, "")
			if err != nil {
				return nil, err
			}
			if len(items) != 1 {
				return nil, kube.E(404, "Secret unavailable.")
			}
			return &items[0], nil
		}
		o, err := api.Get(ctx, name, meta.GetOptions{})
		return o, workErr(err)
	}
	if r.Method == "GET" {
		name := r.URL.Query().Get("name")
		if name != "" && !kube.Name(name) {
			return kube.E(400, "Invalid name.")
		}
		// The scope picker only needs names. Avoid per-resource permissions,
		// ownership checks, and the directory-wide storage inventory.
		if k == "namespaces" && r.URL.Query().Get("view") == "scope" {
			if name != "" {
				return kube.E(400, "Scope selection requires a namespace list.")
			}
			names := client.ManagedList{Items: []client.ManagedItem{}}
			cursor := ""
			for {
				list, e := api.List(ctx, meta.ListOptions{Limit: 250, Continue: cursor})
				if e != nil {
					return workErr(e)
				}
				for i := range list.Items {
					names.Items = append(names.Items, client.ManagedItem{Name: list.Items[i].GetName(), Actions: []string{}})
				}
				cursor = list.GetContinue()
				if cursor == "" {
					break
				}
			}
			output(w, 200, names)
			return nil
		}
		result := client.ManagedList{Items: []client.ManagedItem{}, CanCreate: allow("create", "")}
		if k == "helmreleases" && name == "" {
			// Discovery is optional. Keep manual references available with narrower RBAC.
			repos := dyn.Resource(schema.GroupVersionResource{Group: "source.toolkit.fluxcd.io", Version: "v1", Resource: "helmrepositories"})
			scopes := []string{ns}
			if ns != "flux-system" {
				scopes = append(scopes, "flux-system")
			}
			for _, scope := range scopes {
				list, e := repos.Namespace(scope).List(ctx, meta.ListOptions{Limit: 100})
				if e == nil {
					for i := range list.Items {
						result.Sources = append(result.Sources, scope+"/"+list.Items[i].GetName())
					}
				}
			}
			slices.Sort(result.Sources)
		}
		patch, del := allow("patch", name), allow("delete", name)
		var guard namespaceGuard
		if k == "namespaces" {
			guard = s.namespaceGuard(ctx, dyn)
		}
		add := func(o *u.Unstructured) {
			v := managedSummary(k, o, name != "")
			if k == "namespaces" {
				v = guard.summary(o)
				if name != "" {
					namespaceImpact(ctx, dyn, &v)
				}
			}
			v.Actions = slices.DeleteFunc(v.Actions, func(a string) bool {
				if a == "delete" {
					return !del
				}
				return !patch
			})
			result.Items = append(result.Items, v)
		}
		if name != "" {
			o, err := read(name)
			if err != nil {
				return err
			}
			add(o)
		} else {
			cursor := ""
			for {
				if k == "secrets" {
					items, next, err := secretMetadata(r, c, s.Cluster.Base, ns, "", cursor)
					if err != nil {
						return err
					}
					for i := range items {
						add(&items[i])
					}
					cursor = next
				} else {
					list, err := api.List(ctx, meta.ListOptions{Limit: 50, Continue: cursor})
					if err != nil {
						return workErr(err)
					}
					for i := range list.Items {
						add(&list.Items[i])
					}
					cursor = list.GetContinue()
				}
				if cursor == "" {
					break
				}
				if len(result.Items) >= 2000 {
					return kube.E(413, "Too many resources in this scope.")
				}
			}
		}
		if k == "namespaces" && name == "" {
			directoryStorage(ctx, dyn, result.Items)
		}
		output(w, 200, result)
		return nil
	}
	var in client.ManagedChange
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if !kube.Name(in.Name) {
		return kube.E(400, "Check the resource name.")
	}
	if k == "configmaps" && ns == "kube-system" && (in.Name == "coredns" || in.Name == "coredns-custom") {
		return kube.E(403, "Manage cluster DNS through its source or the DNS workspace.")
	}
	created(w, in.Name)
	verb := "patch"
	if in.Action == "create" {
		verb = "create"
	} else if in.Action == "delete" {
		verb = "delete"
	}
	target := in.Name
	if verb == "create" {
		target = ""
	}
	if !allow(verb, target) {
		return kube.E(403, "Kubernetes denied this change.")
	}
	var current, result *u.Unstructured
	if verb != "create" {
		if in.ConfirmName != in.Name || in.UID == "" || in.ResourceVersion == "" {
			return kube.E(400, "Review and confirm the exact resource.")
		}
		current, err = read(in.Name)
		if err != nil {
			return err
		}
		if string(current.GetUID()) != in.UID || current.GetResourceVersion() != in.ResourceVersion {
			return kube.E(409, "Resource changed. Review again.")
		}
		if k == "namespaces" {
			if err := verifyNamespaceChange(ctx, dyn, s.namespaceGuard(ctx, dyn), current, in); err != nil {
				return err
			}
		} else if !slices.Contains(managedSummary(k, current, true).Actions, in.Action) {
			return kube.E(403, "Change unavailable. Check ownership and resource state.")
		}
	}
	if rec, ok := w.(*activityWriter); ok {
		rec.action = in.Action
	}
	switch verb {
	case "delete":
		uid := types.UID(in.UID)
		err = api.Delete(ctx, in.Name, meta.DeleteOptions{Preconditions: &meta.Preconditions{UID: &uid, ResourceVersion: &in.ResourceVersion}})
		result = current
	case "create":
		if k == "namespaces" && s.Mode == "managed" && slices.Contains(s.Managed.namespaces, in.Name) {
			return kube.E(409, "This name still has workload grants. Remove the old enrolment before reusing it.")
		}
		if (k == "namespaces" && reservedNamespace(in.Name)) || !kube.Label(in.Name) || (k == "helmreleases" && !strings.HasPrefix(in.Name, "desk-")) {
			return kube.E(400, "Use an available DNS label outside protected namespaces. Helm release names must start with desk-.")
		}
		fields, errBuild := managedFields(k, ns, in, nil)
		if errBuild != nil {
			return errBuild
		}
		md := object{"name": in.Name, "labels": object{ownerKey: "true"}}
		if ns != "" {
			md["namespace"] = ns
		}
		if k == "namespaces" {
			md["annotations"] = object{descriptionKey: in.Description, namespaceCreator: s.principal(r).actor}
		}
		obj := object{"apiVersion": gvr.GroupVersion().String(), "kind": kind, "metadata": md}
		for key, val := range fields {
			obj[key] = val
		}
		result, err = api.Create(ctx, &u.Unstructured{Object: obj}, meta.CreateOptions{FieldManager: "cluster-desk"})
	default:
		fields, buildErr := managedFields(k, ns, in, current)
		if k == "namespaces" && in.Action == "adopt" {
			fields = adoptionFields(current, s.principal(r).actor)
		}
		if buildErr != nil {
			return buildErr
		}
		ops := []object{{"op": "test", "path": "/metadata/uid", "value": in.UID}, {"op": "test", "path": "/metadata/resourceVersion", "value": in.ResourceVersion}}
		for key, val := range fields {
			ops = append(ops, object{"op": "add", "path": "/" + key, "value": val})
		}
		body, marshalErr := json.Marshal(ops)
		if marshalErr != nil {
			return kube.E(400, "Invalid change.")
		}
		result, err = api.Patch(ctx, in.Name, types.JSONPatchType, body, meta.PatchOptions{FieldManager: "cluster-desk"})
		// A failed JSON Patch version test is reported as Invalid by Kubernetes.
		var status *kube.Error
		if errors.As(err, &status) && status.Code == 422 {
			latest, readErr := read(in.Name)
			if readErr == nil && (string(latest.GetUID()) != in.UID || latest.GetResourceVersion() != in.ResourceVersion) {
				return kube.E(409, "Resource changed. Review again.")
			}
		}
	}
	if err != nil {
		return workErr(err)
	}
	if result == nil || result.GetUID() == "" {
		return kube.E(502, "Refresh to verify the change.")
	}
	if verb == "patch" {
		s.rememberConfigEdit(ns, kind, in.Name, in.UID, current, result)
	}
	if k == "configmaps" && verb == "patch" {
		s.rememberConfigMapRevision(current, result)
	}
	output(w, 202, client.WorkloadResult{Name: result.GetName(), UID: string(result.GetUID())})
	return nil
}

// Request metadata only. Do not fall back to full Secret lists or forward API error bodies.
func secretMetadata(r *http.Request, c *http.Client, base, ns, name, cursor string) ([]u.Unstructured, string, error) {
	path := base + "/api/v1/namespaces/" + ns + "/secrets"
	kind := "PartialObjectMetadataList"
	if name != "" {
		path += "/" + name
		kind = "PartialObjectMetadata"
	} else {
		path += "?" + url.Values{"limit": {"100"}, "continue": {cursor}}.Encode()
	}
	req, err := http.NewRequestWithContext(r.Context(), "GET", path, nil)
	if err != nil {
		return nil, "", workErr(err)
	}
	req.Header.Set("Accept", "application/json;as="+kind+";g=meta.k8s.io;v=v1")
	res, err := c.Do(req)
	if err != nil {
		return nil, "", workErr(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, "", kube.E(res.StatusCode, "Secret metadata unavailable.")
	}
	var list meta.PartialObjectMetadataList
	if name != "" {
		var o meta.PartialObjectMetadata
		err = json.NewDecoder(res.Body).Decode(&o)
		list.Items = []meta.PartialObjectMetadata{o}
	} else {
		err = json.NewDecoder(res.Body).Decode(&list)
	}
	if err != nil {
		return nil, "", kube.E(502, "Invalid metadata response.")
	}
	items := []u.Unstructured{}
	for _, m := range list.Items {
		var o u.Unstructured
		o.SetName(m.Name)
		o.SetUID(m.UID)
		o.SetResourceVersion(m.ResourceVersion)
		o.SetLabels(m.Labels)
		o.SetAnnotations(m.Annotations)
		o.SetOwnerReferences(m.OwnerReferences)
		o.SetDeletionTimestamp(m.DeletionTimestamp)
		items = append(items, o)
	}
	return items, list.Continue, nil
}

func managedSummary(k string, o *u.Unstructured, detail bool) client.ManagedItem {
	v := client.ManagedItem{Name: o.GetName(), UID: string(o.GetUID()), ResourceVersion: o.GetResourceVersion(), Status: "External", Actions: []string{}}
	owned := o.GetLabels()[ownerKey] == "true" && protectedWorkload(o) == "" && !(k == "configmaps" && (o.GetName() == libraryName || o.GetName() == sgRegistryName || o.GetNamespace() == "kube-system" && (o.GetName() == "coredns" || o.GetName() == "coredns-custom")))
	if k == "namespaces" {
		owned = false
	} else if k == "helmreleases" {
		owned = owned && strings.HasPrefix(v.Name, "desk-")
	}
	if owned {
		v.Status = "Managed"
		v.Actions = []string{"update", "delete"}
	}
	switch k {
	case "configmaps":
		data, _, _ := u.NestedStringMap(o.Object, "data")
		v.Detail = fmt.Sprintf("Text keys · %d", len(data))
		if detail {
			v.Data = data
		}
		if immutable, _, _ := u.NestedBool(o.Object, "immutable"); immutable && owned {
			v.Actions = []string{"delete"}
			v.Status = "Immutable"
		}
	case "secrets":
		v.Detail = "Values hidden. Updates replace all keys."
	case "namespaces":
		v.Detail = o.GetAnnotations()[descriptionKey]
		v.Status, _, _ = u.NestedString(o.Object, "status", "phase")
	case "helmreleases":
		helmSummary(o, &v, owned)
	}
	return v
}
func managedFields(k, ns string, in client.ManagedChange, current *u.Unstructured) (object, error) {
	if k == "helmreleases" {
		return helmFields(ns, in, current)
	}
	if k == "namespaces" {
		if len(in.Description) > 512 {
			return nil, kube.E(400, "Use a shorter description.")
		}
		if current == nil {
			return object{}, nil
		}
		a := current.GetAnnotations()
		if a == nil {
			a = map[string]string{}
		}
		a[descriptionKey] = in.Description
		return object{"metadata/annotations": a}, nil
	}
	data := object{}
	for key, value := range in.Data {
		if len(validation.IsConfigMapKey(key)) != 0 {
			return nil, kube.E(400, "Invalid configuration key.")
		}
		data[key] = value
	}
	if k == "secrets" {
		if len(data) == 0 {
			return nil, kube.E(400, "Supply the full replacement key set.")
		}
		return secretFields(data, current == nil), nil
	}
	return object{"data": data}, nil
}
func secretFields(data object, create bool) object {
	for key, value := range data {
		data[key] = base64.StdEncoding.EncodeToString([]byte(value.(string)))
	}
	fields := object{"data": data}
	if create {
		fields["type"] = "Opaque"
	}
	return fields
}
