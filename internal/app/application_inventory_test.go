package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

func TestApplicationInventoryAcrossNamespaces(t *testing.T) {
	var calls, ownerChecks atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/apis/helm.cattle.io/v1/namespaces/media/helmcharts/seerr" {
			ownerChecks.Add(1)
			w.WriteHeader(404)
			fmt.Fprint(w, `{"kind":"Status","status":"Failure","reason":"NotFound","code":404}`)
			return
		}
		ns := filepath.Base(r.URL.Path)
		if r.Method != "GET" || r.URL.Path != "/api/v1/namespaces/"+ns || ns != "media" && ns != "stale" && ns != "work" && ns != "offline" {
			t.Errorf("unexpected lookup %s", r.URL.Path)
		}
		if ns == "offline" {
			w.WriteHeader(403)
			fmt.Fprint(w, `{"kind":"Status","status":"Failure","reason":"Forbidden","code":403}`)
			return
		}
		fmt.Fprintf(w, `{"kind":"Namespace","apiVersion":"v1","metadata":{"name":%q,"uid":%q},"status":{"phase":"Active"}}`, ns, ns+"-uid")
	}))
	defer up.Close()
	desk, activity, err := OpenDesk(filepath.Join(t.TempDir(), "desk"), "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer desk.Close()
	s := &Server{Mode: "managed", ClusterName: "home", Managed: &Managed{namespaces: []string{"media", "work", "stale", "offline"}}, Cluster: &kube.Connection{Base: up.URL}, Desk: desk, Activity: activity}
	add := func(ns, name, actor, cluster, mode, uid, status string) {
		scope := applicationScope{cluster, ns, uid, actor, mode}
		rec := newApplicationRecord(scope, client.ApplicationConfirmation{Intent: client.ApplicationIntent{Name: name}, IdempotencyKey: deskID()})
		rec.Operation.State = status
		rec.Operation.UID = "release-" + name
		rec.Operation.Package.Digest = "approved"
		if _, won, e := acceptApplication(activity.db, rec); e != nil || !won {
			t.Fatal(name, e)
		}
	}
	add("media", "seerr", "sam", "home", "managed", "media-uid", "endpointsReady")
	add("media", "second", "sam", "home", "managed", "media-uid", "reconciling")
	add("media", "old", "sam", "home", "managed", "media-uid", "superseded")
	add("media", "hidden", "alex", "home", "managed", "media-uid", "reserved")
	add("work", "tools", "sam", "home", "managed", "work-uid", "reserved")
	add("work", "wrong", "sam", "other", "managed", "work-uid", "reserved")
	add("work", "local", "sam", "home", "local", "work-uid", "reserved")
	add("stale", "replaced", "sam", "home", "managed", "gone", "reserved")
	add("offline", "unverified", "sam", "home", "managed", "offline-uid", "reserved")
	add("outside", "private", "sam", "home", "managed", "outside-uid", "reserved")
	engine := installationEngine{server: s}
	mux := http.NewServeMux()
	engine.register(func(route string, _ bool, handler func(http.ResponseWriter, *http.Request, *http.Client) error) {
		mux.HandleFunc(route, func(w http.ResponseWriter, r *http.Request) {
			if err := handler(w, r, up.Client()); err != nil {
				fail(w, err)
			}
		})
	})
	get := func(role string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/v1/management/app-installs", nil)
		mux.ServeHTTP(w, req.WithContext(context.WithValue(req.Context(), principalKey{}, principal{actor: "sam", role: role})))
		return w
	}
	if w := get("operator"); w.Code != 403 || calls.Load() != 0 {
		t.Fatalf("operator: %d", w.Code)
	}
	w := get("administrator")
	var out struct {
		Items   []client.ApplicationOperation
		Partial bool
	}
	if w.Code != 200 || w.Header().Get("Cache-Control") != "private, no-store" || json.Unmarshal(w.Body.Bytes(), &out) != nil || !out.Partial || len(out.Items) != 3 || calls.Load() != 4 {
		t.Fatalf("inventory: %d %s (%d calls)", w.Code, w.Body.String(), calls.Load())
	}
	if out.Items[0].Name != "second" || out.Items[1].Name != "seerr" || out.Items[2].Name != "tools" {
		t.Fatalf("unexpected releases: %v", out.Items)
	}

	// A configured route is not a shortcut. Only a matching live owner may
	// supply a destination, including in the all-namespace launcher.
	s.ApplicationRoutes = []ApplicationRoute{
		{Namespace: "media", Release: "seerr", PackageDigest: "approved", Host: "seerr.example.test"},
		{Namespace: "outside", Release: "private", PackageDigest: "approved", Host: "other.example.test"},
	}
	k := kube.NewClients(up.URL, up.Client())
	for _, tc := range []struct {
		actor, ns string
		checks    int32
	}{
		{"sam", "", 1}, {"sam", "work", 0}, {"alex", "", 0}, {"sam", "media", 1},
	} {
		ownerChecks.Store(0)
		calls.Store(0)
		req := httptest.NewRequest("GET", "/api/v1/launcher", nil)
		req = req.WithContext(context.WithValue(req.Context(), principalKey{}, principal{actor: tc.actor, role: "administrator"}))
		var inv client.LauncherInventory
		s.appendApplicationRoutes(req, k, tc.ns, &inv)
		if ownerChecks.Load() != tc.checks || calls.Load() != 2*tc.checks || len(inv.Items) != 0 {
			t.Fatalf("unverified route %+v: %d calls, %d owners, %d items", tc, calls.Load(), ownerChecks.Load(), len(inv.Items))
		}
	}
}
