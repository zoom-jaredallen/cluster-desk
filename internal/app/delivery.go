package app

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	auth "k8s.io/api/authorization/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
)

const (
	deliveryDetailRoute    = "/api/v1/namespaces/{ns}/delivery/{kind}/{name}"
	deliveryReconcileRoute = "POST " + deliveryDetailRoute + "/reconcile"
	deliveryTimeout        = 12 * time.Second
)

type deliveryKind struct {
	name     string
	resource schema.GroupVersionResource
}

var deliveryKinds = []deliveryKind{
	{"Kustomization", schema.GroupVersionResource{Group: "kustomize.toolkit.fluxcd.io", Version: "v1", Resource: "kustomizations"}},
	{"HelmRelease", schema.GroupVersionResource{Group: "helm.toolkit.fluxcd.io", Version: "v2", Resource: "helmreleases"}},
	{"GitRepository", schema.GroupVersionResource{Group: "source.toolkit.fluxcd.io", Version: "v1", Resource: "gitrepositories"}},
	{"HelmRepository", schema.GroupVersionResource{Group: "source.toolkit.fluxcd.io", Version: "v1", Resource: "helmrepositories"}},
	{"OCIRepository", schema.GroupVersionResource{Group: "source.toolkit.fluxcd.io", Version: "v1", Resource: "ocirepositories"}},
	{"HelmChart", schema.GroupVersionResource{Group: "source.toolkit.fluxcd.io", Version: "v1", Resource: "helmcharts"}},
}

func deliveryKindFor(name string) (deliveryKind, bool) {
	for _, k := range deliveryKinds {
		if k.name == name {
			return k, true
		}
	}
	return deliveryKind{}, false
}

func (s *Server) registerDelivery(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	route("GET /api/v1/delivery", false, s.deliveryInventory)
	route("GET "+deliveryDetailRoute, false, s.deliveryDetail)
	route(deliveryReconcileRoute, true, s.deliveryReconcile)
}

func (k deliveryKind) hasIdentity(o *u.Unstructured, ns, name string) bool {
	return o.GetKind() == k.name && o.GetAPIVersion() == k.resource.GroupVersion().String() &&
		kube.Label(o.GetNamespace()) && (ns == "" || ns == o.GetNamespace()) &&
		diagnosticIdentity(o, o.GetNamespace(), name) && o.GetGeneration() > 0 &&
		deliveryIdentityToken(string(o.GetUID())) && deliveryIdentityToken(o.GetResourceVersion())
}

func (s *Server) deliveryInventory(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(query["namespace"]) > 1 || len(query["kind"]) > 1 {
		return kube.E(400, "Select one Flux kind and namespace.")
	}
	kinds := deliveryKinds
	if query.Has("kind") {
		kind, ok := deliveryKindFor(query.Get("kind"))
		if !ok {
			return kube.E(400, "Select a supported Flux kind.")
		}
		kinds = []deliveryKind{kind}
	}
	access, err := s.operationsAccess(r, query.Get("namespace"))
	if err != nil {
		return err
	}
	d, err := kube.NewClients(s.Cluster.Base, h).Dynamic()
	if err != nil {
		return diagnosticReadError(err, "Could not open the Flux inventory.")
	}
	ctx, cancel := context.WithTimeout(r.Context(), deliveryTimeout)
	defer cancel()
	// At most one reader per kind. Project bounded pages before retaining them.
	results := make([]diagnosticList[client.DeliveryItem], len(kinds))
	var readers sync.WaitGroup
	for i, k := range kinds {
		readers.Go(func() {
			results[i] = diagnosticRead(ctx, access.scopes, meta.ListOptions{}, func(ns string, opts meta.ListOptions) ([]client.DeliveryItem, string, error) {
				page, err := d.Resource(k.resource).Namespace(ns).List(ctx, opts)
				if err != nil {
					return nil, "", err
				}
				if page.GetAPIVersion() != k.resource.GroupVersion().String() || page.GetKind() != k.name+"List" || len(page.Items) > diagnosticPageSize {
					return nil, "", kube.E(502, "Invalid Flux inventory page.")
				}
				items := make([]client.DeliveryItem, 0, len(page.Items))
				for i := range page.Items {
					o := &page.Items[i]
					// Kubernetes can omit TypeMeta from list items. The validated
					// list envelope supplies it, without accepting a mismatched item.
					if o.GetKind() == "" {
						o.SetKind(k.name)
					}
					if o.GetAPIVersion() == "" {
						o.SetAPIVersion(k.resource.GroupVersion().String())
					}
					if !k.hasIdentity(o, ns, "") {
						return nil, "", kube.E(502, "Unexpected Flux resource identity or scope.")
					}
					items = append(items, deliveryItem(o))
				}
				return items, page.GetContinue(), nil
			})
		})
	}
	readers.Wait()
	out := client.DeliveryInventory{Coverage: access.coverage, Items: []client.DeliveryItem{}, Kinds: []client.DeliveryKindState{}}
	for i, result := range results {
		out.Kinds = append(out.Kinds, client.DeliveryKindState{Kind: kinds[i].name, State: result.state})
		out.Items = append(out.Items, result.items...)
	}
	slices.SortFunc(out.Items, func(a, b client.DeliveryItem) int {
		if byNamespace := strings.Compare(a.Namespace, b.Namespace); byNamespace != 0 {
			return byNamespace
		}
		if byKind := strings.Compare(a.Kind, b.Kind); byKind != 0 {
			return byKind
		}
		return strings.Compare(a.Name, b.Name)
	})
	return diagnosticOutput(r.Context(), w, out)
}

