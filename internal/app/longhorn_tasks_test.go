package app

import (
	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLonghornTaskJournal(t *testing.T) {
	s := Server{Mode: "local", Cluster: &kube.Connection{Base: "https://lab.invalid"}}
	r := httptest.NewRequest("POST", "/", nil)
	p := lhPlan{longhornRequest: longhornRequest{providerNamespace: "longhorn-system"}, body: map[string]any{"fromBackup": "private-backup-url"}}
	in := client.LonghornIntent{Action: "restore", Name: "source", UID: "one", Revision: "10", Values: map[string]string{"name": "copy"}}
	cmd := client.LonghornCommand{Title: "Restore copy"}
	if _, e := s.lhBegin(r, &p, "backups", in, cmd); e == nil {
		t.Fatal("missing persistent state")
	}
	db := t.TempDir() + "/desk.db"
	s.Desk = lhTestDesk(t, db)
	task, e := s.lhBegin(r, &p, "backups", in, cmd)
	if e != nil {
		t.Fatal(e)
	}
	if task.Kind != "volumes" || task.Name != "copy" || task.UID != "" {
		t.Fatal(task)
	}
	if e = s.Desk.Close(); e != nil {
		t.Fatal(e)
	}
	s.Desk = lhTestDesk(t, db)
	if _, e = s.lhBegin(r, &p, "backups", in, cmd); e == nil {
		t.Fatal("replayed an interrupted submission")
	}
	err := s.Desk.db.View(func(tx state.Tx) error {
		if strings.Contains(string(tx.Get(state.Meta, task.key())), "private-backup-url") {
			t.Fatal("credential in journal")
		}
		rows, e := lhRows(tx, s.lhScope("another", "longhorn-system")+"/")
		if e != nil || len(rows) > 0 {
			t.Fatal("cross-actor task")
		}
		rows, e = lhRows(tx, s.lhScope("local", "another")+"/")
		if e != nil || len(rows) > 0 {
			t.Fatal("cross-namespace task")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	task.At = time.Now().Add(-20 * time.Minute)
	if got := s.lhObserve(p.longhornRequest, task); got.State != "Unknown" {
		t.Fatal(got)
	}
}
func TestLonghornRevertChecksHead(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case longhornTestGroup:
			fmt.Fprint(w, `{"groupVersion":"longhorn.io/v1beta2","resources":[{"name":"snapshots","kind":"Snapshot","namespaced":true,"verbs":["get"]}]}`)
		case longhornTestPath + "/snapshots/removed":
			w.WriteHeader(404)
		case longhornTestPath + "/snapshots/denied":
			w.WriteHeader(403)
		case longhornTestPath + "/snapshots/point":
			fmt.Fprint(w, `{"apiVersion":"longhorn.io/v1beta2","kind":"Snapshot","metadata":{"name":"point","uid":"one","namespace":"longhorn-system","resourceVersion":"2"},"status":{"readyToUse":true,"children":{"volume-head":true}}}`)
		default:
			t.Error("unexpected call")
			w.WriteHeader(404)
		}
	}))
	defer up.Close()
	q := longhornRequest{ctx: t.Context(), c: kube.NewClients(up.URL, up.Client()), providerNamespace: "longhorn-system"}
	task := lhTask{Name: "point", UID: "one", Revision: "2", Kind: "snapshots", Action: "snapshotRevert"}
	if got, _ := task.inspect(q); got != "Observed" {
		t.Fatal("unchanged snapshot revision with head", got)
	}
	deletion := lhTask{Kind: "snapshots", UID: "old", Name: "removed", Action: "delete"}
	if got, _ := deletion.inspect(q); got != "Observed" {
		t.Fatal(got)
	}
	deletion.Name = "denied"
	if got, _ := deletion.inspect(q); got != "Pending" {
		t.Fatal(got)
	}
	task.UID = "old"
	if got, _ := task.inspect(q); got != "Replaced" {
		t.Fatal(got)
	}
}
func TestLonghornNoRawEventMessages(t *testing.T) {
	b, _ := json.Marshal(lhEventExplanation("FailedMount"))
	if !strings.Contains(string(b), "mount") {
		t.Fatal("no operator guidance")
	}
	if strings.Contains(lhEventExplanation("private-url"), "private-url") {
		t.Fatal("interpolated provider message")
	}
}

