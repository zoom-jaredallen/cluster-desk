package app

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
)

type policyReview struct {
	Actor, Cluster, Namespace string
	Intent                    client.NamespacePolicyChange
	Versions                  []storageVersion
	Expires                   int
}

func (rev policyReview) token() string {
	data, _ := json.Marshal(rev)
	mac := hmac.New(sha256.New, storageCoreKey[:])
	mac.Write([]byte("namespace-policy\x00"))
	mac.Write(data)
	return hex.EncodeToString(mac.Sum(nil))
}

type policyPlan struct {
	versions []storageVersion
	result   client.NamespacePolicyChangeResult
	run      func(context.Context, bool) error
}

func (s *Server) changeNamespacePolicy(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	ns := r.PathValue("ns")
	if !kube.Label(ns) {
		return kube.E(http.StatusBadRequest, "Select a valid namespace.")
	}
	if !s.policyWritable(r, ns) {
		return kube.E(http.StatusForbidden, "Namespace policy changes require administrator access to an eligible namespace.")
	}
	var in client.NamespacePolicyChange
	if err := decodeLimit(w, r, &in, 8<<10); err != nil {
		return err
	}
	edits, err := validatePolicyChange(in)
	if err != nil {
		return err
	}
	created(w, in.Name)
	if recorder, ok := w.(*activityWriter); ok {
		recorder.action = "review"
		if in.Confirm != nil {
			recorder.action = "apply"
		}
		recorder.operation = strings.ToLower(in.Kind) + "-" + in.Action
	}
	confirm := in.Confirm
	in.Confirm = nil
	now := time.Now()
	rev := policyReview{
		Actor: s.principal(r).actor, Cluster: s.Cluster.Base, Namespace: ns, Intent: in,
		Expires: int(now.Add(storageReviewLife).Unix()),
	}
	if confirm != nil {
		if confirm.Name != in.Name || len(confirm.Token) != sha256.Size*2 ||
			confirm.Expires <= int(now.Unix()) || confirm.Expires > rev.Expires {
			return storageStaleReview
		}
		rev.Expires = confirm.Expires
	}
	api, err := kube.NewClients(s.Cluster.Base, h).CoreV1()
	if err != nil {
		return err
	}
	ctx := r.Context()
	resolve := func() (policyPlan, error) {
		namespace, err := activePolicyNamespace(ctx, api, ns)
		if err != nil {
			return policyPlan{}, err
		}
		plan, err := resolvePolicyPlan(ctx, api, ns, in, edits)
		if err == nil {
			rev.Versions = append(plan.versions, storageRevision(namespace))
		}
		return plan, err
	}
	plan, err := resolve()
	if err != nil {
		return err
	}
	if confirm != nil && !hmac.Equal([]byte(confirm.Token), []byte(rev.token())) {
		return storageStaleReview
	}
	if err := plan.run(ctx, true); err != nil {
		return err
	}
	if confirm == nil {
		plan.result.State, plan.result.Token, plan.result.Expires = "review", rev.token(), &rev.Expires
		output(w, http.StatusOK, plan.result)
		return nil
	}
	plan, err = resolve()
	if err != nil {
		return err
	}
	if time.Now().Unix() >= int64(confirm.Expires) || !hmac.Equal([]byte(confirm.Token), []byte(rev.token())) {
		return storageStaleReview
	}
	if err := plan.run(ctx, false); err != nil {
		return err
	}
	plan.result.State = "accepted"
	output(w, http.StatusAccepted, plan.result)
	return nil
}

func activePolicyNamespace(ctx context.Context, api coreclient.CoreV1Interface, ns string) (*core.Namespace, error) {
	namespace, err := api.Namespaces().Get(ctx, ns, meta.GetOptions{})
	if err != nil {
		return nil, storageError(err, "Could not verify the destination namespace.")
	}
	if !storageIdentity(namespace, "", ns) || namespace.Status.Phase != core.NamespaceActive || namespace.DeletionTimestamp != nil {
		return nil, kube.E(http.StatusConflict, "The destination namespace is unavailable for policy changes.")
	}
	if policyNamespaceProtected(namespace) {
		return nil, kube.E(http.StatusForbidden, "This namespace is protected from policy changes.")
	}
	return namespace, nil
}

