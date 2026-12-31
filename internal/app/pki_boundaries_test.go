package app

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
	cm "github.com/cert-manager/cert-manager/pkg/apis/certmanager/v1"
	cmmeta "github.com/cert-manager/cert-manager/pkg/apis/meta/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
)

func TestTypedCertificateSummaryParity(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, raw := range []string{
		`{"metadata":{"name":"leaf","namespace":"lab","generation":2,"uid":"test","labels":{"app.kubernetes.io/managed-by":"clusterdesk"}},"spec":{"issuerRef":{"name":"ca"},"dnsNames":["example.test"],"secretName":"leaf-tls"},"status":{"revision":2,"notAfter":"2026-02-01T00:00:00Z","renewalTime":"2026-01-02T00:00:00Z","conditions":[{"type":"Ready","status":"True","observedGeneration":2,"reason":"Ready","lastTransitionTime":"2025-12-01T00:00:00Z"}]}}`,
		`{"metadata":{"name":"leaf","namespace":"lab","generation":3,"ownerReferences":[{"kind":"Ingress"}]},"spec":{"issuerRef":{"kind":"ClusterIssuer","name":"external"}},"status":{"failedIssuanceAttempts":3,"conditions":[{"type":"Ready","status":"True","observedGeneration":1},{"type":"Issuing","status":"False","observedGeneration":3,"reason":"sensitive"},{"type":"Other","status":"True"}]}}`,
	} {
		var v cm.Certificate
		if err := json.Unmarshal([]byte(raw), &v); err != nil {
			t.Fatal(err)
		}
		m, err := runtime.DefaultUnstructuredConverter.ToUnstructured(&v)
		if err != nil {
			t.Fatal(err)
		}
		want := certSummary(&unstructured.Unstructured{Object: m}, now)
		got, err := pkiSummary(&v, now)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("typed summary differs: %#v; want %#v", got, want)
		}
	}
}

func signedPKITestCSR(t *testing.T, extra ...pkix.Extension) []byte {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{DNSNames: []string{"lab.test"}, ExtraExtensions: extra}, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: raw})
}

func TestPKIHiddenSAN(t *testing.T) {
	// DNS plus registeredID is legal ASN.1. Go's DNS list omits the second identity.
	raw, err := asn1.Marshal([]asn1.RawValue{{Class: 2, Tag: 2, Bytes: []byte("lab.test")}, {Class: 2, Tag: 8, Bytes: []byte{42, 3}}})
	if err != nil {
		t.Fatal(err)
	}
	request := signedPKITestCSR(t, pkix.Extension{Id: asn1.ObjectIdentifier{2, 5, 29, 17}, Value: raw})
	if _, err := pkiCSR(&cm.CertificateRequestSpec{Request: request}); err == nil {
		t.Fatal("incomplete identity review")
	}
}

func TestPKISignerReplacement(t *testing.T) {
	t.Setenv("CLUSTERDESK_PKI_APPROVALS", "true")
	csr := signedPKITestCSR(t)
	uid, rv := "first", "1"
	writes := 0
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case certTestGroup:
			certTestDiscovery(w)
		case "/api/v1/namespaces/lab":
			fmt.Fprint(w, `{"metadata":{"name":"lab","uid":"ns"},"status":{"phase":"Active"}}`)
		case certTestNS + "/issuers/ca":
			fmt.Fprintf(w, `{"apiVersion":"cert-manager.io/v1","kind":"Issuer","metadata":{"name":"ca","namespace":"lab","uid":%q,"resourceVersion":%q,"generation":1},"status":{"conditions":[{"type":"Ready","status":"True","observedGeneration":1}]}}`, uid, rv)
		case certTestNS + "/certificaterequests/leaf":
			json.NewEncoder(w).Encode(cm.CertificateRequest{ObjectMeta: meta.ObjectMeta{Name: "leaf", Namespace: "lab", UID: "request", ResourceVersion: "1"}, Spec: cm.CertificateRequestSpec{Request: csr, IssuerRef: cmmeta.IssuerReference{Name: "ca", Kind: "Issuer", Group: certGroup}}})
		case "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews":
			fmt.Fprint(w, `{"status":{"allowed":true}}`)
		case certTestNS + "/certificaterequests/leaf/status":
			if r.URL.Query().Get("dryRun") != "All" {
				writes++
			}
			var got cm.CertificateRequest
			json.NewDecoder(r.Body).Decode(&got)
			json.NewEncoder(w).Encode(got)
		default:
			http.NotFound(w, r)
		}
	}))
	defer up.Close()
	change := client.PKIChange{Action: "approve", Name: "leaf", UID: "request", ResourceVersion: "1", Reason: "verified"}
	send := func() *httptest.ResponseRecorder {
		data, _ := json.Marshal(change)
		return certTestRequest(t, up, "POST", "/api/v1/namespaces/lab/pki/change", "alice", string(data))
	}
	res := send()
	var review client.PKIResult
	if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &review) != nil || review.Expires == nil {
		t.Fatal(res.Code, res.Body)
	}
	change.Confirm = &client.PKIConfirm{Name: "leaf", Token: review.Token, Expires: *review.Expires}
	rv = "2"
	if send().Code != 409 || writes != 0 {
		t.Fatal("changed issuer accepted")
	}
	uid, rv = "replacement", "1"
	if send().Code != 409 || writes != 0 {
		t.Fatal("replaced issuer accepted")
	}
	uid = "first"
	if send().Code != 200 || writes != 1 {
		t.Fatal("valid approval failed")
	}
}

