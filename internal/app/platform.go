package app

import (
	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"encoding/base64"
	"encoding/json"
	"fmt"
	auth "k8s.io/api/authorization/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"

	"k8s.io/apimachinery/pkg/util/validation"
	"net/http"
	"net/url"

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

	q := managedResource{server: s, request: r, http: c, clients: clients, dyn: dyn, api: dyn.Resource(gvr).Namespace(ns), gvr: gvr, namespace: ns}
	if r.Method == http.MethodGet {
		return q.directory(w)
	}
	return q.change(w)
}

// One request owns the transport, scope and authorization checks. Secret
// reads must always use metadata negotiation, including conflict readback.
type managedResource struct {
	server    *Server
	request   *http.Request
	http      *http.Client
	clients   *kube.Clients
	dyn       dynamic.Interface
	api       dynamic.ResourceInterface
	gvr       schema.GroupVersionResource
	namespace string
}

func (q managedResource) allow(verb, name string) bool {
	ok, err := q.clients.Review(q.request.Context(), auth.ResourceAttributes{
		Group: q.gvr.Group, Version: q.gvr.Version, Resource: q.gvr.Resource, Namespace: q.namespace, Name: name, Verb: verb,
	})
	return err == nil && ok
}
func (q managedResource) read(name string) (*u.Unstructured, error) {
	if q.gvr.Resource != "secrets" {
		o, err := q.api.Get(q.request.Context(), name, meta.GetOptions{})
		return o, workErr(err)
	}
	items, _, err := q.secretPage(name, "")
	if err != nil {
		return nil, err
	}
	if len(items) != 1 {
		return nil, kube.E(404, "Secret unavailable.")
	}
	return &items[0], nil
}
func (q managedResource) secretPage(name, cursor string) ([]u.Unstructured, string, error) {
	return secretMetadata(q.request, q.http, q.server.Cluster.Base, q.namespace, name, cursor)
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
