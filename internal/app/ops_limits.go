package app

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
)

const (
	policyManagedLabel = "clusterdesk.local/policy-managed"
	policyFieldManager = "cluster-desk-policy"
	policyChangeRoute  = "POST /api/v1/namespaces/{ns}/operations/limits/change"
	policyQuota        = "ResourceQuota"
	policyRange        = "LimitRange"
	policyReadMax      = storageListLimit * storageListPages
	policyReadCalls    = 500
	policyReadTimeout  = 15 * time.Second
)

func (s *Server) registerLimits(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	route("GET /api/v1/operations/limits", false, s.readNamespacePolicies)
	route(policyChangeRoute, true, s.changeNamespacePolicy)
}

func (s *Server) policyWritable(r *http.Request, ns string) bool {
	return kube.Label(ns) && !reservedNamespace(ns) && s.writable(r) &&
		(s.Mode != "managed" || s.Managed != nil && s.principal(r).role == "administrator" && s.managesNamespace(r, ns))
}

func (s *Server) policyReadScopes(r *http.Request, ns string) ([]string, error) {
	if s.Mode == "proxy-viewer" {
		return nil, kube.E(http.StatusForbidden, "Namespace policies are unavailable in the proxy viewer.")
	}
	if s.Mode != "managed" || s.allNamespaceAdmin(r) {
		return []string{ns}, nil
	}
	if s.Managed == nil || ns != "" && !s.managesNamespace(r, ns) {
		return nil, kube.E(http.StatusForbidden, "Namespace policy inventory is outside your scope.")
	}
	if ns != "" {
		return []string{ns}, nil
	}
	scopes := slices.Clone(s.Managed.namespaces)
	slices.Sort(scopes)
	return slices.Compact(scopes), nil
}

func (s *Server) readNamespacePolicies(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	ns, err := storageScope(r)
	if err != nil {
		return err
	}
	scopes, err := s.policyReadScopes(r, ns)
	if err != nil {
		return err
	}
	api, err := kube.NewClients(s.Cluster.Base, h).CoreV1()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), policyReadTimeout)
	defer cancel()
	var quotas, ranges []client.NamespacePolicy
	var quotaState, rangeState string
	var writable bool
	var reads sync.WaitGroup
	reads.Go(func() {
		quotas, quotaState = policyInventory(ctx, scopes, func(ns string, opts meta.ListOptions) ([]core.ResourceQuota, string, error) {
			return policyListQuotas(ctx, api, ns, opts)
		}, summarizePolicyQuota)
	})
	reads.Go(func() {
		ranges, rangeState = policyInventory(ctx, scopes, func(ns string, opts meta.ListOptions) ([]core.LimitRange, string, error) {
			return policyListRanges(ctx, api, ns, opts)
		}, summarizePolicyRange)
	})
	if s.policyWritable(r, ns) {
		reads.Go(func() {
			_, err := activePolicyNamespace(ctx, api, ns)
			writable = err == nil
		})
	}
	reads.Wait()
	if err := r.Context().Err(); err != nil {
		return err
	}
	items := append(quotas, ranges...)
	slices.SortFunc(items, func(a, b client.NamespacePolicy) int {
		return strings.Compare(a.Namespace+"/"+a.Name+"/"+a.Kind, b.Namespace+"/"+b.Name+"/"+b.Kind)
	})
	output(w, http.StatusOK, client.NamespacePolicyInventory{
		Items: items, QuotaState: quotaState, LimitRangeState: rangeState, Writable: writable,
	})
	return nil
}

func policyInventory[T any](ctx context.Context, scopes []string, list func(string, meta.ListOptions) ([]T, string, error), summarize func(*T) client.NamespacePolicy) ([]client.NamespacePolicy, string) {
	items := []client.NamespacePolicy{}
	state := "available"
	remainingCalls := policyReadCalls
	complete := 0
	for _, ns := range scopes {
		if ctx.Err() != nil || remainingCalls == 0 || len(items) >= policyReadMax {
			return items, "partial"
		}
		batch, err := storageList(meta.ListOptions{}, func(opts meta.ListOptions) ([]T, string, error) {
			if remainingCalls == 0 {
				return nil, "", kube.E(http.StatusServiceUnavailable, "Namespace policy inventory exceeded its request limit.")
			}
			remainingCalls--
			return list(ns, opts)
		})
		for i := range batch {
			if len(items) == policyReadMax {
				return items, "partial"
			}
			items = append(items, summarize(&batch[i]))
		}
		if err == nil {
			complete++
			continue
		}
		failed := storageReadState(err, len(batch) != 0)
		if state == "available" {
			state = failed
		} else if state != failed {
			state = "partial"
		}
	}
	if state != "available" && (complete != 0 || len(items) != 0) {
		state = "partial"
	}
	return items, state
}

