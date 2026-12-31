package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/catalog/externaldns"
	"clusterdesk.local/clusterdesk/internal/kube"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/route53"
	"github.com/aws/aws-sdk-go-v2/service/route53/types"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type zonesFake struct{}

func (zonesFake) ListHostedZones(ctx context.Context, in *route53.ListHostedZonesInput, _ ...func(*route53.Options)) (*route53.ListHostedZonesOutput, error) {
	z := types.HostedZone{Name: aws.String("example.org."), Id: aws.String("/hostedzone/Z1234"), Config: &types.HostedZoneConfig{PrivateZone: in.Marker == nil}}
	var next *string
	if in.Marker == nil {
		next = aws.String("second")
	}
	return &route53.ListHostedZonesOutput{HostedZones: []types.HostedZone{z}, IsTruncated: in.Marker == nil, NextMarker: next}, nil
}
func TestDNSProfileAuthority(t *testing.T) {
	choices, e := routeZones(t.Context(), zonesFake{})
	if e != nil || len(choices) != 1 || choices[0].Id != "Z1234" {
		t.Fatal(choices, e)
	}
	in := client.DNSSetupInput{Id: "home", Provider: "route53", Zone: "example.org", Target: "Z1234"}
	b, e := dnsProfile(in, choices, "owner")
	if e != nil || !b.AllowPublic || b.Audience != "public" {
		t.Fatal(b, e)
	}
	in.Zone = "other.org"
	if _, e = dnsProfile(in, choices, "owner"); e == nil {
		t.Fatal("unlisted zone")
	}
	if _, e = joinDNS([]DNSBinding{b}, []DNSBinding{b}); e == nil {
		t.Fatal("duplicate profile")
	}
	if _, e = providerChoices(t.Context(), client.DNSSetupInput{Provider: "unifi", Host: "https://127.0.0.1/path", Secret: "fixture1"}); e == nil {
		t.Fatal("invalid host")
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "fixture1" || r.URL.Path != "/proxy/network/integration/v1/sites" {
			t.Error("invalid UniFi request")
		}
		fmt.Fprint(w, `{"totalCount":1,"data":[{"name":"Home","id":"id1"}]}`)
	}))
	defer server.Close()
	sites, e := unifiSites(t.Context(), server.Client(), client.DNSSetupInput{Host: strings.TrimPrefix(server.URL, "https://"), Secret: "fixture1"})
	if e != nil || len(sites) != 1 || sites[0].Name != "Home" {
		t.Fatal(sites, e)
	}
}

