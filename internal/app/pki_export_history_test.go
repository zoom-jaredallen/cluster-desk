package app

import (
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"strconv"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
)

// A former CA and its reclassified leaf can have identical public keys even
// though their certificate fingerprints, usages and issuers differ.
func (f *exportFixture) priorRevision(t *testing.T, revision int, key *ecdsa.PrivateKey, signer bool) exportJSON {
	t.Helper()
	leaf := &x509.Certificate{SerialNumber: big.NewInt(int64(revision + 20)), Subject: pkix.Name{CommonName: "previous.test"}, NotBefore: time.Now().Add(-48 * time.Hour), NotAfter: time.Now().Add(-24 * time.Hour), BasicConstraintsValid: true, IsCA: signer, KeyUsage: x509.KeyUsageDigitalSignature}
	if signer {
		leaf.KeyUsage = x509.KeyUsageCertSign
	}
	cert := exportTestPEM("CERTIFICATE", exportMust(x509.CreateCertificate(rand.Reader, leaf, leaf, &key.PublicKey, key)))
	csr := exportTestPEM("CERTIFICATE REQUEST", exportMust(x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: leaf.Subject}, key)))
	n := strconv.Itoa(revision)
	return exportJSON{"apiVersion": certAPIVersion, "kind": "CertificateRequest",
		"metadata": exportJSON{"name": "prior-" + n, "uid": "prior-" + n + "-uid", "resourceVersion": "3", "namespace": "lab",
			"ownerReferences": []any{exportJSON{"apiVersion": certAPIVersion, "kind": "Certificate", "name": "leaf", "uid": "leaf-uid", "controller": true}},
			"annotations":     exportJSON{"cert-manager.io/certificate-revision": n}},
		"spec":   exportJSON{"request": csr, "isCA": signer},
		"status": exportJSON{"certificate": cert, "conditions": []any{exportJSON{"type": "Approved", "status": "True"}, exportJSON{"type": "Ready", "status": "True"}}}}
}

func TestPKIExportSigningHistory(t *testing.T) {
	for _, scenario := range []string{"same signing key", "another owner", "requested signing usage", "actual signing constraints", "older signing reuse", "rotated", "ordinary renewal", "pruned", "gap", "malformed", "duplicate", "replaced during review", "pruned during review"} {
		t.Run(scenario, func(t *testing.T) {
			f := exportSetup(t)
			f.enroll(t)
			f.mu.Lock()
			secret := f.objects["/api/v1/namespaces/lab/secrets/leaf-tls"]
			block, _ := pem.Decode(secret["data"].(exportJSON)["tls.key"].([]byte))
			current := exportMust(x509.ParsePKCS8PrivateKey(block.Bytes)).(*ecdsa.PrivateKey)
			cert := f.objects[certTestNS+"/certificates/leaf"]
			cert["spec"].(exportJSON)["privateKey"] = exportJSON{"rotationPolicy": "Never"}
			page := f.objects[certTestNS+"/certificaterequests"]
			requests := page["items"].([]exportJSON)
			revision := 2
			prior := f.priorRevision(t, 1, current, true)
			switch scenario {
			case "another owner":
				revision = 1
				prior["metadata"].(exportJSON)["ownerReferences"] = []any{}
			case "rotated", "replaced during review", "pruned during review":
				prior = f.priorRevision(t, 1, exportTestKey(), true)
			case "ordinary renewal":
				prior = f.priorRevision(t, 1, current, false)
			case "requested signing usage":
				prior = f.priorRevision(t, 1, current, false)
				prior["spec"].(exportJSON)["usages"] = []string{"cert sign"}
			case "actual signing constraints":
				prior["spec"].(exportJSON)["isCA"] = false
			case "older signing reuse":
				revision = 3
				requests = append(requests, f.priorRevision(t, 2, exportTestKey(), false))
			case "pruned":
				prior = nil
				cert["spec"].(exportJSON)["privateKey"] = exportJSON{"rotationPolicy": "Always"}
			case "gap":
				revision = 3
				prior = f.priorRevision(t, 2, exportTestKey(), false)
			case "malformed":
				prior["status"].(exportJSON)["certificate"] = []byte("unreadable")
			case "duplicate":
				prior = f.priorRevision(t, 1, exportTestKey(), false)
				requests = append(requests, prior)
			}
			if prior != nil {
				requests = append(requests, prior)
			}
			cert["status"].(exportJSON)["revision"] = revision
			requests[0]["metadata"].(exportJSON)["annotations"] = exportJSON{"cert-manager.io/certificate-revision": strconv.Itoa(revision)}
			page["items"] = requests
			f.mu.Unlock()
			var source client.PKIExportSource
			if err := json.Unmarshal(f.call(t, "inspect", client.PKIExportTarget{UID: "leaf-uid"}, 200).Body.Bytes(), &source); err != nil {
				t.Fatal(err)
			}
			public := f.review(t, "pem")
			f.call(t, "download", client.PKIExportDownload{Ticket: public.Ticket}, 200)
			if scenario == "rotated" || scenario == "ordinary renewal" || scenario == "pruned during review" || scenario == "replaced during review" {
				review := f.review(t, "pkcs8")
				status := 200
				if scenario == "replaced during review" {
					f.mu.Lock()
					prior["metadata"].(exportJSON)["uid"] = "replacement-uid"
					f.mu.Unlock()
					status = 409
				}
				if scenario == "pruned during review" {
					f.mu.Lock()
					page["items"] = requests[:1]
					f.mu.Unlock()
					status = 403
				}
				f.call(t, "download", f.private(review), status)
				return
			}
			if source.PrivateNotice == "" || len(source.Exporters) != 0 {
				t.Fatal("unsafe signing history left private export available")
			}
			f.call(t, "review", client.PKIExportIntent{UID: "leaf-uid", Format: "pfx", Exporter: "alice"}, 403)
		})
	}
}