func policyListQuotas(ctx context.Context, api coreclient.CoreV1Interface, ns string, opts meta.ListOptions) ([]core.ResourceQuota, string, error) {
	page, err := api.ResourceQuotas(ns).List(ctx, opts)
	if err != nil {
		return nil, "", err
	}
	for i := range page.Items {
		if !policyListIdentity(&page.Items[i], ns) {
			return nil, "", kube.E(http.StatusBadGateway, "Unexpected ResourceQuota identity.")
		}
	}
	return page.Items, page.Continue, nil
}

func policyListRanges(ctx context.Context, api coreclient.CoreV1Interface, ns string, opts meta.ListOptions) ([]core.LimitRange, string, error) {
	page, err := api.LimitRanges(ns).List(ctx, opts)
	if err != nil {
		return nil, "", err
	}
	for i := range page.Items {
		if !policyListIdentity(&page.Items[i], ns) {
			return nil, "", kube.E(http.StatusBadGateway, "Unexpected LimitRange identity.")
		}
	}
	return page.Items, page.Continue, nil
}

func policyListIdentity(m meta.Object, scope string) bool {
	ns := m.GetNamespace()
	return kube.Label(ns) && (scope == "" || ns == scope) && storageIdentity(m, ns, "")
}

func policyManaged(m meta.ObjectMeta) bool {
	if m.Labels[policyManagedLabel] != "true" || len(m.OwnerReferences) != 0 || len(m.Finalizers) != 0 || externallyManaged(m) {
		return false
	}
	ownsLabel := false
	for _, f := range m.ManagedFields {
		if f.Subresource != "" || f.FieldsV1 == nil {
			continue
		}
		var fields map[string]json.RawMessage
		if json.Unmarshal(f.FieldsV1.Raw, &fields) != nil {
			return false
		}
		if f.Manager == policyFieldManager {
			var metadata struct {
				Labels map[string]json.RawMessage `json:"f:labels"`
			}
			if json.Unmarshal(fields["f:metadata"], &metadata) == nil && metadata.Labels["f:"+policyManagedLabel] != nil {
				ownsLabel = true
			}
		} else if fields["f:spec"] != nil {
			return false
		}
	}
	return ownsLabel
}

func summarizePolicy(kind string, m meta.ObjectMeta) client.NamespacePolicy {
	return client.NamespacePolicy{
		Kind: kind, Namespace: m.Namespace, Name: m.Name, UID: string(m.UID), ResourceVersion: m.ResourceVersion,
		Managed: policyManaged(m), Terminating: policyBool(m.DeletionTimestamp != nil),
	}
}

func policyBool(v bool) *bool { return &v }

func summarizePolicyQuota(v *core.ResourceQuota) client.NamespacePolicy {
	out := summarizePolicy(policyQuota, v.ObjectMeta)
	out.Scoped = policyBool(len(v.Spec.Scopes) != 0 || v.Spec.ScopeSelector != nil)
	keys := map[core.ResourceName]bool{}
	for _, l := range []core.ResourceList{v.Spec.Hard, v.Status.Hard} {
		for k := range l {
			keys[k] = true
		}
	}
	for k := range keys {
		if len(validation.IsQualifiedName(string(k))) != 0 {
			continue
		}
		row := client.NamespaceQuotaResource{Resource: string(k), Editable: policyBool(policyQuotaUnit(string(k)) != "")}
		if hard, ok := v.Spec.Hard[k]; ok {
			row.Hard = hard.String()
		}
		if enforced, ok := v.Status.Hard[k]; ok && enforced.Sign() >= 0 {
			row.Enforced = enforced.String()
			if used, ok := v.Status.Used[k]; ok && used.Sign() >= 0 {
				row.Used = used.String()
				enforced = enforced.DeepCopy()
				enforced.Sub(used)
				if enforced.Sign() < 0 {
					enforced = resource.Quantity{}
				}
				row.Headroom = enforced.String()
			}
		}
		out.Quota = append(out.Quota, row)
	}
	slices.SortFunc(out.Quota, func(a, b client.NamespaceQuotaResource) int { return strings.Compare(a.Resource, b.Resource) })
	return out
}

func summarizePolicyRange(v *core.LimitRange) client.NamespacePolicy {
	out := summarizePolicy(policyRange, v.ObjectMeta)
	out.Entries = policyLimitEntries(v.Spec.Limits)
	return out
}
