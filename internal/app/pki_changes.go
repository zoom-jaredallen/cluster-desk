package app

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	cmutil "github.com/cert-manager/cert-manager/pkg/api/util"
	cm "github.com/cert-manager/cert-manager/pkg/apis/certmanager/v1"
	cmmeta "github.com/cert-manager/cert-manager/pkg/apis/meta/v1"
	core "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

type pkiPlan struct {
	certificateUID string
	result         client.PKIResult
	binding        []string
	run            func([]string) error
}

func pkiMAC(values ...any) string {
	data, _ := json.Marshal(values)
	mac := hmac.New(sha256.New, certReviewKey[:])
	mac.Write(data)
	return hex.EncodeToString(mac.Sum(nil))
}

func pkiStale() error {
	return kube.E(409, "The resource, permissions or review changed. Refresh and review again.")
}

func (s *Server) pkiChange(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	ctx, ns := r.Context(), r.PathValue("ns")
	var in client.PKIChange
	if err := decodeLimit(w, r, &in, 64<<10); err != nil {
		return err
	}
	if !kube.Name(in.Name) || !slices.Contains([]string{"create", "edit", "delete", "renew", "rotate", "submit", "approve", "deny"}, in.Action) {
		return kube.E(400, "Select a valid certificate operation and resource name.")
	}
	created(w, in.Name)
	confirm := in.Confirm
	in.Confirm = nil
	if a, ok := w.(*activityWriter); ok {
		a.operation = in.Action
		a.action = "review"
		if confirm != nil {
			a.action = "apply"
		}
	}
	expires := int(time.Now().Add(certReviewLifetime).Unix())
	if confirm != nil {
		if confirm.Name != in.Name || confirm.Expires > expires || int64(confirm.Expires) <= time.Now().Unix() {
			return pkiStale()
		}
		expires = confirm.Expires
	}
	c := kube.NewClients(s.Cluster.Base, h)
	coreAPI, err := c.CoreV1()
	if err != nil {
		return err
	}
	namespace, err := coreAPI.Namespaces().Get(ctx, ns, meta.GetOptions{})
	if err != nil {
		return certError(err, "The namespace could not be verified.")
	}
	if namespace.Name != ns || namespace.UID == "" || namespace.DeletionTimestamp != nil || namespace.Status.Phase != core.NamespaceActive {
		return pkiStale()
	}
	actor := s.principal(r).actor
	plan := &pkiPlan{result: client.PKIResult{State: "review", Warnings: []string{}}, binding: []string{actor, s.Cluster.Base, ns, string(namespace.UID)}}
	if a, ok := w.(*activityWriter); ok {
		defer func() { a.certificateUID = plan.certificateUID }()
	}
	switch in.Action {
	case "approve", "deny", "submit":
		if s.Mode == "managed" && !s.allNamespaceAdmin(r) {
			return kube.E(403, "Signing requests require cluster-wide administration in managed mode.")
		}
		err = plan.requestChange(ctx, c, ns, in)
	default:
		if in.Action == "create" && in.Policy != nil && in.Policy.SecretName == "" {
			// Reproduce the unguessable destination during confirmation without storing the draft.
			in.Policy.SecretName = certSecretPrefix + pkiMAC(plan.binding, in, expires)[:32]
		}
		err = plan.certificateChange(ctx, c, ns, in, s.pkiSourceAccess(r))
	}
	if err != nil {
		return err
	}
	if plan.run == nil {
		if confirm != nil && plan.result.State != "active" {
			return pkiStale()
		}
		output(w, 200, plan.result)
		return nil
	}
	if err := plan.run([]string{meta.DryRunAll}); err != nil {
		return certError(err, "Kubernetes rejected the preview. Check permissions, admission policy and the selected configuration.")
	}
	token := pkiMAC(plan.binding, in, expires, plan.result)
	if confirm == nil {
		plan.result.Expires = &expires
		plan.result.Token = token
		output(w, 200, plan.result)
		return nil
	}
	if !hmac.Equal([]byte(token), []byte(confirm.Token)) || int64(expires) <= time.Now().Unix() {
		return pkiStale()
	}
	if err := plan.run(nil); err != nil {
		return certError(err, "The change could not be confirmed. Refresh live state before retrying.")
	}
	plan.result.State = "accepted"
	output(w, 200, plan.result)
	return nil
}