func policyNamespaceProtected(ns *core.Namespace) bool {
	for _, labels := range []map[string]string{ns.Labels, ns.Annotations} {
		if _, found := labels["clusterdesk.local/protected"]; found {
			return true
		}
	}
	return false
}

type policyClient[T meta.Object] interface {
	Get(context.Context, string, meta.GetOptions) (T, error)
	Create(context.Context, T, meta.CreateOptions) (T, error)
	Patch(context.Context, string, types.PatchType, []byte, meta.PatchOptions, ...string) (T, error)
	Delete(context.Context, string, meta.DeleteOptions) error
}

func resolvePolicyPlan(ctx context.Context, api coreclient.CoreV1Interface, ns string, in client.NamespacePolicyChange, edits []policyEdit) (policyPlan, error) {
	plan := policyPlan{result: client.NamespacePolicyChangeResult{
		Kind: in.Kind, Action: in.Action, Name: in.Name, Namespace: ns, Entries: []client.NamespacePolicyEntry{},
		Impact: policyImpact(in),
	}}
	switch in.Kind {
	case policyQuota:
		return planPolicy(ctx, plan, in, api.ResourceQuotas(ns), func(opts meta.ListOptions) ([]core.ResourceQuota, string, error) {
			return policyListQuotas(ctx, api, ns, opts)
		}, func(v *core.ResourceQuota) meta.ObjectMeta { return v.ObjectMeta },
			func(v *core.ResourceQuota) []client.NamespacePolicyEntry { return policyQuotaEntries(v.Spec.Hard) },
			func(current *core.ResourceQuota) (*core.ResourceQuota, adminPatch, error) {
				return editPolicyQuota(current, edits)
			},
			func(a, b *core.ResourceQuota) bool { return equality.Semantic.DeepEqual(a.Spec, b.Spec) })
	default:
		return planPolicy(ctx, plan, in, api.LimitRanges(ns), func(opts meta.ListOptions) ([]core.LimitRange, string, error) {
			return policyListRanges(ctx, api, ns, opts)
		}, func(v *core.LimitRange) meta.ObjectMeta { return v.ObjectMeta },
			func(v *core.LimitRange) []client.NamespacePolicyEntry { return policyLimitEntries(v.Spec.Limits) },
			func(current *core.LimitRange) (*core.LimitRange, adminPatch, error) {
				return editPolicyRange(current, edits)
			},
			func(a, b *core.LimitRange) bool { return equality.Semantic.DeepEqual(a.Spec, b.Spec) })
	}
}

