package modules

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const example = `{"apiVersion":"clusterdesk.local/v1","name":"backups","resources":[{"group":"backup.example.org","version":"v1","resource":"backups","kind":"Backup","columns":{"Phase":"status.phase","Ready":"condition.Ready"}}]}`

func TestDraftPreviewUsesDeclaredColumnsOnly(t *testing.T) {
	draft := []byte(`{"apiVersion":"clusterdesk.local/v2","version":"1.0.0","name":"demo","resources":[{"group":"example.org","version":"v1","resource":"widgets","kind":"Widget","columns":{"Ready":"condition.Ready"}}]}`)
	fixture := []byte(`[{"apiVersion":"example.org/v1","kind":"Widget","metadata":{"name":"sample","namespace":"lab","annotations":{"note":"private"}},"status":{"phase":"private","conditions":[{"type":"Ready","status":"True","message":"private"}]}}]`)
	report, err := PreviewDraft(draft, fixture)
	if err != nil || len(report.Items) != 1 || report.Items[0].Fields["Ready"] != "True" {
		t.Fatal(err, report)
	}
	raw, _ := json.Marshal(report)
	if strings.Contains(string(raw), "private") {
		t.Fatal("undisclosed field in preview")
	}
	other := strings.Replace(string(fixture), `"Widget"`, `"Secret"`, 1)
	if _, err := PreviewDraft(draft, []byte(other)); err == nil {
		t.Fatal("unexpected fixture accepted")
	}
}

func TestWorkloadKind(t *testing.T) {
	reg, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/apis/batch/v1/namespaces/lab/jobs" || r.URL.Query().Get("limit") != "100" {
			t.Errorf("unexpected list: %s", r.URL)
		}
		fmt.Fprint(w, `{"apiVersion":"batch/v1","kind":"JobList","items":[{"metadata":{"name":"job","namespace":"lab"}}]}`)
	}))
	defer up.Close()
	out, err := reg.ReadKind(t.Context(), up.Client(), up.URL, "lab", "workloads", "Job")
	if err != nil || len(out.Items) != 1 || out.Items[0].Kind != "Job" {
		t.Fatal(err, out)
	}
	if _, err := reg.ReadKind(t.Context(), up.Client(), up.URL, "lab", "workloads", "Secret"); err == nil {
		t.Fatal("unknown kind allowed")
	}
}

func custom(t *testing.T, s string) (*Registry, error) {
	t.Helper()
	d := t.TempDir()
	if e := os.WriteFile(filepath.Join(d, "module.json"), []byte(s), 0600); e != nil {
		t.Fatal(e)
	}
	return New(d)
}
func TestCustomRead(t *testing.T) {
	m, e := custom(t, example)
	if e != nil {
		t.Fatal(e)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/apis/backup.example.org/v1":
			fmt.Fprint(w, `{"groupVersion":"backup.example.org/v1","resources":[{"name":"backups","namespaced":true,"kind":"Backup","verbs":["get","list"]}]}`)
		case "/apis/backup.example.org/v1/namespaces/lab/backups":
			if r.URL.Query().Get("limit") == "" {
				t.Error("missing page limit")
			}
			fmt.Fprint(w, `{"apiVersion":"backup.example.org/v1","kind":"BackupList","items":[{"metadata":{"name":"daily","namespace":"lab","annotations":{"key":"private"}},"spec":{"password":"secret"},"status":{"phase":"Complete","conditions":[{"type":"Ready","status":"True","message":"private data"}]}}]}`)
		default:
			t.Errorf("unexpected path %v", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	result, e := m.Read(context.Background(), server.Client(), server.URL, "lab", "backups")
	if e != nil || len(result.Items) != 1 {
		t.Fatalf("%+v %v", result, e)
	}
	i := result.Items[0]
	if i.Name != "daily" || i.Fields["Phase"] != "Complete" || i.Fields["Ready"] != "True" || len(i.Fields) != 2 {
		t.Fatalf("%+v", i)
	}
}
func TestRejectedManifest(t *testing.T) {
	for _, s := range []string{strings.Replace(example, "backup.example.org", "rbac.authorization.k8s.io", 1), strings.Replace(example, `"backups","kind"`, `"../secrets","kind"`, 1), strings.Replace(example, "status.phase", "spec.password", 1), strings.Replace(example, `"resource":"backups"`, `"resource":"secrets"`, 1), strings.Replace(example, `"name":"backups"`, `"name":"workloads"`, 1), example + `{}`} {
		if _, e := custom(t, s); e == nil {
			t.Errorf("accepted %s", s)
		}
	}
}
func TestAccess(t *testing.T) {
	m, e := custom(t, example)
	if e != nil {
		t.Fatal(e)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/apis/backup.example.org/v1" {
			fmt.Fprint(w, `{"groupVersion":"backup.example.org/v1","resources":[{"name":"backups","namespaced":false,"kind":"Backup","verbs":["list"]}]}`)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/apis/backup.") {
			t.Error("should not access cluster-scoped objects")
		}
		w.WriteHeader(403)
	}))
	defer server.Close()
	for _, tc := range []struct {
		name, ns string
		code     int
	}{{"workloads", "lab", 403}, {"backups", "lab", 422}, {"nothing", "lab", 404}, {"workloads", "../lab", 400}} {
		_, e := m.Read(context.Background(), server.Client(), server.URL, tc.ns, tc.name)
		var ae *APIError
		if !errors.As(e, &ae) || ae.StatusCode != tc.code {
			t.Fatalf("%s: got %v want %d", tc.name, e, tc.code)
		}
	}
}

