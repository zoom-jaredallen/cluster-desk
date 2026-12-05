package app

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"k8s.io/apimachinery/pkg/api/equality"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
)

const (
	deliveryRequestedAt = "reconcile.fluxcd.io/requestedAt"
	deliveryProtected   = "clusterdesk.local/protected"
	deliveryReviewLife  = 2 * time.Minute
)

var deliveryStale = kube.E(409, "The Flux object changed or the reconcile confirmation expired. Refresh and review again.")

type deliveryBinding struct {
	Actor, Cluster, Namespace, Kind, Name string
	UID, ResourceVersion, RequestedAt     string
	Expires                               int
}

func (binding deliveryBinding) token() string {
	return signReview([]any{"flux-reconcile/v1", binding})
}

func deliveryBlock(o *u.Unstructured, item client.DeliveryItem) string {
	if requested, handled := deliveryRequestValues(o); requested != "" && requested != handled {
		return "Wait for Flux to handle the pending request before requesting another reconciliation."
	}
	_, protectedByLabel := o.GetLabels()[deliveryProtected]
	_, protectedByAnnotation := o.GetAnnotations()[deliveryProtected]
	if _, found, err := u.NestedFieldNoCopy(o.Object, "spec", "suspend"); err != nil ||
		found && deliveryBool(o.Object, "spec", "suspend") == nil {
		return "Flux did not report a valid suspension setting."
	}
	switch {
	case deliveryRemote(o):
		return "Review and reconcile remote targets with the destination cluster administrator."
	case protectedByLabel || protectedByAnnotation:
		return "This Flux resource is protected from manual reconcile requests."
	case item.Health == "terminating":
		return "This Flux resource is terminating."
	case item.Health == "suspended":
		return "This Flux resource is suspended. Check the source before resuming it."
	case item.Health == "stale":
		return "Flux status is stale. Refresh after the controller observes this generation."
	case deliveryPassiveHelmRepo(o):
		return "OCI HelmRepositories do not reconcile. Inspect the HelmChart or OCIRepository that uses this source."
	}
	return ""
}

func deliveryRequestValues(o *u.Unstructured) (requested, handled string) {
	return o.GetAnnotations()[deliveryRequestedAt], deliveryString(o.Object, "status", "lastHandledReconcileAt")
}

func (s *Server) deliveryReconcile(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	if !s.fluxReconcile(r) || !s.permitWrite(r, deliveryReconcileRoute) {
		return kube.E(403, "Manual Flux reconcile requests require installation opt-in and write access to this namespace.")
	}
	var in client.DeliveryReconcile
	if err := decodeLimit(w, r, &in, 4<<10); err != nil {
		return err
	}
	if !deliveryIdentityToken(in.UID) || !deliveryIdentityToken(in.ResourceVersion) {
		return kube.E(400, "Supply the current Flux resource UID and resource version.")
	}
	if recorder, ok := w.(*activityWriter); ok {
		recorder.action, recorder.operation = "review", "reconcile"
		if in.Confirm != nil {
			recorder.action = "apply"
		}
	}
	q, err := s.openDelivery(r, h)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), deliveryTimeout)
	defer cancel()
	now := time.Now()
	binding := deliveryBinding{
		Actor: s.principal(r).actor, Cluster: s.Cluster.Base, Namespace: q.namespace, Kind: q.kind.name, Name: q.name,
		UID: in.UID, ResourceVersion: in.ResourceVersion, RequestedAt: diagnosticStamp(now), Expires: int(now.Add(deliveryReviewLife).Unix()),
	}
	if c := in.Confirm; c != nil {
		binding.RequestedAt, binding.Expires = c.RequestedAt, c.Expires
		stamp, err := time.Parse(time.RFC3339Nano, c.RequestedAt)
		if len(c.RequestedAt) > 40 || err != nil || diagnosticStamp(stamp) != c.RequestedAt ||
			c.Name != q.name || c.Expires <= int(now.Unix()) || c.Expires > int(now.Add(deliveryReviewLife).Unix()) ||
			len(c.Token) != sha256.Size*2 || !hmac.Equal([]byte(c.Token), []byte(binding.token())) {
			return deliveryStale
		}
	}
	allowed, err := q.mayPatch(ctx)
	if err != nil {
		return diagnosticReadError(err, "Could not verify Kubernetes patch permission for this Flux resource.")
	}
	if !allowed {
		return kube.E(403, "Kubernetes denied patch permission for this Flux resource.")
	}
	resolve := func() (*u.Unstructured, error) {
		o, err := q.fetch(ctx)
		if err != nil {
			if in.Confirm != nil && storageReadState(err, false) == "missing" {
				return nil, deliveryStale
			}
			return nil, diagnosticReadError(err, "Could not verify the selected Flux resource.")
		}
		if string(o.GetUID()) != in.UID || o.GetResourceVersion() != in.ResourceVersion {
			return nil, deliveryStale
		}
		if why := deliveryBlock(o, deliveryItem(o)); why != "" {
			return nil, kube.E(409, why)
		}
		requested, handled := deliveryRequestValues(o)
		annotations := o.GetAnnotations()
		if binding.RequestedAt == requested || binding.RequestedAt == handled ||
			binding.RequestedAt == annotations["reconcile.fluxcd.io/forceAt"] ||
			binding.RequestedAt == annotations["reconcile.fluxcd.io/resetAt"] {
			return nil, deliveryStale
		}
		return o, nil
	}
	target, err := resolve()
	if err != nil {
		return err
	}
	if err := q.requestReconcile(ctx, target, binding.RequestedAt, true); err != nil {
		return err
	}
	out := client.DeliveryReconcileResult{
		State: "review", Namespace: q.namespace, Kind: q.kind.name, Name: q.name, UID: in.UID, RequestedAt: binding.RequestedAt,
	}
	if in.Confirm == nil {
		out.Token, out.Expires = binding.token(), &binding.Expires
		output(w, http.StatusOK, out)
		return nil
	}
	// Admission dry run cannot reserve the target. Re-read it before the
	// atomic patch, and stop if anything changed during admission review.
	target, err = resolve()
	if err != nil {
		return err
	}
	if time.Now().Unix() >= int64(binding.Expires) {
		return deliveryStale
	}
	if err := q.requestReconcile(ctx, target, binding.RequestedAt, false); err != nil {
		return err
	}
	out.State = "accepted"
	output(w, http.StatusAccepted, out)
	return nil
}

