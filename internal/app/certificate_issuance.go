package app

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"reflect"
	"regexp"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/dynamic"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
)

const (
	certReviewLifetime = 5 * time.Minute
	certSecretPrefix   = "clusterdesk-tls-"
)

var (
	certSecretName      = regexp.MustCompile("^" + certSecretPrefix + "[a-f0-9]{32}$")
	certSecretCollision = kube.E(409, "Another Certificate already targets the reviewed TLS Secret. Review again for a new destination.")
)

var certReviewKey = func() [32]byte {
	var key [32]byte
	rand.Read(key[:])
	return key
}()

type certBinding struct {
	Actor, Cluster, NamespaceUID, IssuerUID, IssuerVersion, SecretName string
	Namespace                                                          string
	Expires                                                            int
	Intent                                                             client.CertificateIssue
}

func (b certBinding) token() string {
	data, _ := json.Marshal(b)
	mac := hmac.New(sha256.New, certReviewKey[:])
	mac.Write(data)
	return hex.EncodeToString(mac.Sum(nil))
}

func validateCertIssue(in *client.CertificateIssue) error {
	if !kube.Name(in.Name) || !kube.Name(in.IssuerName) || in.IssuerKind != issuers.kind && in.IssuerKind != clusterIssuers.kind {
		return kube.E(400, "Supply a valid Certificate name and select an Issuer or ClusterIssuer.")
	}
	if len(in.DnsNames) < 1 || len(in.DnsNames) > 32 {
		return kube.E(400, "Supply 1–32 DNS names.")
	}
	seen := map[string]bool{}
	for i, name := range in.DnsNames {
		name = strings.ToLower(strings.TrimSpace(name))
		lastDot := strings.LastIndexByte(name, '.')
		if lastDot < 0 || !strings.ContainsAny(name[lastDot+1:], "abcdefghijklmnopqrstuvwxyz") || !kube.Name(name) || net.ParseIP(name) != nil || seen[name] {
			return kube.E(400, "Use unique, fully qualified DNS hostnames without IP addresses or wildcards.")
		}
		seen[name] = true
		in.DnsNames[i] = name
	}
	return nil
}

func certDraft(ns, secretName string, in client.CertificateIssue) *unstructured.Unstructured {
	dns := make([]any, len(in.DnsNames))
	for i, name := range in.DnsNames {
		dns[i] = name
	}
	return &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": certAPIVersion, "kind": certificates.kind,
		"metadata": map[string]any{
			"name": in.Name, "namespace": ns,
			"labels": map[string]any{certManagerLabel: "clusterdesk"},
		},
		"spec": map[string]any{
			"dnsNames": dns, "secretName": secretName,
			"issuerRef":  map[string]any{"name": in.IssuerName, "kind": in.IssuerKind, "group": certGroup},
			"usages":     []any{"digital signature", "key encipherment", "server auth"},
			"privateKey": map[string]any{"rotationPolicy": "Always"},
		},
	}}
}

func certAdmitted(want, got *unstructured.Unstructured) bool {
	return got.GetAPIVersion() == want.GetAPIVersion() && got.GetKind() == want.GetKind() &&
		got.GetName() == want.GetName() && got.GetGenerateName() == "" &&
		got.GetNamespace() == want.GetNamespace() && got.GetDeletionTimestamp() == nil &&
		len(got.GetOwnerReferences()) == 0 && len(got.GetFinalizers()) == 0 &&
		len(got.GetAnnotations()) == 0 && reflect.DeepEqual(got.GetLabels(), want.GetLabels()) &&
		reflect.DeepEqual(want.Object["spec"], got.Object["spec"])
}