func planPolicy[V any, T interface {
	*V
	meta.Object
}](ctx context.Context, plan policyPlan, in client.NamespacePolicyChange, api policyClient[T],
	list func(meta.ListOptions) ([]V, string, error), objectMeta func(T) meta.ObjectMeta, entries func(T) []client.NamespacePolicyEntry,
	edit func(T) (T, adminPatch, error), equalSpec func(T, T) bool,
) (policyPlan, error) {
	current, err := api.Get(ctx, in.Name, meta.GetOptions{})
	if in.Action == "create" {
		if err := storageAbsent(err, "Could not verify that the policy name is available."); err != nil {
			return plan, err
		}
		current = nil
	} else {
		if err != nil {
			return plan, storageError(err, "Could not verify the selected namespace policy.")
		}
		if !storageIdentity(current, plan.result.Namespace, in.Name) || string(current.GetUID()) != in.TargetUid || current.GetResourceVersion() != in.TargetRevision {
			return plan, storageStaleReview
		}
		if !policyManaged(objectMeta(current)) {
			return plan, kube.E(http.StatusConflict, "Only Cluster Desk policies with verified ownership can change. Manage external policies at their source.")
		}
		plan.result.Previous = entries(current)
	}
	siblings, err := storageList(meta.ListOptions{}, list)
	if err != nil {
		return plan, storageError(err, "Could not verify the namespace's policy inventory. Refresh and review again.")
	}
	found := false
	for j := range siblings {
		sibling := T(&siblings[j])
		if sibling.GetName() == in.Name {
			if current == nil || storageRevision(current) != storageRevision(sibling) || found {
				return plan, storageStaleReview
			}
			found = true
		}
		plan.versions = append(plan.versions, storageRevision(sibling))
	}
	if current != nil && !found {
		return plan, storageStaleReview
	}
	slices.SortFunc(plan.versions, func(a, b storageVersion) int { return strings.Compare(string(a.UID), string(b.UID)) })
	if in.Kind == policyRange && len(siblings) > 0 && (current == nil || len(siblings) > 1) {
		plan.result.Impact = append(plan.result.Impact, "Other LimitRanges also apply. When multiple LimitRanges set a default for the same resource, Kubernetes may choose any of those defaults.")
	}
	if in.Action == "delete" {
		plan.run = func(ctx context.Context, dry bool) error {
			opts := storageDeleteOptions(current, dry)
			orphan := meta.DeletePropagationOrphan
			opts.PropagationPolicy = &orphan
			return policyWriteError(api.Delete(ctx, in.Name, opts), dry)
		}
		return plan, nil
	}
	want, patch, err := edit(current)
	if err != nil {
		return plan, err
	}
	if current == nil {
		want.SetName(in.Name)
		want.SetNamespace(plan.result.Namespace)
		want.SetLabels(map[string]string{policyManagedLabel: "true"})
	}
	plan.result.Entries = entries(want)
	plan.run = func(ctx context.Context, dry bool) error {
		var got T
		var err error
		if current == nil {
			got, err = api.Create(ctx, want, meta.CreateOptions{
				DryRun: storageDryRun(dry), FieldManager: policyFieldManager, FieldValidation: meta.FieldValidationStrict,
			})
		} else {
			body, _ := json.Marshal(patch)
			got, err = api.Patch(ctx, in.Name, types.JSONPatchType, body, meta.PatchOptions{
				DryRun: storageDryRun(dry), FieldManager: policyFieldManager, FieldValidation: meta.FieldValidationStrict,
			})
		}
		if err != nil {
			return policyWriteError(err, dry)
		}
		return storageAdmissionResult(dry, storageAdmitted(want, got) &&
			(dry || storageIdentity(got, plan.result.Namespace, in.Name)) && equalSpec(want, got) &&
			len(got.GetFinalizers()) == 0 && !externallyManaged(objectMeta(got)))
	}
	return plan, nil
}

func policyWriteError(err error, dry bool) error {
	if err == nil {
		return nil
	}
	if dry {
		return storageError(err, "Kubernetes did not admit the policy dry run. Check the values, namespace permissions and admission rules.")
	}
	return storageError(err, "Kubernetes did not confirm the reviewed policy change. Check the live policy before retrying.")
}

func policyImpact(in client.NamespacePolicyChange) []string {
	if in.Kind == policyQuota {
		if in.Action == "delete" {
			return []string{"This quota will stop limiting future admissions once removed. Any other quotas still apply."}
		}
		return []string{
			"Kubernetes rejects future requests that exceed quota at admission. Reducing a quota can block new requests when current usage exceeds the new limit.",
			"The quota controller reports enforced limits and usage after reconciling the requested limits.",
		}
	}
	if in.Action == "delete" {
		return []string{"Future requests will no longer receive defaults or bounds from this LimitRange after removal. Other LimitRanges still apply."}
	}
	return []string{
		"New Pods and persistent volume claims can be affected by these defaults or bounds. Existing Pods keep the requests and limits assigned at admission.",
		"A default request can affect scheduling capacity. A request outside the allowed range is rejected at admission.",
	}
}

func policyPatchBase(current meta.Object) adminPatch {
	return adminPatch{
		{"op": "test", "path": "/metadata/uid", "value": string(current.GetUID())},
		{"op": "test", "path": "/metadata/resourceVersion", "value": current.GetResourceVersion()},
	}
}