func (q deliveryTarget) requestReconcile(ctx context.Context, target *u.Unstructured, stamp string, dry bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	annotations, present, err := u.NestedStringMap(target.Object, "metadata", "annotations")
	if err != nil {
		return kube.E(409, "The Flux resource has invalid annotations.")
	}
	path := "/metadata/annotations/reconcile.fluxcd.io~1requestedAt"
	var value any = stamp
	if !present || annotations == nil {
		annotations = map[string]string{}
		path, value = "/metadata/annotations", annotations
	}
	annotations[deliveryRequestedAt] = stamp
	patch, err := json.Marshal([]rolloutPatch{
		{"test", "/metadata/uid", target.GetUID()},
		{"test", "/metadata/resourceVersion", target.GetResourceVersion()},
		{"add", path, value},
	})
	if err != nil {
		return kube.E(500, "Could not prepare the reconcile request.")
	}
	opts := meta.PatchOptions{FieldManager: "cluster-desk-delivery", FieldValidation: meta.FieldValidationStrict}
	if dry {
		opts.DryRun = []string{meta.DryRunAll}
	}
	got, err := q.resource().Patch(ctx, q.name, types.JSONPatchType, patch, opts)
	if err != nil {
		if dry {
			return diagnosticReadError(err, "Kubernetes did not admit the reconcile dry run. Check permissions and admission policy, then refresh.")
		}
		var apiError *kube.Error
		if errors.As(kube.SDKError(err), &apiError) && (apiError.Code == 404 || apiError.Code == 409 || apiError.Code == 422) {
			return deliveryStale
		}
		return diagnosticReadError(err, "Kubernetes did not confirm the request. Refresh the live Flux resource before retrying.")
	}
	want := target.DeepCopy()
	want.SetAnnotations(annotations)
	if q.kind.hasIdentity(got, q.namespace, q.name) && got.GetGeneration() == target.GetGeneration() &&
		storageAdmitted(want, got) && equality.Semantic.DeepEqual(want.GetFinalizers(), got.GetFinalizers()) &&
		equality.Semantic.DeepEqual(want.Object["spec"], got.Object["spec"]) {
		return nil
	}
	if dry {
		return kube.E(409, "Admission changed the reviewed Flux object. Check cluster policy and review again.")
	}
	return kube.E(502, "Kubernetes returned an unexpected result. Refresh the live Flux resource before retrying.")
}