func TestPKISourceScope(t *testing.T) {
	lookups := 0
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { lookups++; http.NotFound(w, r) }))
	defer up.Close()
	c := kube.NewClients(up.URL, up.Client())
	reg, err := modules.New("")
	if err != nil {
		t.Fatal(err)
	}
	s := Server{Mode: "managed", Managed: &Managed{namespaces: []string{"lab"}}, Modules: reg}
	r := httptest.NewRequest("GET", "/", nil)
	cert := &cm.Certificate{ObjectMeta: meta.ObjectMeta{Name: "leaf", Namespace: "lab", Labels: map[string]string{fluxLabel + "namespace": "outside", fluxLabel + "name": "private"}}}
	for _, ns := range []string{"outside", "lab"} {
		if ns == "lab" {
			if err := reg.Disable("gitops"); err != nil {
				t.Fatal(err)
			}
		}
		cert.Labels[fluxLabel+"namespace"] = ns
		owner, source, link, rev := pkiSource(context.Background(), c, cert, s.pkiSourceAccess(r))
		if owner != "Flux" || strings.Contains(source, "private") || link != "" || rev != "" || lookups != 0 {
			t.Fatal("source scope bypass")
		}
	}
}

func TestPKIEmptyConsumerCoverage(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/apis/gateway.networking.k8s.io/v1" {
			fmt.Fprint(w, `{"groupVersion":"gateway.networking.k8s.io/v1","resources":[{"name":"gateways"}]}`)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/issuers") {
			fmt.Fprint(w, `{"apiVersion":"cert-manager.io/v1","kind":"IssuerList","items":[]}`)
			return
		}
		parts := strings.Split(r.URL.Path, "/")
		kind := map[string]string{
			"deployments": "DeploymentList", "statefulsets": "StatefulSetList", "daemonsets": "DaemonSetList",
			"jobs": "JobList", "cronjobs": "CronJobList", "gateways": "GatewayList",
		}[parts[len(parts)-1]]
		if kind == "" || len(parts) < 4 {
			t.Errorf("unexpected consumer request %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"apiVersion":%q,"kind":%q,"items":[]}`, parts[2]+"/"+parts[3], kind)
	}))
	defer up.Close()
	report := newPKIReport()
	pkiOtherConsumers(context.Background(), kube.NewClients(up.URL, up.Client()), "lab", "tls", &report)
	if len(report.Items) != 0 || len(report.Warnings) != 0 {
		t.Fatal(report)
	}
}

// Measure the paged read and public projection without cluster network latency.
// Serve pre-encoded pages so fixture generation does not dominate the result.
func BenchmarkPKIInventory(b *testing.B) {
	for _, count := range []int{500, 2000} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			pages := map[string][]byte{}
			cursor := ""
			for base := 0; base < count; base += certPageSize {
				page := cm.CertificateList{TypeMeta: meta.TypeMeta{APIVersion: certAPIVersion, Kind: "CertificateList"}}
				for i := base; i < base+certPageSize; i++ {
					name := fmt.Sprintf("leaf-%d", i)
					page.Items = append(page.Items, cm.Certificate{ObjectMeta: meta.ObjectMeta{Name: name, Namespace: fmt.Sprintf("team-%d", i%100), ResourceVersion: "1"}, Spec: cm.CertificateSpec{DNSNames: []string{name + ".example.test"}, SecretName: name + "-tls", IssuerRef: cmmeta.IssuerReference{Name: "ca", Kind: "ClusterIssuer"}}})
				}
				if base+certPageSize < count {
					page.Continue = fmt.Sprint(base + certPageSize)
				}
				raw, err := json.Marshal(page)
				if err != nil {
					b.Fatal(err)
				}
				pages[cursor] = raw
				cursor = page.Continue
			}
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Path == certTestGroup {
					certTestDiscovery(w)
					return
				}
				w.Write(pages[r.URL.Query().Get("continue")])
			}))
			defer up.Close()
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				var result client.CertificateList
				if err := pkiInventory(context.Background(), kube.NewClients(up.URL, up.Client()), "", &result); err != nil || len(result.Items) != count {
					b.Fatal(err, len(result.Items))
				}
			}
		})
	}
}
