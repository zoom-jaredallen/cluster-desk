package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	client "clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
	"clusterdesk.local/clusterdesk/internal/state"
)

func TestVerifyRestoreWithInstallerHistory(t *testing.T) {
	s := deskFixture(t)
	key, err := s.Desk.key()
	deskOK(t, err)
	for _, local := range []bool{false, true} {
		if local {
			priorInstallerWrite(t, s, handoffStart())
		}
		raw, err := state.Seal(s.Desk.db, key, time.Now())
		deskOK(t, err)
		e := verifyRestore(s.Desk.path, raw, key)
		t.Logf("local installer row %v verification result %v", local, e)
		if e != nil {
			t.Error(e)
		}
	}
}

func TestTemplateCloneSources(t *testing.T) {
	var o apps.StatefulSet
	deskOK(t, json.Unmarshal([]byte(`{"metadata":{"name":"db","namespace":"lab"},"spec":{"replicas":0,"volumeClaimTemplates":[{"metadata":{"name":"cache"},"spec":{"dataSource":{"kind":"PersistentVolumeClaim","name":"data"}}}]}}`), &o))
	var p core.PodSpec
	deskOK(t, json.Unmarshal([]byte(`{"volumes":[{"name":"cache","ephemeral":{"volumeClaimTemplate":{"spec":{"dataSourceRef":{"kind":"PersistentVolumeClaim","name":"data"}}}}}]}`), &p))
	r := storageReference{claim: "data", namespace: "lab"}
	if !r.statefulClaims(&o) {
		t.Error("StatefulSet clone dependency omitted")
	}
	if !r.podVolumes(&p, "") {
		t.Error("Ephemeral clone dependency omitted")
	}
}

func TestLonghornMalformedDiskMap(t *testing.T) {
	f := map[string]string{}
	lhNested(f, map[string]any{"disks": "unexpected"}, "disks", "allowScheduling")
	if f["disksIncomplete"] != "true" {
		t.Errorf("invalid disk map projected as %v", f)
	}
}

func TestRecentPowerIncludesVisiblePending(t *testing.T) {
	s := deskFixture(t)
	var err error
	s.Modules, err = modules.New("")
	deskOK(t, err)
	s.Mode = "managed"
	s.Managed = &Managed{namespaces: []string{"lab"}}
	r := httptest.NewRequest("GET", "/api/v1/desk/tasks?recent=true", nil)
	r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{"one", "operator"}))
	owner := s.profileKey(r)
	deskOK(t, s.Desk.db.Update(func(tx state.Tx) error {
		for i := 0; i < 5000; i++ {
			p := powerRecord{Owner: owner, Task: client.PowerTask{Id: fmt.Sprintf("%019d-example-01", i), State: "Observed", Namespace: "lab", Name: "vm", At: i}}
			switch {
			case i < 47 || i == 4997:
				p.Task.State = "Requested"
			case i == 4998:
				p.Task.State = "Sending"
				p.Owner = "another"
			case i == 4999:
				p.Task.State = "Queued"
				p.Task.Namespace = "foreign"
			}
			if err := storeTask(tx, p); err != nil {
				return err
			}
		}
		return nil
	}))
	w := httptest.NewRecorder()
	deskOK(t, s.powerTasks(w, r, nil))
	var out client.PowerTasks
	deskOK(t, json.Unmarshal(w.Body.Bytes(), &out))
	if len(out.Items) != 100 {
		t.Fatalf("got %d tasks", len(out.Items))
	}
	last, pending := 4998, 0
	for _, task := range out.Items {
		if task.At >= last || task.Namespace != "lab" {
			t.Fatal("hidden, unordered or duplicate task")
		}
		last = task.At
		if pendingPower(task.State) {
			pending++
		}
	}
	if pending != 48 {
		t.Errorf("visible pending tasks: %d", pending)
	}
	s.Managed.namespaces = []string{"other"}
	w = httptest.NewRecorder()
	deskOK(t, s.powerTasks(w, r, nil))
	deskOK(t, json.Unmarshal(w.Body.Bytes(), &out))
	if len(out.Items) != 0 {
		t.Fatal("tasks survived namespace revocation")
	}
}

