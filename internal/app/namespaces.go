package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
)

const namespaceCreator = "clusterdesk.local/created-by"
const adoptedUID = "clusterdesk.local/adopted-uid"
const adoptedBy = "clusterdesk.local/adopted-by"

func reservedNamespace(n string) bool {
	return strings.HasPrefix(n, "kube-") || slices.Contains([]string{"default", "flux-system", "longhorn-system", "cattle-system", "cluster-desk", "cluster-desk-lab", "cert-manager", "kubevirt", "kubevirt-manager", "cdi", "cattle-fleet-local-system", "system-upgrade"}, n)
}
func externalNamespace(o *u.Unstructured) bool {
	if protectedWorkload(o) != "" {
		return true
	}
	for _, m := range []map[string]string{o.GetLabels(), o.GetAnnotations()} {
		for k := range m {
			if k == "app.kubernetes.io/managed-by" || k == "clusterdesk.local/protected" || strings.HasPrefix(k, "helm.sh/") || strings.HasPrefix(k, "argocd.") || strings.HasPrefix(k, "helm.cattle.io/") {
				return true
			}
		}
	}
	for _, f := range o.GetManagedFields() {
		switch f.Manager {
		case "kustomize-controller", "helm-controller", "argocd-controller", "argocd-application-controller", "helm":
			return true
		}
	}
	return false
}

// Older installations only marked desk-prefixed namespaces with the managed label.
// New objects record the creator, while adoption must match this exact UID.
func hasNamespaceProvenance(o *u.Unstructured) bool {
	a := o.GetAnnotations()
	if a[adoptedUID] != "" || a[adoptedBy] != "" {
		return a[adoptedUID] == string(o.GetUID()) && a[adoptedBy] != ""
	}
	return a[namespaceCreator] != "" || strings.HasPrefix(o.GetName(), "desk-")
}

func namespaceSummary(o *u.Unstructured, adoption, enrolled, external bool) client.ManagedItem {
	v := managedSummary("namespaces", o, true)
	v.Actions = []string{}
	v.Owner = "Protected"
	if t := o.GetCreationTimestamp(); !t.IsZero() {
		v.CreatedAt = t.UTC().Format(time.RFC3339)
	}
	a, l := o.GetAnnotations(), o.GetLabels()
	switch {
	case o.GetDeletionTimestamp() != nil || v.Status != "Active":
		v.Reason = "Only active namespaces can change. Refresh to check the current phase."
	case reservedNamespace(v.Name):
		v.Reason = "This platform namespace is protected."
	case external || externalNamespace(o):
		v.Owner = "External"
		v.Reason = "An external owner or protection marker was found. Manage this namespace at its source."
	case v.UID == "" || v.ResourceVersion == "":
		v.Reason = "Namespace identity is incomplete."
	case l[ownerKey] == "true" && hasNamespaceProvenance(o):
		v.Owner = "Cluster Desk"
		v.AdoptedBy = a[adoptedBy]
		v.Actions = []string{"update"}
		if enrolled {
			v.Reason = "Remove workload enrolment through Flux before deleting this namespace."
		} else {
			v.Actions = append(v.Actions, "delete")
		}
	case enrolled:
		v.Reason = "This namespace has active workload grants. Review its owner and remove enrolment before adoption."
	case l[ownerKey] != "" || a[namespaceCreator] != "" || a[adoptedUID] != "" || a[adoptedBy] != "":
		v.Reason = "Ownership metadata does not match this namespace."
	case !adoption:
		v.Reason = "Namespace adoption is disabled on this installation."
	default:
		v.Owner = "Unclaimed"
		v.Actions = []string{"adopt"}
		v.Reason = "No recognised owner was found. Confirm independent ownership before adopting."
	}
	return v
}
func adoptionFields(o *u.Unstructured, actor string) object {
	l, a := o.GetLabels(), o.GetAnnotations()
	if l == nil {
		l = map[string]string{}
	}
	if a == nil {
		a = map[string]string{}
	}
	l[ownerKey] = "true"
	a[adoptedUID] = string(o.GetUID())
	a[adoptedBy] = actor
	return object{"metadata/labels": l, "metadata/annotations": a}
}

func nsResource(d dynamic.Interface, g, v, k string) dynamic.NamespaceableResourceInterface {
	return d.Resource(schema.GroupVersionResource{Group: g, Version: v, Resource: k})
}
func nsEach(ctx context.Context, api dynamic.ResourceInterface, fn func(*u.Unstructured)) bool {
	opts := meta.ListOptions{Limit: 100}
	for {
		list, err := api.List(ctx, opts)
		if err != nil {
			return false
		}
		for j := range list.Items {
			fn(&list.Items[j])
		}
		opts.Continue = list.GetContinue()
		if opts.Continue == "" {
			return true
		}
	}
}

// Flux inventory also catches namespaces applied without tracking labels.
// In adoption mode, missing inventory must never imply independent ownership.
type namespaceGuard struct {
	flux            map[string]bool
	verified, adopt bool
	enrolled        []string
}

