package inventory

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSectionScope(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/persistentvolumeclaims") && !strings.HasSuffix(r.URL.Path, "/datavolumes") {
			t.Errorf("unrelated list: %s", r.URL.Path)
		}
		fmt.Fprint(w, `{"items":[]}`)
	}))
	defer up.Close()
	s, err := ReadSection(t.Context(), up.Client(), up.URL, "lab", func(string) bool { return true }, "disks")
	if err != nil || s.BoundStorage == nil {
		t.Fatal(err)
	}
}

func BenchmarkSmallNode(b *testing.B) {
	page := func(row string) string {
		return `{"items":[` + strings.Repeat(row+",", 99) + row + `]}`
	}
	claims := page(`{"metadata":{"namespace":"lab"},"spec":{"storageClassName":"fast","resources":{"requests":{"storage":"1Gi"}}},"status":{"phase":"Bound"}}`)
	vms := page(`{"metadata":{"namespace":"lab","name":"guest"},"spec":{"template":{"spec":{"architecture":"arm64","volumes":[{"dataVolume":{"name":"disk"}}]}}},"status":{"printableStatus":"Running"}}`)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/persistentvolumeclaims"):
			switch r.URL.Query().Get("continue") {
			case "":
				fmt.Fprint(w, `{"metadata":{"continue":"1"},`+claims[1:])
			case "1":
				fmt.Fprint(w, `{"metadata":{"continue":"2"},`+claims[1:])
			default:
				fmt.Fprint(w, claims)
			}
		case strings.HasSuffix(r.URL.Path, "/virtualmachines"):
			fmt.Fprint(w, vms)
		default:
			fmt.Fprint(w, `{"items":[]}`)
		}
	}))
	defer up.Close()
	for _, metrics := range []bool{false, true} {
		b.Run(fmt.Sprintf("metrics=%t", metrics), func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				var s Snapshot
				var err error
				if metrics {
					s, err = ReadMetrics(context.Background(), up.Client(), up.URL, "lab", func(string) bool { return true })
				} else {
					s, err = Read(context.Background(), up.Client(), up.URL, "lab")
				}
				if err != nil || len(s.VMs) != 100 || s.BoundStorage == nil || (*s.BoundStorage)[0].Claims != 300 {
					b.Fatal(err)
				}
				if metrics {
					_ = Metrics(s)
				}
			}
		})
	}
}

func TestSnapshotClassifiesWarnings(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "metrics.k8s.io"):
			w.WriteHeader(404)
		case strings.HasSuffix(r.URL.Path, "/persistentvolumeclaims"):
			w.WriteHeader(403)
		case strings.HasSuffix(r.URL.Path, "/datavolumes"):
			w.WriteHeader(503)
		default:
			fmt.Fprint(w, `{"items":[]}`)
		}
	}))
	defer up.Close()
	s, err := Read(t.Context(), up.Client(), up.URL, "lab")
	if err != nil || len(s.Warnings) != 3 || len(s.WarningDetails) != 3 {
		t.Fatalf("snapshot %+v: %v", s, err)
	}
	for i, want := range []string{"compute/missing", "disks/unavailable", "disks/denied"} {
		w := s.WarningDetails[i]
		if w.Section+"/"+w.Cause != want || w.Message != s.Warnings[i] {
			t.Errorf("got %+v, want %s", w, want)
		}
	}
}
