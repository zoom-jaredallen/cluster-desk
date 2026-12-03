package console

import (
	"clusterdesk.local/clusterdesk/internal/kube"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestPodTerminalBindsRunningContainer(t *testing.T) {
	var denied, privileged, restarted atomic.Bool
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews":
			fmt.Fprintf(w, `{"status":{"allowed":%t}}`, !denied.Load())
		case "/api/v1/namespaces/lab/pods/example":
			fmt.Fprintf(w, `{"apiVersion":"v1","kind":"Pod","metadata":{"uid":"pod-id"},"spec":{"containers":[{"name":"main","securityContext":{"privileged":%t}}]},"status":{"phase":"Running","containerStatuses":[{"name":"main","containerID":"instance-%t","state":{"running":{}}}]}}`, privileged.Load(), restarted.Load())
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer up.Close()
	conn := &kube.Connection{Base: up.URL, Transport: http.DefaultTransport}
	s := New(conn)
	r := WithActor(httptest.NewRequest("POST", "/", nil), "operator")
	mint := func(uid string) (string, error) { return s.IssuePod(r, "", "lab", "example", uid, "main") }
	denied.Store(true)
	if _, err := mint("pod-id"); err == nil {
		t.Fatal("missing exec permission")
	}
	denied.Store(false)
	privileged.Store(true)
	if _, err := mint("pod-id"); err == nil {
		t.Fatal("privileged target accepted")
	}
	privileged.Store(false)
	if _, err := mint("stale"); err == nil {
		t.Fatal("replaced Pod accepted")
	}
	key, err := mint("pod-id")
	if err != nil {
		t.Fatal(err)
	}
	b := bindRequest(r, "", "lab", "example", podPrefix+"main")
	ticket, err := s.consume(key, b)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.consume(key, b); err == nil {
		t.Fatal("ticket reused")
	}
	if err = s.verify(r.Context(), conn.Client(""), ticket); err != nil {
		t.Fatal(err)
	}
	restarted.Store(true)
	if err = s.verify(r.Context(), conn.Client(""), ticket); err == nil {
		t.Fatal("restarted container accepted")
	}
}
