package app

import (
	"clusterdesk.local/clusterdesk/internal/kube"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPKIPlatformDenied(t *testing.T) {
	s := Server{Mode: "managed", Managed: &Managed{allAdmins: false}}
	r := httptest.NewRequest("GET", "/", nil)
	r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{role: "administrator"}))
	for _, fn := range []func(http.ResponseWriter, *http.Request, *http.Client) error{s.pkiInstallation, s.pkiPlatformReview} {
		w := httptest.NewRecorder()
		fail(w, fn(w, r, nil))
		if w.Code != 403 {
			t.Fatalf("scoped admin received %d", w.Code)
		}
	}
}

func TestPKIPlatformReview(t *testing.T) {
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	template := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, template, template, pub, key)
	if err != nil {
		t.Fatal(err)
	}
	ca := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	for _, tc := range []struct {
		name string
		code int
		want string
	}{
		{"bundle", 200, "kubernetes.io/metadata.name: lab"}, {"alerts", 200, "certmanager_certificate_expiration_timestamp_seconds"}, {"collision", 409, "already"}, {"bad CA", 422, "CA"}, {"denied", 403, "permission"}, {"invalid", 400, "namespace"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method != "GET" {
					t.Error("draft attempted write")
				}
				switch r.URL.Path {
				case "/apis/trust.cert-manager.io/v1alpha1":
					fmt.Fprint(w, `{"groupVersion":"trust.cert-manager.io/v1alpha1","resources":[{"name":"bundles","kind":"Bundle","namespaced":false,"verbs":["list","get","create"]}]}`)
				case "/apis/monitoring.coreos.com/v1":
					fmt.Fprint(w, `{"groupVersion":"monitoring.coreos.com/v1","resources":[{"name":"prometheusrules","kind":"PrometheusRule","namespaced":true,"verbs":["list","get","create"]}]}`)
				case "/api/v1/namespaces/lab":
					fmt.Fprint(w, `{"apiVersion":"v1","kind":"Namespace","metadata":{"name":"lab","uid":"ns","labels":{"kubernetes.io/metadata.name":"lab"}},"status":{"phase":"Active"}}`)
				case "/api/v1/namespaces/trust/configmaps/roots":
					if tc.name == "denied" {
						certTestError(w, 403, "Forbidden")
						return
					}
					data := ca
					if tc.name == "bad CA" {
						data += "fixture private payload"
					}
					fmt.Fprintf(w, `{"apiVersion":"v1","kind":"ConfigMap","metadata":{"namespace":"trust","name":"roots","uid":"src","resourceVersion":"7"},"data":{"ca.crt":%q}}`, data)
				case "/api/v1/namespaces/lab/configmaps/example":
					if tc.name == "collision" {
						fmt.Fprint(w, `{"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":"example","namespace":"lab"}}`)
						return
					}
					certTestError(w, 404, "NotFound")
				case "/apis/trust.cert-manager.io/v1alpha1/bundles/example", "/apis/monitoring.coreos.com/v1/namespaces/lab/prometheusrules/example":
					certTestError(w, 404, "NotFound")
				default:
					t.Errorf("unexpected %s", r.URL.Path)
					certTestError(w, 500, "Failure")
				}
			}))
			defer up.Close()
			body := `{"kind":"Bundle","name":"example","namespace":"lab","trustNamespace":"trust","configMap":"roots"}`
			if tc.name == "alerts" {
				body = `{"kind":"PrometheusRule","name":"example","namespace":"lab","days":14}`
			}
			if tc.name == "invalid" {
				body = strings.Replace(body, "lab", "../lab", 1)
			}
			got := certTestRequest(t, up, "POST", "/api/v1/pki/installation/review", "alice", body)
			if got.Code != tc.code || !strings.Contains(got.Body.String(), tc.want) || strings.Contains(got.Body.String(), "fixture private payload") || strings.Contains(got.Body.String(), "BEGIN CERTIFICATE") {
				t.Fatalf("got %d %s", got.Code, got.Body)
			}
			if tc.code == 200 {
				var result struct {
					Manifest string
					Checks   []string
				}
				if json.Unmarshal(got.Body.Bytes(), &result) != nil || len(result.Checks) == 0 || result.Manifest == "" {
					t.Fatal("missing review")
				}
			}
		})
	}
}