func policyQuotaEntries(values core.ResourceList) []client.NamespacePolicyEntry {
	out := make([]client.NamespacePolicyEntry, 0, len(values))
	for name, q := range values {
		out = append(out, client.NamespacePolicyEntry{Resource: string(name), Value: q.String(), Editable: policyBool(policyQuotaUnit(string(name)) != "")})
	}
	slices.SortFunc(out, func(a, b client.NamespacePolicyEntry) int { return strings.Compare(a.Resource, b.Resource) })
	return out
}

func editPolicyQuota(current *core.ResourceQuota, edits []policyEdit) (*core.ResourceQuota, adminPatch, error) {
	want := &core.ResourceQuota{}
	var patch adminPatch
	if current != nil {
		want = current.DeepCopy()
		patch = policyPatchBase(current)
	}
	if want.Spec.Hard == nil {
		want.Spec.Hard = core.ResourceList{}
		patch.add("add", "/spec/hard", want.Spec.Hard)
	}
	for _, e := range edits {
		want.Spec.Hard[core.ResourceName(e.Resource)] = e.quantity
		if current != nil && current.Spec.Hard != nil {
			patch.add("add", "/spec/hard/"+e.Resource, e.quantity.String())
		}
	}
	return want, patch, nil
}

func editPolicyRange(current *core.LimitRange, edits []policyEdit) (*core.LimitRange, adminPatch, error) {
	want := &core.LimitRange{}
	var patch adminPatch
	count := 0
	if current != nil {
		want = current.DeepCopy()
		patch = policyPatchBase(current)
		count = len(current.Spec.Limits)
	}
	indexes := map[core.LimitType]int{}
	for i := range want.Spec.Limits {
		kind := want.Spec.Limits[i].Type
		if _, found := indexes[kind]; found {
			return nil, nil, kube.E(http.StatusConflict, "The LimitRange has ambiguous resource bounds. Edit it at its source.")
		}
		indexes[kind] = i
	}
	for _, e := range edits {
		kind := core.LimitType(e.Type)
		i, found := indexes[kind]
		if !found {
			i = len(want.Spec.Limits)
			indexes[kind] = i
			want.Spec.Limits = append(want.Spec.Limits, core.LimitRangeItem{Type: kind})
		}
		values := policyRangeFields(&want.Spec.Limits[i])[e.Field]
		path := "/spec/limits/" + strconv.Itoa(i) + "/" + e.Field
		if len(*values) == 0 {
			*values = core.ResourceList{}
			if i < count {
				patch.add("add", path, *values)
			}
		} else if i < count {
			patch.add("add", path+"/"+e.Resource, e.quantity.String())
		}
		(*values)[core.ResourceName(e.Resource)] = e.quantity
	}
	// Match core/v1's documented LimitRange defaults so the dry-run result
	// can be checked against the intent and shown before confirmation.
	for i := range want.Spec.Limits {
		policyContainerDefaults(&want.Spec.Limits[i])
	}
	if current != nil && count == 0 {
		patch.add("add", "/spec/limits", want.Spec.Limits)
	} else if current != nil {
		for i := count; i < len(want.Spec.Limits); i++ {
			patch.add("add", "/spec/limits/-", want.Spec.Limits[i])
		}
	}
	return want, patch, nil
}

func policyContainerDefaults(item *core.LimitRangeItem) {
	if item.Type != core.LimitTypeContainer {
		return
	}
	policyDefaultQuantities(&item.Default, item.Max)
	policyDefaultQuantities(&item.DefaultRequest, item.Default)
	policyDefaultQuantities(&item.DefaultRequest, item.Min)
}

func policyDefaultQuantities(dst *core.ResourceList, source core.ResourceList) {
	for k, q := range source {
		if _, ok := (*dst)[k]; ok {
			continue
		}
		if *dst == nil {
			*dst = core.ResourceList{}
		}
		(*dst)[k] = q.DeepCopy()
	}
}
