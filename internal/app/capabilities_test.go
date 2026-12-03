package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
	auth "k8s.io/api/authorization/v1"
)

func TestModuleAccess(t *testing.T) {
	var reviews, discovery atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/prefix/apis/apps/v1":
			discovery.Add(1)
			fmt.Fprint(w, `{"groupVersion":"apps/v1","resources":[{"name":"deployments","kind":"Deployment","namespaced":true,"verbs":["list"]}]}`)
		case "/prefix/apis/batch/v1":
			w.WriteHeader(404)
		case "/prefix/api/v1":
			fmt.Fprint(w, `{"groupVersion":"v1","resources":[{"name":"pods","kind":"Pod","namespaced":true,"verbs":["list"]}]}`)
		case "/prefix/apis/authorization.k8s.io/v1/selfsubjectaccessreviews":
			reviews.Add(1)
			var review auth.SelfSubjectAccessReview
			if json.NewDecoder(r.Body).Decode(&review) != nil {
				t.Error("invalid review")
				return
			}
			a := review.Spec.ResourceAttributes
			if a.Verb != "list" || a.Name != "" || a.Version != "v1" {
				t.Errorf("wrong attributes %+v", a)
			}
			if a.Resource == "pods" {
				w.WriteHeader(503)
				return
			}
			review.Status.Allowed = r.Header.Get("Authorization") == "Bearer reader" && a.Namespace == "lab" && a.Group == "apps"
			json.NewEncoder(w).Encode(review)
		default:
			t.Error("unexpected upstream request", r.URL)
			w.WriteHeader(500)
		}
	}))
	defer up.Close()
	reg, _ := modules.New("")
	reg.Disable("gitops")
	s := Server{Mode: "cluster", Modules: reg, Cluster: &kube.Connection{Base: up.URL + "/prefix", Transport: http.DefaultTransport}}
	h := s.Handler()
	call := func(path, token string, code int, want ...string) {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/v1/modules/"+path, nil)
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		for _, v := range want {
			if !strings.Contains(w.Body.String(), v) {
				t.Errorf("missing %s in %s", v, w.Body.String())
			}
		}
		if code == 200 && !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
			t.Error("cacheable response")
		}
	}
	path := "workloads/capabilities?namespace=lab"
	call(path, "", 401)
	call("gitops/capabilities", "reader", 404)
	call("secrets/capabilities", "reader", 404)
	call(path+"/bad", "reader", 400)
	call(path, "reader", 200, `"state":"allowed"`, `"state":"missing"`, `"state":"unknown"`)
	call(path, "reader", 200, `"state":"allowed"`)
	call(path+"&refresh=1", "reader", 200, `"state":"allowed"`)
	call(path, "other", 200, `"state":"denied"`)
	call("workloads/capabilities", "reader", 200, `"state":"denied"`)
	if reviews.Load() != 9 || discovery.Load() != 5 {
		t.Errorf("review calls %d discovery calls %d", reviews.Load(), discovery.Load())
	}
}
