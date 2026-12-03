package app

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
	auth "k8s.io/api/authorization/v1"
)

func TestPermissionDiscovery(t *testing.T) {
	var calls atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "POST" || r.URL.Path != "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews" {
			t.Error(r.URL)
			w.WriteHeader(403)
			return
		}
		var review auth.SelfSubjectAccessReview
		if err := json.NewDecoder(r.Body).Decode(&review); err != nil {
			t.Error(err)
			return
		}
		a := review.Spec.ResourceAttributes
		if a.Resource != "persistentvolumeclaims" || a.Verb != "patch" || a.Group != "" || a.Name == "" {
			t.Error(a)
		}
		if a.Name == "unavailable" {
			w.WriteHeader(503)
			return
		}
		review.Status.Allowed = r.Header.Get("Authorization") == "Bearer first" && a.Namespace == "lab" && a.Name == "disk"
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(review)
	}))
	defer up.Close()
	reg, _ := modules.New("")
	s := Server{Mode: "cluster", Writes: true, Cluster: &kube.Connection{Base: up.URL, Transport: http.DefaultTransport}, Modules: reg}
	h := s.Handler()
	check := func(ns, token, query string, status int, part string) {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/v1/namespaces/"+ns+"/permissions/"+query, nil)
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status || !strings.Contains(w.Body.String(), part) {
			t.Errorf("%d %s", w.Code, w.Body.String())
		}
	}
	check("lab", "", "expand?name=disk", 401, "")
	check("lab", "first", "arbitrary", 400, "")
	check("lab", "first", "expand", 400, "")
	for i := 0; i < 2; i++ {
		check("lab", "first", "expand?name=disk", 200, `"allowed":true`)
	}
	check("lab", "second", "expand?name=disk", 200, "persistentvolumeclaims")
	check("other", "first", "expand?name=disk", 200, `"allowed":false`)
	check("lab", "first", "expand?name=another", 200, `"allowed":false`)
	check("lab", "first", "expand?name=disk&refresh=1", 200, `"allowed":true`)
	for i := 0; i < 2; i++ {
		check("lab", "first", "expand?name=unavailable", 200, `"state":"unknown"`)
	}
	if calls.Load() != 7 {
		t.Fatalf("reviews %d", calls.Load())
	}
}
func TestPermissionScopeAndExpiry(t *testing.T) {
	s := Server{Mode: "managed", Writes: true, Managed: &Managed{namespaces: []string{"lab"}}}
	r := httptest.NewRequest("GET", "/", nil)
	r.SetPathValue("ns", "lab")
	as := func(role string) *http.Request {
		return r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{"user", role}))
	}
	if s.permissionScope(as("operator"), actions["expand"]) == "" || s.permissionScope(as("administrator"), actions["expand"]) != "" {
		t.Fatal("role scope")
	}
	r.SetPathValue("ns", "other")
	if s.permissionScope(as("administrator"), actions["expand"]) == "" {
		t.Fatal("namespace scope")
	}
	cache := newReviews()
	k := reviewKey{}
	cache.put(k, true, time.Now().Add(-time.Minute), 0)
	if _, ok := cache.get(k, time.Now()); ok {
		t.Fatal("expired decision reused")
	}
	cache.clear()
	cache.put(k, true, time.Now(), 0)
	if _, ok := cache.get(k, time.Now()); ok {
		t.Fatal("in-flight decision survived invalidation")
	}
}

func TestBridgeDiscoveryRequiresCrossNamespaceReads(t *testing.T) {
	var checked atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var review auth.SelfSubjectAccessReview
		if err := json.NewDecoder(r.Body).Decode(&review); err != nil {
			t.Error(err)
			return
		}
		a := review.Spec.ResourceAttributes
		if a.Verb == "list" && a.Namespace != "" {
			t.Error("cross-namespace check was narrowed")
		}
		review.Status.Allowed = a.Resource != "pods"
		checked.Add(1)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(review)
	}))
	defer up.Close()
	s := Server{Mode: "local", Writes: true, Cluster: &kube.Connection{Base: up.URL, Transport: http.DefaultTransport}}
	h := s.Handler()
	for i := 0; i < 2; i++ {
		r := httptest.NewRequest("GET", "http://localhost/api/v1/namespaces/lab/permissions/bridgeDelete?name=br", nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 || !strings.Contains(w.Body.String(), "list on pods across namespaces") {
			t.Error(w.Code, w.Body.String())
		}
	}
	if checked.Load() != 4 {
		t.Fatal("expected delete and three cached dependency checks", checked.Load())
	}
}

func TestPermissionContract(t *testing.T) {
	var doc struct {
		Paths map[string]struct {
			Get struct {
				Parameters []struct {
					Name   string
					Schema struct{ Enum []string }
				}
			}
		}
	}
	if err := json.Unmarshal(api.OpenAPI, &doc); err != nil {
		t.Fatal(err)
	}
	var listed []string
	for _, p := range doc.Paths["/api/v1/namespaces/{ns}/permissions/{action}"].Get.Parameters {
		if p.Name == "action" {
			listed = p.Schema.Enum
		}
	}
	if !slices.Equal(listed, slices.Sorted(maps.Keys(actions))) {
		t.Fatalf("OpenAPI actions out of sync: %v", listed)
	}
}