func (p *pkiPlan) bindIssuer(ctx context.Context, c *kube.Clients, ns string, ref cmmeta.IssuerReference, dns []string) error {
	if ref.Kind == "ClusterIssuer" {
		ns = ""
	}
	status, v, err := readCertIssuer(ctx, c, client.CertificateIssuer{Name: ref.Name, Namespace: ns, Kind: ref.Kind, Group: ref.Group})
	if err != nil {
		return err
	}
	if status.State != "ready" || v.GetDeletionTimestamp() != nil || v.GetUID() == "" || v.GetResourceVersion() == "" {
		return kube.E(409, "Select a ready issuer and review again.")
	}
	p.binding = append(p.binding, string(v.GetUID()), v.GetResourceVersion())
	if slices.ContainsFunc(dns, func(n string) bool { return strings.HasPrefix(n, "*.") }) {
		var issuer cm.IssuerSpec
		raw, _ := json.Marshal(v.Object["spec"])
		if json.Unmarshal(raw, &issuer) != nil {
			return pkiStale()
		}
		if issuer.ACME != nil {
			hasDNS := false
			for _, solver := range issuer.ACME.Solvers {
				if solver.DNS01 != nil {
					hasDNS = true
				}
			}
			if !hasDNS {
				return kube.E(422, "Wildcard ACME certificates require a DNS-01 solver.")
			}
			p.result.Warnings = append(p.result.Warnings, "Verify that the DNS-01 solver selector matches every wildcard.")
		}
	}
	return nil
}

func pkiMatches(obj meta.Object, ns string, in client.PKIChange) bool {
	return diagnosticIdentity(obj, ns, in.Name) && obj.GetDeletionTimestamp() == nil && string(obj.GetUID()) == in.UID && obj.GetResourceVersion() == in.ResourceVersion
}

