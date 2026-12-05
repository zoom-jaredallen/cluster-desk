package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

const (
	certTestGroup = "/apis/cert-manager.io/v1"
	certTestNS    = certTestGroup + "/namespaces/lab"
	certTestAPI   = "/api/v1/namespaces/lab/certificates"
)

func certTestRequest(t *testing.T, upstream *httptest.Server, method, path, actor, body string) *httptest.ResponseRecorder {
	t.Helper()
	s := &Server{Mode: "local", Cluster: &kube.Connection{Base: upstream.URL}}
	mux := http.NewServeMux()
	s.registerCertificates(func(pattern string, write bool, handle func(http.ResponseWriter, *http.Request, *http.Client) error) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if err := handle(&activityWriter{ResponseWriter: w}, r, upstream.Client()); err != nil {
				fail(w, err)
			}
		})
	})
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{actor: actor, role: "administrator"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func certTestDiscovery(w http.ResponseWriter) {
	fmt.Fprint(w, `{"groupVersion":"cert-manager.io/v1","resources":[{"name":"certificates","kind":"Certificate","namespaced":true,"verbs":["get","list","create"]},{"name":"issuers","kind":"Issuer","namespaced":true,"verbs":["get","list"]},{"name":"clusterissuers","kind":"ClusterIssuer","namespaced":false,"verbs":["get","list"]}]}`)
}

func certTestError(w http.ResponseWriter, code int, reason string) {
	w.WriteHeader(code)
	fmt.Fprintf(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","code":%d,"reason":%q,"message":"fixture private payload"}`, code, reason)
}

func TestCertificateInventoryStates(t *testing.T) {
	for _, tt := range []struct {
		name, want         string
		discovery, listing int
	}{
		{"missing", "missing", 404, 0},
		{"discovery denied", "denied", 403, 0},
		{"list denied", "denied", 200, 403},
		{"empty", "available", 200, 200},
	} {
		t.Run(tt.name, func(t *testing.T) {
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case certTestGroup:
					if tt.discovery == 200 {
						certTestDiscovery(w)
					} else {
						certTestError(w, tt.discovery, "fixture")
					}
				case certTestNS + "/certificates":
					if tt.listing == 200 {
						fmt.Fprint(w, `{"apiVersion":"cert-manager.io/v1","kind":"CertificateList","items":[]}`)
					} else {
						certTestError(w, tt.listing, "Forbidden")
					}
				default:
					t.Errorf("unexpected upstream path %s", r.URL.Path)
					w.WriteHeader(500)
				}
			}))
			defer up.Close()
			got := certTestRequest(t, up, "GET", "/api/v1/certificates?namespace=lab", "alice", "")
			if got.Code != 200 || !strings.Contains(got.Body.String(), `"state":"`+tt.want+`"`) || !strings.Contains(got.Body.String(), `"items":[]`) || strings.Contains(got.Body.String(), "fixture private payload") {
				t.Fatalf("unexpected list response %d %s", got.Code, got.Body)
			}
		})
	}
}

