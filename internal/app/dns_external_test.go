package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

const extAPI = "/apis/externaldns.k8s.io/v1alpha1"
const extDiscovery = `{"groupVersion":"externaldns.k8s.io/v1alpha1","resources":[{"name":"dnsendpoints","kind":"DNSEndpoint","namespaced":true,"verbs":["get","list","watch","create","patch","delete"]},{"name":"dnsendpoints/status","kind":"DNSEndpoint","namespaced":true,"verbs":["update"]}]}`

type extFixture struct {
	forbidden, occupied                                 bool
	writeCode                                           int
	c                                                   *kube.Clients
	b                                                   DNSBinding
	in                                                  client.DNSIntent
	args, other                                         []string
	services, ingresses, endpoints, discovery, revision string
	deny, next                                          string
	writes                                              []string
}

func newExt(t *testing.T) *extFixture {
	t.Helper()
	f := &extFixture{
		b:         DNSBinding{ID: "lan", Kind: "external", Zone: "example.test", Audience: "private", Mode: "direct", Exclusive: true, Controller: "dns/controller", Namespaces: []string{"apps"}, Labels: map[string]string{"publish": "lan"}, Types: []string{"A"}, Resolver: "192.0.2.1"},
		in:        client.DNSIntent{Destination: "lan", Action: "create", Namespace: "apps", Name: "web.example.test", Type: "A", Ttl: 300, Values: []string{"192.0.2.10"}},
		args:      []string{"--source=service", "--source=ingress", "--source=crd", "--provider=webhook", "--webhook-provider-url=https://PRIVATE.invalid", "--annotation-prefix=external-dns.alpha.kubernetes.io/", "--policy=upsert-only", "--registry=txt", "--txt-owner-id=lan", "--txt-prefix=lan.", "--domain-filter=example.test", "--label-filter=publish=lan,!skip", "--managed-record-types=A"},
		discovery: extDiscovery, revision: "3",
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == f.deny {
			http.Error(w, "PRIVATE", 403)
			return
		}
		if r.URL.Path == "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews" {
			var q struct {
				Spec struct {
					ResourceAttributes struct{ Namespace, Resource, Group, Verb, Name string }
				}
			}
			if json.NewDecoder(r.Body).Decode(&q) != nil {
				t.Error("invalid review")
			}
			a := q.Spec.ResourceAttributes
			if a.Group != "externaldns.k8s.io" || a.Resource != "dnsendpoints" || a.Namespace != "apps" || a.Verb != map[string]string{"create": "create", "update": "patch", "delete": "delete"}[f.in.Action] || a.Name != f.in.SourceName {
				t.Errorf("wrong access review %+v", a)
			}
			fmt.Fprintf(w, `{"apiVersion":"authorization.k8s.io/v1","kind":"SelfSubjectAccessReview","status":{"allowed":%t}}`, !f.forbidden)
			return
		}
		if r.Method == "GET" && strings.HasPrefix(r.URL.Path, extAPI+"/namespaces/apps/dnsendpoints/clusterdesk-") {
			if f.occupied {
				fmt.Fprint(w, `{"apiVersion":"externaldns.k8s.io/v1alpha1","kind":"DNSEndpoint","metadata":{"name":"foreign"}}`)
			} else {
				http.NotFound(w, r)
			}
			return
		}
		if r.Method != "GET" {
			if f.writeCode != 0 {
				w.WriteHeader(f.writeCode)
				fmt.Fprint(w, `{"message":"PRIVATE"}`)
				return
			}
			data, _ := io.ReadAll(r.Body)
			f.writes = append(f.writes, r.Method+" "+r.URL.Path+" "+string(data))
			fmt.Fprint(w, `{"apiVersion":"externaldns.k8s.io/v1alpha1","kind":"DNSEndpoint","metadata":{"name":"ok"}}`)
			return
		}
		switch r.URL.Path {
		case "/apis/apps/v1/namespaces/dns/deployments/controller", "/apis/apps/v1/namespaces/dns/deployments/other":
			name, args := "controller", f.args
			if strings.HasSuffix(r.URL.Path, "/other") {
				name, args = "other", f.other
			}
			data, _ := json.Marshal(args)
			fmt.Fprintf(w, `{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"namespace":"dns","name":%q,"uid":"controller","resourceVersion":%q,"generation":1},"spec":{"replicas":1,"template":{"spec":{"containers":[{"name":"external-dns","args":%s,"env":[{"name":"AWS_SECRET_ACCESS_KEY","value":"PRIVATE"}]},{"name":"webhook","args":["--secret=PRIVATE"]}]}}},"status":{"observedGeneration":1,"replicas":1,"updatedReplicas":1,"availableReplicas":1,"readyReplicas":1}}`, name, f.revision, data)
		case "/apis/kustomize.toolkit.fluxcd.io/v1/namespaces/delivery/kustomizations/git":
			fmt.Fprintf(w, `{"apiVersion":"kustomize.toolkit.fluxcd.io/v1","kind":"Kustomization","metadata":{"name":"git","namespace":"delivery","uid":"k","resourceVersion":"3","generation":1},"status":{"lastAppliedRevision":"main@sha1:abc","inventory":{"entries":[{"id":"apps_%s_externaldns.k8s.io_DNSEndpoint"}]}}}`, f.in.SourceName)
		case extAPI:
			fmt.Fprint(w, f.discovery)
		case "/api/v1/services", "/api/v1/namespaces/apps/services":
			fmt.Fprintf(w, `{"apiVersion":"v1","kind":"ServiceList","metadata":{"continue":%q},"items":[%s]}`, f.next, f.services)
		case "/apis/networking.k8s.io/v1/ingresses", "/apis/networking.k8s.io/v1/namespaces/apps/ingresses":
			fmt.Fprintf(w, `{"apiVersion":"networking.k8s.io/v1","kind":"IngressList","items":[%s]}`, f.ingresses)
		case extAPI + "/dnsendpoints", extAPI + "/namespaces/apps/dnsendpoints":
			fmt.Fprintf(w, `{"apiVersion":"externaldns.k8s.io/v1alpha1","kind":"DNSEndpointList","items":[%s]}`, f.endpoints)
		default:
			t.Errorf("unexpected request %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	f.c = kube.NewClients(s.URL, s.Client())
	return f
}
func (f *extFixture) read(t *testing.T, in *client.DNSIntent) dnsSnapshot {
	t.Helper()
	s, err := dnsExternal(t.Context(), f.c, f.b, []DNSBinding{f.b}, in)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func TestDNSExternalInventoryWithoutCRD(t *testing.T) {
	f := newExt(t)
	f.args = append(f.args[:2], f.args[3:]...)
	f.services = `{"metadata":{"uid":"s","resourceVersion":"1","namespace":"other","name":"svc","labels":{"publish":"lan"},"annotations":{"external-dns.alpha.kubernetes.io/hostname":"Web.EXAMPLE.test.,outside.test","external-dns.alpha.kubernetes.io/ttl":"120"}},"spec":{"type":"LoadBalancer"},"status":{"loadBalancer":{"ingress":[{"ip":"192.0.2.20"}]}}}`
	f.ingresses = `{"metadata":{"uid":"i","resourceVersion":"1","namespace":"other","name":"ing","labels":{"publish":"lan","kustomize.toolkit.fluxcd.io/name":"apps"}},"spec":{"rules":[{"host":"admin.example.test"}]},"status":{"loadBalancer":{"ingress":[{"ip":"192.0.2.21"}]}}}`
	s := f.read(t, nil)
	if s.Destination.CanReview || !s.Destination.CanLookup || !strings.Contains(s.Destination.Message, "--source=crd") || len(s.Records) != 2 || strings.Contains(fmt.Sprint(s), "PRIVATE") {
		t.Fatalf("%+v", s)
	}
	for _, r := range s.Records {
		if r.Editable || len(r.Values) != 1 || r.SourceKind == "Service" && (r.Name != "web.example.test" || r.Ttl != 120) || r.SourceKind == "Ingress" && r.Owner != "Flux" {
			t.Fatalf("%+v", r)
		}
	}
}
func TestDNSExternalGitAndControllerIsolation(t *testing.T) {
	f := newExt(t)
	f.b.Mode = "git"
	f.b.Exclusive = false
	other := f.b
	other.ID = "public"
	other.Audience = "public"
	other.Controller = "dns/other"
	other.Labels = map[string]string{"publish": "public"}
	f.other = strings.Fields(strings.ReplaceAll(strings.Join(f.args, " "), "publish=lan", "publish=public"))
	all := []DNSBinding{f.b, other}
	s, err := dnsExternal(t.Context(), f.c, f.b, all, &f.in)
	if err != nil || s.Execute != nil || s.Review.Mode != "git" || !strings.Contains(s.Review.Fragment, "web.example.test") || strings.Contains(fmt.Sprint(s), "PRIVATE") {
		t.Fatalf("%+v %v", s, err)
	}
	f.other = f.args
	if _, err = dnsExternal(t.Context(), f.c, f.b, all, &f.in); err == nil || len(f.writes) != 0 {
		t.Fatal("overlapping controller selected")
	}
}
func TestDNSExternalDirectLifecycle(t *testing.T) {
	f := newExt(t)
	s := f.read(t, &f.in)
	if s.Execute == nil || s.Bind == "" || s.Review.Mode != "direct" || len(f.writes) != 0 {
		t.Fatal("unsafe review")
	}
	f.revision = "4"
	if f.read(t, &f.in).Bind == s.Bind {
		t.Fatal("controller revision ignored")
	}
	if err := s.Execute(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(f.writes) != 1 || !strings.HasPrefix(f.writes[0], "POST "+extAPI+"/namespaces/apps/dnsendpoints ") {
		t.Fatal(f.writes)
	}
	var o map[string]any
	if err := json.Unmarshal([]byte(strings.SplitN(f.writes[0], " ", 3)[2]), &o); err != nil {
		t.Fatal(err)
	}
	m := o["metadata"].(map[string]any)
	m["uid"] = "endpoint"
	m["resourceVersion"] = "5"
	m["annotations"].(map[string]any)["unrelated"] = "PRIVATE"
	m["managedFields"] = []any{map[string]any{"manager": "clusterdesk-dns", "operation": "Update", "fieldsType": "FieldsV1", "fieldsV1": map[string]any{"f:spec": map[string]any{"f:endpoints": map[string]any{}}}}}
	ep := o["spec"].(map[string]any)["endpoints"].([]any)[0].(map[string]any)
	ep["futureField"] = "PRIVATE"
	save := func() { data, _ := json.Marshal(o); f.endpoints = string(data) }
	save()
	f.in.Action = "update"
	f.in.UID = "endpoint"
	f.in.Revision = "5"
	f.in.SourceName = m["name"].(string)
	f.in.Values = []string{"192.0.2.12"}
	s = f.read(t, &f.in)
	if !strings.Contains(s.Review.Before, "192.0.2.10") || strings.Contains(fmt.Sprint(s.Review), "PRIVATE") {
		t.Fatal(s.Review)
	}
	if err := s.Execute(t.Context()); err != nil {
		t.Fatal(err)
	}
	patch := f.writes[1]
	if !strings.HasPrefix(patch, "PATCH ") || strings.Count(patch, `"op":"test"`) < 4 || !strings.Contains(patch, "/metadata/uid") || !strings.Contains(patch, "/metadata/resourceVersion") || !strings.Contains(patch, "/spec/endpoints/0/targets") || strings.Contains(patch, "PRIVATE") {
		t.Fatal(patch)
	}
	f.in.Action = "delete"
	f.in.Values = []string{"192.0.2.10"}
	s = f.read(t, &f.in)
	if !strings.Contains(s.Review.Warning, "remain") || s.Review.Confirm != f.in.Name {
		t.Fatal(s.Review)
	}
	if err := s.Execute(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(f.writes[2], "DELETE ") || !strings.Contains(f.writes[2], `"preconditions":{"uid":"endpoint","resourceVersion":"5"}`) {
		t.Fatal(f.writes)
	}
	original := f.endpoints
	for _, mutate := range []func(map[string]any){
		func(m map[string]any) { delete(m, "managedFields") },
		func(m map[string]any) { m["labels"].(map[string]any)["kustomize.toolkit.fluxcd.io/name"] = "git" },
		func(m map[string]any) { m["resourceVersion"] = "6" },
		func(m map[string]any) { m["uid"] = "replacement" },
	} {
		o = nil
		if err := json.Unmarshal([]byte(original), &o); err != nil {
			t.Fatal(err)
		}
		mutate(o["metadata"].(map[string]any))
		save()
		if _, err := dnsExternal(t.Context(), f.c, f.b, nil, &f.in); err == nil {
			t.Fatal("unsafe edit")
		}
	}
}
func TestDNSExternalFailClosed(t *testing.T) {
	for name, change := range map[string]func(*extFixture){
		"incomplete registration":     func(f *extFixture) { f.b.Exclusive = false },
		"public":                      func(f *extFixture) { f.b.Audience = "public" },
		"denied":                      func(f *extFixture) { f.deny = "/api/v1/services" },
		"occupied object":             func(f *extFixture) { f.occupied = true },
		"missing discovery":           func(f *extFixture) { f.discovery = "{}" },
		"repeated page":               func(f *extFixture) { f.next = "more" },
		"excluded selector":           func(f *extFixture) { f.b.Labels["skip"] = "yes" },
		"excluded name":               func(f *extFixture) { f.args = append(f.args, "--exclude-domains=web.example.test") },
		"unsupported target template": func(f *extFixture) { f.args = append(f.args, "--fqdn-target-template=PRIVATE") },
		"unsupported template":        func(f *extFixture) { f.args = append(f.args, "--fqdn-template=PRIVATE") },
		"unsupported source":          func(f *extFixture) { f.args = append(f.args, "--source=gateway-httproute") },
		"wrong scope":                 func(f *extFixture) { f.in.Namespace = "other" },
		"other namespace ingress": func(f *extFixture) {
			f.ingresses = `{"metadata":{"uid":"i","resourceVersion":"2","name":"ing","namespace":"other","labels":{"publish":"lan"}},"spec":{"rules":[{"host":"WEB.example.test"}]}}`
		},
		"hidden TXT collision": func(f *extFixture) {
			f.endpoints = `{"apiVersion":"externaldns.k8s.io/v1alpha1","kind":"DNSEndpoint","metadata":{"uid":"i","resourceVersion":"2","name":"txt","namespace":"other","labels":{"publish":"lan"}},"spec":{"endpoints":[{"dnsName":"web.example.test","recordType":"TXT","targets":["PRIVATE"]}]}}`
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newExt(t)
			change(f)
			s, err := dnsExternal(t.Context(), f.c, f.b, nil, &f.in)
			if err == nil || strings.Contains(fmt.Sprint(s, err), "PRIVATE") || len(f.writes) > 0 {
				t.Fatalf("%+v %v", s, err)
			}
		})
	}
	f := newExt(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := dnsExternal(ctx, f.c, f.b, nil, &f.in); err == nil {
		t.Fatal("cancellation ignored")
	}
}

func TestDNSExternalPermissionAndWriteErrors(t *testing.T) {
	f := newExt(t)
	f.forbidden = true
	_, err := dnsExternal(t.Context(), f.c, f.b, nil, &f.in)
	var denied *kube.Error
	if !errors.As(err, &denied) || denied.Code != 403 {
		t.Fatalf("denial = %v", err)
	}
	f.forbidden = false
	s := f.read(t, &f.in)
	for _, code := range []int{403, 409, 500} {
		f.writeCode = code
		err = s.Execute(t.Context())
		if err == nil || strings.Contains(err.Error(), "PRIVATE") {
			t.Fatalf("write error = %v", err)
		}
	}
}
func TestDNSExternalAliasCycle(t *testing.T) {
	f := newExt(t)
	f.b.Types = []string{"CNAME"}
	f.args = append(f.args, "--managed-record-types=CNAME")
	f.in.Type = "CNAME"
	f.in.Values = []string{"other.example.test."}
	f.read(t, &f.in)
	f.endpoints = `{"apiVersion":"externaldns.k8s.io/v1alpha1","kind":"DNSEndpoint","metadata":{"uid":"i","resourceVersion":"2","name":"alias","namespace":"other","labels":{"publish":"lan"}},"spec":{"endpoints":[{"dnsName":"other.example.test","recordType":"CNAME","targets":["Web.EXAMPLE.test."]}]}}`
	if _, err := dnsExternal(t.Context(), f.c, f.b, nil, &f.in); err == nil {
		t.Fatal("alias cycle accepted")
	}
}

func TestDNSExternalGitEditUsesOnlyOwnedFields(t *testing.T) {
	f := newExt(t)
	f.b.Mode = "git"
	f.b.GitURL = "https://example.test/source"
	f.forbidden = true
	create := f.read(t, &f.in)
	_, body, ok := strings.Cut(create.Review.Fragment, "\n")
	var obj map[string]any
	if !ok || json.Unmarshal([]byte(body), &obj) != nil {
		t.Fatal("expected a standalone manifest after the prior-state comment")
	}
	m := obj["metadata"].(map[string]any)
	m["uid"] = "id"
	m["resourceVersion"] = "81"
	labels := m["labels"].(map[string]any)
	labels["kustomize.toolkit.fluxcd.io/name"] = "git"
	labels["kustomize.toolkit.fluxcd.io/namespace"] = "delivery"
	m["annotations"].(map[string]any)["sensitive"] = "PRIVATE"
	data, _ := json.Marshal(obj)
	f.endpoints = string(data)
	f.in.Action = "update"
	f.in.UID = "id"
	f.in.Revision = "81"
	f.in.SourceName = m["name"].(string)
	f.in.Values = []string{"192.0.2.55"}
	s := f.read(t, &f.in)
	if s.Execute != nil || len(f.writes) != 0 || s.Review.GitURL != f.b.GitURL || strings.Contains(s.Review.Fragment, "PRIVATE") || !strings.Contains(s.Review.Fragment, "192.0.2.55") || !strings.Contains(s.Review.Fragment, "192.0.2.10") || !strings.Contains(s.Review.Fragment, "81") || !strings.Contains(s.Review.Fragment, "main@sha1:abc") {
		t.Fatalf("%+v", s.Review)
	}
}

func TestDNSHeadlessExplicitTarget(t *testing.T) {
	f := newExt(t)
	f.services = `{"metadata":{"uid":"s","resourceVersion":"1","namespace":"other","name":"svc","labels":{"publish":"lan"},"annotations":{"external-dns.alpha.kubernetes.io/hostname":"existing.example.test","external-dns.alpha.kubernetes.io/target":"192.0.2.77"}},"spec":{"type":"ClusterIP","clusterIP":"None"}}`
	x := f.read(t, &f.in)
	if !x.Destination.CanReview || len(x.Records) != 1 || x.Records[0].Values[0] != "192.0.2.77" {
		t.Fatalf("explicit target blocked: %+v", x.Destination)
	}
	f.services = strings.Replace(f.services, "192.0.2.77", "", 1)
	if f.read(t, nil).Destination.CanReview {
		t.Fatal("unresolved per-pod names allowed")
	}
}

func TestDNSScopedInventory(t *testing.T) {
	f := newExt(t)
	f.services = `{"metadata":{"uid":"s","resourceVersion":"1","namespace":"apps","name":"svc","labels":{"publish":"lan"},"annotations":{"external-dns.alpha.kubernetes.io/hostname":"web.example.test"}},"spec":{"type":"LoadBalancer"},"status":{"loadBalancer":{"ingress":[{"ip":"192.0.2.20"}]}}}`
	f.deny = "/api/v1/services"
	s := &Server{Mode: "managed", Managed: &Managed{namespaces: []string{"apps", "not-enrolled"}}}
	r := httptest.NewRequest("GET", "/", nil)
	r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{actor: "u", role: "operator"}))
	if !s.dnsReader(r) || s.dnsAdmin(r) {
		t.Fatal("incorrect role")
	}
	for _, ns := range []string{"", "apps", "other", "not-enrolled"} {
		result, err := s.dnsScopedPage(r, f.c, f.b, dnsRecordQuery{namespace: ns, complete: true})
		if ns != "apps" {
			if err == nil {
				t.Fatal("accepted", ns)
			}
			continue
		}
		if err != nil || len(result.Items) != 1 || result.Items[0].Editable || result.Items[0].Namespace != "apps" || len(result.Warnings) > 0 {
			t.Fatal(result, err)
		}
	}
	f.b.Kind = "core"
	if _, err := s.dnsScopedPage(r, f.c, f.b, dnsRecordQuery{namespace: "apps"}); err == nil {
		t.Fatal("exposed pod zone")
	}
	r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{actor: "u", role: "viewer"}))
	if s.dnsReader(r) {
		t.Fatal("viewer had access")
	}
}
func TestDNSDiscoveryProjection(t *testing.T) {
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/apis/apps/v1/namespaces/kube-system/deployments/coredns":
			fmt.Fprint(w, `{"metadata":{"name":"coredns"}}`)
		case "/apis/apps/v1/deployments":
			if r.URL.Query().Get("labelSelector") != "app.kubernetes.io/name=external-dns" || r.URL.Query().Get("limit") != "100" {
				t.Error("unbounded discovery")
			}
			fmt.Fprint(w, `{"items":[{"metadata":{"name":"public","namespace":"dns","annotations":{"ignore":"PRIVATE"}}}]}`)
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer h.Close()
	got := strings.Join(dnsDiscover(t.Context(), kube.NewClients(h.URL, h.Client())), " ")
	if strings.Contains(got, "PRIVATE") || !strings.Contains(got, "dns/public") || !strings.Contains(got, "CoreDNS") {
		t.Fatal(got)
	}
}