func TestModulePaginationAndProjection(t *testing.T) {
	reg, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("limit") != "100" {
			t.Error("missing limit")
		}
		switch r.URL.Path {
		case "/api/v1/namespaces/lab/pods":
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"PodList","items":[{"metadata":{"namespace":"other","name":"hidden"}}]}`)
		case "/apis/apps/v1/namespaces/lab/deployments":
			fmt.Fprint(w, `{"apiVersion":"apps/v1","kind":"DeploymentList","items":[{"metadata":{"namespace":"lab","name":"app"},"spec":{"replicas":0},"status":{"readyReplicas":0}}]}`)
		case "/apis/apps/v1/namespaces/lab/daemonsets":
			fmt.Fprint(w, `{"apiVersion":"apps/v1","kind":"DaemonSetList","items":[]}`)
		case "/apis/batch/v1/namespaces/lab/jobs":
			fmt.Fprint(w, `{"apiVersion":"batch/v1","kind":"JobList","items":[]}`)
		case "/apis/batch/v1/namespaces/lab/cronjobs":
			fmt.Fprint(w, `{"apiVersion":"batch/v1","kind":"CronJobList","items":[]}`)
		case "/apis/apps/v1/namespaces/lab/statefulsets":
			w.WriteHeader(403)
		case "/apis/cert-manager.io/v1/namespaces/lab/certificates":
			switch r.URL.Query().Get("continue") {
			case "":
				fmt.Fprint(w, `{"apiVersion":"cert-manager.io/v1","kind":"CertificateList","metadata":{"continue":"a+/="},"items":[]}`)
			case "a+/=":
				fmt.Fprint(w, `{"apiVersion":"cert-manager.io/v1","kind":"CertificateList","items":[{"metadata":{"name":"leaf","namespace":"lab"},"spec":{"issuerRef":{"name":"issuer"}}}]}`)
			default:
				t.Error("bad cursor")
				w.WriteHeader(400)
			}
		default:
			t.Error(r.URL)
			w.WriteHeader(404)
		}
	}))
	defer up.Close()
	work, err := reg.Read(t.Context(), up.Client(), up.URL, "lab", "workloads")
	if err != nil || len(work.Items) != 1 || work.Items[0].Fields["Ready"] != "0" || len(work.Warnings) != 1 {
		t.Fatal(work, err)
	}
	certs, err := reg.Read(t.Context(), up.Client(), up.URL, "lab", "certificates")
	if err != nil || len(certs.Items) != 1 || certs.Items[0].Fields["Issuer"] != "issuer" {
		t.Fatal(certs, err)
	}
}

func TestBatchActiveProjection(t *testing.T) {
	for _, tc := range []struct{ kind, active, state string }{{"jobs", "2", "Running"}, {"cronjobs", `[{"name":"child"}]`, "Scheduled"}} {
		var obj resourceObject
		if err := json.Unmarshal([]byte(`{"status":{"active":`+tc.active+`}}`), &obj); err != nil {
			t.Fatal(err)
		}
		values := map[string]string{}
		state, _ := summarize(resource{Group: "batch", Resource: tc.kind}, obj, values)
		if state != tc.state || tc.kind == "jobs" && values["Active"] != "2" {
			t.Fatal(state, values)
		}
	}
}

func TestRejectAmbiguousLegacyManifest(t *testing.T) {
	m := strings.Replace(example, `"name":`, `"name":"other","name":`, 1)
	if _, err := custom(t, m); err == nil {
		t.Fatal("accepted duplicate name in a legacy manifest")
	}
}

func TestWorkloadExactLimit(t *testing.T) {
	reg, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	for _, count := range []int{499, 500, 501} {
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			offset, _ := strconv.Atoi(r.URL.Query().Get("continue"))
			end := min(offset+100, count)
			next := ""
			if end < count {
				next = strconv.Itoa(end)
			}
			fmt.Fprintf(w, `{"apiVersion":"batch/v1","kind":"JobList","metadata":{"continue":%q},"items":[`, next)
			for i := offset; i < end; i++ {
				if i != offset {
					fmt.Fprint(w, ",")
				}
				fmt.Fprintf(w, `{"metadata":{"namespace":"lab","name":"job-%d"}}`, i)
			}
			fmt.Fprint(w, "]}")
		}))
		out, err := reg.ReadKind(t.Context(), up.Client(), up.URL, "lab", "workloads", "Job")
		up.Close()
		if err != nil || len(out.Items) != min(count, 500) || (len(out.Warnings) != 0) != (count > 500) {
			t.Errorf("%d jobs: %d rows, %v, %v", count, len(out.Items), out.Warnings, err)
		}
	}
}

func TestReadCertificateValidatesListScopeAndType(t *testing.T) {
	reg, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	const row = `{"kind":"Certificate","metadata":{"namespace":"lab","name":"leaf"},"status":{"phase":"private","conditions":[{"type":"Ready","status":"True","message":"private"}]}}`
	const list = `{"kind":"CertificateList","apiVersion":"cert-manager.io/v1","items":[` + row + `]}`
	for _, tc := range []struct {
		name, body     string
		upstream, want int
	}{
		{"exact", list, 200, 200},
		{"empty", strings.Replace(list, row, "", 1), 200, 200},
		{"missing items", `{"kind":"CertificateList","apiVersion":"cert-manager.io/v1"}`, 200, 502},
		{"duplicate", strings.Replace(list, row, row+","+row, 1), 200, 502},
		{"continued", strings.Replace(list, `"items"`, `"metadata":{"continue":"more"},"items"`, 1), 200, 502},
		{"wrong list", strings.Replace(list, "CertificateList", "IssuerList", 1), 200, 502},
		{"wrong version", strings.Replace(list, "cert-manager.io/v1", "other.io/v1", 1), 200, 502},
		{"wrong kind", strings.Replace(list, `"Certificate"`, `"Issuer"`, 1), 200, 502},
		{"wrong name", strings.Replace(list, "leaf", "other", 1), 200, 502},
		{"wrong namespace", strings.Replace(list, "lab", "other", 1), 200, 502},
		{"denied", "private", 403, 403},
		{"unavailable", "private", 503, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.upstream)
				fmt.Fprint(w, tc.body)
			}))
			defer up.Close()
			result, err := reg.ReadCertificate(t.Context(), up.Client(), up.URL, "lab", "leaf")
			if tc.want != 200 {
				var failure *APIError
				if !errors.As(err, &failure) || failure.StatusCode != tc.want || len(result.Items) > 0 || strings.Contains(err.Error(), "private") {
					t.Fatalf("expected sanitized HTTP %d, got %v and %d items", tc.want, err, len(result.Items))
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.name == "exact" {
				if len(result.Items) != 1 || result.Items[0].Status != "Ready" {
					t.Fatal("expected status derived from projected readiness")
				}
			} else if len(result.Items) != 0 || (len(result.Warnings) > 0) != (tc.upstream == 503) {
				t.Fatalf("unexpected result %+v", result)
			}
		})
	}
}

func TestModulePageEnvelope(t *testing.T) {
	reg, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	viewer, err := custom(t, example)
	if err != nil {
		t.Fatal(err)
	}
	const item = `{"metadata":{"name":"job","namespace":"lab"}}`
	for _, tc := range []struct {
		name, body string
		valid      bool
	}{
		{"empty", `{"items":[]}`, true},
		{"missing", `{"metadata":{}}`, false},
		{"null", `{"items":null}`, false},
		{"null row", `{"items":[null]}`, false},
		{"missing name", `{"items":[{"metadata":{"namespace":"lab"}}]}`, false},
		{"over limit", `{"items":[` + strings.Repeat(item+",", 100) + item + `]}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Path == "/apis/backup.example.org/v1" {
					fmt.Fprint(w, `{"groupVersion":"backup.example.org/v1","resources":[{"name":"backups","namespaced":true,"kind":"Backup","verbs":["list"]}]}`)
					return
				}
				version, kind := "batch/v1", "JobList"
				if strings.HasPrefix(r.URL.Path, "/apis/backup.example.org/v1/") {
					version, kind = "backup.example.org/v1", "BackupList"
				}
				if r.URL.Query().Get("continue") == "" {
					fmt.Fprintf(w, `{"apiVersion":%q,"kind":%q,"metadata":{"continue":"next"},"items":[%s]}`, version, kind, item)
					return
				}
				fmt.Fprintf(w, `{"apiVersion":%q,"kind":%q,%s`, version, kind, tc.body[1:])

			}))
			defer up.Close()
			check := func(out Result, err error) {
				t.Helper()
				if tc.valid {
					if err != nil || len(out.Items) != 1 {
						t.Errorf("valid result: %v %d rows", err, len(out.Items))
					}
					return
				}
				var status *APIError
				if !errors.As(err, &status) || status.StatusCode != 502 || len(out.Items) != 0 {
					t.Errorf("invalid last page returned %d rows, err %v", len(out.Items), err)
				}
			}
			check(reg.ReadKind(t.Context(), up.Client(), up.URL, "lab", "workloads", "Job"))
			check(viewer.Read(t.Context(), up.Client(), up.URL, "lab", "backups"))
		})
	}
}
