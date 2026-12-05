package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"fmt"
	cmpki "github.com/cert-manager/cert-manager/pkg/util/pki"
	"os"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	cmutil "github.com/cert-manager/cert-manager/pkg/api/util"
	cm "github.com/cert-manager/cert-manager/pkg/apis/certmanager/v1"
	cmmeta "github.com/cert-manager/cert-manager/pkg/apis/meta/v1"
	auth "k8s.io/api/authorization/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// crypto/x509 silently omits some GeneralName forms. Only authorize identities
// that the operator can see in the request and compare during export.
func pkiVisibleSANs(extensions []pkix.Extension) bool {
	for _, ext := range extensions {
		if !ext.Id.Equal(asn1.ObjectIdentifier{2, 5, 29, 17}) {
			continue
		}
		if _, err := cmpki.UnmarshalSANs(ext.Value); err != nil {
			return false
		}
		var values []asn1.RawValue
		rest, err := asn1.Unmarshal(ext.Value, &values)
		if err != nil || len(rest) != 0 {
			return false
		}
		for _, v := range values {
			if v.Class != asn1.ClassContextSpecific || v.IsCompound || !slices.Contains([]int{1, 2, 6, 7}, v.Tag) {
				return false
			}
		}
	}
	return true
}

func pkiCSR(spec *cm.CertificateRequestSpec) (string, error) {
	bad := kube.E(422, "Provide a single signed PEM certificate request.")
	raw := bytes.TrimSpace(spec.Request)
	block, rest := pem.Decode(raw)
	if block == nil || block.Type != "CERTIFICATE REQUEST" || len(bytes.TrimSpace(rest)) != 0 || bytes.Count(raw, []byte("-----BEGIN ")) != 1 || !bytes.HasPrefix(raw, []byte("-----BEGIN CERTIFICATE REQUEST-----")) {
		return "", bad
	}
	csr, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil || csr.CheckSignature() != nil {
		return "", bad
	}
	if !pkiVisibleSANs(csr.Extensions) {
		return "", kube.E(422, "This request contains identities the review cannot display. Use a compatible approver.")
	}
	for _, uri := range csr.URIs {
		if uri.User != nil || uri.RawQuery != "" || uri.Fragment != "" || uri.Opaque != "" {
			return "", bad
		}
	}
	duration := "issuer default"
	if spec.Duration != nil {
		duration = spec.Duration.Duration.String()
	}
	return fmt.Sprintf("Signature verified · %s · Subject %s · DNS %v · IP %v · Email %v · URI %v · Usages %v · CA %t · Lifetime %s · SHA-256 %X", csr.PublicKeyAlgorithm, csr.Subject, csr.DNSNames, csr.IPAddresses, csr.EmailAddresses, csr.URIs, spec.Usages, spec.IsCA, duration, sha256.Sum256(csr.Raw)), nil
}

func pkiSignerAccess(ctx context.Context, c *kube.Clients, ns string, ref cmmeta.IssuerReference) error {
	if ref.Group != "" && ref.Group != certGroup {
		return kube.E(403, "Use the configured external approver for this signer.")
	}
	var signer string
	switch ref.Kind {
	case "Issuer", "":
		signer = "issuers." + certGroup + "/" + ns + "." + ref.Name
	case "ClusterIssuer":
		signer = "clusterissuers." + certGroup + "/" + ref.Name
	default:
		return kube.E(403, "The signer scope cannot be verified.")
	}
	api, err := c.AuthorizationV1()
	if err != nil {
		return err
	}
	review, err := api.SelfSubjectAccessReviews().Create(ctx, &auth.SelfSubjectAccessReview{Spec: auth.SelfSubjectAccessReviewSpec{ResourceAttributes: &auth.ResourceAttributes{Verb: "approve", Group: certGroup, Resource: "signers", Name: signer}}}, meta.CreateOptions{})
	if err != nil || !review.Status.Allowed || review.Status.Denied {
		return kube.E(403, "Approval permission for the exact signer is required.")
	}
	return nil
}