func TestLonghornOrphanIdentityAndManagedTransport(t *testing.T) {
	id := "orphan-" + strings.Repeat("b", 64)
	if !lhValidName("orphans", id) || lhValidName("volumes", id) || lhValidName("orphans", id+"/status") || lhValidName("orphans", id+"f") {
		t.Fatal("invalid orphan identity")
	}
	t.Setenv("CLUSTERDESK_LONGHORN_SERVICE", "true")
	s := Server{Mode: "managed", Cluster: &kube.Connection{Base: "https://cluster.invalid"}}
	q := longhornRequest{providerNamespace: "longhorn-system"}
	cred := gitMock(func(r *http.Request) (*http.Response, error) {
		t.Fatal("used Kubernetes credentials for manager service")
		return nil, nil
	})
	c := s.lhClient(&http.Client{Transport: cred})
	tr, ok := c.Transport.(*http.Transport)
	if !ok || tr.Proxy != nil || c.Jar != nil || c.CheckRedirect(nil, nil) != http.ErrUseLastResponse || s.lhEndpoint(q, "settings") != "http://longhorn-backend.longhorn-system.svc:9500/v1/settings" {
		t.Fatal("untrusted transport")
	}
	s.Mode = "local"
	if !strings.HasPrefix(s.lhEndpoint(q, "settings"), s.Cluster.Base+"/api/v1/") {
		t.Fatal("local mode must retain the Kubernetes proxy")
	}
}

func TestLonghornPurgeObservesEngine(t *testing.T) {
	status := `{}`
	engine := "engine-1"
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case longhornTestGroup:
			fmt.Fprint(w, `{"groupVersion":"longhorn.io/v1beta2","resources":[{"name":"volumes","kind":"Volume","namespaced":true,"verbs":["get"]},{"name":"engines","kind":"Engine","namespaced":true,"verbs":["list"]}]}`)
		case longhornTestPath + "/volumes/orders":
			fmt.Fprint(w, `{"apiVersion":"longhorn.io/v1beta2","kind":"Volume","metadata":{"name":"orders","uid":"one","namespace":"longhorn-system","resourceVersion":"2"}}`)
		case longhornTestPath + "/engines":
			if r.URL.Query().Get("labelSelector") != "longhornvolume=orders" {
				t.Error("unscoped engines")
			}
			fmt.Fprintf(w, `{"apiVersion":"longhorn.io/v1beta2","kind":"EngineList","items":[{"apiVersion":"longhorn.io/v1beta2","kind":"Engine","metadata":{"name":"orders-e-0","uid":%q,"resourceVersion":"5","namespace":"longhorn-system","ownerReferences":[{"apiVersion":"longhorn.io/v1beta2","kind":"Volume","uid":"one","name":"orders"}]},"spec":{"volumeName":"orders","active":true},"status":{"currentState":"running","currentReplicaAddressMap":{"a":"one","b":"two"},"purgeStatus":%s}}]}`, engine, status)
		default:
			t.Error("unexpected call")
			w.WriteHeader(404)
		}
	}))
	defer up.Close()
	q := longhornRequest{ctx: t.Context(), c: kube.NewClients(up.URL, up.Client()), providerNamespace: "longhorn-system"}
	s := Server{Mode: "local", Cluster: &kube.Connection{Base: "https://lab.invalid"}, Desk: lhTestDesk(t, t.TempDir()+"/desk.db")}
	p := lhPlan{longhornRequest: q}
	req := httptest.NewRequest("POST", "/", nil)
	in := client.LonghornIntent{Name: "orders", UID: "one", Revision: "2", Action: "snapshotPurge"}
	task, err := s.lhBegin(req, &p, "volumes", in, client.LonghornCommand{Title: "Purge"})
	if err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		got, reason := task.inspect(q)
		if got != want || strings.Contains(reason, "private") {
			t.Fatalf("want %s, got %s %s", want, got, reason)
		}
	}
	check("Pending")
	status = `{"one":{"state":"complete","progress":100,"isPurging":false}}`
	check("Pending")
	status = `{"one":{"state":"complete","progress":100,"isPurging":false},"two":{"state":"in_progress","progress":70,"isPurging":true}}`
	check("Pending")
	done := `{"one":{"state":"complete","progress":100,"isPurging":false},"two":{"state":"complete","progress":100,"isPurging":false}}`
	status = done
	check("Observed")
	// A later purge cannot reuse a previous pass, even after a restart.
	sample, err := task.purgeSample(q)
	if err != nil {
		t.Fatal(err)
	}
	task.Purge = sample.lhPurge
	check("Pending")
	status = `{"tcp://one":{"state":"complete","progress":100,"isPurging":false},"tcp://two":{"state":"in_progress","progress":45,"isPurging":true}}`
	check("Pending")
	raw, _ := json.Marshal(task)
	if strings.Contains(string(raw), "tcp://") {
		t.Fatal("journal leaked an endpoint")
	}
	var restarted lhTask
	if err := json.Unmarshal(raw, &restarted); err != nil {
		t.Fatal(err)
	}
	task = restarted
	status = done
	check("Observed")
	status = `{"one":{"state":"error","error":"private endpoint"},"two":{"state":"in_progress","isPurging":true}}`
	check("Failed")
	engine = "replacement"
	check("Replaced")
}

