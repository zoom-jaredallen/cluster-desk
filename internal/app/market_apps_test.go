package app

import (
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
	"encoding/json"
	"fmt"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"

	"clusterdesk.local/clusterdesk/api/client"
	"testing"
)

func TestMarketConfig(t *testing.T) {
	in := client.ManagedChange{Name: "desk-test", Chart: "nginx", Version: "1.1.0", Data: map[string]string{"size": "small", "service": "ClusterIP"}}
	if !marketValid(in) {
		t.Fatal("valid nginx")
	}
	for _, k := range []string{"image", "hostNetwork", "secret", "claim", "values"} {
		in.Data[k] = "bad"
		if marketValid(in) {
			t.Fatal(k)
		}
		delete(in.Data, k)
	}
	in.Chart = "pihole"
	if marketValid(in) {
		t.Fatal("missing PVC/secret")
	}
	in.Data["claim"] = "config"
	in.Data["secret"] = "dns"
	if !marketValid(in) {
		t.Fatal("pihole")
	}
	in.Data["service"] = "LoadBalancer"
	if marketValid(in) {
		t.Fatal("public dns")
	}
}

func TestMarketReview(t *testing.T) {
	var writes, previews int
	var incomplete atomic.Bool
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/ingresses"):
			if incomplete.Load() {
				fmt.Fprint(w, `{"items":[{"metadata":{"namespace":"lab","name":"route","uid":"id","resourceVersion":"2"},"spec":{"rules":[{"http":{"paths":[{}]}}]}}]}`)
				return
			}
			fmt.Fprint(w, `{"apiVersion":"networking.k8s.io/v1","kind":"IngressList","items":[]}`)
		case strings.HasSuffix(r.URL.Path, "/helmrepositories"):
			fmt.Fprintf(w, `{"apiVersion":"source.toolkit.fluxcd.io/v1","kind":"HelmRepositoryList","items":[{"metadata":{"generation":1,"namespace":"flux-system","name":"cluster-desk-apps"},"spec":{"url":%q},"status":{"observedGeneration":1,"conditions":[{"type":"Ready","status":"True"}]}}]}`, marketSource)
		case strings.HasSuffix(r.URL.Path, "/helmreleases") && r.Method == "POST":
			var o u.Unstructured
			if err := json.NewDecoder(r.Body).Decode(&o); err != nil {
				t.Error(err)
			}
			if _, ok := marketRead(&o, false); !ok {
				t.Error("invalid Flux release")
			}
			if r.URL.Query().Get("dryRun") == "All" {
				previews++
			} else {
				writes++
			}
			o.SetUID("test")
			json.NewEncoder(w).Encode(o.Object)
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer up.Close()
	reg, _ := modules.New("")
	s := Server{Mode: "cluster", Writes: true, Modules: reg, Cluster: &kube.Connection{Base: up.URL, Transport: http.DefaultTransport}}
	h := s.Handler()
	in := client.ManagedChange{Name: "desk-test", ConfirmName: "desk-test", Action: "create", Chart: "nginx", Version: "1.1.0", Data: map[string]string{"size": "small", "service": "ClusterIP"}}
	post := func(code int) string {
		b, _ := json.Marshal(in)
		r := httptest.NewRequest("POST", "/api/v1/namespaces/lab/management/marketapps", strings.NewReader(string(b)))
		r.Header.Set("Authorization", "Bearer caller")
		r.Header.Set("X-ClusterDesk-Request", "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		var res client.WorkloadResult
		json.Unmarshal(w.Body.Bytes(), &res)
		return res.ReviewToken
	}
	incomplete.Store(true)
	post(502)
	incomplete.Store(false)
	in.ReviewToken = post(202)
	if in.ReviewToken == "" || writes != 0 || previews != 1 {
		t.Fatal("missing dry run")
	}
	incomplete.Store(true)
	post(502)
	if writes != 0 || previews != 1 {
		t.Fatal("incomplete evidence reached an upstream write")
	}
	incomplete.Store(false)
	in.Data["service"] = "LoadBalancer"
	post(409)
	in.Data["service"] = "ClusterIP"
	post(202)
	if writes != 1 {
		t.Fatal(writes)
	}
}
func TestMarketControllersAndRollback(t *testing.T) {
	for _, local := range []bool{true, false} {
		for _, chart := range []string{"nginx", "home-assistant", "pihole"} {
			in := client.ManagedChange{Name: "desk-test", Chart: chart, Version: "1.1.0", Data: map[string]string{"service": "ClusterIP", "size": "standard"}}
			if chart != "nginx" {
				in.Data["claim"] = "owned"
			}
			if chart == "pihole" {
				in.Data["secret"] = "dns"
			}
			prior := in
			prior.Version = "1.0.0"
			o := &u.Unstructured{Object: object{"spec": marketSpec("lab", in, local)}}
			o.SetName(in.Name)
			o.SetNamespace("lab")
			o.SetLabels(map[string]string{marketLabel: chart, ownerKey: "true"})
			o.SetAnnotations(map[string]string{marketLabel: marketRecord(in), marketPrior: marketRecord(prior)})
			if _, ok := marketRead(o, local); !ok {
				t.Fatal(chart, local)
			}
			if v, ok := marketPrevious(o, in); !ok || v.Version != prior.Version {
				t.Fatal("bad previous version")
			}
			u.SetNestedField(o.Object, "other", "spec", "targetNamespace")
			if _, ok := marketRead(o, local); ok {
				t.Fatal("accepted redirected release")
			}
		}
	}
}

func TestMarketSourceRequiresCompleteEvidence(t *testing.T) {
	if marketReady(&u.Unstructured{Object: object{}}) {
		t.Error("missing generations reported ready")
	}
	for _, tc := range []struct {
		conditions string
		ready      bool
	}{
		{`[{"type":"Ready","status":"True"}]`, true},
		{`[{"type":"Ready","status":"True"},null]`, false},
		{`[{"type":"Ready","status":"False"},{"type":"Ready","status":"True"}]`, false},
		{`[null]`, false},
	} {
		t.Run(tc.conditions, func(t *testing.T) {
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprintf(w, `{"apiVersion":"source.toolkit.fluxcd.io/v1","kind":"HelmRepositoryList","items":[{"metadata":{"namespace":"flux-system","generation":3,"name":"cluster-desk-apps"},"spec":{"url":%q},"status":{"observedGeneration":3,"conditions":%s}}]}`, marketSource, tc.conditions)
			}))
			defer up.Close()
			d, err := kube.NewClients(up.URL, up.Client()).Dynamic()
			if err != nil {
				t.Fatal(err)
			}
			if marketSourceReady(t.Context(), d) != tc.ready {
				t.Error("wrong readiness")
			}
		})
	}
}
