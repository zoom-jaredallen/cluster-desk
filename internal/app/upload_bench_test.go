package app

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/storage"
)

// TestUploadRelayVolume measures the full HTTP relay to a TLS receiver. The
// optional run discards bytes at the simulated CDI endpoint without storing a disk.
func TestUploadRelayVolume(t *testing.T) {
	raw := os.Getenv("CLUSTERDESK_RELAY_BYTES")
	if raw == "" {
		t.Skip("set CLUSTERDESK_RELAY_BYTES for a streaming benchmark")
	}
	size, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || size <= 0 {
		t.Fatal("invalid byte count")
	}
	received := make(chan int64, 1)
	endpoint := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer pvc-bound" {
			w.WriteHeader(403)
			return
		}
		n, err := io.Copy(io.Discard, r.Body)
		received <- n
		if err != nil {
			w.WriteHeader(400)
		}
	}))
	defer endpoint.Close()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/datavolumes/disk"):
			io.WriteString(w, `{"metadata":{"uid":"disk-id"},"spec":{"source":{"upload":{}}},"status":{"phase":"UploadReady"}}`)
		case strings.HasSuffix(r.URL.Path, "/uploadtokenrequests"):
			io.WriteString(w, `{"status":{"token":"pvc-bound"}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()
	relay := httptest.NewServer((&Server{Mode: "local", Writes: true, Cluster: &kube.Connection{Base: api.URL, Transport: api.Client().Transport}, Proxy: &storage.Proxy{URL: endpoint.URL + "/v1beta1/upload-async", Client: endpoint.Client()}}).Handler())
	defer relay.Close()
	src, err := os.Open("/dev/zero")
	if err != nil {
		t.Skip("benchmark requires /dev/zero")
	}
	defer src.Close()
	req, err := http.NewRequest("POST", relay.URL+"/api/v1/namespaces/lab/uploads/disk/content", io.LimitReader(src, size))
	if err != nil {
		t.Fatal(err)
	}
	req.ContentLength = size
	req.Header.Set("X-ClusterDesk-Request", "1")
	req.Header.Set("X-ClusterDesk-Disk-UID", "disk-id")
	res, err := relay.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 202 {
		t.Fatal(res.Status)
	}
	if n := <-received; n != size {
		t.Fatalf("received %d of %d bytes", n, size)
	}
	t.Logf("TLS receiver consumed %d bytes", size)
}
