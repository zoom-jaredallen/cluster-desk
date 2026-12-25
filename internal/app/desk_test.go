package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
)

func deskOK(t testing.TB, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func deskFixture(t testing.TB) *Server {
	t.Helper()
	dir := t.TempDir()
	key := filepath.Join(dir, "key")
	deskOK(t, os.WriteFile(key, []byte(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))), 0600))
	d, a, e := OpenDesk(filepath.Join(dir, "desk.db"), "", key)
	deskOK(t, e)
	t.Cleanup(func() { d.Close() })
	return &Server{Mode: "local", Writes: true, Desk: d, Activity: a, Cluster: &kube.Connection{}}
}
func deskCall(t *testing.T, h http.Handler, method, path string, body any, code int, headers ...string) []byte {
	t.Helper()
	raw, ok := body.([]byte)
	if !ok && body != nil {
		var e error
		raw, e = json.Marshal(body)
		deskOK(t, e)
	}
	r := httptest.NewRequest(method, "http://localhost/api/v1/desk/"+path, bytes.NewReader(raw))
	r.Header.Set("X-ClusterDesk-Request", "1")
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != code {
		t.Fatalf("%s %s got %d want %d %s", method, path, w.Code, code, w.Body.String()[:min(w.Body.Len(), 180)])
	}
	return w.Body.Bytes()
}
func TestDeskMigration(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "activity.json")
	path := filepath.Join(dir, "desk.db")
	deskOK(t, os.WriteFile(file, []byte("bad"), 0600))
	if d, _, e := OpenDesk(path, file, ""); e == nil {
		d.Close()
		t.Fatal("invalid migration succeeded")
	}
	data, _ := json.Marshal([]ActivityEntry{{Actor: "first", Time: time.Now().UTC()}})
	deskOK(t, os.WriteFile(file, data, 0600))
	d, a, e := OpenDesk(path, file, "")
	deskOK(t, e)
	deskOK(t, a.record(ActivityEntry{Actor: "second", Time: time.Now().UTC()}))
	deskOK(t, d.Close())
	before, e := os.ReadFile(file)
	deskOK(t, e)
	if !bytes.Equal(before, data) {
		t.Fatal("migration changed source")
	}
	// An existing Kubernetes fsGroup can grant group access on each remount.
	deskOK(t, os.Chmod(path, 0660))
	d, a, e = OpenDesk(path, file, "")
	deskOK(t, e)
	defer d.Close()
	if len(a.list("", true)) != 2 || len(a.list("first", false)) != 1 || !a.ready() {
		t.Fatal("migration, scope or readiness failed")
	}
}
func TestDeskProfileAndBackupRecovery(t *testing.T) {
	s := deskFixture(t)
	h := s.Handler()
	p := blankProfile()
	p.Favourites = []client.Favourite{{Name: "bad", Url: "javascript:alert(1)"}}
	deskCall(t, h, "PUT", "profile", p, 400)
	p.Favourites[0].Url = "#/vms?namespace=lab"
	deskOK(t, json.Unmarshal(deskCall(t, h, "PUT", "profile", p, 200), &p))
	deskCall(t, h, "PUT", "profile", blankProfile(), 409)
	deskCall(t, h, "PUT", "profile", p, 403, "X-ClusterDesk-Request", "")
	var file client.DeskBackup
	deskOK(t, json.Unmarshal(deskCall(t, h, "POST", "backups", nil, 201), &file))
	data := deskCall(t, h, "GET", "backups/"+file.Name, nil, 200)
	if bytes.Contains(data, []byte("namespace=lab")) {
		t.Fatal("plaintext backup")
	}
	bad := bytes.Clone(data)
	bad[len(bad)-1] ^= 1
	deskCall(t, h, "POST", "restore/review", bad, 400)
	review := func() []string {
		var g client.RestoreReview
		deskOK(t, json.Unmarshal(deskCall(t, h, "POST", "restore/review", data, 200), &g))
		return []string{"X-Desk-Review", g.Ticket, "X-Desk-Confirm", "RESTORE"}
	}
	headers := review()
	p.Favourites = []client.Favourite{}
	deskCall(t, h, "PUT", "profile", p, 200)
	deskCall(t, h, "POST", "restore/apply", data, 409, headers...)
	headers = review()
	deskCall(t, h, "POST", "restore/apply", data, 200, headers...)
	deskCall(t, h, "POST", "restore/apply", data, 409, headers...)
	if !bytes.Contains(deskCall(t, h, "GET", "profile", nil, 200), []byte("namespace=lab")) {
		t.Fatal("profile not restored")
	}
	deskCall(t, h, "POST", "check", nil, 200)
	s.Writes = false
	deskCall(t, h, "GET", "settings", nil, 403)
	deskCall(t, h, "GET", "backups/"+file.Name, nil, 403)
	deskCall(t, h, "POST", "restore/review", data, 403)
}
func TestDeskRetentionAndSchedule(t *testing.T) {
	s := deskFixture(t)
	d := s.Desk
	h := s.Handler()
	var cfg client.DeskStatus
	deskOK(t, json.Unmarshal(deskCall(t, h, "GET", "settings", nil, 200), &cfg))
	p := cfg.Policy
	p.Scheduled = true
	p.Schedule = "* * * * *"
	deskCall(t, h, "PUT", "settings", p, 400)
	p.Schedule = "0 2 * * *"
	deskCall(t, h, "PUT", "settings", p, 200)
	deskCall(t, h, "PUT", "settings", p, 409)
	now := time.Now().UTC()
	due := time.Date(now.Year(), now.Month(), now.Day(), 2, 0, 0, 0, time.UTC)
	deskOK(t, s.Activity.record(ActivityEntry{Time: now.AddDate(0, 0, -120), Actor: "expired"}))
	deskOK(t, d.cycle(due, true))
	deskOK(t, d.cycle(due.Add(time.Second), true))
	files, e := d.files()
	deskOK(t, e)
	if len(files) != 1 || len(s.Activity.list("expired", false)) != 0 {
		t.Fatal("retention or duplicate schedule")
	}
	deskOK(t, d.cycle(due.AddDate(0, 0, 10), true))
	if _, e = os.Stat(filepath.Join(d.dir(), files[0].Name)); !os.IsNotExist(e) {
		t.Fatal("expired file retained")
	}
}
func TestDeskPowerIdentityPermissionAndRecovery(t *testing.T) {
	s := deskFixture(t)
	var writes atomic.Int32
	var allowed, started atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		path := r.URL.Path
		switch {
		case strings.HasSuffix(path, "/selfsubjectaccessreviews"):
			fmt.Fprintf(w, `{"apiVersion":"authorization.k8s.io/v1","kind":"SelfSubjectAccessReview","status":{"allowed":%t}}`, allowed.Load())
		case strings.HasSuffix(path, "/start"):
			writes.Add(1)
			started.Store(true)
			w.WriteHeader(202)
		case strings.Contains(path, "/virtualmachineinstances/"):
			if !started.Load() {
				w.WriteHeader(404)
				fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404}`)
				return
			}
			fmt.Fprint(w, `{"metadata":{"name":"vm","uid":"new","resourceVersion":"2","ownerReferences":[{"kind":"VirtualMachine","name":"vm","uid":"original","controller":true}]},"status":{"phase":"Running","nodeName":"host"}}`)
		case strings.Contains(path, "/virtualmachines/"):
			status := "Stopped"
			if started.Load() {
				status = "Running"
			}
			fmt.Fprintf(w, `{"metadata":{"name":"vm","uid":"original","resourceVersion":"1"},"spec":{"runStrategy":"Manual","template":{"spec":{}}},"status":{"printableStatus":"%s","ready":%t}}`, status, started.Load())
		default:
			t.Errorf("unexpected upstream %s", path)
			w.WriteHeader(500)
		}
	}))
	defer upstream.Close()
	s.Cluster = &kube.Connection{Base: upstream.URL, Transport: upstream.Client().Transport}
	h := s.Handler()
	b := client.PowerBatch{Id: deskID(), Action: "start", Targets: []client.PowerTarget{{Namespace: "lab", Name: "vm", UID: "original"}}}
	latest := func(want string) powerRecord {
		t.Helper()
		var rows []powerRecord
		deskOK(t, s.Desk.db.View(func(tx state.Tx) error { var e error; rows, e = readTasks(tx); return e }))
		p := rows[len(rows)-1]
		if p.Task.State != want {
			t.Fatalf("wanted %s got %+v", want, p.Task)
		}
		return p
	}
	submit := func() { deskCall(t, h, "POST", "tasks", b, 202); deskCall(t, h, "POST", "tasks", b, 202) }
	step := func(from string) { s.stepPower(context.Background(), latest(from)) }
	submit()
	step("Queued")
	latest("Skipped")
	allowed.Store(true)
	b.Id = deskID()
	b.Targets[0].UID = "stale"
	submit()
	step("Queued")
	latest("Skipped")
	if writes.Load() != 0 {
		t.Fatal("unsafe write")
	}
	b.Id = deskID()
	b.Targets[0].UID = "original"
	submit()
	p := latest("Queued")
	p.Task.State = "Sending"
	deskOK(t, s.Desk.transition(p, "Queued"))
	deskOK(t, s.Desk.db.Update(func(tx state.Tx) error { return recoverTasks(tx, time.Now()) }))
	latest("Unknown")
	b.Id = deskID()
	submit()
	queued := latest("Queued")
	queued.Task.At = milliseconds(time.Now().Add(-4*time.Minute - 45*time.Second))
	expiry := time.UnixMilli(int64(queued.Task.At)).Add(5 * time.Minute)
	transport := s.Cluster.Transport
	s.Cluster.Transport = powerTransport(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/start") {
			if d, ok := r.Context().Deadline(); !ok || d.After(expiry) {
				t.Error("power write can outlive its review")
			}
		}
		return transport.RoundTrip(r)
	})
	s.stepPower(context.Background(), queued)
	step("Requested")
	latest("Observed")
	if writes.Load() != 1 {
		t.Fatalf("writes %d", writes.Load())
	}
	deskCall(t, h, "GET", "tasks", nil, 200)
}

func TestDeskManagedScopeAndRevocation(t *testing.T) {
	s := deskFixture(t)
	s.Mode = "managed"
	s.Managed = &Managed{roles: map[string]string{"one": "operator", "two": "administrator"}, namespaces: []string{"lab"}}
	req := func(actor, role string) *http.Request {
		return httptest.NewRequest("POST", "http://localhost/", nil).WithContext(context.WithValue(context.Background(), principalKey{}, principal{actor, role}))
	}
	one, two := req("one", "operator"), req("two", "administrator")
	if s.profileKey(one) == s.profileKey(two) || s.deskAdmin(one) || s.deskAdmin(two) {
		t.Fatal("identity or global scope isolation")
	}
	s.Managed.allAdmins = true
	if !s.deskAdmin(two) || s.deskAdmin(one) {
		t.Fatal("global admin")
	}
	b := client.PowerBatch{Id: deskID(), Action: "start", Targets: []client.PowerTarget{{Name: "vm", Namespace: "other", UID: "v"}}}
	post := func(r *http.Request) error {
		raw, _ := json.Marshal(b)
		r.Body = io.NopCloser(bytes.NewReader(raw))
		return s.powerTasks(httptest.NewRecorder(), r, nil)
	}
	if post(one) == nil {
		t.Fatal("out of scope accepted")
	}
	b.Targets[0].Namespace = "lab"
	deskOK(t, post(one))
	b.Action = "stop"
	if post(one) == nil {
		t.Fatal("conflicting batch ID accepted")
	}
	two.Method = "GET"
	w := httptest.NewRecorder()
	deskOK(t, s.powerTasks(w, two, nil))
	var result client.PowerTasks
	deskOK(t, json.Unmarshal(w.Body.Bytes(), &result))
	if len(result.Items) != 0 {
		t.Fatal("another actor's tasks leaked")
	}
	delete(s.Managed.roles, "one")
	var pending []powerRecord
	deskOK(t, s.Desk.db.View(func(tx state.Tx) error { var e error; pending, e = pendingTasks(tx); return e }))
	if len(pending) != 1 {
		t.Fatal("expected queued task")
	}
	if _, e := s.powerAccess(context.Background(), pending[0]); e == nil {
		t.Fatal("revoked operator allowed")
	}
}
func TestDeskRestoreNeverReplaysPendingWork(t *testing.T) {
	s := deskFixture(t)
	h := s.Handler()
	b := client.PowerBatch{Id: deskID(), Action: "start", Targets: []client.PowerTarget{{Name: "vm", Namespace: "lab", UID: "v"}}}
	deskCall(t, h, "POST", "tasks", b, 202)
	key, e := s.Desk.key()
	deskOK(t, e)
	data, e := state.Seal(s.Desk.db, key, time.Now())
	deskOK(t, e)
	dest := deskFixture(t)
	h = dest.Handler()
	var review client.RestoreReview
	deskOK(t, json.Unmarshal(deskCall(t, h, "POST", "restore/review", data, 200), &review))
	deskCall(t, h, "POST", "restore/apply", data, 200, "X-Desk-Review", review.Ticket, "X-Desk-Confirm", "RESTORE")
	var items client.PowerTasks
	deskOK(t, json.Unmarshal(deskCall(t, h, "GET", "tasks", nil, 200), &items))
	if len(items.Items) != 1 || items.Items[0].State != "Unknown" {
		t.Fatal("restored task could be replayed")
	}
	deskOK(t, dest.Desk.db.View(func(tx state.Tx) error {
		rows, e := pendingTasks(tx)
		if len(rows) != 0 {
			t.Fatal("restored task queued")
		}
		return e
	}))
}
func TestDeskMemoryAndMissingKey(t *testing.T) {
	d, a, e := OpenDesk("", "", "")
	deskOK(t, e)
	defer d.Close()
	s := &Server{Desk: d, Activity: a, Mode: "local", Writes: true, Cluster: &kube.Connection{}}
	h := s.Handler()
	deskCall(t, h, "POST", "backups", nil, 409)
	if a.recordExportStart(ActivityEntry{Time: time.Now()}, true) == nil {
		t.Fatal("memory treated as durable audit")
	}
	s.Mode = "cluster"
	if s.canQueue(httptest.NewRequest("GET", "/", nil)) {
		t.Fatal("caller token background queue enabled")
	}
}

func TestProvisioningStopChecksPendingInstanceAndFlux(t *testing.T) {
	for _, tc := range []struct{ name, owner, instance, phase, want string }{
		{"pending", "", "boot", "Pending", "Requested"},
		{"replacement", "", "different", "Pending", "Skipped"},
		{"already running", "", "boot", "Running", "Skipped"},
		{"Flux", "flux-system", "boot", "Pending", "Skipped"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := deskFixture(t)
			var writes atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case strings.HasSuffix(r.URL.Path, "/selfsubjectaccessreviews"):
					fmt.Fprint(w, `{"apiVersion":"authorization.k8s.io/v1","kind":"SelfSubjectAccessReview","status":{"allowed":true}}`)
				case strings.HasSuffix(r.URL.Path, "/stop"):
					writes.Add(1)
					w.WriteHeader(202)
				case strings.Contains(r.URL.Path, "/virtualmachineinstances/"):
					fmt.Fprintf(w, `{"metadata":{"name":"vm","uid":%q,"resourceVersion":"2","ownerReferences":[{"kind":"VirtualMachine","name":"vm","uid":"original","controller":true}]},"status":{"phase":%q}}`, tc.instance, tc.phase)
				case strings.Contains(r.URL.Path, "/virtualmachines/"):
					fmt.Fprintf(w, `{"metadata":{"name":"vm","uid":"original","resourceVersion":"1","labels":{"kustomize.toolkit.fluxcd.io/name":%q,"kustomize.toolkit.fluxcd.io/namespace":"flux-system"}},"spec":{"runStrategy":"Always","template":{"spec":{"domain":{}}}},"status":{"printableStatus":"Provisioning","created":true}}`, tc.owner)
				default:
					t.Errorf("unexpected upstream %s", r.URL.Path)
					w.WriteHeader(500)
				}
			}))
			defer upstream.Close()
			s.Cluster = &kube.Connection{Base: upstream.URL, Transport: upstream.Client().Transport}
			deskCall(t, s.Handler(), "POST", "tasks", client.PowerBatch{Id: deskID(), Action: "stop", Targets: []client.PowerTarget{{Namespace: "lab", Name: "vm", UID: "original", InstanceUID: "boot", ResourceVersion: "1", InstanceVersion: "2"}}}, 202)
			latest := func() powerRecord {
				var rows []powerRecord
				deskOK(t, s.Desk.db.View(func(tx state.Tx) error { var err error; rows, err = readTasks(tx); return err }))
				return rows[len(rows)-1]
			}
			s.stepPower(context.Background(), latest())
			if got := latest(); got.Task.State != tc.want || (writes.Load() == 1) != (tc.want == "Requested") {
				t.Fatalf("got %s, writes %d, want %s", got.Task.State, writes.Load(), tc.want)
			}
		})
	}
}

type powerTransport func(*http.Request) (*http.Response, error)

func (f powerTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
