package app

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"os"
	"slices"
	"strconv"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	cm "github.com/cert-manager/cert-manager/pkg/apis/certmanager/v1"
	cmmeta "github.com/cert-manager/cert-manager/pkg/apis/meta/v1"
	"github.com/cert-manager/cert-manager/pkg/util/pki"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

type exportSnapshot struct {
	source   client.PKIExportSource
	material exportMaterial
	identity string
}

func exportLive(o meta.Object) bool {
	return o.GetUID() != "" && o.GetResourceVersion() != "" && o.GetDeletionTimestamp() == nil
}
func exportIssuer(ref cmmeta.IssuerReference) cmmeta.IssuerReference {
	ref.Kind = cmp.Or(ref.Kind, "Issuer")
	ref.Group = cmp.Or(ref.Group, certGroup)
	return ref
}

func exportPages[T any](ctx context.Context, list func(context.Context, meta.ListOptions) ([]T, string, error), visit func(*T) error) error {
	next := ""
	for range certMaxPages {
		items, cursor, err := list(ctx, meta.ListOptions{Limit: certPageSize, Continue: next})
		if err != nil {
			return certError(err, "Cannot check all certificate references and retained requests.")
		}
		if items == nil || len(items) > certPageSize {
			break
		}
		for i := range items {
			if err := visit(&items[i]); err != nil {
				return err
			}
		}
		if cursor == "" {
			return nil
		}
		if cursor == next {
			break
		}
		next = cursor
	}
	return kube.E(503, "Certificate reference coverage is incomplete.")
}

func exportRequestReady(req *cm.CertificateRequest) bool {
	var approved, ready bool
	for _, c := range req.Status.Conditions {
		if c.Status != "True" {
			continue
		}
		switch c.Type {
		case cm.CertificateRequestConditionApproved:
			approved = true
		case cm.CertificateRequestConditionReady:
			ready = true
		case cm.CertificateRequestConditionDenied, cm.CertificateRequestConditionInvalidRequest:
			return false
		}
	}
	return approved && ready
}

