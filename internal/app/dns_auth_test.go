package app

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/catalog/externaldns"
	"clusterdesk.local/clusterdesk/internal/kube"
	auth "k8s.io/api/authorization/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestDNSAuthenticationBoundary(t *testing.T) {
	pkg, e := externaldns.Load()
	if e != nil {
		t.Fatal(e)
	}
	for _, in := range []client.DNSSetupInput{
		{Provider: "unifi", AuthMethod: "unifi-cloud", Host: "my-router.test", ConsoleId: "abcd"},
		{Provider: "unifi", AuthMethod: "unifi-local", Host: "api.ui.com"},
		{Provider: "unifi", AuthMethod: "unifi-cloud", Host: "api.ui.com", ConsoleId: "../secret"},
		{Provider: "route53", AuthMethod: "aws-stack", Target: "Z1", StackZone: "Z2"},
		{Provider: "route53", AuthMethod: "cloudflare-account"},
		{Provider: "route53", AuthMethod: "aws-keys", Action: "consoles"},
		{Provider: "cloudflare", AuthMethod: "cloudflare-user", SecretName: "cf", SecretNamespace: "keys", Secret: "inline"},
		{Provider: "cloudflare", AuthMethod: "cloudflare-account", SecretName: "../cf", SecretNamespace: "keys"},
	} {
		if validateDNSAuth(in, pkg.Authentication) == nil {
			t.Fatalf("accepted %+v", in)
		}
	}
	in := client.DNSSetupInput{Provider: "unifi", Host: "api.ui.com", AuthMethod: "unifi-cloud", Action: "consoles", Secret: "fixture-key"}
	if validateDNSAuth(in, nil) == nil {
		t.Fatal("old package enabled connector")
	}
	pages := 0
	tr := cloudflareTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.ui.com" || r.URL.Scheme != "https" || r.Header.Get("X-API-Key") != in.Secret {
			t.Fatal("wrong endpoint")
		}
		pages++
		body := ""
		switch pages {
		case 1:
			body = `{"data":[{"id":"abc:12","type":"console","reportedState":{"hostname":"Test"}}],"nextToken":"a&b"}`
		case 2:
			if r.URL.Path != "/v1/hosts" || r.URL.Query().Get("nextToken") != "a&b" {
				t.Fatal("pagination")
			}
			body = `{"data":[{"id":"def","type":"console"}]}`
		case 3:
			if r.URL.Path != "/v1/connector/consoles/abc:12/proxy/network/integration/v1/sites" {
				t.Fatal("connector path")
			}
			body = `{"data":[{"id":"s1","name":"Main"}],"totalCount":1}`
		default:
			t.Fatal("extra request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	list, e := discoverDNSProviders(t.Context(), in, tr)
	if e != nil || len(list) != 2 || list[0].Name != "Test" {
		t.Fatal(e, list)
	}
	in.Action, in.ConsoleId = "discover", list[0].Id
	list, e = discoverDNSProviders(t.Context(), in, tr)
	if e != nil || len(list) != 1 || list[0].Id != "s1" {
		t.Fatal(e, list)
	}
}

func TestDNSSecretImportAndRotation(t *testing.T) {
	pkg, e := externaldns.Load()
	if e != nil {
		t.Fatal(e)
	}
	in := client.DNSSetupInput{Action: "connect", Provider: "cloudflare", AuthMethod: "cloudflare-account", SecretNamespace: "keys", SecretName: "dns"}
	reads := 0
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews":
			var check auth.SelfSubjectAccessReview
			if json.NewDecoder(r.Body).Decode(&check) != nil {
				t.Error("invalid authorization")
			}
			a := check.Spec.ResourceAttributes
			if a == nil || a.Resource != "secrets" || a.Namespace != "keys" || a.Name != "dns" || a.Verb != "get" {
				t.Error("broad grant")
			}
			fmt.Fprint(w, `{"status":{"allowed":true}}`)
		case "/api/v1/namespaces/keys/secrets/dns":
			if r.Method != "GET" {
				t.Error("source mutation")
			}
			reads++
			json.NewEncoder(w).Encode(core.Secret{ObjectMeta: meta.ObjectMeta{Name: "dns", Namespace: "keys", UID: "source", ResourceVersion: fmt.Sprint(reads)}, Type: core.SecretTypeOpaque, Data: map[string][]byte{"CF_API_TOKEN": []byte("fixture-key"), "extra": []byte("unused")}})
		default:
			t.Error("unexpected request", r.URL.Path)
		}
	}))
	defer api.Close()
	c := kube.NewClients(api.URL, api.Client())
	var prev []string
	for range 2 {
		req := in
		proof, e := resolveDNSAuth(t.Context(), c, &req, pkg.Authentication)
		if e != nil || slices.Equal(proof, prev) || len(proof) != 2 || proof[0] != "source" {
			t.Fatal(e, proof)
		}
		prev = proof
		dest := dnsCredential(req, "provider", "owner")
		if len(dest.Data) != 1 || string(dest.Data["CF_API_TOKEN"]) != "fixture-key" || !*dest.Immutable {
			t.Fatal("copy fields")
		}
	}
	m := dnsManaged{Profile: client.DNSManagedProfile{AuthMethod: in.AuthMethod, SecretName: "dns", SecretNamespace: "keys"}}
	m.changeSource(client.DNSSetupInput{Action: "rotate", AuthMethod: "cloudflare-user", Secret: "fixture-key"})
	if m.Profile.SecretName != "" || m.Profile.AuthMethod != "cloudflare-user" {
		t.Fatal("stale source")
	}
	m.changeSource(client.DNSSetupInput{Action: "rollback"})
	m.changeSource(client.DNSSetupInput{Action: "retire"})
	raw, _ := json.Marshal(m)
	if m.Profile.SecretName != "dns" || m.Profile.AuthMethod != in.AuthMethod || m.PreviousSource.Method != "" || strings.Contains(string(raw), "fixture-key") {
		t.Fatal("invalid restored inventory")
	}
}

func TestDNSCloudflareTokenOwner(t *testing.T) {
	in := client.DNSSetupInput{Action: "inspect", Provider: "cloudflare", Target: strings.Repeat("a", 32), Account: strings.Repeat("b", 32), Secret: "fixture-key"}
	for method, path := range map[string]string{"cloudflare-account": "/accounts/" + in.Account, "cloudflare-user": "/user"} {
		in.AuthMethod = method
		tr := cloudflareTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host != "api.cloudflare.com" || r.URL.Path != "/client/v4"+path+"/tokens/verify" || r.Header.Get("Authorization") != "Bearer "+in.Secret {
				t.Fatal("invalid verification request")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"success":true,"result":{"status":"disabled"}}`))}, nil
		})
		if _, e := discoverDNSProviders(t.Context(), in, tr); e == nil || strings.Contains(e.Error(), in.Secret) {
			t.Fatal("disabled token")
		}
	}
}
