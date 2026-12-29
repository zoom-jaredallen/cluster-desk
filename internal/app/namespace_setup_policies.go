package app

import (
	"context"
	"encoding/json"
	"maps"
	"strings"

	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
	"sigs.k8s.io/yaml"
)

type setupOperation struct {
	kind    string
	before  setupSnapshot
	desired string
	pending bool
	run     func(bool) (meta.Object, error)
}

type setupInventory struct {
	quota     *core.ResourceQuota
	limits    *core.LimitRange
	conflicts map[string]string
	versions  map[string]storageVersion
}

// Check the individual name as well as list scope. A partial list cannot
// establish absence, and an overlapping rule can make a profile misleading.
func (q *setupSession) inventory(api coreclient.CoreV1Interface) (setupInventory, error) {
	return q.readInventory(api, true)
}

func (q *setupSession) readInventory(api coreclient.CoreV1Interface, retryQuota bool) (setupInventory, error) {
	ns, ctx := q.in.Namespace, q.r.Context()
	inv := setupInventory{conflicts: map[string]string{}, versions: map[string]storageVersion{}}
	quotaEdits, limitEdits := setupEdits(q.out.Rows)
	quotas, err := storageList(meta.ListOptions{}, func(o meta.ListOptions) ([]core.ResourceQuota, string, error) {
		return policyListQuotas(ctx, api, ns, o)
	})
	if err != nil {
		return inv, err
	}
	for i := range quotas {
		v := &quotas[i]
		if _, duplicate := inv.versions["quota/"+v.Name]; duplicate {
			return inv, storageStaleReview
		}
		inv.versions["quota/"+v.Name] = storageRevision(v)
		if v.Name == setupName {
			inv.quota = v
			if !policyManaged(v.ObjectMeta) || len(v.Spec.Scopes) != 0 || v.Spec.ScopeSelector != nil {
				inv.conflicts[policyQuota] = "The target quota is scoped or its ownership cannot be verified. Review it at its source."
			}
			continue
		}
		for _, edit := range quotaEdits {
			_, exact := v.Spec.Hard[core.ResourceName(edit.Resource)]
			_, alias := v.Spec.Hard[core.ResourceName(strings.TrimPrefix(edit.Resource, "requests."))]
			if exact || alias {
				inv.conflicts[policyQuota] = "Another ResourceQuota already limits this resource. Review overlapping quotas first."
			}
		}
	}
	if err := setupCheckTarget(ctx, api.ResourceQuotas(ns), ns, inv.quota); err != nil {
		// Quota status accounting can advance resourceVersion between LIST and
		// GET. Retry that read window once, rebuilding all conflicts and revisions.
		// The reviewed UID, ownership and spec checks still apply to the fresh pair.
		if retryQuota && err == storageStaleReview && inv.quota != nil {
			return q.readInventory(api, false)
		}
		return inv, err
	}
	if len(limitEdits) == 0 {
		return inv, nil
	}
	limits, err := storageList(meta.ListOptions{}, func(o meta.ListOptions) ([]core.LimitRange, string, error) {
		return policyListRanges(ctx, api, ns, o)
	})
	if err != nil {
		return inv, err
	}
	for i := range limits {
		v := &limits[i]
		if _, duplicate := inv.versions["limits/"+v.Name]; duplicate {
			return inv, storageStaleReview
		}
		inv.versions["limits/"+v.Name] = storageRevision(v)
		if v.Name == setupName {
			inv.limits = v
			if !policyManaged(v.ObjectMeta) {
				inv.conflicts[policyRange] = "The target LimitRange is externally managed or its ownership cannot be verified."
			}
			continue
		}
		for _, item := range v.Spec.Limits {
			if item.Type == core.LimitTypeContainer && (len(item.Default) > 0 || len(item.DefaultRequest) > 0 || len(item.Max) > 0 || len(item.Min) > 0 || len(item.MaxLimitRequestRatio) > 0) {
				inv.conflicts[policyRange] = "Another LimitRange sets container rules. Review it before setting defaults."
			}
		}
	}
	return inv, setupCheckTarget(ctx, api.LimitRanges(ns), ns, inv.limits)
}

func setupCheckTarget[V any, T interface {
	*V
	meta.Object
}](ctx context.Context, api policyClient[T], ns string, listed T) error {
	got, err := api.Get(ctx, setupName, meta.GetOptions{})
	if listed == nil {
		return storageAbsent(err, "Could not verify the policy name.")
	}
	if err != nil {
		return err
	}
	if !storageIdentity(got, ns, setupName) || storageRevision(got) != storageRevision(listed) {
		return storageStaleReview
	}
	return nil
}

func (q *setupSession) populate(inv setupInventory) {
	for i := range q.out.Rows {
		row := &q.out.Rows[i]
		field, key, _ := strings.Cut(row.Key, ".")
		if field == "defaultRequest" || field == "defaultLimit" {
			if inv.limits == nil {
				continue
			}
			for _, item := range inv.limits.Spec.Limits {
				if item.Type != core.LimitTypeContainer {
					continue
				}
				values := item.DefaultRequest
				if field == "defaultLimit" {
					values = item.Default
				}
				if value, ok := values[core.ResourceName(key)]; ok {
					row.Configured = value.String()
					row.Enforced = row.Configured
				}
			}
			continue
		}
		if inv.quota == nil {
			continue
		}
		for _, v := range summarizePolicyQuota(inv.quota).Quota {
			if v.Resource != row.Key {
				continue
			}
			row.Configured, row.Enforced, row.Used = v.Hard, v.Enforced, v.Used
			if v.Used != "" {
				remaining := quantityDifference(row.Proposed, v.Used)
				row.Remaining = remaining
			}
		}
	}
}

