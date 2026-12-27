package app

import (
	"clusterdesk.local/clusterdesk/internal/kube"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestManagedProfile(t *testing.T) {
	dir := t.TempDir()
	upstream := httptest.NewTLSServer(http.NotFoundHandler())
	defer upstream.Close()
	cert := upstream.Certificate()
	trust := filepath.Join(dir, "client.crt")
	if err := os.WriteFile(trust, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	m, err := NewManaged(trust, `{"reader":"viewer","ops":"operator","owner":"administrator"}`, `["lab"]`)
	if err != nil {
		t.Fatal(err)
	}
	audit, err := OpenActivity(filepath.Join(dir, "activity.json"))
	if err != nil {
		t.Fatal(err)
	}
	s := Server{ClusterName: "Sydney lab", Cluster: &kube.Connection{}, Mode: "managed", Managed: m, PublicURL: "https://desk.example", Writes: true, Activity: audit}
	h := s.Handler()
	call := func(method, path, user string, verified bool, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "https://desk.example"+path, nil)
		r.Header.Set("X-ClusterDesk-User", user)
		r.Header.Set("X-ClusterDesk-Request", "1")
		if verified {
			r.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{cert}}
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s got %d want %d", method, path, w.Code, want)
		}
		return w
	}
	call("GET", "/healthz", "", false, 200)
	call("GET", "/api/v1/modules/certificates?namespace=other&name=leaf", "reader", true, 403)
	call("HEAD", "/api/v1/namespaces/lab/vms/guest/recovery", "reader", true, 405)
	call("HEAD", "/api/v1/namespaces/other/vms/guest/recovery/saved", "owner", true, 405)
	call("GET", "/api/v1/session", "ops", false, 401)
	call("GET", "/api/v1/session", "unknown", true, 401)
	for user, write := range map[string]bool{"reader": false, "ops": true, "owner": true} {
		w := call("GET", "/api/v1/session", user, true, 200)
		var v struct {
			Authenticated, Writable     bool
			Username, Role, ClusterName string
			WriteNamespaces             []string
		}
		if json.Unmarshal(w.Body.Bytes(), &v) != nil || !v.Authenticated || v.ClusterName != "Sydney lab" || v.Username != user || v.Role == "" || v.Writable != write || write && (len(v.WriteNamespaces) != 1 || v.WriteNamespaces[0] != "lab") {
			t.Fatal("incorrect session", user)
		}
	}
	m.allAdmins = true
	for _, user := range []string{"owner", "ops", "reader"} {
		w := call("GET", "/api/v1/session", user, true, 200)
		var v struct {
			AllNamespaceAdmin bool
			WriteNamespaces   []string
		}
		if json.Unmarshal(w.Body.Bytes(), &v) != nil || v.AllNamespaceAdmin != (user == "owner") || (v.WriteNamespaces == nil) != (user == "owner") {
			t.Fatal("wrong advertised scope", user)
		}
	}
	call("POST", "/api/v1/namespaces/other/vms/demo/start", "ops", true, 403)
	m.allAdmins = false
	call("POST", "/api/v1/namespaces/other/vms/demo/start", "owner", true, 403)
	call("POST", "/api/v1/namespaces/lab/vms/demo/start", "reader", true, 403)
	call("DELETE", "/api/v1/namespaces/lab/vms/demo/administration", "ops", true, 403)
	call("PATCH", "/api/v1/namespaces/lab/vms/demo/template-yaml", "ops", true, 403)
	call("POST", "/api/v1/namespaces/lab/vms/demo/services", "ops", true, 403)
	for user, count := range map[string]int{"owner": 6, "reader": 1, "ops": 4} {
		w := call("GET", "/api/v1/activity", user, true, 200)
		var v struct{ Items []ActivityEntry }
		if json.Unmarshal(w.Body.Bytes(), &v) != nil || len(v.Items) != count || v.Items[0].Status != 403 || v.Items[0].RequestID == "" {
			t.Fatalf("activity %s %s", user, w.Body.String())
		}
	}
	reopened, err := OpenActivity(filepath.Join(dir, "activity.json"))
	if err != nil || len(reopened.list("owner", true)) != 6 {
		t.Fatal("activity persistence", err)
	}
	call("GET", "/api/v1/namespaces/other/workload-publishing/web?uid=uid", "owner", true, 403)
	call("GET", "/api/v1/namespaces/other/autoscalers?deployment=web", "owner", true, 403)
	call("GET", "/api/v1/namespaces/lab/workload-proposals/opaque", "owner", true, 403)
	for _, phase := range []string{"review", "apply"} {
		call("POST", "/api/v1/namespaces/lab/workload-proposals/"+phase, "owner", true, 403)
		call("POST", "/api/v1/namespaces/other/autoscalers/"+phase, "owner", true, 403)
		call("POST", "/api/v1/namespaces/lab/autoscalers/"+phase, "ops", true, 403)
	}
	for _, path := range []string{"classes", "volumes"} {
		call("POST", "/api/v1/storage/"+path+"/change", "owner", true, 403)
	}
	// Exercise registered routes so policy changes stay aligned with URL templates.
	for _, action := range []struct{ method, path string }{
		{"POST", "storage/claims/change"},
		{"POST", "storage/snapshots"},
		{"POST", "certificates"},
		{"POST", "ingresses"},
		{"DELETE", "ingresses/web"},
		{"POST", "load-balancers"},
		{"POST", "imports"},
		{"PATCH", "disks/disk/management"},
		{"POST", "vms/demo/recovery/snap"},
		{"DELETE", "vms/demo/recovery/snap"},
		{"POST", "bridge-networks"},
		{"POST", "pools"},
		{"PATCH", "pools/demo"},
		{"DELETE", "pools/demo"},
		{"DELETE", "vms/demo/migration"},
	} {
		call(action.method, "/api/v1/namespaces/lab/"+action.path, "ops", true, 403)
		call(action.method, "/api/v1/namespaces/other/"+action.path, "owner", true, 403)
	}
	if err := os.WriteFile(trust, []byte("unavailable"), 0600); err != nil {
		t.Fatal(err)
	}
	call("GET", "/api/v1/session", "owner", true, 401)
}