func (s *Server) namespaceGuard(ctx context.Context, d dynamic.Interface) namespaceGuard {
	g := namespaceGuard{flux: map[string]bool{}, verified: true, adopt: os.Getenv("CLUSTERDESK_NAMESPACE_ADOPTION") == "true"}
	if s.Mode == "managed" {
		g.enrolled = s.Managed.namespaces
	}
	if g.adopt {
		valid := true
		g.verified = nsEach(ctx, nsResource(d, "kustomize.toolkit.fluxcd.io", "v1", "kustomizations"), func(o *u.Unstructured) {
			entries, _, err := u.NestedSlice(o.Object, "status", "inventory", "entries")
			if err != nil {
				valid = false
			}
			for _, e := range entries {
				m, _ := e.(map[string]any)
				id, _ := m["id"].(string)
				if id == "" {
					valid = false
				}
				if strings.HasPrefix(id, "_") && strings.HasSuffix(id, "__Namespace") {
					g.flux[strings.TrimSuffix(id[1:], "__Namespace")] = true
				}
			}
		})
		g.verified = g.verified && valid
	}
	return g
}
func (g namespaceGuard) summary(o *u.Unstructured) client.ManagedItem {
	v := namespaceSummary(o, g.adopt, slices.Contains(g.enrolled, o.GetName()), g.flux[o.GetName()])
	if !g.verified {
		v.Actions = []string{}
		v.Owner = "Unknown"
		v.Reason = "Flux ownership could not be checked. Refresh before making changes."
	}
	return v
}
func claimBytes(o *u.Unstructured) *float64 {
	raw, _, _ := u.NestedString(o.Object, "spec", "resources", "requests", "storage")
	q, err := resource.ParseQuantity(raw)
	if err != nil || q.Sign() < 0 {
		return nil
	}
	n := q.AsApproximateFloat64()
	return &n
}

// One paginated pass for the directory. Never report a partial list as zero.
func directoryStorage(ctx context.Context, d dynamic.Interface, items []client.ManagedItem) {
	totals := map[string]float64{}
	missing := map[string]bool{}
	if !nsEach(ctx, nsResource(d, "", "v1", "persistentvolumeclaims"), func(o *u.Unstructured) {
		n := o.GetNamespace()
		if b := claimBytes(o); b != nil {
			totals[n] += *b
		} else {
			missing[n] = true
		}
	}) {
		return
	}
	for j := range items {
		n := items[j].Name
		if !missing[n] {
			b := totals[n]
			items[j].RequestedBytes = &b
		}
	}
}
func namespaceImpact(ctx context.Context, d dynamic.Interface, v *client.ManagedItem) {
	var ids []string
	count := func(group, kind string) *int {
		n := 0
		if !nsEach(ctx, nsResource(d, group, "v1", kind).Namespace(v.Name), func(o *u.Unstructured) { n++; ids = append(ids, kind+"/"+string(o.GetUID())) }) {
			return nil
		}
		return &n
	}
	v.VmCount = count("kubevirt.io", "virtualmachines")
	v.PodCount = count("", "pods")
	var claims []client.NamespaceClaim
	total := 0.
	known := true
	ok := nsEach(ctx, nsResource(d, "", "v1", "persistentvolumeclaims").Namespace(v.Name), func(o *u.Unstructured) {
		c := client.NamespaceClaim{Name: o.GetName(), RequestedBytes: claimBytes(o), Reclaim: "Unknown"}
		if c.RequestedBytes == nil {
			known = false
		} else {
			total += *c.RequestedBytes
		}
		pv, _, _ := u.NestedString(o.Object, "spec", "volumeName")
		if pv == "" {
			c.Reclaim = "Unbound"
		} else if len(claims) < 100 {
			if vol, err := nsResource(d, "", "v1", "persistentvolumes").Get(ctx, pv, meta.GetOptions{}); err == nil {
				uid, _, _ := u.NestedString(vol.Object, "spec", "claimRef", "uid")
				if policy, _, _ := u.NestedString(vol.Object, "spec", "persistentVolumeReclaimPolicy"); uid == string(o.GetUID()) && policy != "" {
					c.Reclaim = policy
				}
			}
		}
		ids = append(ids, "claim/"+string(o.GetUID())+"/"+pv)
		claims = append(claims, c)
	})
	if ok {
		sort.Slice(claims, func(i, j int) bool { return claims[i].Name < claims[j].Name })
		v.Claims = claims
		n := len(claims)
		v.ClaimCount = &n
		if known {
			v.RequestedBytes = &total
		}
	}
	if !slices.Contains(v.Actions, "delete") {
		return
	}
	if !ok || v.PodCount == nil || v.VmCount == nil {
		v.Actions = slices.DeleteFunc(v.Actions, func(a string) bool { return a == "delete" })
		v.Reason = "The resource review is incomplete. Check inventory access before deleting."
		return
	}
	sort.Strings(ids)
	b, _ := json.Marshal([]any{v.UID, v.ResourceVersion, ids, claims})
	v.ReviewToken = fmt.Sprintf("%x", sha256.Sum256(b))
}
func verifyNamespaceChange(ctx context.Context, d dynamic.Interface, g namespaceGuard, o *u.Unstructured, in client.ManagedChange) error {
	v := g.summary(o)
	if !slices.Contains(v.Actions, in.Action) {
		return kube.E(403, "Namespace action unavailable. Refresh and check ownership and access.")
	}
	if in.Action == "adopt" && (in.AcknowledgeOwnership == nil || !*in.AcknowledgeOwnership) {
		return kube.E(400, "Confirm independent ownership before adopting.")
	}
	if in.Action == "delete" {
		namespaceImpact(ctx, d, &v)
		if v.ReviewToken == "" || in.ReviewToken != v.ReviewToken {
			return kube.E(409, "The resource review is missing or changed. Review the namespace again.")
		}
	}
	return nil
}