func (q *setupSession) operations(api coreclient.CoreV1Interface, inv setupInventory) ([]setupOperation, error) {
	ns, ctx := q.in.Namespace, q.r.Context()
	quotaEdits, limitEdits := setupEdits(q.out.Rows)
	quota, patch, err := editPolicyQuota(inv.quota, quotaEdits)
	if err != nil {
		return nil, err
	}
	ops := []setupOperation{setupPolicy(ctx, api.ResourceQuotas(ns), ns, q.marker(), policyQuota, inv.quota, quota, patch,
		func(v *core.ResourceQuota) meta.ObjectMeta { return v.ObjectMeta }, func(v *core.ResourceQuota) any { return v.Spec })}
	if len(limitEdits) > 0 {
		limits, patch, err := editPolicyRange(inv.limits, limitEdits)
		if err != nil {
			return nil, err
		}
		ops = append(ops, setupPolicy(ctx, api.LimitRanges(ns), ns, q.marker(), policyRange, inv.limits, limits, patch,
			func(v *core.LimitRange) meta.ObjectMeta { return v.ObjectMeta }, func(v *core.LimitRange) any { return v.Spec }))
	}
	return ops, nil
}

func setupPolicy[V any, T interface {
	*V
	meta.Object
}](ctx context.Context, api policyClient[T], ns, marker, kind string,
	current, want T, patch adminPatch, metadata func(T) meta.ObjectMeta, spec func(T) any) setupOperation {
	op := setupOperation{kind: kind, pending: true, desired: setupDigest(spec(want))}
	if current == nil {
		want.SetName(setupName)
		want.SetNamespace(ns)
		want.SetLabels(map[string]string{policyManagedLabel: "true"})
	} else {
		op.before = setupSnapshot{UID: string(current.GetUID()), Revision: current.GetResourceVersion(), Spec: setupDigest(spec(current)), Marker: setupDigest(current.GetAnnotations()[setupAnnotation])}
		op.pending = !equality.Semantic.DeepEqual(spec(current), spec(want))
	}
	annotations := maps.Clone(want.GetAnnotations())
	if len(annotations) == 0 {
		annotations = map[string]string{}
		patch.add("add", "/metadata/annotations", annotations)
	} else {
		patch.add("add", "/metadata/annotations/clusterdesk.local~1namespace-setup", marker)
	}
	annotations[setupAnnotation] = marker
	want.SetAnnotations(annotations)
	op.run = func(dry bool) (meta.Object, error) {
		var got T
		var err error
		if current == nil {
			got, err = api.Create(ctx, want, meta.CreateOptions{DryRun: storageDryRun(dry), FieldManager: policyFieldManager, FieldValidation: meta.FieldValidationStrict})
		} else {
			body, _ := json.Marshal(patch)
			got, err = api.Patch(ctx, setupName, types.JSONPatchType, body, meta.PatchOptions{DryRun: storageDryRun(dry), FieldManager: policyFieldManager, FieldValidation: meta.FieldValidationStrict})
		}
		if err != nil {
			return nil, policyWriteError(err, dry)
		}
		return got, storageAdmissionResult(dry, storageAdmitted(want, got) && equality.Semantic.DeepEqual(spec(want), spec(got)) &&
			!externallyManaged(metadata(got)) && len(got.GetFinalizers()) == 0 && (dry || storageIdentity(got, ns, setupName) && policyManaged(metadata(got))))
	}
	return op
}

func (q *setupSession) export() error {
	quotaEdits, limitEdits := setupEdits(q.out.Rows)
	quota, _, err := editPolicyQuota(nil, quotaEdits)
	if err != nil {
		return err
	}
	docs := []string{}
	add := func(kind string, spec any) error {
		b, err := yaml.Marshal(map[string]any{"apiVersion": "v1", "kind": kind, "metadata": map[string]string{"name": setupName, "namespace": q.in.Namespace}, "spec": spec})
		if err == nil {
			docs = append(docs, string(b))
		}
		return err
	}
	if err := add(policyQuota, quota.Spec); err != nil {
		return err
	}
	if len(limitEdits) > 0 {
		limits, _, err := editPolicyRange(nil, limitEdits)
		if err != nil {
			return err
		}
		if err := add(policyRange, limits.Spec); err != nil {
			return err
		}
	}
	q.out.Manifest = strings.Join(docs, "---\n")
	q.out.State, q.out.Message = "export", "An external owner manages this namespace. Review the manifests at its source. Nothing was applied."
	return nil
}

func quantityDifference(proposed, used string) string {
	q := resource.MustParse(proposed)
	q.Sub(resource.MustParse(used))
	if q.Sign() < 0 {
		return "0"
	}
	return q.String()
}
