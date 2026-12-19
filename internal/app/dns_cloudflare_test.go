package app

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/catalog/externaldns"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

type cloudflareTransport func(*http.Request) (*http.Response, error)

func (f cloudflareTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDNSCloudflareZoneBinding(t *testing.T) {
	const zone = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const account = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	const body = `{"id":"` + zone + `","name":"desk.test","status":"active","account":{"id":"` + account + `","name":"Lab"}}`
	in := client.DNSSetupInput{Id: "cf", Provider: "cloudflare", Secret: "fixture-key", Action: "discover"}
	status := 200
	calls := 0
	transport := cloudflareTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" || r.URL.Scheme != "https" || r.URL.Host != "api.cloudflare.com" || r.Header.Get("Authorization") != "Bearer fixture-key" || strings.Contains(r.URL.String(), in.Secret) {
			t.Fatal("credential boundary")
		}
		payload := ""
		switch r.URL.Path {
		case "/client/v4/zones":
			page := r.URL.Query().Get("page")
			item := body
			if page == "1" {
				item = strings.Replace(body, "active", "pending", 1)
			}
			payload = fmt.Sprintf(`{"success":true,"result":[%s],"result_info":{"page":%s,"total_pages":2}}`, item, page)
		case "/client/v4/zones/" + zone:
			payload = `{"success":true,"result":` + body + `}`
		case "/client/v4/zones/" + zone + "/dns_records":
			payload = `{"success":true,"result":[]}`
		default:
			t.Fatal("unexpected API request")
		}
		if status != 200 {
			payload = in.Secret
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Location": {"https://other.invalid"}}, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})
	list, e := discoverDNSProviders(t.Context(), in, transport)
	if e != nil || len(list) != 1 || list[0].Account != account || calls != 2 {
		t.Fatal(list, e)
	}
	in.Account, in.Target, in.Zone = account, zone, "desk.test"
	for _, action := range []string{"inspect", "connect", "rotate"} {
		in.Action = action
		list, e = discoverDNSProviders(t.Context(), in, transport)
		if e != nil || len(list) != 1 || list[0].Hint == "" {
			t.Fatal(list, e)
		}
	}
	b, e := dnsProfile(in, list, "owner")
	if e != nil || !b.AllowPublic || b.Resolver != "1.1.1.1" {
		t.Fatal(b, e)
	}
	secret := dnsCredential(in, "provider", "owner")
	if len(secret.Data) != 1 || string(secret.Data["CF_API_TOKEN"]) != in.Secret || !*secret.Immutable {
		t.Fatal("credential mapping")
	}
	for _, mutate := range []func(*client.DNSSetupInput){
		func(v *client.DNSSetupInput) { v.Zone = "other.test" },
		func(v *client.DNSSetupInput) { v.Target = "../zones" },
		func(v *client.DNSSetupInput) { v.Account = zone },
		func(v *client.DNSSetupInput) { v.Host = "other.test" },
		func(v *client.DNSSetupInput) { v.AccessKey = "unrelated" },
	} {
		bad := in
		mutate(&bad)
		if _, err := discoverDNSProviders(t.Context(), bad, transport); err == nil {
			t.Fatal("unbound credential accepted")
		}
	}
	for _, status = range []int{302, 403, 429, 500} {
		before := calls
		if _, err := discoverDNSProviders(t.Context(), in, transport); err == nil || strings.Contains(err.Error(), in.Secret) || calls != before+1 {
			t.Fatal("unsafe error or redirect")
		}
	}
}

func TestDNSCloudflareRequiresSignedProfile(t *testing.T) {
	prev, e := externaldns.Release(externaldns.OnboardingDigest)
	if e != nil {
		t.Fatal(e)
	}
	latest, e := externaldns.Load()
	if e != nil {
		t.Fatal(e)
	}
	d := dnsRegistry{cm: &core.ConfigMap{ObjectMeta: meta.ObjectMeta{UID: "desk"}, Data: map[string]string{}}}
	b := DNSBinding{Kind: "external", ID: "cf", Zone: "desk.test", Controller: "cd-dns-cf/external-dns", Namespaces: []string{"cd-dns-cf"}, Labels: map[string]string{dnsOwnerLabel: profileOwner("desk", "cf")}}
	d.added = []DNSBinding{b}
	d.remember(dnsManaged{Profile: client.DNSManagedProfile{Id: "cf", Zone: b.Zone, Provider: "cloudflare"}, Target: strings.Repeat("a", 32), Active: "provider", UIDs: map[string]types.UID{"Namespace": "ns"}})
	plan := dnsSetupPlan{}
	if err := plan.versionProfiles(t.Context(), nil, d, latest, prev, prev); err == nil || !strings.Contains(err.Error(), "cannot run cloudflare") {
		t.Fatal(err)
	}
	if dnsCredential(client.DNSSetupInput{Provider: "unknown"}, "provider", "owner") != nil {
		t.Fatal("unknown provider received credentials")
	}
}

func TestDNSCloudflareRecordVerification(t *testing.T) {
	in := client.DNSSetupInput{Zone: "desk.test", Target: strings.Repeat("a", 32), Account: strings.Repeat("b", 32), TestName: "cd-check-0123456789abcdef.desk.test", Secret: "fixture-key"}
	owner := "cd-test"
	proxied := false
	transport := cloudflareTransport(func(r *http.Request) (*http.Response, error) {
		result := fmt.Sprintf(`{"id":%q,"name":"desk.test","account":{"id":%q},"status":"active"}`, in.Target, in.Account)
		switch name := r.URL.Query().Get("name"); name {
		case in.TestName:
			result = fmt.Sprintf(`[{"type":"A","name":%q,"content":"192.0.2.45","proxied":%t}]`, name, proxied)
		case "k8s.a-" + in.TestName:
			result = fmt.Sprintf(`[{"type":"TXT","name":%q,"content":"heritage=external-dns,external-dns/owner=%s"}]`, name, owner)
		case "":
		default:
			t.Fatal("unexpected search")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"success":true,"result":` + result + `}`))}, nil
	})
	verify := func() error { return verifyCloudflareRecords(t.Context(), transport, in, "cd-test") }
	if err := verify(); err != nil {
		t.Fatal(err)
	}
	owner = "cd-test-other"
	if verify() == nil {
		t.Fatal("wrong TXT owner")
	}
	owner = "cd-test"
	proxied = true
	if verify() == nil {
		t.Fatal("proxied answer accepted")
	}
	proxied = false
	in.TestName = "www.desk.test"
	if verify() == nil {
		t.Fatal("arbitrary record accepted")
	}
}