type deliveryTarget struct {
	clients         *kube.Clients
	dynamic         *dynamic.DynamicClient
	kind            deliveryKind
	namespace, name string
}

func (s *Server) openDelivery(r *http.Request, h *http.Client) (deliveryTarget, error) {
	k, ok := deliveryKindFor(r.PathValue("kind"))
	ns, name := r.PathValue("ns"), r.PathValue("name")
	if !ok || !kube.Label(ns) || !storageValidName(name) {
		return deliveryTarget{}, kube.E(400, "Select a supported Flux kind, namespace and name.")
	}
	if _, err := s.operationsAccess(r, ns); err != nil {
		return deliveryTarget{}, err
	}
	clients := kube.NewClients(s.Cluster.Base, h)
	d, err := clients.Dynamic()
	if err != nil {
		return deliveryTarget{}, diagnosticReadError(err, "Could not open the Flux API.")
	}
	return deliveryTarget{clients, d, k, ns, name}, nil
}

func (q deliveryTarget) resource() dynamic.ResourceInterface {
	return q.dynamic.Resource(q.kind.resource).Namespace(q.namespace)
}

func (q deliveryTarget) fetch(ctx context.Context) (*u.Unstructured, error) {
	out, err := q.resource().Get(ctx, q.name, meta.GetOptions{})
	if err != nil {
		return nil, err
	}
	if !q.kind.hasIdentity(out, q.namespace, q.name) {
		return nil, kube.E(502, "Unexpected Flux resource identity.")
	}
	return out, nil
}

func (q deliveryTarget) mayPatch(ctx context.Context) (bool, error) {
	return q.clients.Review(ctx, auth.ResourceAttributes{
		Group: q.kind.resource.Group, Version: q.kind.resource.Version, Resource: q.kind.resource.Resource,
		Namespace: q.namespace, Name: q.name, Verb: "patch",
	})
}

func (s *Server) deliveryDetail(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	uid := r.URL.Query().Get("uid")
	if uid != "" && !deliveryIdentityToken(uid) {
		return kube.E(400, "Invalid Flux resource identity.")
	}
	q, err := s.openDelivery(r, h)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), deliveryTimeout)
	defer cancel()
	o, err := q.fetch(ctx)
	if err != nil {
		return diagnosticReadError(err, "Could not read this Flux resource. Check the selection, namespace and API.")
	}
	if uid != "" && uid != string(o.GetUID()) {
		return kube.E(409, "This Flux resource was replaced. Return to GitOps and select its current identity.")
	}
	out := deliveryObserve(o)
	if s.fluxReconcile(r) && s.permitWrite(r, deliveryReconcileRoute) {
		out.ReconcileBlock = deliveryBlock(o, out.Item)
		if out.ReconcileBlock == "" {
			allowed, err := q.mayPatch(ctx)
			switch {
			case err != nil:
				out.ReconcileBlock = "Kubernetes patch permission could not be verified."
			case !allowed:
				out.ReconcileBlock = "Kubernetes denied patch permission for this resource."
			default:
				out.ReconcileAllowed = true
			}
		}
	}
	source, outSourceState := s.deliverySource(ctx, r, q, out.Source)
	out.SourceState = outSourceState
	chart, _ := s.deliverySource(ctx, r, q, out.Chart)
	deliveryDesired(&out, o, source, chart)
	return diagnosticOutput(r.Context(), w, out)
}

func (s *Server) deliverySource(ctx context.Context, r *http.Request, q deliveryTarget, reference *client.DeliveryReference) (*u.Unstructured, string) {
	if reference == nil {
		return nil, ""
	}
	if _, err := s.operationsAccess(r, reference.Namespace); err != nil {
		return nil, "denied"
	}
	k, supported := deliveryKindFor(reference.Kind)
	if !supported || k.resource.Group != "source.toolkit.fluxcd.io" {
		return nil, "unavailable"
	}
	related := deliveryTarget{q.clients, q.dynamic, k, reference.Namespace, reference.Name}
	o, err := related.fetch(ctx)
	if err != nil {
		return nil, storageReadState(err, false)
	}
	reference.UID = string(o.GetUID())
	return o, "available"
}
