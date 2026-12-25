package app

import (
	"context"
	"encoding/pem"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/internal/accounts"
	"clusterdesk.local/clusterdesk/internal/state"
)

func TestLocalReadinessChecks(t *testing.T) {
	dir := t.TempDir()
	token, peer, history := filepath.Join(dir, "projected"), filepath.Join(dir, "peer"), filepath.Join(dir, "history")
	cert := httptest.NewTLSServer(http.NotFoundHandler())
	defer cert.Close()
	leaf := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate().Raw})
	write := func(path string, data []byte) {
		t.Helper()
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	a, err := OpenActivity(history)
	if err != nil {
		t.Fatal(err)
	}
	s := Server{Mode: "managed", Managed: &Managed{peerFile: peer}, Activity: a, identityFile: token}
	h := s.Handler()
	probe := func(path string, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s got %d %q", path, w.Code, w.Body.String())
		}
		if want == 503 && w.Body.String() != "unavailable\n" {
			t.Fatal("probe must not expose configuration")
		}
	}
	probe("/healthz", 200)
	probe("/readyz", 503)
	write(peer, leaf)
	write(token, nil)
	probe("/readyz", 503)
	write(token, []byte("test projection"))
	probe("/readyz", 200)
	write(peer, []byte("rotating"))
	probe("/readyz", 503)
	probe("/healthz", 200)
	write(peer, leaf)
	probe("/readyz", 200)
	if err := os.Rename(dir, dir+"-moved"); err != nil {
		t.Fatal(err)
	}
	a.record(ActivityEntry{Actor: "test", Status: 202})
	if err := os.Rename(dir+"-moved", dir); err != nil {
		t.Fatal(err)
	}
	probe("/readyz", 200)
	restored, err := OpenActivity(history)
	if err != nil || len(restored.items) != 1 {
		t.Fatalf("activity did not recover: %v", err)
	}
	if err := os.Remove(history); err != nil {
		t.Fatal(err)
	}
	probe("/readyz", 503)
	probe("/healthz", 200)
}

func TestDrainWaitsForWriteAndCancelsStreams(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	started, release, stream, closed := make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			close(stream)
			<-r.Context().Done()
			close(closed)
			return
		}
		close(started)
		<-release
		w.WriteHeader(202)
	})
	done := make(chan error, 1)
	go func() { done <- serve(ctx, ln, handler, "", "", false) }()
	url := "http://" + ln.Addr().String()
	results := make(chan int, 2)
	call := func(method, path string) {
		req, _ := http.NewRequest(method, url+path, nil)
		res, e := http.DefaultClient.Do(req)
		if e != nil {
			results <- 0
			return
		}
		res.Body.Close()
		results <- res.StatusCode
	}
	go call("GET", "/api/v1/events")
	go call("POST", "/action")
	wait := func(ch <-chan struct{}) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(3 * time.Second):
			t.Fatal("timeout")
		}
	}
	wait(started)
	wait(stream)
	stop()
	wait(closed)
	select {
	case <-done:
		t.Fatal("returned before mutation finished")
	case <-time.After(30 * time.Millisecond):
	}
	close(release)
	select {
	case err = <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("drain did not finish")
	}
	one, two := <-results, <-results
	if one+two != 402 {
		t.Fatalf("stream/write HTTP responses %d %d", one, two)
	}
}

func TestProbeRoutesStayNarrow(t *testing.T) {
	for _, mode := range []string{"cluster", "proxy-viewer", "managed"} {
		t.Run(mode, func(t *testing.T) {
			s := Server{Mode: mode, identityFile: filepath.Join(t.TempDir(), "missing")}
			h := s.Handler()
			for _, tc := range []struct {
				method, path string
				want         int
			}{
				{"GET", "/healthz", 200},
				{"GET", "/readyz", 503},
				{"GET", "/readyz/extra", 401},
				{"POST", "/readyz", 401},
				{"GET", "/api/v1/inventory", 401},
			} {
				if mode == "cluster" {
					if tc.path == "/readyz" && tc.method == "GET" {
						tc.want = 200
					}
					if tc.path == "/readyz/extra" || tc.method == "POST" {
						continue
					}
				}
				w := httptest.NewRecorder()
				h.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
				if w.Code != tc.want {
					t.Errorf("%s %s got %d want %d", tc.method, tc.path, w.Code, tc.want)
				}
			}
		})
	}
}

// Built-in accounts have no ingress client certificate. Readiness then
// depends on the projected API token alone.
func TestAccountsReadinessNeedsNoIngressCertificate(t *testing.T) {
	token := filepath.Join(t.TempDir(), "projected")
	db, err := state.Open("")
	if err != nil {
		t.Fatal(err)
	}
	users, err := accounts.New(db, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLUSTERDESK_ALL_NAMESPACE_ADMINS", "true")
	m, err := NewManagedAccounts("[]")
	if err != nil {
		t.Fatal(err)
	}
	s := Server{Mode: "managed", Managed: m, Accounts: users, PublicURL: "https://desk.example", identityFile: token}
	probe := func(want int) {
		t.Helper()
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/readyz", nil))
		if w.Code != want {
			t.Fatalf("readyz got %d, want %d", w.Code, want)
		}
	}
	probe(503)
	if err := os.WriteFile(token, []byte("test projection"), 0o600); err != nil {
		t.Fatal(err)
	}
	probe(200)
}

func TestListenerFailureWaitsForAcceptedWrite(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	started, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	done := make(chan error, 1)
	go func() {
		done <- serve(t.Context(), ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			close(started)
			<-release
		}), "", "", false)
	}()
	go func() {
		res, err := http.Post("http://"+ln.Addr().String()+"/action", "application/json", nil)
		if err == nil {
			res.Body.Close()
		}
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("handler did not start")
	}
	ln.Close()
	select {
	case err := <-done:
		t.Fatalf("server left a write running after listener failure: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	unblock()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("listener error lost")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("handler did not drain")
	}
}

func TestShutdownCancelsStalledWriteAndWaitsForCleanup(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	started, finished := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- serve(ctx, ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			close(started)
			<-r.Context().Done()
			time.Sleep(20 * time.Millisecond)
			close(finished)
		}), "", "", false)
	}()
	go func() {
		res, err := http.Post("http://"+ln.Addr().String()+"/action", "application/json", nil)
		if err == nil {
			res.Body.Close()
		}
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("request did not start")
	}
	stop()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected deadline, got %v", err)
		}
		select {
		case <-finished:
		default:
			t.Fatal("server returned before handler cleanup")
		}
	case <-time.After(22 * time.Second):
		t.Fatal("server did not stop")
	}
}
