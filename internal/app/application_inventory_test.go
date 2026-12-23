package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
	"clusterdesk.local/clusterdesk/internal/state"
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
		rec.HTTPPort = 80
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
		{Namespace: "work", Release: "tools", PackageDigest: "approved", Host: "pending.example.test"},
		{Namespace: "outside", Release: "private", PackageDigest: "approved", Host: "other.example.test"},
	}
	k := kube.NewClients(up.URL, up.Client())
	// A rotated package digest cannot produce a launch address.
	s.ApplicationRoutes[0].PackageDigest = "changed"
	req := httptest.NewRequest("GET", "/api/v1/launcher", nil)
	req = req.WithContext(context.WithValue(req.Context(), principalKey{}, principal{actor: "sam", role: "administrator"}))
	calls.Store(0)
	s.appendApplicationRoutes(req, k, "", &client.LauncherInventory{})
	if n := calls.Load(); n != 0 {
		t.Errorf("stale and pending routes made %d Kubernetes calls, want zero", n)
	}
	s.ApplicationRoutes[0].PackageDigest = "approved"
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

func TestLauncherOverlappingNamespaceChecks(t *testing.T) {
	desk, activity, err := OpenDesk(filepath.Join(t.TempDir(), "desk"), "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer desk.Close()
	scope := applicationScope{"home", "media", "media-uid", "local", "local"}
	rec := newApplicationRecord(scope, client.ApplicationConfirmation{Intent: client.ApplicationIntent{Name: "demo"}, IdempotencyKey: deskID()})
	rec.Operation.State = "endpointsReady"
	rec.Operation.UID = "release"
	rec.Operation.Package.Digest = "approved"
	rec.HTTPPort = 80
	rec.UIDs = map[string]string{"Service/demo": "service-uid"}
	if _, won, e := acceptApplication(activity.db, rec); e != nil || !won {
		t.Fatal(e)
	}
	synctest.Test(t, func(t *testing.T) {
		var calls, exits atomic.Int32
		transport := workloadTransport(func(r *http.Request) (*http.Response, error) {
			if strings.HasSuffix(r.URL.Path, "/helmreleases") {
				return &http.Response{
					StatusCode: 200,
					Header:     http.Header{"Content-Type": {"application/json"}},
					Body:       io.NopCloser(strings.NewReader(`{"apiVersion":"helm.toolkit.fluxcd.io/v2","kind":"HelmReleaseList","items":[]}`)),
				}, nil
			}
			if r.URL.Path != "/api/v1/namespaces/media" {
				t.Errorf("unexpected request %s", r.URL.Path)
			}
			calls.Add(1)
			<-r.Context().Done()
			exits.Add(1)
			return nil, r.Context().Err()
		})
		reg, _ := modules.New("")
		s := Server{
			Mode: "local", ClusterName: "home", Modules: reg, Activity: activity, Desk: desk,
			Cluster: &kube.Connection{Base: "https://cluster.invalid", Transport: transport},
			ApplicationRoutes: []ApplicationRoute{{
				Namespace: "media", Release: "demo", PackageDigest: "approved", Host: "demo.example.test", Ingress: "web",
			}},
		}
		h := s.Handler()
		const list = "/api/v1/namespaces/media/management/app-installs"
		start := func(path, actor, token string) context.CancelFunc {
			ctx, cancel := context.WithCancel(context.WithValue(t.Context(), principalKey{}, principal{actor: actor}))
			req := httptest.NewRequestWithContext(ctx, "GET", "http://localhost"+path, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			go h.ServeHTTP(httptest.NewRecorder(), req)
			synctest.Wait()
			return cancel
		}
		check := func(started, ended int32) {
			t.Helper()
			synctest.Wait()
			if calls.Load() != started || exits.Load() != ended {
				t.Fatalf("namespace GETs %d exits %d, want %d and %d", calls.Load(), exits.Load(), started, ended)
			}
		}
		route := start("/api/v1/launcher?namespace=media", "local", "one")
		defer route()
		check(1, 0)
		all := start("/api/v1/management/app-installs", "local", "one")
		defer all()
		same := start(list, "local", "one")
		defer same()
		route()
		check(1, 0)
		defer start(list, "other", "one")()
		defer start(list, "local", "two")()
		check(3, 0)
		// Even a denied write advances the handler generation.
		write := httptest.NewRequest("POST", "http://localhost"+list+"/confirm", nil)
		write.Header.Set("X-ClusterDesk-Request", "1")
		h.ServeHTTP(httptest.NewRecorder(), write)
		defer start(list, "local", "one")()
		check(4, 0)
		same()
		all()
		check(4, 1)
	})
}

func TestInventoryAccessHint(t *testing.T) {
	var row applicationRecord
	row.Operation.UID = "installed"
	row.HTTPPort = 80
	if row.inventoryOperation().AccessKind != "" {
		t.Fatal("unknown state advertised access")
	}
	row.Operation.State = "endpointsReady"
	if op := row.inventoryOperation(); op.AccessKind != "web" || op.PrivatePort != nil || op.WebBackend != nil || op.PrivateService != "" {
		t.Fatal("inventory must advertise a hint only")
	}
	row.HTTPPort = 0
	if row.inventoryOperation().AccessKind != "client" || row.Operation.AccessKind != "" {
		t.Fatal("expected a transient client hint")
	}
}

func TestLauncherCombinedInventory(t *testing.T) {
	for _, n := range []int{1, 10, 100, 250} {
		for _, namespaces := range []int{1, n} {
			t.Run(fmt.Sprintf("%d-apps-%d-namespaces", n, namespaces), func(t *testing.T) {
				var reads atomic.Int32
				up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					if strings.HasSuffix(r.URL.Path, "/helmreleases") {
						fmt.Fprint(w, `{"apiVersion":"helm.toolkit.fluxcd.io/v2","kind":"HelmReleaseList","items":[]}`)
						return
					}
					ns := filepath.Base(r.URL.Path)
					if !strings.HasPrefix(r.URL.Path, "/api/v1/namespaces/test-") {
						t.Errorf("out of scope: %s", r.URL.Path)
					}
					reads.Add(1)
					fmt.Fprintf(w, `{"kind":"Namespace","apiVersion":"v1","metadata":{"name":%q,"uid":%q},"status":{"phase":"Active"}}`, ns, ns+"-uid")
				}))
				defer up.Close()
				desk, activity, err := OpenDesk(filepath.Join(t.TempDir(), "desk"), "", "")
				if err != nil {
					t.Fatal(err)
				}
				defer desk.Close()
				s := Server{Mode: "local", ClusterName: "home", Cluster: &kube.Connection{Base: up.URL}, Desk: desk, Activity: activity}
				err = activity.db.Update(func(tx state.Tx) error {
					for i := 0; i < n+3; i++ {
						ns := fmt.Sprintf("test-%03d", i%namespaces)
						scope := applicationScope{"home", ns, ns + "-uid", "local", "local"}
						switch i {
						case n:
							scope.NamespaceUID = "replaced"
						case n + 1:
							scope.Actor = "another"
						case n + 2:
							scope.Cluster = "another"
						}
						name := fmt.Sprintf("app-%03d", i)
						rec := newApplicationRecord(scope, client.ApplicationConfirmation{Intent: client.ApplicationIntent{Name: name}, IdempotencyKey: deskID()})
						rec.HTTPPort = 80
						rec.Operation.State = "endpointsReady"
						rec.Operation.UID = "release-" + name
						if err := putRecord(tx, state.Meta, applicationPrefix+rec.Key, rec); err != nil {
							return err
						}
					}
					return nil
				})
				if err != nil {
					t.Fatal(err)
				}
				get := func(query string) client.LauncherInventory {
					t.Helper()
					reads.Store(0)
					req := httptest.NewRequest("GET", "/api/v1/launcher"+query, nil)
					w := httptest.NewRecorder()
					if err := s.launcher(w, req, up.Client()); err != nil {
						t.Fatal(err)
					}
					var inv client.LauncherInventory
					if err := json.Unmarshal(w.Body.Bytes(), &inv); err != nil {
						t.Fatal(err)
					}
					return inv
				}
				if inv := get(""); inv.Installations != nil || reads.Load() != 0 {
					t.Fatal("legacy read accessed installations")
				}
				start := time.Now()
				inv := get("?includeInstallations=true")
				t.Logf("combined read %s, %d namespace checks", time.Since(start), reads.Load())
				if inv.Partial || len(inv.Items) != 0 || inv.Installations == nil || len(inv.Installations.Items) != n || int(reads.Load()) != namespaces {
					t.Fatal("incomplete or unscoped snapshot")
				}
				for i, op := range inv.Installations.Items {
					if op.Name != fmt.Sprintf("app-%03d", i) || op.AccessKind != "web" {
						t.Fatalf("unexpected operation %s: %s", op.Name, op.AccessKind)
					}
				}
				inv = get("?namespace=test-000&includeInstallations=true")
				if inv.Partial || inv.Installations == nil || len(inv.Installations.Items) != n/namespaces || reads.Load() != 1 {
					t.Fatal("namespace filter was not applied before lookup")
				}
			})
			if n == 1 {
				break
			}
		}
	}
}