func TestLonghornTaskConvergence(t *testing.T) {
	interval, credential := "2m0s", "lab"
	modes, replicas := `{"r1":"RW","r2":"RW"}`, 2
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/replicas") || strings.HasSuffix(r.URL.Path, "/engines") {
			if r.URL.Query().Get("labelSelector") != "longhornvolume=orders" {
				t.Error("unscoped list")
			}
		}
		switch r.URL.Path {
		case longhornTestGroup:
			fmt.Fprint(w, `{"groupVersion":"longhorn.io/v1beta2","resources":[{"name":"volumes","kind":"Volume","namespaced":true,"verbs":["get"]},{"name":"backuptargets","kind":"BackupTarget","namespaced":true,"verbs":["get"]},{"name":"engines","kind":"Engine","namespaced":true,"verbs":["list"]},{"name":"replicas","kind":"Replica","namespaced":true,"verbs":["list"]}]}`)
		case longhornTestPath + "/backuptargets/lab":
			fmt.Fprintf(w, `{"apiVersion":"longhorn.io/v1beta2","kind":"BackupTarget","metadata":{"name":"lab","uid":"two","namespace":"longhorn-system","resourceVersion":"2"},"spec":{"pollInterval":%q,"credentialSecret":%q}}`, interval, credential)
		case longhornTestPath + "/volumes/orders":
			fmt.Fprint(w, `{"apiVersion":"longhorn.io/v1beta2","kind":"Volume","metadata":{"name":"orders","uid":"one","namespace":"longhorn-system","resourceVersion":"2"},"spec":{"numberOfReplicas":1},"status":{"state":"attached","robustness":"healthy"}}`)
		case longhornTestPath + "/replicas":
			if replicas < 0 {
				w.WriteHeader(403)
				return
			}
			rows := []string{}
			for i := 1; i <= replicas; i++ {
				rows = append(rows, fmt.Sprintf(`{"apiVersion":"longhorn.io/v1beta2","kind":"Replica","metadata":{"name":"r%[1]d","labels":{"longhornvolume":"orders"},"uid":"r%[1]d","namespace":"longhorn-system","resourceVersion":"2","ownerReferences":[{"apiVersion":"longhorn.io/v1beta2","kind":"Volume","uid":"one","name":"orders"}]},"spec":{"volumeName":"orders","active":true,"healthyAt":"2026-12-17T10:12:13Z"},"status":{"currentState":"running"}}`, i))
			}
			fmt.Fprintf(w, `{"apiVersion":"longhorn.io/v1beta2","kind":"ReplicaList","items":[%s]}`, strings.Join(rows, ","))
		case longhornTestPath + "/engines":
			fmt.Fprintf(w, `{"apiVersion":"longhorn.io/v1beta2","kind":"EngineList","items":[{"apiVersion":"longhorn.io/v1beta2","kind":"Engine","metadata":{"name":"orders-e-0","uid":"e1","resourceVersion":"5","namespace":"longhorn-system","ownerReferences":[{"apiVersion":"longhorn.io/v1beta2","kind":"Volume","uid":"one","name":"orders"}]},"spec":{"volumeName":"orders","active":true},"status":{"currentState":"running","replicaModeMap":%s}}]}`, modes)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer up.Close()
	q := longhornRequest{ctx: t.Context(), c: kube.NewClients(up.URL, up.Client()), providerNamespace: "longhorn-system"}
	check := func(task lhTask, want string) {
		t.Helper()
		if got, msg := task.inspect(q); got != want {
			t.Errorf("%s: got %s (%s), want %s", task.Action, got, msg, want)
		}
	}
	target := lhTask{Kind: "backuptargets", Name: "lab", UID: "two", Revision: "1", Action: "backupTargetUpdate", Expected: map[string]string{"pollInterval": lhDigest("120"), "credentialSecret": lhDigest("lab")}}
	check(target, "Observed")
	for _, interval = range []string{"2m1s", "120.5s", "garbage"} {
		check(target, "Pending")
	}
	interval, credential = "120s", "different"
	check(target, "Pending")
	count := lhTask{Kind: "volumes", Name: "orders", UID: "one", Revision: "1", Action: "updateReplicaCount", Expected: map[string]string{"numberOfReplicas": lhDigest(1)}}
	check(count, "Pending")
	replicas = 1
	for _, modes = range []string{`{"r1":"RW","r2":"RW"}`, `{"r1":"WO"}`, `{"wrong":"RW"}`, `{}`} {
		check(count, "Pending")
	}
	modes = `{"r1":"RW"}`
	check(count, "Observed")
	replicas = -1
	check(count, "Pending")
}