func TestActivityBoundAndCancellation(t *testing.T) {
	a := &Activity{items: make([]ActivityEntry, activityLimit)}
	s := Server{Mode: "local", Activity: a}
	r := httptest.NewRequest("POST", "/uploads", nil)
	ctx, cancel := context.WithCancel(r.Context())
	cancel()
	w := &activityWriter{ResponseWriter: httptest.NewRecorder()}
	s.audit(w, r.WithContext(ctx), "POST /uploads")
	w = &activityWriter{ResponseWriter: httptest.NewRecorder()}
	created(w, "guest-disk")
	w.WriteHeader(201)
	s.audit(w, r, "POST /uploads")
	items := a.list("", true)
	if len(items) != activityLimit || items[0].Resource != "guest-disk" || items[0].Status != 201 || items[1].Status != 499 {
		t.Fatal("wrong activity order, status, resource or limit")
	}
}

func TestClusterWideAdministrator(t *testing.T) {
	t.Setenv("CLUSTERDESK_ALL_NAMESPACE_ADMINS", "true")
	m, err := NewManaged("peer", `{"owner":"administrator","ops":"operator","read":"viewer"}`, `["lab"]`)
	if err != nil {
		t.Fatal(err)
	}
	s := Server{Mode: "managed", Managed: m, Writes: true}
	for _, tc := range []struct {
		role, ns string
		want     bool
	}{{"administrator", "new-team", true}, {"operator", "new-team", false}, {"operator", "lab", true}, {"viewer", "lab", false}, {"administrator", "bad/name", false}} {
		r := httptest.NewRequest("POST", "/", nil).WithContext(context.WithValue(context.Background(), principalKey{}, principal{"user", tc.role}))
		r.SetPathValue("ns", tc.ns)
		if s.permitWrite(r, "POST /api/v1/namespaces/{ns}/vms") != tc.want {
			t.Error(tc)
		}
		if tc.role == "administrator" && tc.want && s.sshScope(r, tc.ns) != nil {
			t.Fatal("SSH scope stale")
		}
	}
	if _, err := NewManaged("peer", `{"owner":"administrator"}`, "[]"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLUSTERDESK_ALL_NAMESPACE_ADMINS", "false")
	if _, err := NewManaged("peer", `{"owner":"administrator"}`, "[]"); err == nil {
		t.Fatal("empty restricted scope accepted")
	}
}

func TestStorageWriteBoundaries(t *testing.T) {
	for _, all := range []bool{false, true} {
		for _, enabled := range []bool{false, true} {
			flag := "false"
			if enabled {
				flag = "true"
			}
			t.Setenv("CLUSTERDESK_STORAGE_CLUSTER_ADMIN", flag)
			for _, role := range []string{"administrator", "operator", "viewer"} {
				s := Server{Mode: "managed", Writes: true, Managed: &Managed{namespaces: []string{"lab"}, allAdmins: all}}
				r := httptest.NewRequest("POST", "/", nil).WithContext(context.WithValue(context.Background(), principalKey{}, principal{"user", role}))
				admin := role == "administrator"
				if s.permitWrite(r, "POST /api/v1/storage/classes/change") != (enabled && all && admin) {
					t.Errorf("cluster write role=%s all=%v enabled=%v", role, all, enabled)
				}
				for _, ns := range []string{"lab", "elsewhere"} {
					r.SetPathValue("ns", ns)
					if s.permitWrite(r, "POST /api/v1/namespaces/{ns}/storage/snapshots") != (admin && (all || ns == "lab")) {
						t.Errorf("snapshot write role=%s ns=%s all=%v", role, ns, all)
					}
				}
			}
		}
	}
	t.Setenv("CLUSTERDESK_STORAGE_CLUSTER_ADMIN", "false")
	r := httptest.NewRequest("POST", "/", nil)
	for _, mode := range []string{"cluster", "local"} {
		s := Server{Mode: mode, Writes: true}
		if s.permitWrite(r, "POST /api/v1/storage/volumes/change") {
			t.Errorf("%s ignored cluster opt-in", mode)
		}
	}
}