func resolveExport(ctx context.Context, clients *kube.Clients, ns, name, uid string, access exportAccess) (exportSnapshot, error) {
	var result exportSnapshot
	k, err := clients.CoreV1()
	if err != nil {
		return result, err
	}
	manager, err := clients.CertManagerV1()
	if err != nil {
		return result, err
	}
	namespace, err := k.Namespaces().Get(ctx, ns, meta.GetOptions{})
	if err != nil {
		return result, certError(err, "Cannot verify the namespace identity.")
	}
	cert, err := manager.Certificates(ns).Get(ctx, name, meta.GetOptions{})
	if err != nil {
		return result, certError(err, "Cannot read the selected Certificate.")
	}
	if !exportLive(namespace) || namespace.Name != ns || !exportLive(cert) || string(cert.UID) != uid || cert.Namespace != ns || cert.Name != name || !kube.Name(cert.Spec.SecretName) || cert.Status.Revision == nil || *cert.Status.Revision < 1 {
		return result, badExportSource()
	}
	revision := *cert.Status.Revision
	destination := cert.Spec.SecretName
	found := false
	err = exportPages(ctx, func(ctx context.Context, o meta.ListOptions) ([]cm.Certificate, string, error) {
		p, e := manager.Certificates(ns).List(ctx, o)
		if e != nil {
			return nil, "", e
		}
		return p.Items, p.Continue, nil
	}, func(other *cm.Certificate) error {
		if other.Namespace != ns || other.UID == "" || other.Spec.SecretName == "" || other.Status.NextPrivateKeySecretName != nil && *other.Status.NextPrivateKeySecretName == destination {
			return badExportSource()
		}
		if other.Spec.SecretName == destination {
			if found || other.UID != cert.UID || other.ResourceVersion != cert.ResourceVersion {
				return badExportSource()
			}
			found = true
		}
		return nil
	})
	if err != nil {
		return result, err
	}
	if !found {
		return result, badExportSource()
	}
	var issued *cm.CertificateRequest
	history := newExportHistory()
	err = exportPages(ctx, func(ctx context.Context, o meta.ListOptions) ([]cm.CertificateRequest, string, error) {
		p, e := manager.CertificateRequests(ns).List(ctx, o)
		if e != nil {
			return nil, "", e
		}
		return p.Items, p.Continue, nil
	}, func(req *cm.CertificateRequest) error {
		if req.Namespace != ns {
			return badExportSource()
		}
		if len(access.users) > 0 {
			history.observe(cert, req, revision)
		}
		if !meta.IsControlledBy(req, cert) || req.Annotations[cm.CertificateRequestRevisionAnnotationKey] != strconv.Itoa(revision) {
			return nil
		}
		owner := meta.GetControllerOf(req)
		if issued != nil || !exportLive(req) || owner.Name != name || owner.Kind != "Certificate" || owner.APIVersion != certAPIVersion || !exportRequestReady(req) || exportIssuer(req.Spec.IssuerRef) != exportIssuer(cert.Spec.IssuerRef) {
			return badExportSource()
		}
		issued = req.DeepCopy()
		return nil
	})
	if err != nil {
		return result, err
	}
	if issued == nil || len(issued.Spec.Request) > 128<<10 {
		return result, badExportSource()
	}
	if fields, err := pki.RequestMatchesSpec(issued, cert.Spec); err != nil || len(fields) != 0 {
		return result, badExportSource()
	}
	secret, err := k.Secrets(ns).Get(ctx, destination, meta.GetOptions{})
	if err != nil {
		return result, certError(err, "Cannot read the current TLS Secret.")
	}
	defer clear(secret.Data[core.TLSPrivateKeyKey])
	a := secret.Annotations
	ref := exportIssuer(cmmeta.IssuerReference{Name: a[cm.IssuerNameAnnotationKey], Kind: a[cm.IssuerKindAnnotationKey], Group: a[cm.IssuerGroupAnnotationKey]})
	_, temporary := secret.Labels[cm.IsNextPrivateKeySecretLabelKey]
	if !exportLive(secret) || secret.Namespace != ns || secret.Name != destination || secret.Type != core.SecretTypeTLS || temporary || a[cm.CertificateNameKey] != name || !kube.Name(ref.Name) || ref != exportIssuer(cert.Spec.IssuerRef) || !bytes.Equal(secret.Data[core.TLSCertKey], issued.Status.Certificate) || !bytes.Equal(secret.Data["ca.crt"], issued.Status.CA) {
		return result, badExportSource()
	}
	for _, owner := range secret.OwnerReferences {
		if owner.UID != cert.UID || owner.Name != name || owner.Kind != "Certificate" || owner.APIVersion != certAPIVersion {
			return result, badExportSource()
		}
	}
	material, err := matchExportMaterial(secret.Data[core.TLSCertKey], secret.Data[core.TLSPrivateKeyKey], secret.Data["ca.crt"], issued.Spec.Request)
	if err != nil {
		return result, err
	}
	leaf := material.chain[0]
	if cert.Status.NotBefore == nil || cert.Status.NotAfter == nil || !cert.Status.NotBefore.Time.Equal(leaf.NotBefore) || !cert.Status.NotAfter.Time.Equal(leaf.NotAfter) {
		return result, badExportSource()
	}
	result.material = material
	result.identity = fmt.Sprintf("namespaceUID=%s certificateUID=%s@%s revision=%d requestUID=%s@%s secretUID=%s@%s sha256=%s", namespace.UID, cert.UID, cert.ResourceVersion, revision, issued.UID, issued.ResourceVersion, secret.UID, secret.ResourceVersion, exportDigest(leaf.Raw))
	result.source = client.PKIExportSource{Secret: destination, Revision: revision, NotBefore: leaf.NotBefore.UTC().Format(time.RFC3339), NotAfter: leaf.NotAfter.UTC().Format(time.RFC3339), Chain: exportFingerprints(material.chain), Ca: exportFingerprints(material.ca), Public: access.public, Exporters: []client.PKIExportExporter{}, PrivateNotice: access.notice}
	if len(access.users) > 0 {
		identity, notice := history.check(revision, leaf)
		result.identity += identity
		result.source.PrivateNotice = notice
		if notice == "" {
			result.source.PrivateNotice = exportPrivateNotice(ctx, clients, cert, issued, material)
		}
		if result.source.PrivateNotice == "" {
			for _, user := range access.users {
				result.source.Exporters = append(result.source.Exporters, client.PKIExportExporter{Name: user.Exporter, Approved: user.Credential != nil})
			}
		}
	}
	return result, nil
}