func TestCertificateReviewedIssuance(t *testing.T) {
	for _, scenario := range []string{"success", "issuer replacement", "namespace replacement", "actor change", "intent change", "existing certificate", "certificate target collision", "collision inventory conflict", "secret collision", "destination claimed during dry run", "forbidden collision check", "admission change", "admission changed between review and apply", "cluster issuer denied", "replay"} {
		t.Run(scenario, func(t *testing.T) {
			phase := "review"
			dryRuns, writes := 0, 0
			secretName := ""
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case certTestGroup:
					certTestDiscovery(w)
				case "/api/v1/namespaces/lab":
					uid := "namespace-1"
					if phase == "apply" && scenario == "namespace replacement" {
						uid = "namespace-2"
					}
					fmt.Fprintf(w, `{"apiVersion":"v1","kind":"Namespace","metadata":{"name":"lab","uid":%q,"resourceVersion":"5"},"status":{"phase":"Active"}}`, uid)
				case certTestNS + "/issuers/lab-ca":
					uid := "issuer-1"
					if phase == "apply" && scenario == "issuer replacement" {
						uid = "issuer-2"
					}
					fmt.Fprintf(w, `{"apiVersion":"cert-manager.io/v1","kind":"Issuer","metadata":{"name":"lab-ca","namespace":"lab","uid":%q,"resourceVersion":"5","generation":1},"status":{"conditions":[{"type":"Ready","status":"True","observedGeneration":1,"reason":"IsReady"}]}}`, uid)
				case certTestGroup + "/clusterissuers/lab-ca":
					certTestError(w, http.StatusForbidden, "Forbidden")
				case certTestNS + "/certificates/test-leaf":
					if writes > 0 || scenario == "existing certificate" {
						fmt.Fprint(w, `{"apiVersion":"cert-manager.io/v1","kind":"Certificate","metadata":{"name":"test-leaf","namespace":"lab","uid":"external-1"},"spec":{"secretName":"foreign"}}`)
						return
					}
					certTestError(w, http.StatusNotFound, "NotFound")
				case certTestNS + "/certificates":
					if r.Method == http.MethodGet {
						if phase == "apply" && scenario == "collision inventory conflict" {
							certTestError(w, http.StatusConflict, "Conflict")
							return
						}
						if phase == "apply" && scenario == "certificate target collision" {
							fmt.Fprintf(w, `{"apiVersion":"cert-manager.io/v1","kind":"CertificateList","items":[{"metadata":{"name":"other","namespace":"lab"},"spec":{"secretName":%q}}]}`, secretName)
						} else {
							fmt.Fprint(w, `{"apiVersion":"cert-manager.io/v1","kind":"CertificateList","items":[]}`)
						}
						return
					}
					var obj struct {
						APIVersion string         `json:"apiVersion"`
						Kind       string         `json:"kind"`
						Metadata   map[string]any `json:"metadata"`
						Spec       map[string]any `json:"spec"`
					}
					if err := json.NewDecoder(r.Body).Decode(&obj); err != nil {
						t.Error(err)
						w.WriteHeader(400)
						return
					}
					if r.Method != http.MethodPost || obj.Spec["secretName"] != secretName || obj.Kind != "Certificate" || obj.Metadata["name"] != "test-leaf" {
						t.Errorf("unexpected upstream request: %s %+v", r.Method, obj)
					}
					if r.URL.Query().Get("dryRun") == "All" {
						dryRuns++
					} else {
						writes++
					}
					if scenario == "admission change" {
						obj.Spec["secretName"] = "foreign"
					}
					if scenario == "admission changed between review and apply" && phase == "apply" {
						obj.Spec["duration"] = "24h"
					}
					obj.Metadata["uid"], obj.Metadata["resourceVersion"] = "certificate-1", "10"
					w.WriteHeader(http.StatusCreated)
					_ = json.NewEncoder(w).Encode(obj)
				default:
					prefix := "/api/v1/namespaces/lab/secrets/"
					if !strings.HasPrefix(r.URL.Path, prefix) || r.Method != http.MethodGet || !strings.Contains(r.Header.Get("Accept"), "as=PartialObjectMetadata") {
						t.Errorf("unexpected upstream request %s %s Accept=%s", r.Method, r.URL.Path, r.Header.Get("Accept"))
						w.WriteHeader(500)
						return
					}
					secretName = strings.TrimPrefix(r.URL.Path, prefix)
					if phase == "apply" && (scenario == "secret collision" ||
						scenario == "destination claimed during dry run" && dryRuns == 2) {
						fmt.Fprintf(w, `{"apiVersion":"meta.k8s.io/v1","kind":"PartialObjectMetadata","metadata":{"name":%q,"namespace":"lab","annotations":{"unsafe":"fixture private payload"}}}`, secretName)
					} else if scenario == "forbidden collision check" {
						certTestError(w, http.StatusForbidden, "Forbidden")
					} else {
						certTestError(w, http.StatusNotFound, "NotFound")
					}
				}
			}))
			defer up.Close()
			intent := map[string]any{"name": "test-leaf", "dnsNames": []string{"web.example.test"}, "issuerKind": "Issuer", "issuerName": "lab-ca"}
			if scenario == "cluster issuer denied" {
				intent["issuerKind"] = "ClusterIssuer"
			}
			call := func(actor string) *httptest.ResponseRecorder {
				body, err := json.Marshal(intent)
				if err != nil {
					t.Fatal(err)
				}
				return certTestRequest(t, up, "POST", certTestAPI, actor, string(body))
			}
			review := call("alice")
			rejectReview := map[string]int{"existing certificate": 409, "forbidden collision check": 403, "admission change": 409, "cluster issuer denied": 403}
			if code := rejectReview[scenario]; code != 0 {
				if review.Code != code || writes != 0 || strings.Contains(review.Body.String(), "fixture private payload") {
					t.Fatalf("unsafe review %d %s (writes %d)", review.Code, review.Body, writes)
				}
				return
			}
			if review.Code != 200 || dryRuns != 1 || writes != 0 || !strings.HasPrefix(secretName, "clusterdesk-tls-") {
				t.Fatalf("unexpected review %d %s (dry runs %d, writes %d)", review.Code, review.Body, dryRuns, writes)
			}
			var response struct {
				State, Token string
				Expires      int
				Certificate  struct{ SecretName string }
			}
			if err := json.Unmarshal(review.Body.Bytes(), &response); err != nil || response.State != "review" || response.Token == "" || response.Certificate.SecretName != secretName {
				t.Fatalf("invalid review %+v: %v", response, err)
			}
			intent["confirm"] = map[string]any{"name": "test-leaf", "secretName": response.Certificate.SecretName, "token": response.Token, "expires": response.Expires}
			phase = "apply"
			actor := "alice"
			if scenario == "actor change" {
				actor = "bob"
			}
			if scenario == "intent change" {
				intent["dnsNames"] = []string{"changed.example.test"}
			}
			got := call(actor)
			if scenario == "success" || scenario == "replay" {
				if got.Code != 202 || dryRuns != 2 || writes != 1 || !strings.Contains(got.Body.String(), `"state":"accepted"`) {
					t.Fatalf("unexpected apply %d %s (dry runs %d, writes %d)", got.Code, got.Body, dryRuns, writes)
				}
				if scenario == "replay" {
					got = call(actor)
					if got.Code != 409 || writes != 1 {
						t.Fatalf("replay issued a write: %d %s", got.Code, got.Body)
					}
				}
			} else if got.Code != 409 || writes != 0 || strings.Contains(got.Body.String(), "fixture private payload") {
				t.Fatalf("unsafe apply %d %s (writes %d)", got.Code, got.Body, writes)
			}
		})
	}
}

