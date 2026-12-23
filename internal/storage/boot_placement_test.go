package storage

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestBootPlacementEvidence(t *testing.T) {
	var volume atomic.Value
	volume.Store(`{"spec":{"claimRef":{"namespace":"lab","name":"actual-claim","uid":"claim"},"nodeAffinity":{"required":{"nodeSelectorTerms":[{"matchExpressions":[{"key":"zone","operator":"In","values":["east"]}]}]}}}}`)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case guestVolumesPath + "/target":
			io.WriteString(w, vmTarget)
		case "/api/v1/namespaces/lab/persistentvolumeclaims/actual-claim":
			io.WriteString(w, `{"metadata":{"uid":"claim"},"spec":{"volumeName":"local"},"status":{"phase":"Bound"}}`)
		case "/api/v1/persistentvolumes/local":
			pv := volume.Load().(string)
			if pv == "" {
				w.WriteHeader(403)
				return
			}
			io.WriteString(w, pv)
		case "/api/v1/nodes":
			if r.URL.Query().Get("continue") == "" {
				io.WriteString(w, `{"metadata":{"continue":"next"},"items":[{"metadata":{"name":"other"}}]}`)
			} else {
				io.WriteString(w, `{"items":[{"metadata":{"name":"host","labels":{"zone":"east","kubernetes.io/arch":"amd64"}}}]}`)
			}
		default:
			t.Errorf("unexpected %s", r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	defer api.Close()
	get := func() BootPlacement {
		p, err := DiskPlacement(context.Background(), api.Client(), api.URL, "lab", "target")
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := get()
	if p.UID != "b" || p.State != "restricted" || len(p.Nodes) != 1 || p.Nodes[0].Name != "host" || !compatiblePlacement("amd64", "host", p) || compatiblePlacement("arm64", "", p) || compatiblePlacement("amd64", "other", p) || compatiblePlacement("amd64", "", p, BootPlacement{State: "restricted", Nodes: []BootHost{{Name: "other", Architecture: "amd64"}}}) {
		t.Fatal(p)
	}
	volume.Store(`{"spec":{"claimRef":{"namespace":"lab","name":"actual-claim","uid":"claim"}}}`)
	if get().State != "unrestricted" {
		t.Fatal("shared")
	}
	volume.Store(`{"spec":{"claimRef":{"namespace":"lab","name":"actual-claim","uid":"old"}}}`)
	if get().State != "changed" {
		t.Fatal("stale binding")
	}
	volume.Store("")
	if get().State != "unknown" {
		t.Fatal("restricted visibility")
	}
}

func TestCannotReuseWritableBootDisk(t *testing.T) {
	in := VMCreate{Name: "guest", Disk: "source", ExpectedDiskUID: "a", Architecture: "amd64", CPU: 2, MemoryGiB: 2}
	out, err := makeGuest(t, in, vmSource, "", map[string]string{"pods": `{"items":[{"spec":{"volumes":[{"persistentVolumeClaim":{"claimName":"source"}}]}}]}`})
	if err == nil || out != nil {
		t.Fatal("reused mounted disk")
	}
}

func TestBootClaimReadErrors(t *testing.T) {
	for _, code := range []int{403, 404, 503} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
		}))
		p := topology(t.Context(), srv.Client(), srv.URL, "lab", "app", "x")
		srv.Close()
		expected := "unknown"
		if code == 404 {
			expected = "changed"
		}
		if p.State != expected || compatiblePlacement("arm64", "", p) != (code != 404) {
			t.Errorf("HTTP %d gave %s, want %s", code, p.State, expected)
		}
	}
}
