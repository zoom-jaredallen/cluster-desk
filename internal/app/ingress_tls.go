package app

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"slices"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

const certificateSecretOwner = "cert-manager.io/certificate-name"

var ingressCertificateResource = schema.GroupVersionResource{Group: "cert-manager.io", Version: "v1", Resource: "certificates"}

type ingressTLSBinding struct {
	Name        string
	Certificate ingressRevision
	Secret      ingressRevision
}

func (s *Server) ingressTLS(ctx context.Context, clients *kube.Clients, ns string, in client.IngressCreate) (ingressTLSBinding, error) {
	binding := ingressTLSBinding{Name: in.Secret}
	if in.Certificate != "" {
		if !s.Modules.Enabled("certificates") {
			return binding, kube.E(404, "Certificate management is disabled.")
		}
		name, identity, err := readIngressCertificate(ctx, clients, ns, in.Certificate, in.Host)
		if err != nil {
			return binding, err
		}
		binding.Name, binding.Certificate = name, identity
	}
	if binding.Name == "" {
		return binding, nil
	}
	api, err := clients.CoreV1()
	if err != nil {
		return binding, err
	}
	secret, err := api.Secrets(ns).Get(ctx, binding.Name, meta.GetOptions{})
	if err != nil {
		// Do not return provider error text from any request that handles Secret data.
		var problem *kube.Error
		if errors.As(kube.SDKError(err), &problem) {
			switch problem.Code {
			case 401, 403:
				return binding, kube.E(problem.Code, "The selected TLS Secret cannot be read with the current permissions.")
			case 404:
				return binding, kube.E(422, "The selected TLS Secret is unavailable.")
			}
		}
		if ctx.Err() != nil {
			return binding, ctx.Err()
		}
		return binding, kube.E(502, "Could not validate the selected TLS Secret.")
	}
	binding.Secret = ingressIdentity(secret)
	if secret.Name != binding.Name || secret.Namespace != ns || secret.DeletionTimestamp != nil || !binding.Secret.known() {
		return binding, kube.E(422, "The selected TLS Secret is unavailable.")
	}
	if !ingressSecretMatchesCertificate(secret, in.Certificate, binding.Certificate.UID) {
		return binding, kube.E(422, "Select the matching Certificate for a cert-manager TLS Secret.")
	}
	if !validIngressTLSSecret(secret, in.Host, time.Now()) {
		return binding, kube.E(422, "The TLS Secret must contain a valid server certificate for this hostname and its matching private key.")
	}
	return binding, nil
}

func readIngressCertificate(ctx context.Context, clients *kube.Clients, ns, name, host string) (string, ingressRevision, error) {
	var identity ingressRevision
	api, err := clients.Dynamic()
	if err != nil {
		return "", identity, err
	}
	cert, err := api.Resource(ingressCertificateResource).Namespace(ns).Get(ctx, name, meta.GetOptions{})
	if err != nil {
		var problem *kube.Error
		err = kube.SDKError(err)
		if errors.As(err, &problem) && problem.Code == 404 {
			if check := clients.CheckList(ctx, ingressCertificateResource, "Certificate"); check != nil {
				return "", identity, kube.E(404, "The cert-manager Certificate API is unavailable.")
			}
			return "", identity, kube.E(404, "The selected Certificate was not found in this namespace.")
		}
		return "", identity, err
	}
	identity = ingressIdentity(cert)
	if !identity.known() || cert.GetName() != name || cert.GetNamespace() != ns || cert.GetDeletionTimestamp() != nil {
		return "", identity, kube.E(409, "The selected Certificate changed. Refresh its details.")
	}
	if !ingressCertificateReady(cert) {
		return "", identity, kube.E(422, "The selected Certificate is not ready. Check its issuance and issuer status.")
	}
	names, _, err := unstructured.NestedStringSlice(cert.Object, "spec", "dnsNames")
	if err != nil || !slices.ContainsFunc(names, func(pattern string) bool { return ingressHostMatches(pattern, host) }) {
		return "", identity, kube.E(422, "The selected Certificate does not cover this DNS hostname.")
	}
	secret, _, err := unstructured.NestedString(cert.Object, "spec", "secretName")
	if err != nil || !kube.Name(secret) {
		return "", identity, kube.E(422, "The selected Certificate does not identify a valid TLS Secret.")
	}
	return secret, identity, nil
}

func ingressCertificateReady(cert *unstructured.Unstructured) bool {
	rows, _, err := unstructured.NestedSlice(cert.Object, "status", "conditions")
	if err != nil || cert.GetGeneration() < 1 {
		return false
	}
	for _, row := range rows {
		condition, ok := row.(map[string]any)
		if !ok || condition["type"] != "Ready" {
			continue
		}
		generation, _, _ := unstructured.NestedInt64(condition, "observedGeneration")
		return condition["status"] == "True" && generation == cert.GetGeneration()
	}
	return false
}

func ingressSecretMatchesCertificate(secret *core.Secret, name, uid string) bool {
	associated := secret.Annotations[certificateSecretOwner]
	if associated != "" && associated != name {
		return false
	}
	matched := name == "" || associated == name
	for _, ref := range secret.OwnerReferences {
		if ref.Kind == "Certificate" && ref.APIVersion == "cert-manager.io/v1" {
			matched = true
			if name == "" || uid == "" || name != ref.Name || uid != string(ref.UID) {
				return false
			}
		}
	}
	return matched
}

func validIngressTLSSecret(secret *core.Secret, host string, now time.Time) bool {
	const maximumPEM = 128 << 10
	certPEM, keyPEM := secret.Data[core.TLSCertKey], secret.Data[core.TLSPrivateKeyKey]
	if secret.Type != core.SecretTypeTLS || len(certPEM) > maximumPEM || len(keyPEM) > maximumPEM {
		return false
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil || len(pair.Certificate) == 0 {
		return false
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil || leaf.IsCA || len(leaf.UnhandledCriticalExtensions) > 0 ||
		now.Before(leaf.NotBefore) || !now.Before(leaf.NotAfter) || leaf.VerifyHostname(host) != nil {
		return false
	}
	if len(leaf.ExtKeyUsage)+len(leaf.UnknownExtKeyUsage) > 0 &&
		!slices.Contains(leaf.ExtKeyUsage, x509.ExtKeyUsageServerAuth) &&
		!slices.Contains(leaf.ExtKeyUsage, x509.ExtKeyUsageAny) {
		return false
	}
	previous := leaf
	for _, der := range pair.Certificate[1:] {
		issuer, err := x509.ParseCertificate(der)
		if err != nil || now.Before(issuer.NotBefore) || !now.Before(issuer.NotAfter) || previous.CheckSignatureFrom(issuer) != nil {
			return false
		}
		previous = issuer
	}
	return true
}
