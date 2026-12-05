package app

import (
	"bytes"
	"crypto"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/internal/kube"
	"github.com/youmark/pkcs8"
	pkcs12 "software.sslmate.com/src/go-pkcs12"
)

func exportDigest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func badExportSource() error {
	return kube.E(409, "The current issuance, Secret or key could not be matched. Check the issued revision and refresh.")
}

// Decode exactly one block at the start. pem.Decode otherwise skips malformed
// prefixes in search of a later, valid block.
func exportBlock(raw []byte) (*pem.Block, []byte, error) {
	raw = bytes.TrimSpace(raw)
	block, rest := pem.Decode(raw)
	if block == nil || len(block.Headers) != 0 || !bytes.HasPrefix(raw, []byte("-----BEGIN ")) || bytes.Count(raw[:len(raw)-len(rest)], []byte("-----BEGIN ")) != 1 {
		return nil, nil, badExportSource()
	}
	return block, bytes.TrimSpace(rest), nil
}

func exportCertificates(raw []byte) ([]*x509.Certificate, error) {
	if len(raw) == 0 || len(raw) > 256<<10 {
		return nil, badExportSource()
	}
	var result []*x509.Certificate
	for len(raw) > 0 {
		block, rest, err := exportBlock(raw)
		if err != nil || block.Type != "CERTIFICATE" || len(result) >= 12 {
			return nil, badExportSource()
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, badExportSource()
		}
		for _, prev := range result {
			if cert.Equal(prev) {
				return nil, badExportSource()
			}
		}
		result = append(result, cert)
		raw = rest
	}
	return result, nil
}

func exportPEM(certs []*x509.Certificate) []byte {
	var buf bytes.Buffer
	for _, c := range certs {
		_ = pem.Encode(&buf, &pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})
	}
	return buf.Bytes()
}
func exportFingerprints(certs []*x509.Certificate) []string {
	out := make([]string, 0, len(certs))
	for _, c := range certs {
		out = append(out, fmt.Sprintf("%s · SHA-256 %s", c.Subject.String(), exportDigest(c.Raw)))
	}
	return out
}

type exportMaterial struct {
	chain, ca []*x509.Certificate
	key       crypto.PrivateKey
}

// Issuers may reorder SANs or promote a requested DNS name to Common Name.
// Reject identities outside the signed request, even when the same key was reused.
func exportNamesMatch(csr *x509.CertificateRequest, leaf *x509.Certificate) bool {
	if !pkiVisibleSANs(csr.Extensions) || !pkiVisibleSANs(leaf.Extensions) {
		return false
	}
	equal := func(a, b []string) bool {
		x, y := slices.Clone(a), slices.Clone(b)
		slices.Sort(x)
		slices.Sort(y)
		return slices.Equal(x, y)
	}
	ips := func(values []net.IP) []string {
		out := make([]string, len(values))
		for i, v := range values {
			out[i] = v.String()
		}
		return out
	}
	uris := func(values []*url.URL) []string {
		out := make([]string, len(values))
		for i, v := range values {
			out[i] = v.String()
		}
		return out
	}
	cn := leaf.Subject.CommonName
	return (cn == csr.Subject.CommonName || csr.Subject.CommonName == "" && slices.Contains(csr.DNSNames, cn)) &&
		equal(csr.DNSNames, leaf.DNSNames) && equal(csr.EmailAddresses, leaf.EmailAddresses) &&
		equal(ips(csr.IPAddresses), ips(leaf.IPAddresses)) && equal(uris(csr.URIs), uris(leaf.URIs))
}

