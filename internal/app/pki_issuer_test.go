package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	core "k8s.io/api/core/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
)

func TestPKIIssuerCreateReview(t *testing.T) {
	for _, variation := range []string{"create", "actor", "namespace", "admission", "occupied"} {
		t.Run(variation, func(t *testing.T) {
			phase, writes := "review", 0
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case certTestGroup:
					fmt.Fprint(w, `{"groupVersion":"cert-manager.io/v1","resources":[{"name":"issuers","kind":"Issuer","namespaced":true,"verbs":["get","list","create"]}]}`)
				case "/api/v1/namespaces/lab":
					uid := "lab-id"
					if variation == "namespace" && phase == "apply" {
						uid = "new-id"
					}
					fmt.Fprintf(w, `{"kind":"Namespace","apiVersion":"v1","metadata":{"name":"lab","uid":%q},"status":{"phase":"Active"}}`, uid)
				case certTestNS + "/issuers/draft":
					if writes > 0 || (variation == "occupied" && phase == "apply") {
						fmt.Fprint(w, `{"apiVersion":"cert-manager.io/v1","kind":"Issuer","metadata":{"namespace":"lab","name":"draft","uid":"occupied","resourceVersion":"4"},"spec":{"selfSigned":{}}}`)
						return
					}
					certTestError(w, 404, "NotFound")
				case certTestNS + "/issuers":
					var obj map[string]any
					if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&obj) != nil {
						t.Errorf("unexpected issuer write")
						return
					}
					if r.URL.Query().Get("dryRun") != "All" {
						writes++
					}
					if variation == "admission" && phase == "apply" {
						obj["spec"] = map[string]any{"ca": map[string]any{"secretName": "admission-canary"}}
					}
					md := obj["metadata"].(map[string]any)
					md["uid"], md["resourceVersion"] = "new-issuer", "6"
					w.WriteHeader(201)
					_ = json.NewEncoder(w).Encode(obj)
				default:
					t.Errorf("unexpected upstream path %s", r.URL.Path)
					certTestError(w, 500, "InternalError")
				}
			}))
			defer up.Close()
			const route = "/api/v1/namespaces/lab/pki/issuers"
			const body = `{"action":"create","name":"draft","config":{"provider":"selfSigned","settings":{}}`
			got := certTestRequest(t, up, "POST", route, "alice", body+"}")
			if got.Code != 200 || writes != 0 {
				t.Fatalf("review = %d %s, writes = %d", got.Code, got.Body, writes)
			}
			var review struct {
				Token   string
				Expires int
			}
			if err := json.Unmarshal(got.Body.Bytes(), &review); err != nil || review.Token == "" {
				t.Fatalf("missing confirmation: %v", err)
			}
			apply := fmt.Sprintf(`%s,"confirm":{"name":"draft","token":%q,"expires":%d}}`, body, review.Token, review.Expires)
			phase, actor := "apply", "alice"
			if variation == "actor" {
				actor = "bob"
			}
			got = certTestRequest(t, up, "POST", route, actor, apply)
			if variation == "create" {
				if got.Code != 202 || writes != 1 {
					t.Fatalf("apply = %d %s, writes = %d", got.Code, got.Body, writes)
				}
				got = certTestRequest(t, up, "POST", route, actor, apply)
				if got.Code != 409 || writes != 1 {
					t.Fatalf("replay = %d %s, writes = %d", got.Code, got.Body, writes)
				}
			} else if got.Code != 409 || writes != 0 || strings.Contains(got.Body.String(), "admission-canary") {
				t.Fatalf("unsafe apply = %d %s, writes = %d", got.Code, got.Body, writes)
			}
		})
	}
}

func TestPKIIssuerAdmissionDefaultsKeepSelectorsUnchanged(t *testing.T) {
	want := map[string]any{"acme": map[string]any{"solvers": []any{
		map[string]any{"selector": map[string]any{"matchLabels": map[string]any{"tenant": "lab"}}, "dns01": map[string]any{"route53": map[string]any{"region": "us-east-1"}}},
	}}}
	got := runtime.DeepCopyJSON(want)
	solver := got["acme"].(map[string]any)["solvers"].([]any)[0].(map[string]any)
	solver["dns01"].(map[string]any)["cnameStrategy"] = "None"
	if !pkiIssuerSpecAdmitted(want, got) {
		t.Fatal("a documented solver default should be admissible")
	}
	solver["selector"].(map[string]any)["matchLabels"].(map[string]any)["cnameStrategy"] = "None"
	if pkiIssuerSpecAdmitted(want, got) {
		t.Fatal("admission rewrote a matching condition")
	}
}

