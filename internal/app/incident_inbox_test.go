package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
	batch "k8s.io/api/batch/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
)

func incidentFixture(t *testing.T, s *Server, now func() time.Time, upstream http.HandlerFunc) func(string, int) client.IncidentInboxResult {
	t.Helper()
	host := httptest.NewServer(upstream)
	t.Cleanup(host.Close)
	s.Cluster = &kube.Connection{Base: host.URL}
	inbox := newIncidentInbox(now)
	return func(query string, code int) client.IncidentInboxResult {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/v1/operations/incidents"+query, nil)
		if s.Mode == "managed" {
			r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{"reader", "viewer"}))
		}
		w := httptest.NewRecorder()
		if err := inbox.read(s, w, r, host.Client()); err != nil {
			fail(w, err)
		}
		if w.Code != code || strings.Contains(w.Body.String(), "private-fixture") || w.Body.Len() > 512<<10 {
			t.Fatalf("unexpected response %d %s", w.Code, w.Body.String())
		}
		var result client.IncidentInboxResult
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
}

func TestIncidentInboxBackupReplayAndRecovery(t *testing.T) {
	start := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	now := start
	var step atomic.Int32
	read := incidentFixture(t, &Server{Mode: "local", Writes: true}, func() time.Time { return now }, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		stage := step.Load()
		if r.Method != "GET" {
			t.Error("unexpected write")
		}
		p := marketRecoveryPlan{Action: "backup", Release: "desk-web", Source: "desk-repo-test", Profile: "nginx:1.1.0:small:0:desk-web"}
		switch r.URL.Path {
		case "/apis/batch/v1/namespaces/lab/jobs":
			failed := p.job("lab", "nightly")
			failed.UID, failed.ResourceVersion, failed.CreationTimestamp = "job-one", "2", meta.NewTime(start.Add(-time.Hour))
			failed.Status.Conditions = []batch.JobCondition{{Type: batch.JobFailed, Status: core.ConditionTrue, Message: "private-fixture"}}
			if stage == 4 {
				failed.UID = "job-new"
				failed.CreationTimestamp = meta.NewTime(start.Add(2 * time.Minute))
			}
			items := []batch.Job{*failed}
			if stage > 0 {
				newer := p.job("lab", "retry")
				newer.UID, newer.ResourceVersion, newer.CreationTimestamp = "retry-one", "3", meta.NewTime(start)
				newer.Status.Conditions = []batch.JobCondition{{Type: batch.JobComplete, Status: core.ConditionTrue}}
				items = append(items, *newer)
			}
			output(w, 200, batch.JobList{TypeMeta: meta.TypeMeta{APIVersion: "batch/v1", Kind: "JobList"}, Items: items})
		case "/api/v1/namespaces/lab/pods":
			if stage == 2 {
				http.Error(w, "private-fixture", 503)
				return
			}
			owner := types.UID("retry-one")
			if stage == 1 {
				owner = "wrong-job"
			}
			pod := core.Pod{ObjectMeta: meta.ObjectMeta{Name: "backup-runner", Namespace: "lab", UID: "pod-one", ResourceVersion: "1", Labels: map[string]string{taskLabel: "v1"}, OwnerReferences: []meta.OwnerReference{{APIVersion: "batch/v1", Kind: "Job", Controller: ptr.To(true), Name: "retry", UID: owner}}}}
			pod.Status.Phase = core.PodSucceeded
			pod.Status.ContainerStatuses = []core.ContainerStatus{{Name: "recovery", State: core.ContainerState{Terminated: &core.ContainerStateTerminated{Message: strings.Repeat("b", 64)}}}}
			output(w, 200, core.PodList{TypeMeta: meta.TypeMeta{APIVersion: "v1", Kind: "PodList"}, Items: []core.Pod{pod}})
		default:
			http.NotFound(w, r)
		}
	})
	var fingerprint string
	for i, stage := range []int32{2, 0, 0, 0, 1, 2, 3, 4} {
		step.Store(stage)
		now = start.Add(time.Duration(i) * time.Minute)
		got := read("?namespace=lab", 200)
		if len(got.Items) != 1 {
			t.Fatalf("stage %d expected a single incident, got %+v", stage, got)
		}
		row := got.Items[0]
		if i == 0 {
			fingerprint = row.Fingerprint
		}
		if !strings.Contains(row.RecoveryLink, "item=nightly") || !strings.Contains(row.RecoveryLink, "uid="+row.Affected.UID) || (row.Fingerprint == fingerprint) != (stage != 4) {
			t.Fatalf("unstable identity %+v", row)
		}
		if stage == 0 && (row.FirstObservedAt != start.Format(time.RFC3339) || row.LastObservedAt != now.Format(time.RFC3339)) {
			t.Fatalf("times %+v", row)
		}
		expected := []string{"active", "active", "unknown", "resolved", "active"}[stage]
		if row.State != expected {
			t.Fatalf("stage %d expected %s, got %+v", stage, expected, row)
		}
	}
}