func TestLauncherCombinedScopeFailsClosed(t *testing.T) {
	var checks atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/namespaces/media" {
			t.Errorf("unexpected lookup: %s", r.URL.Path)
		}
		phase := "Active"
		if checks.Add(1) == 1 {
			phase = "Terminating"
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"kind":"Namespace","apiVersion":"v1","metadata":{"name":"media","uid":"current"},"status":{"phase":%q}}`, phase)
	}))
	defer up.Close()
	desk, activity, err := OpenDesk(filepath.Join(t.TempDir(), "desk"), "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer desk.Close()
	s := Server{Mode: "local", ClusterName: "home", Cluster: &kube.Connection{Base: up.URL}, Desk: desk, Activity: activity}
	k := kube.NewClients(up.URL, up.Client())
	check := func(n int32) {
		t.Helper()
		req := httptest.NewRequest("GET", "/api/v1/launcher?namespace=media&includeInstallations=true", nil)
		var inv client.LauncherInventory
		s.appendApplicationRoutes(req, k, "media", &inv)
		if !inv.Partial || inv.Installations != nil || checks.Load() != n {
			t.Fatalf("unexpected scoped result: partial=%v installations=%v checks=%d", inv.Partial, inv.Installations != nil, checks.Load())
		}
	}
	check(1) // Even an empty journal must verify the selected namespace.
	scope := applicationScope{"home", "media", "current", "local", "local"}
	if err := activity.db.Update(func(tx state.Tx) error {
		for range 2 {
			rec := newApplicationRecord(scope, client.ApplicationConfirmation{Intent: client.ApplicationIntent{Name: "notes"}, IdempotencyKey: deskID()})
			if err := putRecord(tx, state.Meta, applicationPrefix+rec.Key, rec); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	check(2) // Duplicate current releases cannot become installable tiles.
}

func TestLauncherLegacyScopeKeepsVerifiedAddress(t *testing.T) {
	s := Server{Mode: "local"}
	inv := client.LauncherInventory{Items: []client.LauncherApp{{Namespace: "cluster-desk-lab", Address: "https://notes.example.test"}}}
	r := httptest.NewRequest("GET", "/api/v1/launcher?namespace=cluster-desk-lab&includeInstallations=true", nil)
	s.appendApplicationRoutes(r, nil, "cluster-desk-lab", &inv)
	if inv.Partial || inv.Installations == nil || len(inv.Installations.Items) != 0 || inv.Items[0].Address == "" {
		t.Fatal("legacy-only namespace must not depend on the signed installation journal")
	}
}