func TestPKIIssuerCredentialReviewKeepsValuesPrivate(t *testing.T) {
	t.Setenv("CLUSTERDESK_PKI_ISSUER_CREDENTIALS", "true")
	const private = "synthetic-credential-canary"
	writes := 0
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/namespaces/lab":
			fmt.Fprint(w, `{"kind":"Namespace","apiVersion":"v1","metadata":{"name":"lab","uid":"lab-id"},"status":{"phase":"Active"}}`)
		case "/api/v1/namespaces/lab/secrets/clusterdesk-pki-dns":
			if writes > 0 {
				fmt.Fprint(w, `{"kind":"Secret","apiVersion":"v1","metadata":{"name":"clusterdesk-pki-dns","namespace":"lab","uid":"new-secret","resourceVersion":"6"},"type":"Opaque"}`)
			} else {
				certTestError(w, 404, "NotFound")
			}
		case "/api/v1/namespaces/lab/secrets":
			var obj core.Secret
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&obj) != nil {
				t.Errorf("unexpected Secret write method or shape")
				w.WriteHeader(500)
				return
			}
			if string(obj.Data["token"]) != private || obj.Type != core.SecretTypeOpaque {
				t.Error("Secret data or type was not admitted correctly")
			}
			obj.APIVersion, obj.Kind = "v1", "Secret"
			obj.UID, obj.ResourceVersion = "new-secret", "6"
			if r.URL.Query().Get("dryRun") != "All" {
				writes++
			}
			w.WriteHeader(201)
			_ = json.NewEncoder(w).Encode(obj)
		default:
			t.Errorf("unexpected upstream path %s", r.URL.Path)
			certTestError(w, 500, "InternalError")
		}
	}))
	defer up.Close()
	const path = "/api/v1/namespaces/lab/pki/issuer-credentials"
	base := fmt.Sprintf(`{"action":"create","name":"clusterdesk-pki-dns","type":"opaque","values":{"token":%q}`, private)
	review := certTestRequest(t, up, "POST", path, "alice", base+"}")
	var read client.PKIIssuerCredentialResult
	if review.Code != 200 || writes != 0 || strings.Contains(review.Body.String(), private) ||
		json.Unmarshal(review.Body.Bytes(), &read) != nil || read.Token == "" || !slices.Equal(read.Keys, []string{"token"}) {
		t.Fatalf("credential review did not protect values or allow the supported change, code %d, writes %d", review.Code, writes)
	}
	body := fmt.Sprintf(`%s,"confirm":{"name":%q,"expires":%d,"token":%q}}`, base, read.Name, *read.Expires, read.Token)
	stale := certTestRequest(t, up, "POST", path, "alice", strings.Replace(body, private, "different-value", 1))
	if stale.Code != 409 || writes != 0 {
		t.Fatalf("a different value reused the review, code %d, writes %d", stale.Code, writes)
	}
	apply := certTestRequest(t, up, "POST", path, "alice", body)
	if apply.Code != 202 || writes != 1 || strings.Contains(apply.Body.String(), private) {
		t.Fatalf("the reviewed credential was not applied safely, code %d, writes %d", apply.Code, writes)
	}
}

func TestPKIIssuerEditPreservesAdvancedSolvers(t *testing.T) {
	live := &u.Unstructured{Object: map[string]any{
		"apiVersion": certAPIVersion, "kind": "Issuer",
		"metadata": map[string]any{"name": "lab-acme", "namespace": "lab", "uid": "issuer-uid", "resourceVersion": "4"},
		"spec": map[string]any{"acme": map[string]any{
			"email": "first@example.test", "server": pkiLEStaging, "enableDurationFeature": true,
			"privateKeySecretRef": map[string]any{"name": "account"},
			"solvers": []any{map[string]any{"http01": map[string]any{"ingress": map[string]any{
				"ingressClassName": "traefik", "podTemplate": map[string]any{"metadata": map[string]any{
					"annotations": map[string]any{"example.test/private": "fixture-canary"},
				}},
			}}}},
		}},
	}}
	settings, editable := pkiConfig(live)
	if !editable || settings.Solvers[0].Settings["ingressClass"] != "traefik" {
		t.Fatal("known HTTP solver could not be inspected")
	}
	settings.Settings["email"] = "next@example.test"
	change, err := pkiIssuerDraft("lab", "lab-acme", issuers, &settings, live)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(pkiIssuerSourcePatch(live, change), "/spec/acme/email") ||
		strings.Contains(pkiIssuerSourcePatch(live, change), "fixture-canary") {
		t.Fatal("the source preview should include only the changed public fields")
	}
	oldSolver, _, _ := u.NestedSlice(live.Object, "spec", "acme", "solvers")
	newSolver, _, _ := u.NestedSlice(change.Object, "spec", "acme", "solvers")
	if !reflect.DeepEqual(oldSolver, newSolver) || change.Object["spec"].(map[string]any)["acme"].(map[string]any)["enableDurationFeature"] != true {
		t.Fatal("the edit dropped advanced ACME fields")
	}
	settings.Settings["accountKey"] = "replacement-secret"
	if _, err := pkiIssuerDraft("lab", "lab-acme", issuers, &settings, live); err == nil {
		t.Fatal("a signing authority change should require a parallel issuer")
	}
}