func (p *pkiPlan) certificateChange(ctx context.Context, c *kube.Clients, ns string, in client.PKIChange, allowed func(string) bool) error {
	api, err := c.CertManagerV1()
	if err != nil {
		return err
	}
	certs := api.Certificates(ns)
	if in.Action == "create" {
		if in.Policy == nil || !kube.Name(in.Policy.SecretName) {
			return kube.E(400, "Provide a policy and a valid destination.")
		}
		spec, err := pkiSpec(*in.Policy, cm.CertificateSpec{})
		if err != nil {
			return err
		}
		if err = p.bindIssuer(ctx, c, ns, spec.IssuerRef, spec.DNSNames); err != nil {
			return err
		}
		k, err := c.CoreV1()
		if err != nil {
			return err
		}
		dyn, err := c.Dynamic()
		if err != nil {
			return err
		}
		dest := dyn.Resource(certGV.WithResource("certificates")).Namespace(ns)
		obj := &cm.Certificate{ObjectMeta: meta.ObjectMeta{Name: in.Name, Namespace: ns, Labels: map[string]string{certManagerLabel: "clusterdesk"}}, Spec: spec}
		p.result.Summary = "Create a Certificate and issue into a new TLS Secret."
		p.result.SecretName = spec.SecretName
		p.run = func(dry []string) error {
			if err := certDestinationFree(ctx, k, dest, ns, in.Name, spec.SecretName); err != nil {
				return err
			}
			got, err := certs.Create(ctx, obj, meta.CreateOptions{DryRun: dry, FieldValidation: meta.FieldValidationStrict})
			if err != nil {
				return err
			}
			if got.Name != in.Name || got.Namespace != ns || got.Spec.SecretName != spec.SecretName || got.Spec.IssuerRef != spec.IssuerRef || pkiOwner(got) != "Direct" {
				return pkiStale()
			}
			if len(dry) == 0 {
				p.certificateUID = string(got.UID)
			}
			after := pkiYAML(pkiPolicy(got.Spec))
			if p.result.After != "" && p.result.After != after {
				return pkiStale()
			}
			p.result.After = after
			return nil
		}
		return nil
	}
	v, err := certs.Get(ctx, in.Name, meta.GetOptions{})
	if err != nil {
		return certError(err, "Cannot read this Certificate.")
	}
	if !pkiMatches(v, ns, in) {
		return pkiStale()
	}
	p.certificateUID = string(v.UID)
	for _, fields := range []map[string]string{v.Labels, v.Annotations} {
		if _, protected := fields[deliveryProtected]; protected {
			return kube.E(403, "The Certificate is protected. Review its ownership before changing it.")
		}
	}
	if pkiSigning(v.Spec) && os.Getenv("CLUSTERDESK_PKI_CA") != "true" {
		return kube.E(403, "Managing a signing certificate requires the CA capability.")
	}
	p.result.SecretName = v.Spec.SecretName
	if in.Action == "renew" || in.Action == "rotate" {
		if cond := cmutil.GetCertificateCondition(v, cm.CertificateConditionIssuing); cond != nil && cond.Status == cmmeta.ConditionTrue {
			p.result.State = "active"
			p.result.Summary = "Issuance is already active. Follow the current request."
			return nil
		}
		if in.Action == "rotate" && (v.Spec.PrivateKey == nil || v.Spec.PrivateKey.RotationPolicy != cm.RotationPolicyAlways) {
			return kube.E(409, "Set key rotation to Always and verify the policy before rotating.")
		}
		p.result.Summary = "Request a new revision through cert-manager. Verify the new serial and public key after issuance."
		rotation := "controller default"
		if v.Spec.PrivateKey != nil && v.Spec.PrivateKey.RotationPolicy != "" {
			rotation = string(v.Spec.PrivateKey.RotationPolicy)
		}
		p.result.Warnings = append(p.result.Warnings, "Key rotation policy: "+rotation+". Issuer limits apply. Existing consumers may need to reload the Secret.")
		cmutil.SetCertificateCondition(v, v.Generation, cm.CertificateConditionIssuing, cmmeta.ConditionTrue, "ManuallyTriggered", "Certificate re-issuance manually triggered")
		p.run = func(dry []string) error {
			got, err := certs.UpdateStatus(ctx, v, meta.UpdateOptions{DryRun: dry})
			if err != nil {
				return err
			}
			cond := cmutil.GetCertificateCondition(got, cm.CertificateConditionIssuing)
			if got.UID != v.UID || cond == nil || cond.Status != cmmeta.ConditionTrue {
				return pkiStale()
			}
			return nil
		}
		return nil
	}
	owner, source, link, revision := pkiSource(ctx, c, v, allowed)
	p.result.Source = source
	p.result.Url = link
	p.result.Revision = revision
	p.result.Before = pkiYAML(pkiPolicy(v.Spec))
	if in.Action == "edit" {
		if in.Policy == nil || in.Policy.SecretName != "" && in.Policy.SecretName != v.Spec.SecretName {
			return kube.E(400, "Edit the existing policy. Moving the destination requires a replacement Certificate.")
		}
		in.Policy.SecretName = v.Spec.SecretName
		desired, err := pkiSpec(*in.Policy, v.Spec)
		if err != nil {
			return err
		}
		if pkiSigning(v.Spec) != pkiSigning(desired) {
			return kube.E(409, "Use a replacement Certificate and a fresh destination when changing between signing and leaf keys.")
		}
		if v.Spec.IssuerRef.Group == "" {
			v.Spec.IssuerRef.Group = certGroup
		}
		if v.Spec.IssuerRef.Kind == "" {
			v.Spec.IssuerRef.Kind = "Issuer"
		}
		patch := pkiSpecPatch(v.Spec, desired)
		if len(patch) == 0 {
			return kube.E(400, "Change at least one policy field.")
		}
		p.result.Before = pkiYAML(map[string]any{"spec": pkiExistingFields(v.Spec, patch)})
		p.result.After = pkiYAML(map[string]any{"spec": patch})
		p.result.Summary = "Update the selected policy fields. Changes may trigger reissuance."
		if owner != "Direct" {
			return p.handoff()
		}
		if err = p.bindIssuer(ctx, c, ns, desired.IssuerRef, desired.DNSNames); err != nil {
			return err
		}
		body, _ := json.Marshal(map[string]any{"metadata": map[string]string{"resourceVersion": in.ResourceVersion, "uid": in.UID}, "spec": patch})
		p.run = func(dry []string) error {
			got, err := certs.Patch(ctx, in.Name, types.MergePatchType, body, meta.PatchOptions{DryRun: dry, FieldValidation: meta.FieldValidationStrict})
			if err != nil {
				return err
			}
			if got.UID != v.UID || pkiOwner(got) != "Direct" || !reflect.DeepEqual(pkiPolicy(got.Spec), pkiPolicy(desired)) {
				return kube.E(409, "Admission changed the requested policy. Check defaults and review again.")
			}
			return nil
		}
		return nil
	}
	p.result.Summary = "Retire this Certificate. Automatic renewal will stop."
	p.result.After = "Remove the Certificate declaration after moving consumers and checking Secret retention."
	if owner != "Direct" {
		return p.handoff()
	}
	report := newPKIReport()
	pkiConsumers(ctx, c, v, &report)
	if len(report.Items) > 0 || len(report.Warnings) > 0 {
		return kube.E(409, "Move visible consumers and resolve incomplete reference checks before retirement.")
	}
	k, err := c.CoreV1()
	if err != nil {
		return err
	}
	var secret meta.PartialObjectMetadata
	if !kube.Name(v.Spec.SecretName) {
		return pkiStale()
	}
	raw, err := k.RESTClient().Get().Namespace(ns).Resource("secrets").Name(v.Spec.SecretName).
		SetHeader("Accept", "application/json;as=PartialObjectMetadata;g=meta.k8s.io;v=v1").DoRaw(ctx)
	if err == nil && (json.Unmarshal(raw, &secret) != nil || secret.Kind != "PartialObjectMetadata" || !diagnosticIdentity(&secret, ns, v.Spec.SecretName)) {
		return pkiStale()
	}
	if err != nil && !apierrors.IsNotFound(err) {
		return certError(err, "Verify Secret retention before retiring this certificate.")
	}
	if err == nil {
		if belongsTo(secret.OwnerReferences, v.UID) {
			return kube.E(409, "The Certificate owns the Secret. Move or back up the material before removing its owner reference.")
		}
		p.binding = append(p.binding, string(secret.UID), secret.ResourceVersion)
	}
	p.result.Warnings = append(p.result.Warnings, "Check cross-namespace Gateways, cluster issuers, custom controllers and external consumers. This action stops renewal and leaves an independently owned Secret in place. It does not revoke the leaf.")
	p.run = func(dry []string) error {
		return certs.Delete(ctx, in.Name, meta.DeleteOptions{DryRun: dry, Preconditions: &meta.Preconditions{UID: &v.UID, ResourceVersion: &v.ResourceVersion}})
	}
	return nil
}

func (p *pkiPlan) handoff() error {
	p.result.State = "git"
	p.result.Warnings = append(p.result.Warnings, "Review the owning source in your browser. Adapt this change to the parent or overlay, remove fields marked null, then verify reconciliation and the live generation.")
	return nil
}

func pkiExistingFields(spec cm.CertificateSpec, patch map[string]any) map[string]any {
	raw, _ := json.Marshal(spec)
	var all map[string]any
	json.Unmarshal(raw, &all)
	before := map[string]any{}
	for k := range patch {
		if k == "secretTemplate" {
			p := pkiPolicy(spec)
			before[k] = map[string]any{"labels": p.SecretLabels, "annotations": p.SecretAnnotations}
			continue
		}
		before[k] = all[k]
	}
	return before
}

func pkiSigning(spec cm.CertificateSpec) bool {
	return spec.IsCA || slices.Contains(spec.Usages, cm.UsageCertSign) || slices.Contains(spec.Usages, cm.UsageCRLSign)
}