func exportPrivateNotice(ctx context.Context, clients *kube.Clients, cert *cm.Certificate, req *cm.CertificateRequest, m exportMaterial) string {
	const unsafe = "Private export excludes signing authorities, temporary keys and issuer credentials."
	leaf := m.chain[0]
	if cert.Spec.IsCA || req.Spec.IsCA || exportSigningCertificate(leaf) || exportSigningUsage(cert.Spec.Usages) || exportSigningUsage(req.Spec.Usages) {
		return unsafe
	}
	leafKey, ok := exportSPKI(leaf.PublicKey)
	if !ok {
		return unsafe
	}
	for _, ca := range append(slices.Clone(m.chain[1:]), m.ca...) {
		if key, ok := exportSPKI(ca.PublicKey); !ok || key == leafKey {
			return unsafe
		}
	}
	ready := false
	for _, c := range cert.Status.Conditions {
		if c.Type == cm.CertificateConditionReady && c.Status == "True" && c.ObservedGeneration == cert.Generation && cert.Generation > 0 {
			ready = true
		}
	}
	if !ready || time.Now().Before(leaf.NotBefore) || !time.Now().Before(leaf.NotAfter) {
		return "Private export requires a valid leaf and a Ready condition for the current generation."
	}
	ref := exportIssuer(cert.Spec.IssuerRef)
	clusterNS := os.Getenv("CLUSTERDESK_PKI_CLUSTER_RESOURCE_NAMESPACE")
	if !kube.Label(clusterNS) || ref.Group != certGroup || !slices.Contains([]string{"Issuer", "ClusterIssuer"}, ref.Kind) {
		return "Private export needs a built-in issuer and a configured cluster resource namespace."
	}
	seen := false
	for _, res := range []certResource{issuers, clusterIssuers} {
		ns := cert.Namespace
		if !res.namespaced {
			ns = ""
		}
		api, err := res.open(ctx, clients, ns, "list")
		if err == nil {
			err = certList(ctx, api, res, ns, func(o *unstructured.Unstructured) error {
				spec, ok := o.Object["spec"].(map[string]any)
				if !ok || len(spec) == 0 {
					return badExportSource()
				}
				if res.kind == ref.Kind && o.GetName() == ref.Name && exportLive(o) {
					seen = true
				}
				if (res.namespaced || clusterNS == cert.Namespace) && exportReferences(spec, cert.Spec.SecretName) {
					return badExportSource()
				}
				return nil
			})
		}
		if err != nil {
			return "Cannot exclude an issuer credential reference. Check issuer configuration and list permissions."
		}
	}
	if !seen {
		return "The issuing resource is missing or being deleted."
	}
	return ""
}

// Walk the original spec, including provider extensions unknown to the SDK.
// An ambiguous exact value is deliberately treated as a possible Secret reference.
func exportReferences(v any, name string) bool {
	switch x := v.(type) {
	case string:
		return x == name
	case map[string]any:
		for _, value := range x {
			if exportReferences(value, name) {
				return true
			}
		}
	case []any:
		for _, value := range x {
			if exportReferences(value, name) {
				return true
			}
		}
	}
	return false
}
