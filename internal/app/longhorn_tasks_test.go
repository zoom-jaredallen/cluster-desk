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