func (s *Server) issueCertificate(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	var in client.CertificateIssue
	if err := decodeLimit(w, r, &in, 16<<10); err != nil {
		return err
	}
	if recorder, ok := w.(*activityWriter); ok {
		recorder.action = "review"
		if in.Confirm != nil {
			recorder.action = "apply"
		}
	}
	if err := validateCertIssue(&in); err != nil {
		return err
	}
	created(w, in.Name)
	ctx, ns := r.Context(), r.PathValue("ns")
	confirm := in.Confirm
	in.Confirm = nil
	now := time.Now()
	binding := certBinding{Actor: s.principal(r).actor, Cluster: s.Cluster.Base, Namespace: ns, Intent: in, Expires: int(now.Add(certReviewLifetime).Unix())}
	if confirm == nil {
		var id [16]byte
		rand.Read(id[:])
		binding.SecretName = certSecretPrefix + hex.EncodeToString(id[:])
	} else {
		if confirm.Name != in.Name || !certSecretName.MatchString(confirm.SecretName) ||
			confirm.Expires <= int(now.Unix()) || confirm.Expires > binding.Expires {
			return kube.E(409, "Review issuance again and enter the exact Certificate name.")
		}
		binding.Expires, binding.SecretName = confirm.Expires, confirm.SecretName
	}

	c := kube.NewClients(s.Cluster.Base, h)
	api, err := certificates.open(ctx, c, ns, "get", "list", "create")
	if err != nil {
		return certError(err, "The cert-manager Certificate API is unavailable for issuance.")
	}
	k, err := c.CoreV1()
	if err != nil {
		return certError(err, "Kubernetes namespace access is unavailable.")
	}
	ref := client.CertificateIssuer{Name: in.IssuerName, Kind: in.IssuerKind, Group: certGroup}
	if ref.Kind == issuers.kind {
		ref.Namespace = ns
	}
	if err := binding.resolve(ctx, c, k, ref); err != nil {
		return err
	}
	token := binding.token()
	if confirm != nil && !hmac.Equal([]byte(confirm.Token), []byte(token)) {
		return kube.E(409, "The request, namespace, or issuer changed. Review issuance again.")
	}
	if err := certDestinationFree(ctx, k, api, ns, in.Name, binding.SecretName); err != nil {
		return err
	}

	draft := certDraft(ns, binding.SecretName, in)
	got, err := api.Create(ctx, draft, meta.CreateOptions{DryRun: []string{meta.DryRunAll}, FieldValidation: meta.FieldValidationStrict})
	if err != nil {
		return certError(err, "Kubernetes did not admit the dry-run Certificate. Check access, policy, and cert-manager webhook health.")
	}
	if !certAdmitted(draft, got) {
		return kube.E(409, "Admission changed the requested Certificate. Check cluster admission policy and review again.")
	}
	if confirm == nil {
		report := certSummary(draft, now)
		output(w, http.StatusOK, client.CertificateIssueResult{State: "review", Certificate: report, Token: token, Expires: &binding.Expires})
		return nil
	}

	// Dry run does not reserve a name. Check dependencies and destinations
	// once more before the only persistent operation, a new object create.
	if err := binding.resolve(ctx, c, k, ref); err != nil {
		return err
	}
	if time.Now().Unix() >= int64(confirm.Expires) || !hmac.Equal([]byte(confirm.Token), []byte(binding.token())) {
		return kube.E(409, "The review expired or the issuer changed. Review issuance again.")
	}
	if err := certDestinationFree(ctx, k, api, ns, in.Name, binding.SecretName); err != nil {
		return err
	}
	got, err = api.Create(ctx, draft, meta.CreateOptions{FieldValidation: meta.FieldValidationStrict})
	if err != nil {
		return certError(err, "Certificate creation was not confirmed. Check the directory for this name before trying again.")
	}
	if !certAdmitted(draft, got) || got.GetUID() == "" || got.GetResourceVersion() == "" {
		return kube.E(409, "Certificate creation returned an unexpected result. Inspect the live Certificate before trying again.")
	}
	report := certSummary(got, time.Now())
	if report.Status == "unknown" {
		report.Status = "pending"
	}
	output(w, http.StatusAccepted, client.CertificateIssueResult{State: "accepted", Certificate: report})
	return nil
}

func (b *certBinding) resolve(ctx context.Context, c *kube.Clients, k coreclient.CoreV1Interface, ref client.CertificateIssuer) error {
	ns, err := k.Namespaces().Get(ctx, b.Namespace, meta.GetOptions{})
	if err != nil {
		return certError(err, "The namespace could not be verified for issuance.")
	}
	if ns.Name != b.Namespace || ns.UID == "" || ns.DeletionTimestamp != nil || ns.Status.Phase != core.NamespaceActive {
		return kube.E(409, "Select an active namespace with a known identity.")
	}
	status, issuer, err := readCertIssuer(ctx, c, ref)
	if err != nil {
		return err
	}
	if status.State != "ready" || issuer.GetUID() == "" || issuer.GetResourceVersion() == "" {
		return kube.E(409, "Select a currently ready issuer with a known identity.")
	}
	b.NamespaceUID, b.IssuerUID, b.IssuerVersion = string(ns.UID), string(issuer.GetUID()), issuer.GetResourceVersion()
	return nil
}

func certDestinationFree(ctx context.Context, k coreclient.CoreV1Interface, api dynamic.ResourceInterface, ns, name, secretName string) error {
	_, err := certGet(ctx, api, certificates, ns, name)
	if err == nil {
		return kube.E(409, "A Certificate with this name already exists. Choose a different name.")
	}
	if !resourceMissing(err) {
		return certError(err, "The Certificate name could not be checked for conflicts.")
	}
	err = certList(ctx, api, certificates, ns, func(v *unstructured.Unstructured) error {
		destination, found, err := unstructured.NestedString(v.Object, "spec", "secretName")
		if err != nil || !found || destination == "" {
			return kube.E(502, "An existing Certificate has an unknown TLS Secret destination.")
		}
		if destination == secretName {
			return certSecretCollision
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, certSecretCollision) {
			return certSecretCollision
		}
		return certError(err, "Certificate destinations could not be checked for conflicts.")
	}
	// Request only Kubernetes' metadata representation. An occupied destination
	// always fails closed, regardless of its type or owner.
	body, err := k.RESTClient().Get().Namespace(ns).Resource("secrets").Name(secretName).
		SetHeader("Accept", "application/json;as=PartialObjectMetadata;g=meta.k8s.io;v=v1").Stream(ctx)
	if err == nil {
		_ = body.Close()
		return kube.E(409, "The reviewed TLS Secret name already exists. Review again for a new destination.")
	}
	if !resourceMissing(kube.SDKError(err)) {
		return certError(err, "The TLS Secret name could not be checked without reading its contents.")
	}
	return nil
}