func TestDNSSetupCoreAndInstall(t *testing.T) {
	t.Setenv("CLUSTERDESK_DNS", "")
	f := newCoreFixture()
	delete(f.custom.Data, "clusterdesk-pods.zone")
	delete(f.custom.Data, "clusterdesk-pods.server")
	const base = "/api/v1/namespaces/kube-system/"
	const registry = base + "configmaps/" + dnsRegistryName
	const definitions = "/apis/apiextensions.k8s.io/v1/customresourcedefinitions"
	var created, conflicted bool
	var stored *core.ConfigMap
	writes := []string{}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews" {
			fmt.Fprint(w, `{"kind":"SelfSubjectAccessReview","apiVersion":"authorization.k8s.io/v1","status":{"allowed":true}}`)
			return
		}
		send := func(v any) { json.NewEncoder(w).Encode(v) }
		if r.Method == "GET" {
			switch r.URL.Path {
			case definitions + "/dnsendpoints.externaldns.k8s.io":
				if created {
					fmt.Fprint(w, `{"apiVersion":"apiextensions.k8s.io/v1","kind":"CustomResourceDefinition","metadata":{"name":"dnsendpoints.externaldns.k8s.io","uid":"shared","resourceVersion":"42"}}`)
					return
				}
			case extAPI:
				fmt.Fprint(w, extDiscovery)
				return
			case registry:
				if stored != nil {
					send(stored)
					return
				}
			case base + "configmaps/coredns":
				send(f.main)
				return
			case base + "configmaps/coredns-custom":
				send(f.custom)
				return
			case base + "services/kube-dns":
				send(f.service)
				return
			case "/apis/apps/v1/namespaces/kube-system/deployments/coredns":
				send(f.deploy)
				return
			}
			w.WriteHeader(404)
			return
		}
		writes = append(writes, r.URL.Path)
		switch r.URL.Path {
		case base + "configmaps", registry:
			if created && !conflicted {
				conflicted = true
				stored.ResourceVersion = "8"
				stored.Data["other"] = "keep"
				w.WriteHeader(http.StatusConflict)
				return
			}
			var cm core.ConfigMap
			json.NewDecoder(r.Body).Decode(&cm)
			cm.UID = "registry"
			cm.ResourceVersion = "7"
			stored = &cm
			send(stored)
		case base + "configmaps/coredns-custom":
			var cm core.ConfigMap
			json.NewDecoder(r.Body).Decode(&cm)
			if cm.ResourceVersion != "17" || cm.Data["ad.server"] != "" || r.Method != "PATCH" || cm.UID != f.custom.UID || cm.Data["clusterdesk-pods.zone"] == "" {
				t.Error("unsafe core setup")
			}
			send(cm)
		case definitions:
			if created {
				t.Error("attempted to replace the shared API")
			}
			created = true
			raw, _ := io.ReadAll(r.Body)
			w.Write(raw)
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(403)
		}
	}))
	defer upstream.Close()
	server := &Server{Writes: true, Mode: "local", Cluster: &kube.Connection{Base: upstream.URL}}
	handler := server.Handler()
	post := func(in client.DNSSetupInput, code int) client.DNSSetupState {
		t.Helper()
		body, _ := json.Marshal(in)
		path := "/api/v1/dns/setup"
		if in.Action == "install" || in.Action == "uninstall" || in.Action == "upgrade" || in.Action == "rollbackPackage" {
			path = dnsMarketPath
		}
		r := httptest.NewRequest("POST", "http://localhost"+path, bytes.NewReader(body))
		r.Header.Set("X-ClusterDesk-Request", "1")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("wanted %d got %d: %s", code, w.Code, w.Body.String())
		}
		var state client.DNSSetupState
		json.Unmarshal(w.Body.Bytes(), &state)
		return state
	}
	in := client.DNSSetupInput{Action: "core", Id: "pods", Zone: "pods.home.arpa"}
	in.Ticket = post(in, 200).Ticket
	if in.Ticket == "" || len(writes) > 0 {
		t.Fatal("unreviewed writes")
	}
	post(in, 409)
	in.Confirm = in.Zone
	post(in, 409)
	in.Ticket = ""
	in.Ticket = post(in, 200).Ticket
	post(in, 200)
	if len(writes) != 2 || stored == nil {
		t.Fatal(writes)
	}
	pkg, _ := externaldns.Load()
	in = client.DNSSetupInput{Action: "install", Digest: pkg.Digest}
	// A harmless registry update still invalidates an outstanding review.
	ticket := post(in, 200).Ticket
	if ticket == "" {
		t.Fatal("missing install ticket")
	}
	in.Ticket = ticket
	version := stored.ResourceVersion
	stored.ResourceVersion = "9"
	post(in, 409)
	stored.ResourceVersion = version
	post(in, 409)
	if len(writes) != 2 {
		t.Fatal("stale review reached the writer", writes)
	}
	in.Ticket = ""
	in.Ticket = post(in, 200).Ticket
	// The API was created but a concurrent registry update won. Only a
	// fresh review can register the package, reusing the existing API.
	post(in, 409)
	if !conflicted || stored.Data["package"] != "" || len(writes) != 4 {
		t.Fatal("partial installation reported as installed", writes)
	}
	post(in, 409)
	in.Ticket = ""
	retry := post(in, 200)
	if !strings.Contains(retry.Summary, "reuse") || retry.Ticket == "" {
		t.Fatal("expected a new review of the shared API")
	}
	in.Ticket = retry.Ticket
	if !post(in, 200).Installed || len(writes) != 5 || stored.Data["other"] != "keep" {
		t.Fatal(writes)
	}
	post(in, 409)
	// An installed previous digest must upgrade without uninstalling or
	// recreating the shared API, then roll back to the same reviewed digest.
	const old = "sha256:f715a7545b7b0188b98ed391162562a26e1ca9ac9b604fa86ea084ed56aec67b"
	change := func(action, digest string) {
		t.Helper()
		in := client.DNSSetupInput{Action: action, Digest: digest, Zone: "ExternalDNS"}
		review := post(in, 200)
		if review.Ticket == "" || review.TargetDigest != digest {
			t.Fatal(review)
		}
		in.Ticket = review.Ticket
		in.Confirm = "ExternalDNS"
		post(in, 200)
		if stored.Data["package"] != digest || stored.Data["other"] != "keep" || stored.Data["profiles"] == "" {
			t.Fatal("registry not preserved")
		}
		post(in, 409)
	}
	undo := client.DNSSetupInput{Action: "rollbackPackage", Digest: old, Zone: "ExternalDNS"}
	post(undo, 409)
	stored.Data["package"] = old
	post(client.DNSSetupInput{Action: "upgrade", Digest: old, Zone: "ExternalDNS"}, 409)
	change("upgrade", pkg.Digest)
	change("rollbackPackage", old)
	change("upgrade", pkg.Digest)
	in = client.DNSSetupInput{Action: "uninstall", Digest: pkg.Digest, Zone: "ExternalDNS", Confirm: "ExternalDNS"}
	in.Ticket = post(in, 200).Ticket
	if post(in, 200).Installed || stored.Data["package"] != "" || stored.Data["profiles"] == "" {
		t.Fatal("lost enrollment")
	}
}