func TestCertificateDetailProjectsIssuerAndRenewal(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case certTestGroup:
			certTestDiscovery(w)
		case certTestNS + "/certificates/test-leaf":
			fmt.Fprint(w, `{
				"apiVersion":"cert-manager.io/v1","kind":"Certificate",
				"metadata":{"name":"test-leaf","namespace":"lab","uid":"leaf-1","generation":2,
					"labels":{"app.kubernetes.io/managed-by":"clusterdesk","kustomize.toolkit.fluxcd.io/name":"lab"},
					"annotations":{"unsafe":"fixture private payload"}},
				"spec":{"secretName":"example-tls","dnsNames":["web.example.test"],"issuerRef":{"name":"root-ca"}},
				"status":{"revision":2,"notBefore":"2026-01-01T00:00:00Z","notAfter":"2099-01-02T00:00:00Z","renewalTime":"2099-01-01T00:00:00Z",
					"failedIssuanceAttempts":2,"lastFailureTime":"2026-01-01T00:00:00Z","nextPrivateKeySecretName":"hidden-key-name",
					"conditions":[{"type":"Ready","status":"True","observedGeneration":1,"reason":"Ready","message":"fixture private payload"},
						{"type":"Issuing","status":"False","observedGeneration":2,"reason":"Failed","message":"fixture private payload"}]}}
			`)
		case certTestNS + "/issuers/root-ca":
			certTestError(w, http.StatusForbidden, "Forbidden")
		default:
			t.Errorf("unexpected upstream read %s", r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	defer up.Close()
	got := certTestRequest(t, up, "GET", certTestAPI+"/test-leaf", "alice", "")
	var result client.Certificate
	if err := json.Unmarshal(got.Body.Bytes(), &result); err != nil || got.Code != 200 {
		t.Fatalf("invalid detail %d %s", got.Code, got.Body)
	}
	if result.Status != "failed" || result.Renewal != "retrying" || result.Source != "external" ||
		result.SecretName != "example-tls" || result.IssuerStatus == nil || result.IssuerStatus.State != "denied" ||
		result.Issuer.Kind != "Issuer" || result.Issuer.Group != "cert-manager.io" ||
		result.Issuer.Namespace != "lab" || len(result.Conditions) != 2 || result.Conditions[0].Current ||
		result.FailedIssuanceAttempts == nil || *result.FailedIssuanceAttempts != 2 {
		t.Fatalf("incorrect availability, ownership or renewal: %+v", result)
	}
	for _, secret := range []string{"fixture private payload", "hidden-key-name"} {
		if strings.Contains(got.Body.String(), secret) {
			t.Fatalf("detail disclosed %q", secret)
		}
	}
}

func TestCertificatePartialInventoryAndSeparateIssuerPermissions(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case certTestGroup:
			certTestDiscovery(w)
		case certTestNS + "/certificates":
			if r.URL.Query().Get("continue") == "" {
				fmt.Fprint(w, `{"apiVersion":"cert-manager.io/v1","kind":"CertificateList","metadata":{"continue":"second+page="},"items":[{"metadata":{"name":"first","namespace":"lab"}}]}`)
				return
			}
			if r.URL.Query().Get("continue") != "second+page=" {
				t.Errorf("bad cursor: %q", r.URL.RawQuery)
			}
			certTestError(w, http.StatusForbidden, "Forbidden")
		case certTestNS + "/issuers":
			fmt.Fprint(w, `{"apiVersion":"cert-manager.io/v1","kind":"IssuerList","items":[{"metadata":{"name":"root-ca","namespace":"lab","generation":2},"spec":{"unsafe":"fixture private payload"},"status":{"conditions":[{"type":"Ready","status":"True","observedGeneration":2,"reason":"KeyPairVerified","message":"fixture private payload"}]}}]}`)
		case certTestGroup + "/clusterissuers":
			certTestError(w, http.StatusForbidden, "Forbidden")
		default:
			t.Errorf("unexpected upstream read %s", r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	defer up.Close()
	page := certTestRequest(t, up, "GET", "/api/v1/certificates?namespace=lab", "alice", "")
	var list client.CertificateList
	if err := json.Unmarshal(page.Body.Bytes(), &list); err != nil || page.Code != 200 || list.State != "partial" ||
		len(list.Items) != 1 || list.Items[0].Name != "first" ||
		strings.Contains(page.Body.String(), "fixture private payload") {
		t.Fatalf("unexpected partial inventory %d %s", page.Code, page.Body)
	}
	got := certTestRequest(t, up, "GET", "/api/v1/namespaces/lab/certificate-issuers", "alice", "")
	var result client.CertificateIssuers
	if err := json.Unmarshal(got.Body.Bytes(), &result); err != nil || got.Code != 200 ||
		result.Issuers.State != "available" || len(result.Issuers.Items) != 1 || result.Issuers.Items[0].State != "ready" ||
		result.ClusterIssuers.State != "denied" || len(result.ClusterIssuers.Items) != 0 ||
		strings.Contains(got.Body.String(), "fixture private payload") {
		t.Fatalf("unexpected issuer scopes %d %s", got.Code, got.Body)
	}
}

func TestCertificateRejectsUnsafeDNSAndSecretInputBeforeKubernetes(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("invalid intent called Kubernetes: %s %s", r.Method, r.URL.Path)
		w.WriteHeader(500)
	}))
	defer up.Close()
	for _, body := range []string{
		`{"name":"test-leaf","dnsNames":["*.example.test"],"issuerKind":"Issuer","issuerName":"root-ca"}`,
		`{"name":"test-leaf","dnsNames":["192.0.2.7"],"issuerKind":"Issuer","issuerName":"root-ca"}`,
		`{"name":"test-leaf","dnsNames":["web.example.test","WEB.example.test"],"issuerKind":"Issuer","issuerName":"root-ca"}`,
		`{"name":"test-leaf","dnsNames":["web.example.test"],"issuerKind":"ExternalIssuer","issuerName":"root-ca"}`,
		`{"name":"test-leaf","dnsNames":["web.example.test"],"secretName":"existing","issuerKind":"Issuer","issuerName":"root-ca"}`,
		`{"name":"test-leaf","dnsNames":["web.example.test"],"issuerKind":"Issuer","issuerName":"root-ca","confirm":{"name":"test-leaf","secretName":"existing","expires":1,"token":"bogus"}}`,
	} {
		got := certTestRequest(t, up, "POST", certTestAPI, "alice", body)
		if got.Code != 400 && got.Code != 409 {
			t.Fatalf("invalid intent returned %d %s", got.Code, got.Body)
		}
	}
}
