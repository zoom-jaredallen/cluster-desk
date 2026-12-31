package modules

import (
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/internal/kube"
)

var backupIdentity = pageResource(resource{Group: "backup.example.org", Version: "v1", Resource: "backups", Kind: "Backup"})

func TestFallbackRetainsPageIdentity(t *testing.T) {
	data := []byte(`{"apiVersion":"backup.example.org/v1","kind":"BackupList","metadata":{"continue":"next"},"items":[{"metadata":{"namespace":"lab","name":"daily"},"spec":{"replicas":"one"}}]}`)
	page, err := decodeCustomPage(data, backupIdentity, kube.PageQuery{Limit: 100})
	if err != nil || page.Kind != "BackupList" || page.APIVersion != "backup.example.org/v1" ||
		page.Continue != "next" || len(page.Items) != 1 || page.Items[0].Metadata.Name != "daily" {
		t.Fatalf("invalid page: %+v, %v", page, err)
	}
}

func BenchmarkViewerPageDecode(b *testing.B) {
	for _, replicas := range []string{"5", `"unknown"`} {
		name := "typed"
		if replicas != "5" {
			name = "fallback"
		}
		b.Run(name, func(b *testing.B) {
			item := fmt.Sprintf(`{"metadata":{"name":"demo","namespace":"lab","annotations":{"note":%q}},"spec":{"replicas":%s},"status":{"phase":"Complete"}}`, strings.Repeat("x", 1536), replicas)
			data := []byte(`{"apiVersion":"backup.example.org/v1","kind":"BackupList","items":[` + strings.Repeat(item+",", 99) + item + `]}`)
			b.ReportAllocs()
			for b.Loop() {
				page, err := decodeCustomPage(data, backupIdentity, kube.PageQuery{Limit: 100})
				if err != nil || len(page.Items) != 100 {
					b.Fatal("invalid viewer page", err)
				}
			}
		})
	}
}

func TestResourcePageContract(t *testing.T) {
	const row = `{"metadata":{"name":"first","namespace":"lab"}}`
	const tail = `"items":[{"metadata":{"name":"second","namespace":"lab"}%s}]}`
	for _, tc := range []struct {
		name                       string
		version, kind, replacement string
		valid                      bool
	}{
		{name: "valid omitted row types", valid: true},
		{name: "wrong group", version: "other.example.org/v1"},
		{name: "wrong version", version: "backup.example.org/v2"},
		{name: "wrong list kind", kind: "UnrelatedList"},
		{name: "wrong row version", replacement: `,"apiVersion":"other.example.org/v1"`},
		{name: "wrong row kind", replacement: `,"kind":"Secret"`},
		{name: "null row version", replacement: `,"apiVersion":null`},
		{name: "empty row kind", replacement: `,"kind":""`},
		{name: "duplicate row kind", replacement: `,"kind":"Secret","kind":"Backup"`},
		{name: "duplicate row metadata", replacement: `,"metadata":{"name":"duplicate","namespace":"lab"}`},
		{name: "valid fallback", replacement: `,"spec":{"replicas":"unavailable"}`, valid: true},
		{name: "wrong type in fallback", replacement: `,"spec":{"replicas":"unavailable"},"kind":"Secret"`},
		{name: "duplicate type in fallback", replacement: `,"spec":{"replicas":"unavailable"},"kind":"Secret","kind":"Backup"`},
		{name: "fallback null kind", replacement: `,"spec":{"replicas":"unavailable"},"kind":null`},
	} {
		for _, isViewer := range []bool{false, true} {
			if !isViewer && strings.Contains(tc.name, "fallback") {
				continue
			}
			testName := "builtin"
			if isViewer {
				testName = "viewer"
			}
			t.Run(tc.name+"/"+testName, func(t *testing.T) {
				reg, err := custom(t, example)
				if err != nil {
					t.Fatal(err)
				}
				wantVersion, wantKind, module := "batch/v1", "Job", "workloads"
				if isViewer {
					wantVersion, wantKind, module = "backup.example.org/v1", "Backup", "backups"
				}
				version, kind := tc.version, tc.kind
				if version == "" {
					version = wantVersion
				}
				if kind == "" {
					kind = wantKind + "List"
				}
				discovery, listed := 0, 0
				h := &http.Client{Transport: moduleTransport(func(req *http.Request) (*http.Response, error) {
					switch req.URL.Path {
					case "/apis/backup.example.org/v1":
						discovery++
						return moduleReply(req, 200, `{"groupVersion":"backup.example.org/v1","resources":[{"name":"backups","namespaced":true,"kind":"Backup","verbs":["list"]}]}`)
					case "/apis/batch/v1/namespaces/lab/jobs", "/apis/backup.example.org/v1/namespaces/lab/backups":
					default:
						t.Errorf("unexpected list path %s", req.URL.Path)
					}
					listed++
					if req.URL.Query().Get("limit") != "100" {
						t.Error("unexpected page limit")
					}
					cursor := req.URL.Query().Get("continue")
					if cursor == "" {
						return moduleReply(req, 200, fmt.Sprintf(`{"apiVersion":%q,"kind":%q,"metadata":{"continue":"a+/="},"items":[%s]}`, wantVersion, wantKind+"List", row))
					}
					if cursor != "a+/=" {
						t.Errorf("unexpected cursor %q", cursor)
					}
					return moduleReply(req, 200, fmt.Sprintf(`{"apiVersion":%q,"kind":%q,`, version, kind)+fmt.Sprintf(tail, tc.replacement))
				})}
				result, err := reg.ReadKind(t.Context(), h, "https://example.test", "lab", module, wantKind)
				if tc.valid {
					if err != nil || len(result.Items) != 2 || result.Items[1].Name != "second" {
						t.Fatalf("valid pages: %+v, %v", result, err)
					}
				} else {
					var apiErr *APIError
					if !errors.As(err, &apiErr) || apiErr.StatusCode != 502 || len(result.Items) != 0 {
						t.Fatalf("rejected second page returned %+v, %v", result, err)
					}
				}
				if listed != 2 || discovery != btoi(isViewer) {
					t.Fatalf("unexpected upstream calls: list=%d, discovery=%d", listed, discovery)
				}
			})
		}
	}
}