func TestDNSSetupBothProviders(t *testing.T) {
	pkg, e := externaldns.Load()
	if e != nil {
		t.Fatal(e)
	}
	for _, provider := range []string{"unifi", "route53"} {
		t.Run(provider, func(t *testing.T) {
			var deployment apps.Deployment
			writes := []string{}
			exists := false
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Path == "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews" {
					fmt.Fprint(w, `{"kind":"SelfSubjectAccessReview","apiVersion":"authorization.k8s.io/v1","status":{"allowed":true}}`)
					return
				}
				if r.Method == "GET" {
					switch r.URL.Path {
					case extAPI:
						fmt.Fprint(w, extDiscovery)
					case "/api/v1/namespaces/cd-dns-home":
						if !exists {
							w.WriteHeader(404)
							return
						}
						fmt.Fprint(w, `{"metadata":{"uid":"ns1"}}`)
					case "/apis/apps/v1/deployments":
						fmt.Fprint(w, `{"items":[]}`)
					case extAPI + "/namespaces/cd-dns-home/dnsendpoints":
						fmt.Fprint(w, `{"apiVersion":"externaldns.k8s.io/v1alpha1","kind":"DNSEndpointList","items":[]}`)
					default:
						t.Error(r.URL.Path)
						w.WriteHeader(403)
					}
					return
				}
				raw, _ := io.ReadAll(r.Body)
				if r.URL.Query().Get("dryRun") == "All" {
					w.Write(raw)
					return
				}
				if bytes.Contains(raw, []byte("fixture-secret")) {
					t.Error("credential in plaintext object")
				}
				writes = append(writes, r.URL.Path)
				if r.URL.Path == "/api/v1/namespaces" {
					exists = true
					fmt.Fprint(w, `{"metadata":{"uid":"ns1"}}`)
					return
				}
				if strings.HasSuffix(r.URL.Path, "/deployments") {
					if e := json.Unmarshal(raw, &deployment); e != nil {
						t.Error(e)
					}
				}
				var obj map[string]any
				json.Unmarshal(raw, &obj)
				obj["metadata"].(map[string]any)["uid"] = "owned"
				json.NewEncoder(w).Encode(obj)
			}))
			defer up.Close()
			d := dnsRegistry{cm: &core.ConfigMap{ObjectMeta: meta.ObjectMeta{Namespace: coreNS, Name: dnsRegistryName, UID: "uid", ResourceVersion: "7"}, Data: map[string]string{}}}
			c := kube.NewClients(up.URL, up.Client())
			in := client.DNSSetupInput{Provider: provider, Id: "home", Target: "Z1", Zone: "example.org", Host: "console.lan", Resolver: "192.168.1.1", Secret: "fixture-secret"}
			plan := dnsSetupPlan{result: client.DNSSetupState{Choices: []client.DNSProviderChoice{{Id: "Z1", Name: "example.org"}}}}
			if e := plan.connect(t.Context(), c, d, nil, pkg, in); e != nil {
				t.Fatal(e)
			}
			if len(writes) > 0 {
				t.Fatal("wrote during review")
			}
			if e := plan.apply(); e != nil {
				t.Fatal(e, writes)
			}
			if len(writes) != 7 || deployment.Spec.Template.Spec.ServiceAccountName != "external-dns" {
				t.Fatal(writes)
			}
			var controller externalController
			controller.parse(&deployment.Spec.Template.Spec.Containers[0])
			if controller.problem != "" || controller.namespace != "cd-dns-home" || !controller.accepts("example.org") {
				t.Fatal(controller)
			}
			if e := plan.connect(t.Context(), c, d, nil, pkg, in); e == nil {
				t.Fatal("existing namespace accepted")
			}
		})
	}
}