func matchExportMaterial(cert, key, ca, request []byte) (exportMaterial, error) {
	var m exportMaterial
	if len(key) > 32<<10 || len(request) > 128<<10 {
		return m, badExportSource()
	}
	chain, err := exportCertificates(cert)
	if err != nil {
		return m, err
	}
	for i := 1; i < len(chain); i++ {
		if !bytes.Equal(chain[i-1].RawIssuer, chain[i].RawSubject) || chain[i-1].CheckSignatureFrom(chain[i]) != nil {
			return m, badExportSource()
		}
	}
	if len(ca) > 0 {
		m.ca, err = exportCertificates(ca)
		if err != nil {
			return m, err
		}
		// cert-manager SelfSigned copies the leaf into ca.crt. A self-signed
		// end entity can be exported as a leaf but cannot be offered as a CA.
		if len(m.ca) == 1 && !chain[0].IsCA && m.ca[0].Equal(chain[0]) && bytes.Equal(chain[0].RawSubject, chain[0].RawIssuer) && chain[0].CheckSignature(chain[0].SignatureAlgorithm, chain[0].RawTBSCertificate, chain[0].Signature) == nil {
			m.ca = nil
		}
		for _, c := range m.ca {
			if !c.IsCA {
				return m, badExportSource()
			}
		}
	}
	csrBlock, tail, err := exportBlock(request)
	if err != nil || csrBlock.Type != "CERTIFICATE REQUEST" || len(tail) > 0 {
		return m, badExportSource()
	}
	csr, err := x509.ParseCertificateRequest(csrBlock.Bytes)
	if err != nil || csr.CheckSignature() != nil || !bytes.Equal(csr.RawSubjectPublicKeyInfo, chain[0].RawSubjectPublicKeyInfo) || !exportNamesMatch(csr, chain[0]) {
		return m, badExportSource()
	}
	block, tail, err := exportBlock(key)
	if err != nil || len(tail) > 0 || !(block.Type == "PRIVATE KEY" || block.Type == "RSA PRIVATE KEY" || block.Type == "EC PRIVATE KEY") {
		return m, badExportSource()
	}
	pair, err := tls.X509KeyPair(cert, key)
	if err != nil {
		return m, badExportSource()
	}
	m.chain, m.key = chain, pair.PrivateKey
	return m, nil
}

func exportPassword(password, confirmation string) bool {
	if password != confirmation || len(password) < 16 || len(password) > 128 || strings.TrimSpace(password) != password {
		return false
	}
	var lower, upper, digit, other bool
	unique := map[rune]bool{}
	for _, c := range password {
		if c < 32 || c > 126 {
			return false
		}
		unique[c] = true
		switch {
		case c >= 'a' && c <= 'z':
			lower = true
		case c >= 'A' && c <= 'Z':
			upper = true
		case c >= '0' && c <= '9':
			digit = true
		default:
			other = true
		}
	}
	return lower && upper && digit && other && len(unique) >= 8
}

type exportArtifact struct {
	data          []byte
	media, suffix string
}

func (m exportMaterial) encode(format, password string) (exportArtifact, error) {
	const pemType = "application/pem-certificate-chain"
	switch format {
	case "pem":
		return exportArtifact{exportPEM(m.chain[:1]), pemType, ".pem"}, nil
	case "der":
		return exportArtifact{m.chain[0].Raw, "application/pkix-cert", ".der"}, nil
	case "chain":
		return exportArtifact{exportPEM(m.chain), pemType, "-chain.pem"}, nil
	case "ca":
		if len(m.ca) > 0 {
			return exportArtifact{exportPEM(m.ca), pemType, "-ca.pem"}, nil
		}
	case "pkcs8", "pfx":
		if !exportPassword(password, password) {
			return exportArtifact{}, kube.E(400, "Use a strong file password.")
		}
		const rounds = 600000
		if format == "pkcs8" {
			der, err := pkcs8.MarshalPrivateKey(m.key, []byte(password), &pkcs8.Opts{Cipher: pkcs8.AES256CBC, KDFOpts: pkcs8.PBKDF2Opts{SaltSize: 16, IterationCount: rounds, HMACHash: crypto.SHA256}})
			if err == nil {
				return exportArtifact{pem.EncodeToMemory(&pem.Block{Type: "ENCRYPTED PRIVATE KEY", Bytes: der}), "application/x-pem-file", "-key.pem"}, nil
			}
		} else {
			data, err := pkcs12.Modern2023.WithIterations(rounds).Encode(m.key, m.chain[0], m.chain[1:], password)
			if err == nil {
				return exportArtifact{data, "application/x-pkcs12", ".pfx"}, nil
			}
		}
		return exportArtifact{}, kube.E(422, "Could not encrypt this key in the selected format.")
	}
	return exportArtifact{}, kube.E(422, "The selected export format is unavailable.")
}