func TestPKIIssuerRejectsUnobservedChange(t *testing.T) {
	for _, action := range []string{"edit", "clone", "retire"} {
		for _, stale := range []string{"uid", "version", "missing", "protected"} {
			t.Run(action+"/"+stale, func(t *testing.T) {
				up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					switch r.URL.Path {
					case certTestGroup:
						fmt.Fprint(w, `{"groupVersion":"cert-manager.io/v1","resources":[{"name":"issuers","kind":"Issuer","namespaced":true,"verbs":["get","list","create","patch","delete"]}]}`)
					case "/api/v1/namespaces/lab":
						fmt.Fprint(w, `{"kind":"Namespace","apiVersion":"v1","metadata":{"name":"lab","uid":"lab-id"},"status":{"phase":"Active"}}`)
					case certTestNS + "/issuers/original":
						if r.Method != "GET" {
							t.Error("an unobserved issuer reached admission")
						}
						fmt.Fprint(w, `{"apiVersion":"cert-manager.io/v1","kind":"Issuer","metadata":{"name":"original","namespace":"lab","uid":"live-id","resourceVersion":"10"},"spec":{"selfSigned":{}}}`)
					case certTestNS + "/issuers/replacement":
						certTestError(w, 404, "NotFound")
					default:
						t.Errorf("unobserved issuer reached unexpected path %s", r.URL.Path)
						certTestError(w, 500, "InternalError")
					}
				}))
				defer up.Close()
				const config = `"config":{"provider":"selfSigned","settings":{"crl":"https://example.test/crl"}}`
				field, name, extra := "identity", "original", ""
				if action == "clone" {
					field, name = "sourceIdentity", "replacement"
					extra = `,"sourceKind":"Issuer","sourceNamespace":"lab","sourceName":"original"`
				}
				if action != "retire" {
					extra += "," + config
				}
				switch stale {
				case "protected":
					t.Setenv("CLUSTERDESK_PKI_RESERVED_ISSUERS", name)
					extra += fmt.Sprintf(`,"%s":{"uid":"live-id","resourceVersion":"10"}`, field)
				case "uid":
					extra += fmt.Sprintf(`,"%s":{"uid":"replaced","resourceVersion":"10"}`, field)
				case "version":
					extra += fmt.Sprintf(`,"%s":{"uid":"live-id","resourceVersion":"9"}`, field)
				}
				body := fmt.Sprintf(`{"action":%q,"name":%q%s}`, action, name, extra)
				got := certTestRequest(t, up, http.MethodPost, "/api/v1/namespaces/lab/pki/issuers", "alice", body)
				if stale == "protected" {
					if got.Code != http.StatusForbidden {
						t.Fatalf("expected policy denial, got %d", got.Code)
					}
					return
				}
				if got.Code != http.StatusConflict || !strings.Contains(got.Body.String(), "reopen") {
					t.Fatalf("unobserved object should require reopening before review, got %d %s", got.Code, got.Body)
				}
			})
		}
	}
}