func btoi(value bool) int {
	if value {
		return 1
	}
	return 0
}

type moduleTransport func(*http.Request) (*http.Response, error)

func (m moduleTransport) RoundTrip(req *http.Request) (*http.Response, error) { return m(req) }

func moduleReply(req *http.Request, code int, body string) (*http.Response, error) {
	return &http.Response{Request: req, StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestSignedViewerListKindOverride(t *testing.T) {
	trust, key := trustFixture(t)
	const override = `"kind":"Backup","listKind":"backup-Inventory"`
	std := versioned("backups", "1.0.0")
	manifest := strings.Replace(std, `"kind":"Backup"`, override, 1)
	base := loadVerified(t, "", trust)
	overridden := reloadExport(t, reviewPackage(t, base, key, manifest), trust, "")
	regular := reloadExport(t, reviewPackage(t, base, key, std), trust, "")
	for _, tc := range []struct {
		name string
		reg  *Registry
		kind string
		ok   bool
	}{
		{"explicit override", overridden, "backup-Inventory", true},
		{"wrong list for override", overridden, "BackupList", false},
		{"unexpected nonstandard kind", regular, "backup-Inventory", false},
		{"default list kind", regular, "BackupList", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			h := &http.Client{Transport: moduleTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				switch req.URL.Path {
				case "/apis/backup.example.org/v1":
					return moduleReply(req, 200, `{"groupVersion":"backup.example.org/v1","resources":[{"name":"backups","namespaced":true,"kind":"Backup","verbs":["list"]}]}`)
				case "/apis/backup.example.org/v1/namespaces/lab/backups":
					return moduleReply(req, 200, fmt.Sprintf(`{"apiVersion":"backup.example.org/v1","kind":%q,"items":[{"metadata":{"name":"demo","namespace":"lab"},"kind":"Backup"}]}`, tc.kind))
				default:
					t.Errorf("unexpected path %s", req.URL.Path)
					return moduleReply(req, 404, "{}")
				}
			})}
			out, err := tc.reg.ReadPage(t.Context(), h, "https://example.test", "lab", "backups", "")
			if calls != 2 || (err == nil) != tc.ok || len(out.Items) != btoi(tc.ok) {
				t.Fatalf("viewer returned %+v, %v after %d requests", out, err, calls)
			}
		})
	}
	for _, m := range []string{
		strings.Replace(example, `"kind":"Backup"`, override, 1),
		strings.Replace(manifest, `"backup-Inventory"`, `null`, 1),
		strings.Replace(manifest, `"backup-Inventory"`, `""`, 1),
		strings.Replace(manifest, `"backup-Inventory"`, `"invalid/list"`, 1),
		strings.Replace(manifest, `"backup-Inventory"`, `"Backup"`, 1),
	} {
		if _, err := parsePackage(key.Public().(ed25519.PublicKey), []byte(m), signed(key, m)); err == nil {
			t.Fatal("accepted malformed or legacy override")
		}
	}
	if _, err := custom(t, manifest); err == nil {
		t.Fatal("accepted unsigned v2 override")
	}
}

func TestModuleRejectsCursorCycleAtResultLimit(t *testing.T) {
	reg, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	pages := 0
	h := &http.Client{Transport: moduleTransport(func(req *http.Request) (*http.Response, error) {
		pages++
		next := fmt.Sprint(pages)
		if pages == 5 {
			next = "1"
		}
		var rows []string
		for i := range 100 {
			rows = append(rows, fmt.Sprintf(`{"metadata":{"name":"job-%d-%d","namespace":"lab"}}`, pages, i))
		}
		return moduleReply(req, 200, fmt.Sprintf(`{"apiVersion":"batch/v1","kind":"JobList","metadata":{"continue":%q},"items":[%s]}`, next, strings.Join(rows, ",")))
	})}
	out, err := reg.ReadKind(t.Context(), h, "https://example.test", "lab", "workloads", "Job")
	var status *APIError
	if !errors.As(err, &status) || status.StatusCode != 502 || len(out.Items) != 0 || pages != 5 {
		t.Fatalf("repeated cursor left %d rows and %v after %d pages", len(out.Items), err, pages)
	}
}