func TestMarketRouteGuardMissingIdentity(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"apiVersion":"networking.k8s.io/v1","kind":"IngressList","metadata":{"resourceVersion":"1"},"items":[{"metadata":{"namespace":"lab"}}]}`)
	}))
	defer srv.Close()
	if err := marketRouteGuard(t.Context(), kube.NewClients(srv.URL, srv.Client()), "lab", "site"); err == nil {
		t.Error("guard accepted malformed ingress evidence")
	}
}

func TestCloneSourceScope(t *testing.T) {
	ref := storageReference{namespace: "lab", claim: "data"}
	other, group := "other", "snapshot.storage.k8s.io"
	src := &core.TypedObjectReference{Kind: "PersistentVolumeClaim", Name: "data", Namespace: &other}
	p := core.PersistentVolumeClaim{Spec: core.PersistentVolumeClaimSpec{DataSourceRef: src}}
	if ref.cloneSource(&p.Spec) {
		t.Fatal("foreign claim blocked local disk")
	}
	src.Namespace = nil
	src.APIGroup = &group
	if ref.cloneSource(&p.Spec) {
		t.Fatal("non-core claim blocked local disk")
	}
	src.APIGroup = nil
	src.Kind = "VolumeSnapshot"
	if ref.cloneSource(&p.Spec) {
		t.Fatal("snapshot confused with claim")
	}
	src.Kind = "PersistentVolumeClaim"
	if !ref.cloneSource(&p.Spec) || pendingClaimSources(&p, "lab")[1] != "data" {
		t.Fatal("local source missing")
	}
	p.Status.Phase = core.ClaimBound
	if pendingClaimSources(&p, "lab") != [2]string{} {
		t.Fatal("bound clone treated as pending")
	}
}

func TestInstallerRestoreVerificationPreservesEvidence(t *testing.T) {
	for _, terminal := range []bool{false, true} {
		e := handoffStart()
		if terminal {
			e.Action = marketplaceEvent("", "ready")
			e.Status = 200
		}
		raw, err := json.Marshal(e)
		deskOK(t, err)
		var fields map[string]json.RawMessage
		deskOK(t, json.Unmarshal(raw, &fields))
		fields["future"] = json.RawMessage("42")
		original, err := json.Marshal(fields)
		deskOK(t, err)
		fields["importedInstaller"] = json.RawMessage("true")
		imported, err := json.Marshal(fields)
		deskOK(t, err)
		if !restoredRecord(state.Activity, original, imported) || !restoredRecord(state.Activity, imported, imported) {
			t.Fatal("valid imported marker rejected")
		}
		if restoredRecord(state.Activity, original, original) || restoredRecord(state.Activity, imported, original) {
			t.Fatal("missing provenance accepted")
		}
		fields["future"] = json.RawMessage("43")
		changed, err := json.Marshal(fields)
		deskOK(t, err)
		if restoredRecord(state.Activity, original, changed) {
			t.Fatal("changed field accepted")
		}
	}
	if restoredRecord(state.Activity, []byte("{}"), []byte(`{"importedInstaller":true}`)) {
		t.Fatal("changed ordinary activity accepted")
	}
}

func TestActivityDatabasePruningLimit(t *testing.T) {
	d := deskFixture(t).Desk
	now := time.Now().UTC()
	deskOK(t, d.db.Update(func(tx state.Tx) error {
		for i := 0; i < 10001; i++ {
			if err := putRecord(tx, state.Activity, fmt.Sprintf("%05d", i), ActivityEntry{Time: now}); err != nil {
				return err
			}
		}
		if err := prune(tx, client.DeskPolicy{ActivityDays: 1, TaskDays: 1}, now); err != nil {
			return err
		}
		if tx.Get(state.Activity, "00000") != nil || tx.Get(state.Activity, "00001") == nil || tx.Get(state.Activity, "10000") == nil {
			t.Fatal("unexpected retention boundary")
		}
		return nil
	}))
}

func TestLonghornDiskEvidence(t *testing.T) {
	for _, raw := range []any{nil, "bad", map[string]any{"fast": nil}, map[string]any{"fast": "bad"}} {
		f := map[string]string{}
		lhNested(f, map[string]any{"diskStatus": raw}, "diskStatus", "storageMaximum")
		if f["diskStatusIncomplete"] != "true" {
			t.Error("incomplete status reported as complete")
		}
	}
	f := map[string]string{}
	lhNested(f, map[string]any{"disks": map[string]any{}}, "disks", "allowScheduling")
	if f["disks"] != "{}" || f["disksIncomplete"] != "" {
		t.Error("valid diskless node rejected")
	}
	conditions := []any{map[string]any{"type": "Ready", "status": "True"}, map[string]any{"type": "Ready", "status": "False"}, map[string]any{"type": "Schedulable", "status": "True"}}
	status := map[string]any{"conditions": conditions}
	n := &unstructured.Unstructured{Object: map[string]any{"status": status, "spec": map[string]any{"allowScheduling": true}}}
	if lhProject("nodes", n).Fields["condition.Ready"] != "Unknown" || longhornCondition(status, "Ready", "conditions") != "Unknown" {
		t.Fatal("conflicting readiness considered conclusive")
	}
}

func TestLonghornPartialCapacity(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case longhornTestGroup:
			longhornTestDiscovery(w)
		case longhornTestPath + "/volumes":
			fmt.Fprintf(w, `{"apiVersion":"longhorn.io/v1beta2","kind":"VolumeList","items":[%s]}`, longhornTestVolume)
		case longhornTestPath + "/nodes":
			fmt.Fprint(w, `{"apiVersion":"longhorn.io/v1beta2","kind":"NodeList","items":[
   {"apiVersion":"longhorn.io/v1beta2","kind":"Node","metadata":{"name":"node-a","namespace":"longhorn-system","uid":"node-1"},"spec":{"disks":{"ssd":{"storageReserved":5}}},"status":{"diskStatus":{"ssd":{"storageMaximum":100,"storageAvailable":50,"storageScheduled":180}}}},
   {"apiVersion":"longhorn.io/v1beta2","kind":"Node","metadata":{"name":"node-b","namespace":"longhorn-system","uid":"node-2"},"spec":{"disks":"invalid"},"status":{"diskStatus":{}}}]}`)
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer up.Close()
	w := longhornTestRequest(up, "local", "", false, longhornTestAPI)
	var inventory client.LonghornInventory
	deskOK(t, json.Unmarshal(w.Body.Bytes(), &inventory))
	c := inventory.Capacity
	if c == nil || c.State != "partial" || c.CapacityBytes != nil || c.ScheduledBytes != nil || len(c.Disks) != 1 || c.Disks[0].ScheduledBytes == nil || *c.Disks[0].ScheduledBytes != 180 {
		t.Fatal("lost local evidence or supplied partial totals", w.Body.String())
	}
}

func TestActivityRetryLimitStillEmitsAuditEvent(t *testing.T) {
	a := deskFixture(t).Activity
	a.pending = map[string]ActivityEntry{}
	for i := 0; i < activityLimit; i++ {
		a.pending[fmt.Sprint(i)] = ActivityEntry{}
	}
	var logs bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(previous)
	err := a.record(ActivityEntry{Action: "PATCH /api/v1/example", Actor: "observer", RequestID: "request-42", Status: 403})
	if err == nil || !bytes.Contains(logs.Bytes(), []byte("activity persistence failed")) || !bytes.Contains(logs.Bytes(), []byte(`"requestId":"request-42"`)) {
		t.Error("missing persistence warning or audit event at retry limit")
	}
}

func TestInstallerArchiveRejectsAmbiguousProvenance(t *testing.T) {
	s := deskFixture(t)
	raw, err := json.Marshal(handoffStart())
	deskOK(t, err)
	var row map[string]json.RawMessage
	deskOK(t, json.Unmarshal(raw, &row))
	row["importedinstaller"] = json.RawMessage("false")
	src, err := json.Marshal(row)
	deskOK(t, err)
	row["importedInstaller"] = json.RawMessage("true")
	dst, err := json.Marshal(row)
	deskOK(t, err)
	if restoredRecord(state.Activity, src, dst) {
		t.Error("verification accepted conflicting marker")
	}
	if err := s.Desk.db.Update(func(tx state.Tx) error { return restoreActivity(tx, "test", src) }); err == nil {
		t.Error("restore accepted ambiguous marker")
	}
}

func TestLonghornRejectsNonscalarEvidence(t *testing.T) {
	spec := map[string]any{"allowScheduling": []any{"true"}, "storageReserved": []any{"0"}}
	status := map[string]any{"storageMaximum": []any{"100"}, "storageAvailable": int64(45), "storageScheduled": int64(80)}
	f := map[string]string{}
	lhFields(f, spec, "allowScheduling storageReserved")
	lhFields(f, status, "storageMaximum storageAvailable storageScheduled")
	if f["allowScheduling"] != "" || f["storageMaximum"] != "" || f["storageReserved"] != "" || f["storageAvailable"] != "45" {
		t.Fatal("invalid values supplied capacity or scheduling evidence")
	}
}