func TestPKIPlatformPartial(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/apis/trust.cert-manager.io/v1alpha1":
			certTestError(w, 403, "Forbidden")
		case "/apis/helm.toolkit.fluxcd.io/v2":
			fmt.Fprint(w, `{"groupVersion":"helm.toolkit.fluxcd.io/v2","resources":[{"name":"helmreleases","kind":"HelmRelease","namespaced":true,"verbs":["list"]}]}`)
		case "/apis/helm.toolkit.fluxcd.io/v2/helmreleases":
			fmt.Fprint(w, `{"apiVersion":"helm.toolkit.fluxcd.io/v2","kind":"HelmReleaseList","metadata":{"continue":"more"},"items":[{"apiVersion":"helm.toolkit.fluxcd.io/v2","kind":"HelmRelease","metadata":{"name":"custom","namespace":"delivery","uid":"release-uid","resourceVersion":"7"},"spec":{"chart":{"spec":{"chart":"cert-manager","version":"v1.21.3"}},"values":{"password":"fixture private payload"}}}]}`)
		default:
			certTestError(w, 404, "NotFound")
		}
	}))
	defer up.Close()
	got := certTestRequest(t, up, "GET", "/api/v1/pki/installation", "alice", "")
	for _, want := range []string{"denied", "missing", "partial", "release-uid", "v1.21.3"} {
		if got.Code != 200 || !strings.Contains(got.Body.String(), want) || strings.Contains(got.Body.String(), "fixture private payload") {
			t.Fatalf("missing %s in %d %s", want, got.Code, got.Body)
		}
	}
}

func TestPKIPlatformSource(t *testing.T) {
	for _, mode := range []string{"match", "wrong inventory", "stale revision", "credentials"} {
		t.Run(mode, func(t *testing.T) {
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/apis/kustomize.toolkit.fluxcd.io/v1/namespaces/flux/kustomizations/system":
					id := "delivery_custom_helm.toolkit.fluxcd.io_HelmRelease"
					if mode == "wrong inventory" {
						id = "unrelated"
					}
					fmt.Fprintf(w, `{"apiVersion":"kustomize.toolkit.fluxcd.io/v1","kind":"Kustomization","metadata":{"name":"system","namespace":"flux","uid":"k","resourceVersion":"1","generation":2},"spec":{"path":"./clusters/lab","sourceRef":{"kind":"GitRepository","name":"system"}},"status":{"observedGeneration":2,"conditions":[{"type":"Ready","status":"True"}],"lastAppliedRevision":"main@sha1:abc","inventory":{"entries":[{"id":%q}]}}}`, id)
				case "/apis/source.toolkit.fluxcd.io/v1/namespaces/flux/gitrepositories/system":
					revision := "main@sha1:abc"
					if mode == "stale revision" {
						revision = "main@sha1:def"
					}
					url := "https://github.com/example/lab.git"
					if mode == "credentials" {
						url = "https://private@github.com/example/lab.git"
					}
					fmt.Fprintf(w, `{"apiVersion":"source.toolkit.fluxcd.io/v1","kind":"GitRepository","metadata":{"name":"system","namespace":"flux","uid":"g","resourceVersion":"1","generation":2},"spec":{"url":%q,"ref":{"branch":"main"}},"status":{"observedGeneration":2,"conditions":[{"type":"Ready","status":"True"}],"artifact":{"revision":%q}}}`, url, revision)
				default:
					t.Errorf("unexpected %s", r.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer up.Close()
			release := &u.Unstructured{}
			release.SetNamespace("delivery")
			release.SetName("custom")
			release.SetUID("r")
			release.SetLabels(map[string]string{fluxLabel + "namespace": "flux", fluxLabel + "name": "system"})
			source, ok := platformSource(context.Background(), kube.NewClients(up.URL, up.Client()), release)
			if ok != (mode == "match") || ok && source.Url != "https://github.com/example/lab/tree/main/clusters/lab" {
				t.Fatalf("source %#v, ok %v", source, ok)
			}
		})
	}
}
