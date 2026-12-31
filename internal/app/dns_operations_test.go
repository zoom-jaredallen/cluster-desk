package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

func TestDNSOperationBoundaries(t *testing.T) {
	f := newCoreFixture()
	upstream, writes := f.upstream(t)
	s := &Server{Mode: "managed", Managed: &Managed{allAdmins: true, namespaces: []string{"lab"}}, Writes: true, Cluster: &kube.Connection{Base: upstream.URL}}
	routes := map[string]func(http.ResponseWriter, *http.Request, *http.Client) error{}
	s.registerDNS(func(pattern string, write bool, fn func(http.ResponseWriter, *http.Request, *http.Client) error) {
		routes[pattern] = fn
	})
	if len(routes) != 9 {
		t.Fatal("unexpected DNS route count", len(routes))
	}
	config := func(mode string) {
		b := coreTestZone().binding
		b.Mode = mode
		data, _ := json.Marshal([]DNSBinding{b})
		t.Setenv("CLUSTERDESK_DNS", string(data))
	}
	config("direct")
	var mu sync.Mutex
	var calls []string
	h := &http.Client{Transport: evidenceTransport(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		calls = append(calls, r.Method+" "+r.URL.Path)
		mu.Unlock()
		return upstream.Client().Transport.RoundTrip(r)
	})}
	admin := principal{"owner", "administrator"}
	send := func(user principal, method, route string, body any) (*httptest.ResponseRecorder, *activityWriter) {
		raw, _ := json.Marshal(body)
		if b, ok := body.([]byte); ok {
			raw = b
		}
		r := httptest.NewRequest(method, "/api/v1/"+route, bytes.NewReader(raw))
		r = r.WithContext(context.WithValue(r.Context(), principalKey{}, user))
		rec := httptest.NewRecorder()
		w := &activityWriter{ResponseWriter: rec}
		key, _, _ := strings.Cut(method+" "+r.URL.Path, "?")
		if err := routes[key](w, r, h); err != nil {
			fail(w, err)
		}
		return rec, w
	}
	check := func(user principal, method, route string, body any, code int) *httptest.ResponseRecorder {
		t.Helper()
		rec, _ := send(user, method, route, body)
		if rec.Code != code {
			t.Fatalf("%s %s got %d want %d", method, route, rec.Code, code)
		}
		return rec
	}
	for key := range routes {
		method, path, _ := strings.Cut(key, " ")
		check(principal{"viewer", "viewer"}, method, strings.TrimPrefix(path, "/api/v1/"), nil, 403)
	}
	if len(calls) != 0 {
		t.Fatal("denial reached provider")
	}
	reader := principal{"reader", "operator"}
	check(reader, "GET", "dns/destinations", nil, 200)
	check(reader, "GET", "dns/records?destination=pods&namespace=lab", nil, 403)
	for _, path := range []string{"dns/setup", "marketplace/external-dns"} {
		check(admin, "GET", path, nil, 200)
		check(admin, "POST", path, []byte("{"), 400)
	}
	check(admin, "GET", "dns/destinations", nil, 200)
	check(admin, "GET", "dns/records?destination=pods", nil, 200)
	check(admin, "GET", "dns/records?destination=pods&cursor=1&cursor=2", nil, 400)
	check(admin, "POST", "dns/lookup", client.DNSQuery{Destination: "missing"}, 422)
	check(admin, "POST", "dns/review", []byte("{"), 400)
	check(admin, "POST", "dns/apply", []byte("{"), 400)
	review := func() client.DNSApply {
		t.Helper()
		calls = nil
		rec, audit := send(admin, "POST", "dns/review", coreIntent())
		var preview client.DNSReview
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &preview) != nil || preview.Mode != "direct" || preview.Ticket == "" {
			t.Fatalf("direct review failed %d", rec.Code)
		}
		if audit.action != "create" || audit.resource != "pods/build.pods.home.arpa" || audit.scope != "" {
			t.Fatal("incorrect audit scope")
		}
		if !slices.Equal(calls, []string{
			"GET /api/v1/namespaces/kube-system/configmaps/clusterdesk-dns-profiles",
			"GET /api/v1/namespaces/kube-system/configmaps/coredns-custom",
			"GET /api/v1/namespaces/kube-system/services/kube-dns",
			"GET /api/v1/namespaces/kube-system/configmaps/coredns",
			"GET /apis/apps/v1/namespaces/kube-system/deployments/coredns",
			"POST /apis/authorization.k8s.io/v1/selfsubjectaccessreviews",
		}) {
			t.Fatalf("review requests changed: %v", calls)
		}
		return client.DNSApply{Ticket: preview.Ticket, Confirm: preview.Confirm}
	}
	ticket := review()
	check(principal{"other", "administrator"}, "POST", "dns/apply", ticket, 409)
	check(admin, "POST", "dns/apply", ticket, 409)
	ticket = review()
	wrong := ticket
	wrong.Confirm = "not the requested name"
	check(admin, "POST", "dns/apply", wrong, 409)
	check(admin, "POST", "dns/apply", ticket, 409)
	ticket = review()
	check(reader, "POST", "dns/apply", ticket, 403)
	config("git")
	check(admin, "POST", "dns/apply", ticket, 409)
	rec := check(admin, "POST", "dns/review", coreIntent(), 200)
	var git client.DNSReview
	if json.Unmarshal(rec.Body.Bytes(), &git) != nil || git.Ticket != "" || git.Mode != "git" {
		t.Fatal("Git review produced direct authority")
	}
	config("direct")
	if len(writes) != 0 {
		t.Fatal("mutation before authorized apply")
	}
	ticket = review()
	codes := make(chan int, 2)
	for range 2 {
		go func() { rec, _ := send(admin, "POST", "dns/apply", ticket); codes <- rec.Code }()
	}
	status := []int{<-codes, <-codes}
	slices.Sort(status)
	if status[0] != 200 || status[1] != 409 || len(writes) != 1 {
		t.Fatal("concurrent redemption", status, len(writes))
	}
	check(admin, "POST", "dns/apply", ticket, 409)
	if len(writes) != 1 {
		t.Fatal("replayed mutation")
	}
}