func (p *pkiPlan) requestChange(ctx context.Context, c *kube.Clients, ns string, in client.PKIChange) error {
	api, err := c.CertManagerV1()
	if err != nil {
		return err
	}
	requests := api.CertificateRequests(ns)
	if in.Action == "submit" {
		if in.Policy == nil {
			return kube.E(400, "Choose a signer.")
		}
		spec, err := pkiSpec(*in.Policy, cm.CertificateSpec{})
		if err != nil {
			return err
		}
		req := &cm.CertificateRequest{ObjectMeta: meta.ObjectMeta{Name: in.Name, Namespace: ns}, Spec: cm.CertificateRequestSpec{IssuerRef: spec.IssuerRef, Request: []byte(in.Csr), Duration: spec.Duration, Usages: spec.Usages, IsCA: spec.IsCA}}
		summary, err := pkiCSR(&req.Spec)
		if err != nil {
			return err
		}
		if err = p.bindIssuer(ctx, c, ns, spec.IssuerRef, nil); err != nil {
			return err
		}
		p.result.Summary = "Submit an immutable CertificateRequest to " + spec.IssuerRef.Kind + " " + spec.IssuerRef.Name
		p.result.After = summary
		p.run = func(dry []string) error {
			got, err := requests.Create(ctx, req, meta.CreateOptions{DryRun: dry, FieldValidation: meta.FieldValidationStrict})
			if err != nil {
				return err
			}
			if got.Namespace != ns || got.Name != in.Name || got.Spec.IssuerRef != spec.IssuerRef || got.Spec.IsCA != spec.IsCA || !bytes.Equal(got.Spec.Request, req.Spec.Request) {
				return pkiStale()
			}
			return nil
		}
		return nil
	}
	if !pkiCanApprove() {
		return kube.E(403, "Request decisions require the separate signer approval capability.")
	}
	if strings.TrimSpace(in.Reason) == "" || len(in.Reason) > 256 {
		return kube.E(400, "Supply a public decision reason of up to 256 bytes.")
	}
	req, err := requests.Get(ctx, in.Name, meta.GetOptions{})
	if err != nil {
		return certError(err, "Cannot read the signing request.")
	}
	if !pkiMatches(req, ns, in) {
		return pkiStale()
	}
	row := pkiRequestRow(req, true)
	if row.CanDecide == nil || !*row.CanDecide || cmutil.GetCertificateRequestCondition(req, cm.CertificateRequestConditionApproved) != nil {
		return kube.E(409, "This request already has a decision or a final result.")
	}
	if err = pkiSignerAccess(ctx, c, ns, req.Spec.IssuerRef); err != nil {
		return err
	}
	summary, err := pkiCSR(&req.Spec)
	decision := cm.CertificateRequestConditionDenied
	if in.Action == "approve" {
		if err != nil {
			return err
		}
		if (req.Spec.IsCA || slices.Contains(req.Spec.Usages, cm.UsageCertSign) || slices.Contains(req.Spec.Usages, cm.UsageCRLSign)) && os.Getenv("CLUSTERDESK_PKI_CA") != "true" {
			return kube.E(403, "CA approval requires the separate CA capability.")
		}
		ref := req.Spec.IssuerRef
		if ref.Group == "" {
			ref.Group = certGroup
		}
		if ref.Kind == "" {
			ref.Kind = "Issuer"
		}
		if err = p.bindIssuer(ctx, c, ns, ref, nil); err != nil {
			return err
		}
		decision = cm.CertificateRequestConditionApproved
	} else if err != nil {
		summary = "Invalid CSR signature or encoding"
	}
	p.result.Before = "Requester " + req.Spec.Username + " · Signer " + row.IssuerKind + " " + row.Issuer + " · " + summary
	p.result.After = string(decision) + " · " + in.Reason
	p.result.Summary = "This decision is final for the current request."
	cmutil.SetCertificateRequestCondition(req, decision, cmmeta.ConditionTrue, "ClusterDesk", in.Reason)
	p.run = func(dry []string) error {
		got, err := requests.UpdateStatus(ctx, req, meta.UpdateOptions{DryRun: dry})
		if err != nil {
			return err
		}
		cond := cmutil.GetCertificateRequestCondition(got, decision)
		if got.UID != req.UID || cond == nil || cond.Status != cmmeta.ConditionTrue {
			return pkiStale()
		}
		return nil
	}
	return nil
}
