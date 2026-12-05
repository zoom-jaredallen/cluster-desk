package app

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"slices"
	"strconv"

	cm "github.com/cert-manager/cert-manager/pkg/apis/certmanager/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Rotation policy describes future issuance. Even the temporary-key annotation
// is present when cert-manager copies the previous key under Never. Keep only
// bounded public evidence while walking the existing paged request inventory.
type exportHistory struct {
	revisions  map[int][2]string
	signing    map[[32]byte]bool
	incomplete bool
}

func newExportHistory() *exportHistory {
	return &exportHistory{revisions: make(map[int][2]string), signing: make(map[[32]byte]bool)}
}

func exportSigningUsage(usages []cm.KeyUsage) bool {
	return slices.Contains(usages, cm.UsageCertSign) || slices.Contains(usages, cm.UsageCRLSign)
}
func exportSigningCertificate(cert *x509.Certificate) bool {
	return cert.IsCA || cert.KeyUsage&(x509.KeyUsageCertSign|x509.KeyUsageCRLSign) != 0
}

// Canonicalize the parsed public key so a different certificate or equivalent
// SubjectPublicKeyInfo encoding cannot disguise a reused key.
func exportSPKI(key any) ([32]byte, bool) {
	der, err := x509.MarshalPKIXPublicKey(key)
	return sha256.Sum256(der), err == nil
}

func (h *exportHistory) collect(raw []byte, signingRequest bool) ([]*x509.Certificate, bool) {
	chain, err := exportCertificates(raw)
	if err != nil {
		return nil, false
	}
	for i, cert := range chain {
		if !exportSigningCertificate(cert) && !(i == 0 && signingRequest) {
			continue
		}
		hash, ok := exportSPKI(cert.PublicKey)
		if !ok {
			return nil, false
		}
		h.signing[hash] = true
	}
	return chain, true
}

func exportRequestKey(raw []byte) ([32]byte, bool) {
	var zero [32]byte
	if len(raw) > 128<<10 {
		return zero, false
	}
	block, rest, err := exportBlock(raw)
	if err != nil || len(rest) != 0 || block.Type != "CERTIFICATE REQUEST" {
		return zero, false
	}
	csr, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil || csr.CheckSignature() != nil {
		return zero, false
	}
	return exportSPKI(csr.PublicKey)
}

func (h *exportHistory) observe(cert *cm.Certificate, req *cm.CertificateRequest, current int) {
	owned := meta.IsControlledBy(req, cert)
	if owned {
		raw := req.Annotations[cm.CertificateRequestRevisionAnnotationKey]
		revision, err := strconv.Atoi(raw)
		owner := meta.GetControllerOf(req)
		if err != nil || raw != strconv.Itoa(revision) || revision < 1 || revision > current || owner.Name != cert.Name || owner.Kind != "Certificate" || owner.APIVersion != certAPIVersion || !exportLive(req) || !exportRequestReady(req) {
			h.incomplete = true
			return
		}
		// The current request and chain are checked separately.
		if revision == current {
			return
		}
		if _, duplicate := h.revisions[revision]; duplicate {
			h.incomplete = true
			return
		}
		h.revisions[revision] = [2]string{string(req.UID), req.ResourceVersion}
	}

	// Other retained requests in this namespace can reveal signing use. Only the
	// selected Certificate's own verified revisions count towards continuity.
	signingRequest := req.Spec.IsCA || exportSigningUsage(req.Spec.Usages)
	issued, valid := h.collect(req.Status.Certificate, signingRequest)
	if len(req.Status.CA) > 0 {
		if _, ok := h.collect(req.Status.CA, false); !ok {
			valid = false
		}
	}
	if !owned && !signingRequest {
		return
	}
	requested, ok := exportRequestKey(req.Spec.Request)
	if signingRequest && ok {
		h.signing[requested] = true
	}
	if !owned {
		return
	}
	if !valid || !ok {
		h.incomplete = true
		return
	}
	if actual, ok := exportSPKI(issued[0].PublicKey); !ok || actual != requested {
		h.incomplete = true
	}
}

func (h *exportHistory) check(current int, leaf *x509.Certificate) (identity, notice string) {
	key, ok := exportSPKI(leaf.PublicKey)
	if !ok || h.signing[key] {
		return "", "A retained request identifies this key as a signing key. Issue a separate leaf with a fresh key and destination."
	}
	// Distinct positive revision numbers strictly below current imply continuity
	// exactly when the count matches. Never allocate based on an untrusted revision.
	if h.incomplete || len(h.revisions) != current-1 {
		return "", "Private export needs a verifiable issued request for every earlier revision. If history was pruned, issue a new leaf with a fresh key and destination."
	}
	if current == 1 {
		return "", ""
	}
	raw, _ := json.Marshal(h.revisions)
	return " history=" + exportDigest(raw), ""
}