func TestIncidentInboxScopeAndPagination(t *testing.T) {
	read := incidentFixture(t, &Server{Mode: "managed", Managed: &Managed{namespaces: []string{"lab"}}}, time.Now, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || !strings.Contains(r.URL.Path, "/namespaces/lab/") || strings.Contains(r.URL.Path, "/jobs") || strings.Contains(r.URL.Path, "longhorn") {
			t.Errorf("unauthorized request %s", r.URL.Path)
		}
		if !strings.HasSuffix(r.URL.Path, "/pods") {
			http.Error(w, "private-fixture", 403)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"apiVersion":"v1","kind":"PodList","items":[{"metadata":{"name":"one","namespace":"lab","uid":"one","resourceVersion":"1"},"status":{"phase":"Pending"}},{"metadata":{"name":"two","namespace":"lab","uid":"two","resourceVersion":"2"},"status":{"phase":"Pending"}}]}`)
	})
	read("?namespace=other", 403)
	read("?limit=101", 400)
	first := read("?limit=1", 200)
	if len(first.Items) != 1 || first.Continue == "" {
		t.Fatalf("expected partial page %+v", first)
	}
	next := "?limit=1&continue=" + url.QueryEscape(first.Continue)
	read(next+"&namespace=lab", 400)
	second := read(next, 200)
	if len(second.Items) != 1 || second.Continue != "" || first.Items[0].Fingerprint == second.Items[0].Fingerprint {
		t.Fatalf("invalid next page %+v", second)
	}
	denied := false
	for _, s := range second.Sources {
		denied = denied || s.State == "denied"
	}
	if !denied {
		t.Fatal("no failed source disclosure")
	}
}

func TestIncidentInboxLocalChecksAndPartialEvidence(t *testing.T) {
	t.Setenv("CLUSTERDESK_LONGHORN_NAMESPACE", "longhorn-system")
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var stage atomic.Int32
	read := incidentFixture(t, &Server{Mode: "local"}, func() time.Time { return now }, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != "GET" {
			t.Errorf("unexpected write to %s", r.URL.Path)
		}
		one := func(version, kind, ns, body string) {
			fmt.Fprintf(w, `{"apiVersion":%q,"kind":%q,"items":[{"metadata":{"namespace":%q,"name":"shop","uid":%q,"resourceVersion":"20","generation":2,"annotations":{"test":"private-fixture"}},%s}]}`, version, kind+"List", ns, kind+"-1", body)
		}
		switch r.URL.Path {
		case "/api/v1/services":
			one("v1", "Service", "lab", `"spec":{"selector":{"app":"web"}}`)
		case "/apis/discovery.k8s.io/v1/endpointslices":
			switch stage.Load() {
			case 0:
				fmt.Fprint(w, `{"apiVersion":"discovery.k8s.io/v1","kind":"EndpointSliceList","items":[{"metadata":{"name":"web-1","namespace":"lab","uid":"slice","resourceVersion":"1","labels":{"kubernetes.io/service-name":"shop"},"ownerReferences":[{"apiVersion":"v1","kind":"Service","name":"shop","uid":"Service-1","controller":true}]},"endpoints":null}]}`)
			case 4:
				fmt.Fprint(w, `{"apiVersion":"discovery.k8s.io/v1","kind":"EndpointSliceList","items":[]}`)
			case 1:
				http.Error(w, "private-fixture", 403)
			default:
				uid := "Service-1"
				if stage.Load() == 2 {
					uid = "old"
				}
				fmt.Fprintf(w, `{"apiVersion":"discovery.k8s.io/v1","kind":"EndpointSliceList","items":[{"metadata":{"name":"web-1","namespace":"lab","uid":"slice","resourceVersion":"1","labels":{"kubernetes.io/service-name":"shop"},"ownerReferences":[{"apiVersion":"v1","kind":"Service","name":"shop","uid":%q,"controller":true}]},"endpoints":[{"addresses":["10.2.0.1"],"conditions":{"ready":true}}]}]}`, uid)
			}
		case "/api/v1/nodes":
			one("v1", "Node", "", `"status":{"conditions":[{"type":"DiskPressure","status":"True"}]}`)
		case "/apis/apps/v1/deployments":
			one("apps/v1", "Deployment", "lab", `"status":{"observedGeneration":2,"conditions":[{"type":"Progressing","status":"False","reason":"ProgressDeadlineExceeded","message":"private-fixture"}]}`)
		case "/apis/kubevirt.io/v1/virtualmachines":
			one("kubevirt.io/v1", "VirtualMachine", "lab", `"status":{"printableStatus":"CrashLoopBackOff"}`)
		case "/apis/kustomize.toolkit.fluxcd.io/v1/kustomizations":
			one("kustomize.toolkit.fluxcd.io/v1", "Kustomization", "lab", `"status":{"observedGeneration":2,"conditions":[{"type":"Stalled","status":"True"}]}`)
		case "/apis/longhorn.io/v1beta2":
			longhornTestDiscovery(w)
		case "/apis/longhorn.io/v1beta2/namespaces/longhorn-system/volumes":
			one("longhorn.io/v1beta2", "Volume", "longhorn-system", `"status":{"robustness":"degraded"}`)
		case "/apis/cert-manager.io/v1/certificates":
			one("cert-manager.io/v1", "Certificate", "lab", `"status":{"notAfter":"2026-01-22T00:00:00Z"}`)
		default:
			http.NotFound(w, r)
		}
	})
	for i, want := range []string{"active", "unknown", "unknown", "resolved", "active"} {
		stage.Store(int32(i))
		got := read("", 200)
		if len(got.Items) != 7 {
			t.Fatalf("incomplete snapshot %+v", got)
		}
		for _, row := range got.Items {
			expected := "active"
			switch row.Affected.Kind {
			case "Service":
				expected = want
			case "Certificate":
				expected = "recommendation"
			}
			if row.State != expected || row.Fingerprint == "" || !strings.HasPrefix(row.RecoveryLink, "#/") {
				t.Fatalf("state or recovery link %+v", row)
			}
			if row.State == "resolved" && strings.Contains(row.Reason, "no ready endpoints") {
				t.Error("recovered Service still described as failing")
			}
		}
	}
}

func TestIncidentInboxCancellationAndReadOnlyRoute(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s := &Server{Cluster: &kube.Connection{Base: "http://127.0.0.1"}, Mode: "local"}
	registrations := 0
	s.registerIncidentInbox(func(pattern string, write bool, action func(http.ResponseWriter, *http.Request, *http.Client) error) {
		registrations++
		if pattern != "GET /api/v1/operations/incidents" || write {
			t.Errorf("unexpected route %q", pattern)
		}
		req := httptest.NewRequest("GET", "/api/v1/operations/incidents", nil).WithContext(ctx)
		if err := action(httptest.NewRecorder(), req, http.DefaultClient); err != context.Canceled {
			t.Fatalf("expected cancellation, got %v", err)
		}
	})
	if registrations != 1 {
		t.Fatal("missing route")
	}
}

func TestIncidentInbox500PodsAndRevokedAccess(t *testing.T) {
	var calls atomic.Int32
	var deny atomic.Bool
	read := incidentFixture(t, &Server{Mode: "managed", Managed: &Managed{namespaces: []string{"lab"}}}, time.Now, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/pods") {
			http.NotFound(w, r)
			return
		}
		if deny.Load() {
			http.Error(w, "private-fixture", 403)
			return
		}
		calls.Add(1)
		if r.URL.Query().Get("limit") != "100" {
			t.Error("unbounded inventory")
		}
		first, _ := strconv.Atoi(r.URL.Query().Get("continue"))
		if first >= 500 {
			t.Error("extra page")
			http.Error(w, "unexpected", 400)
			return
		}
		next := ""
		if first < 400 {
			next = strconv.Itoa(first + 100)
		}
		items := make([]core.Pod, 100)
		for i := range items {
			name := fmt.Sprintf("pod-%d", first+i)
			items[i] = core.Pod{ObjectMeta: meta.ObjectMeta{Name: name, Namespace: "lab", UID: types.UID(name), ResourceVersion: "42"}, Status: core.PodStatus{Phase: core.PodPending, Message: "private-fixture"}}
		}
		output(w, 200, core.PodList{TypeMeta: meta.TypeMeta{APIVersion: "v1", Kind: "PodList"}, ListMeta: meta.ListMeta{Continue: next}, Items: items})
	})
	got := read("", 200)
	if len(got.Items) != 50 || got.Continue == "" || calls.Load() != 5 {
		t.Fatalf("expected 50/500 and five bounded Pod list calls, got %d rows from %d calls", len(got.Items), calls.Load())
	}
	deny.Store(true)
	if got := read("", 200); len(got.Items) != 0 || got.Continue != "" {
		t.Fatal("cached rows leaked after revocation")
	}
	read("?continue="+got.Continue, 400)
}

func TestIncidentInboxDeskBackupAccess(t *testing.T) {
	d, _, err := OpenDesk("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer d.db.Close()
	if err := d.db.Update(func(tx state.Tx) error { return tx.Put(state.Meta, "error", []byte("private-fixture")) }); err != nil {
		t.Fatal(err)
	}
	s := &Server{Mode: "local", Writes: true, Desk: d}
	read := incidentFixture(t, s, time.Now, http.NotFound)
	if got := read("", 200); len(got.Items) != 1 || got.Items[0].Rule != "local-backup" || got.Items[0].State != "active" {
		t.Fatalf("missing Desk backup failure %+v", got.Items)
	}
	s.Writes = false
	if got := read("", 200); len(got.Items) > 0 {
		t.Fatal("failed backup shown to viewer")
	}
}
