package storage

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFirmwareStorage(t *testing.T) {
	denied := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/apis/kubevirt.io/v1/kubevirts":
			if denied {
				w.WriteHeader(403)
				return
			}
			io.WriteString(w, `{"items":[{"spec":{"configuration":{"vmStateStorageClass":"state"}}}]}`)
		case "/apis/storage.k8s.io/v1/storageclasses/state":
			io.WriteString(w, `{"metadata":{"name":"state"},"provisioner":"example.csi"}`)
		case "/apis/storage.k8s.io/v1/csidrivers/example.csi":
			io.WriteString(w, `{"metadata":{"name":"example.csi"}}`)
		case "/apis/storage.k8s.io/v1/csinodes/a":
			io.WriteString(w, `{"spec":{"drivers":null}}`)
		case "/apis/storage.k8s.io/v1/csinodes/b":
			io.WriteString(w, `{"spec":{"drivers":[{"name":"example.csi"}]}}`)
		case "/api/v1/nodes":
			io.WriteString(w, `{"items":[{"metadata":{"name":"a"}}]}`)
		case "/apis/storage.k8s.io/v1/csinodes":
			io.WriteString(w, `{"items":[{"metadata":{"name":"a"},"spec":{"drivers":[]}}]}`)
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	for node, want := range map[string]string{"a": "blocked", "b": "registered", "": "blocked"} {
		got := FirmwareStorage(context.Background(), srv.Client(), srv.URL, "amd64", node)
		if got.State != want {
			t.Errorf("%s: %+v", node, got)
		}
	}
	if err := VerifyFirmwareStorage(context.Background(), srv.Client(), srv.URL, "amd64", "a"); err == nil {
		t.Fatal("server accepted missing driver")
	}
	denied = true
	if got := FirmwareStorage(context.Background(), srv.Client(), srv.URL, "arm64", "b"); got.State != "unknown" {
		t.Fatal(got)
	}
}

func TestFirmwareStoragePrefersVirtualizationDefault(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/apis/kubevirt.io/v1/kubevirts":
			io.WriteString(w, `{"items":[{"spec":{"configuration":{}}}]}`)
		case "/apis/storage.k8s.io/v1/storageclasses":
			io.WriteString(w, `{"items":[
 {"metadata":{"name":"ordinary","annotations":{"storageclass.kubernetes.io/is-default-class":"true"}}},
 {"metadata":{"name":"state","annotations":{"storageclass.kubevirt.io/is-default-virt-class":"true"}}}
 ]}`)
		case "/apis/storage.k8s.io/v1/storageclasses/state":
			io.WriteString(w, `{"metadata":{"name":"state"},"provisioner":"example.csi"}`)
		case "/apis/storage.k8s.io/v1/csidrivers/example.csi":
			io.WriteString(w, `{"metadata":{"name":"example.csi"}}`)
		case "/apis/storage.k8s.io/v1/csinodes/host":
			io.WriteString(w, `{"spec":{"drivers":[]}}`)
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	if got := FirmwareStorage(context.Background(), srv.Client(), srv.URL, "arm64", "host"); got.State != "blocked" {
		t.Fatal(got)
	}
}