func TestDNSSetupDeniesAndRedacts(t *testing.T) {
	t.Setenv("CLUSTERDESK_DNS", "")
	calls := 0
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method == "GET" {
			w.WriteHeader(404)
			return
		}
		if r.URL.Path != "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews" {
			t.Error("write after denied review")
		}
		w.WriteHeader(403)
		fmt.Fprint(w, "PRIVATE")
	}))
	defer up.Close()
	for _, tc := range []struct {
		writes, header bool
		wantCalls      int
	}{{false, true, 0}, {true, false, 0}, {true, true, 2}} {
		s := &Server{Mode: "local", Writes: tc.writes, Cluster: &kube.Connection{Base: up.URL}}
		r := httptest.NewRequest("POST", "http://localhost/api/v1/dns/setup", strings.NewReader(`{"action":"core"}`))
		if tc.header {
			r.Header.Set("X-ClusterDesk-Request", "1")
		}
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		if w.Code != 403 || strings.Contains(w.Body.String(), "PRIVATE") || calls != tc.wantCalls {
			t.Fatal(tc, w.Code, w.Body.String(), calls)
		}
	}
}

func TestDNSConsoleBeforeCredentials(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "" || r.Method != "GET" || r.URL.Path != "/proxy/network/integration/v1/sites" {
			t.Error("unexpected preflight")
		}
		w.WriteHeader(401)
	}))
	defer srv.Close()
	c, e := checkConsole(t.Context(), srv.Client(), strings.TrimPrefix(srv.URL, "https://"))
	if e != nil || len(c) != 1 {
		t.Fatal("trusted console must prompt for a key", e)
	}
}

func TestDNSSiteAccessAndHints(t *testing.T) {
	response := `{"data":[{"domain":"nas.home.example"},{"domain":"router.home.example"}]}`
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/proxy/network/integration/v1/sites/id1/dns/policies" || r.Header.Get("X-API-Key") != "fixture1" {
			t.Error("unexpected site request")
		}
		fmt.Fprint(w, response)
	}))
	defer srv.Close()
	in := client.DNSSetupInput{Action: "inspect", Provider: "unifi", Target: "id1", Host: strings.TrimPrefix(srv.URL, "https://"), Secret: "fixture1"}
	sites := []client.DNSProviderChoice{{Id: "id1", Name: "Home"}}
	check := func(want string) {
		t.Helper()
		c, e := inspectSite(t.Context(), srv.Client(), in, sites)
		if e != nil || len(c) != 1 || c[0].Suffix != want {
			t.Fatal("unexpected hint", e, c)
		}
	}
	check("home.example")
	response = `{"data":[{"domain":"a.home.example"},{"domain":"b.other.example"}]}`
	check("")
	response = `{"data":[]}`
	check("")
	response = `{"error":"denied"}`
	if _, e := inspectSite(t.Context(), srv.Client(), in, sites); e == nil {
		t.Fatal("accepted denial")
	}
	in.Target = "id2"
	if _, e := inspectSite(t.Context(), srv.Client(), in, sites); e == nil {
		t.Fatal("unlisted site")
	}
}