func TestDNSLookupBudget(t *testing.T) {
	g := newDNSGrants()
	for range 60 {
		if !g.allowLookup() {
			t.Fatal("throttled early")
		}
	}
	if g.allowLookup() {
		t.Fatal("limit ignored")
	}
	g.last = time.Now().Add(-time.Minute)
	if !g.allowLookup() {
		t.Fatal("window did not reset")
	}
}

func TestDNSLookupDeadlineAndThrottle(t *testing.T) {
	ctx, cancel := context.WithDeadline(context.Background(), time.Unix(1, 0))
	defer cancel()
	op := dnsOperation{grants: newDNSGrants(), bindings: []DNSBinding{{ID: "lab", Kind: "external", Zone: "home.arpa", Resolver: "192.0.2.1"}}}
	query, _ := json.Marshal(client.DNSQuery{Destination: "lab", Name: "www.home.arpa", Type: "A"})
	lookup := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequestWithContext(ctx, "POST", "/api/v1/dns/lookup", bytes.NewReader(query))
		if err := op.lookup(w, r); err != nil {
			fail(w, err)
		}
		return w
	}
	w := lookup()
	var answer client.DNSAnswer
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &answer) != nil || answer.Status != "timeout" || len(answer.Values) != 0 {
		t.Fatalf("expected no records on timeout, got %d %s", w.Code, answer.Status)
	}
	for range 59 {
		op.grants.allowLookup()
	}
	if w := lookup(); w.Code != 429 {
		t.Fatalf("expected lookup throttle, got %d", w.Code)
	}
}