func TestPKIIssuerEndpointAllowlistUsesProvider(t *testing.T) {
	t.Setenv("CLUSTERDESK_PKI_ISSUER_ENDPOINTS", "vault=https://internal.example.test, vault="+pkiLEStaging+", https://unscoped.example.test")
	for _, scenario := range []struct {
		provider, endpoint string
		allowed            bool
	}{
		{"acme", pkiLEStaging, true},
		{"venafiCloud", "https://api.venafi.cloud/", true},
		{"vault", pkiLEStaging, false},
		{"venafiTPP", "https://api.venafi.cloud/", false},
		{"vault", "https://internal.example.test", true},
		{"venafiTPP", "https://internal.example.test", false},
		{"vault", "https://unscoped.example.test", false},
	} {
		t.Run(scenario.provider+"/"+scenario.endpoint, func(t *testing.T) {
			settings := map[string]string{"server": scenario.endpoint, "path": "pki/sign/role", "tokenSecret": "vault/token"}
			switch scenario.provider {
			case "acme":
				settings = map[string]string{"server": scenario.endpoint, "accountKey": "account"}
			case "venafiCloud":
				settings = map[string]string{"server": scenario.endpoint, "zone": "policy", "apiToken": "venafi/token"}
			case "venafiTPP":
				settings = map[string]string{"server": scenario.endpoint, "zone": "policy", "loginSecret": "venafi"}
			}
			in := client.PKIIssuerConfig{Provider: scenario.provider, Settings: settings}
			if in.Provider == "acme" {
				in.Solvers = []client.PKIIssuerSolver{{Type: "httpIngress", Settings: map[string]string{"ingressClass": "traefik"}}}
			}
			_, err := pkiIssuerSpec(in, nil)
			if scenario.allowed && err != nil || !scenario.allowed && err == nil {
				t.Fatalf("endpoint allowed = %t, want %t", err == nil, scenario.allowed)
			}
		})
	}
}

func TestPKIIssuerCredentialReadsRequireManagedScope(t *testing.T) {
	for _, scenario := range []struct {
		name, role, scope, secretNamespace string
		all, allowed                       bool
	}{
		{"scoped administrator", "administrator", "lab", "lab", false, true},
		{"different Secret namespace", "administrator", "lab", "another", false, false},
		{"different issuer namespace", "administrator", "another", "lab", false, false},
		{"namespaced operator", "operator", "lab", "lab", false, false},
		{"unlisted administrator", "administrator", "another", "another", false, false},
		{"cluster scope requires explicit grant", "administrator", "", "lab", false, false},
		{"cluster administrator", "administrator", "", "cert-manager", true, true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			s := Server{Mode: "managed", Writes: true, Managed: &Managed{namespaces: []string{"lab"}, allAdmins: scenario.all}}
			r := httptest.NewRequest("GET", "/", nil)
			r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{actor: "alice", role: scenario.role}))
			if got := s.pkiIssuerCredentialAllowed(r, scenario.scope, scenario.secretNamespace); got != scenario.allowed {
				t.Fatalf("credential authorization = %t, want %t", got, scenario.allowed)
			}
		})
	}
}

func TestRegistrationEvidence(t *testing.T) {
	for _, tc := range []struct {
		status, reason, uri string
		generation          int64
		want                string
	}{
		{"True", "ACMEAccountRegistered", "", 2, "registered"},
		{"True", "ACMEAccountRegistered", "https://private", 1, "stale"},
		{"False", "ACMEAccountRegistrationFailed", "https://private", 2, "failed"},
		{"Unknown", "Pending", "", 2, "pending"},
		{"Unknown", "", "", 2, "unknown"},
		{"True", "Ready", "https://private", 2, "registered"},
	} {
		obj := &u.Unstructured{Object: map[string]any{"spec": map[string]any{"acme": map[string]any{"server": "https://example.org"}}, "status": map[string]any{"acme": map[string]any{"uri": tc.uri}, "conditions": []any{map[string]any{"type": "Ready", "status": tc.status, "reason": tc.reason, "observedGeneration": tc.generation}}}}}
		obj.SetGeneration(2)
		row := pkiIssuerSummary(obj)
		raw, _ := json.Marshal(row)
		if row.Registration != tc.want || row.ObservedAt == "" || row.RegistrationEvidence == "" || strings.Contains(string(raw), "private") || row.AccountRegistered == nil || *row.AccountRegistered != (tc.want == "registered") {
			t.Errorf("%s: %s", tc.want, raw)
		}
	}
}
func TestIssuerProtection(t *testing.T) {
	v := &u.Unstructured{}
	v.SetName("external")
	t.Setenv("CLUSTERDESK_PKI_MANAGED_ISSUERS_ONLY", "true")
	if pkiIssuerSummary(v).Protection == "" {
		t.Fatal("unmanaged signer was writable")
	}
	v.SetLabels(map[string]string{"app.kubernetes.io/managed-by": "clusterdesk"})
	if pkiIssuerSummary(v).Protection != "" {
		t.Fatal("managed signer blocked")
	}
	t.Setenv("CLUSTERDESK_PKI_RESERVED_ISSUERS", "other,external")
	if pkiIssuerSummary(v).Protection == "" {
		t.Fatal("reserved signer was writable")
	}
}
