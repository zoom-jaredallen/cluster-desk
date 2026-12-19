package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/catalog/externaldns"
	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
)

// A lost write response must leave a recoverable transition. A restarted
// host should verify readiness and finish without replaying the patch.
func TestDNSMarketplaceResumeAfterInterruptedUpdate(t *testing.T) {
	t.Setenv("CLUSTERDESK_DNS", "")
	prev, e := externaldns.Previous()
	if e != nil {
		t.Fatal(e)
	}
	owner := profileOwner("registry", "home")
	b, e := dnsProfile(client.DNSSetupInput{Id: "home", Zone: "desk.test", Target: "Z1", Provider: "route53"}, []client.DNSProviderChoice{{Id: "Z1", Name: "desk.test"}}, owner)
	if e != nil {
		t.Fatal(e)
	}
	profiles, _ := json.Marshal([]DNSBinding{b})
	objs, e := prev.Render("route53", "cd-dns-home", b.Zone, owner, "", "Z1")
	if e != nil {
		t.Fatal(e)
	}
	var dep apps.Deployment
	if e := runtime.DefaultUnstructuredConverter.FromUnstructured(objs[3].Object, &dep); e != nil {
		t.Fatal(e)
	}
	dep.ResourceVersion = "5"
	dep.UID = "controller"
	dep.Generation = 1
	dep.Status = apps.DeploymentStatus{ObservedGeneration: 1, AvailableReplicas: 1, Replicas: 1, ReadyReplicas: 1, UpdatedReplicas: 1}
	container := &dep.Spec.Template.Spec.Containers[0]
	container.ReadinessProbe.HTTPGet.Scheme = core.URISchemeHTTP
	container.LivenessProbe.HTTPGet.Scheme = core.URISchemeHTTP
	d := dnsRegistry{cm: &core.ConfigMap{ObjectMeta: meta.ObjectMeta{Name: dnsRegistryName, Namespace: coreNS, UID: "registry", ResourceVersion: "1", Labels: map[string]string{"clusterdesk.local/dns-registry": "v1"}}, Data: map[string]string{"schema": "v1", "package": prev.Digest, "profiles": string(profiles)}}}
	d.remember(dnsManaged{Profile: client.DNSManagedProfile{Id: b.ID, Provider: "route53", Zone: b.Zone}, Active: "provider", Target: "Z1", SpecHash: dnsSpec(&dep), UIDs: map[string]types.UID{"Namespace": "owned", "Deployment": dep.UID, "Role": "owned", "RoleBinding": "owned", "ServiceAccount": "owned", "provider": "owned"}})
	patches := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		send := func(v any) { json.NewEncoder(w).Encode(v) }
		switch {
		case strings.HasSuffix(r.URL.Path, "/selfsubjectaccessreviews"):
			fmt.Fprint(w, `{"status":{"allowed":true}}`)
		case strings.HasSuffix(r.URL.Path, "/"+dnsRegistryName):
			if r.Method == "PUT" {
				var next core.ConfigMap
				if json.NewDecoder(r.Body).Decode(&next) != nil || next.ResourceVersion != d.cm.ResourceVersion {
					w.WriteHeader(409)
					return
				}
				next.ResourceVersion += "1"
				d.cm = &next
			}
			send(d.cm)
		case r.URL.Path == extAPI:
			fmt.Fprint(w, extDiscovery)
		case strings.HasSuffix(r.URL.Path, "/deployments/external-dns"):
			if r.Method == "PATCH" {
				patches++
				if d.cm.Data["pending"] != externaldns.CurrentDigest || d.cm.Data["package"] != prev.Digest {
					t.Error("registration not reserved")
				}
				var operations []struct {
					Op, Path string
					Value    json.RawMessage
				}
				if json.NewDecoder(r.Body).Decode(&operations) != nil || len(operations) != 5 || operations[0].Op != "test" || string(operations[0].Value) != `"controller"` || operations[1].Op != "test" || string(operations[1].Value) != `"6"` {
					t.Error("missing ownership preconditions")
					w.WriteHeader(409)
					return
				}
				for _, op := range operations[2:] {
					field := strings.TrimPrefix(op.Path, "/spec/template/spec/containers/0/")
					dst := map[string]**core.Probe{"startupProbe": &container.StartupProbe, "livenessProbe": &container.LivenessProbe, "readinessProbe": &container.ReadinessProbe}[field]
					if dst == nil || op.Op != "add" || json.Unmarshal(op.Value, dst) != nil {
						t.Error("unexpected patch")
						w.WriteHeader(409)
						return
					}
					(*dst).HTTPGet.Scheme = core.URISchemeHTTP
				}
				dep.ResourceVersion = "7"
				dep.Generation++
				w.WriteHeader(500)
				return
			}
			send(dep)
		case r.Method == "GET" && strings.Contains(r.URL.Path, "/namespaces/cd-dns-home"):
			fmt.Fprintf(w, `{"apiVersion":"v1","kind":"Namespace","metadata":{"uid":"owned","resourceVersion":"1","labels":{"clusterdesk.local/dns-profile":%q}}}`, owner)
		default:
			t.Error(r.Method, r.URL.Path)
			w.WriteHeader(403)
		}
	}))
	defer upstream.Close()
	host := &Server{Mode: "local", Writes: true, Cluster: &kube.Connection{Base: upstream.URL}}
	h := host.Handler()
	post := func(ticket string, code int) string {
		t.Helper()
		raw, _ := json.Marshal(client.DNSSetupInput{Action: "upgrade", Zone: "ExternalDNS", Digest: externaldns.CurrentDigest, Ticket: ticket, Confirm: "ExternalDNS"})
		req := httptest.NewRequest("POST", "http://localhost"+dnsMarketPath, bytes.NewReader(raw))
		req.Header.Set("X-ClusterDesk-Request", "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("wanted %d got %d %s", code, w.Code, w.Body.String())
		}
		var state client.DNSSetupState
		json.Unmarshal(w.Body.Bytes(), &state)
		return state.Ticket
	}
	ticket := post("", 200)
	dep.ResourceVersion = "6"
	post(ticket, 409)
	if patches != 0 || d.cm.Data["pending"] != "" {
		t.Fatal("stale approval mutated resources")
	}
	post(post("", 200), 409)
	if patches != 1 {
		t.Fatal("expected one interrupted patch")
	}
	h = host.Handler()
	post("", 409)
	dep.Status.ObservedGeneration = dep.Generation
	dep.UID = "replacement"
	post("", 409)
	dep.UID = "controller"
	post(post("", 200), 200)
	if patches != 1 || d.cm.Data["package"] != externaldns.CurrentDigest || d.cm.Data["pending"] != "" || d.cm.Data["rollback"] != prev.Digest {
		t.Fatal("failed to finish after restart")
	}
}
