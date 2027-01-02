package app

import (
	"context"
	"crypto/tls"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"runtime/debug"
	"strings"
	"sync"
	"time"
)

func Listen(ctx context.Context, h http.Handler, addr, cert, key string, requestClient bool) error {
	if (cert == "") != (key == "") {
		return errors.New("both TLS certificate and key are required")
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	log.Printf("Cluster Desk listening at %s", ln.Addr())
	return serve(ctx, ln, h, cert, key, requestClient)
}

func serve(ctx context.Context, ln net.Listener, h http.Handler, cert, key string, requestClient bool) error {
	// Count handlers, including hijacked WebSockets which http.Server.Shutdown
	// does not wait for. Stop admission before waiting on the last activity write.
	streams, stopStreams := context.WithCancel(ctx)
	defer stopStreams()
	requests, cancelRequests := context.WithCancel(context.Background())
	defer cancelRequests()
	var mu sync.Mutex
	var active sync.WaitGroup
	draining := false
	base := requests
	stopIdle := func() {}
	// Opt in only for the controlled reclamation trial. The default lets
	// Go scavenge normally without arming timers on user requests.
	if os.Getenv("CLUSTERDESK_IDLE_RECLAIM") == "1" {
		idle := newIdleRelease(readHeapPressure, debug.FreeOSMemory)
		base = context.WithValue(requests, idleKey{}, idle)
		stopIdle = idle.stop
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		if draining || ctx.Err() != nil {
			mu.Unlock()
			unavailable(w)
			return
		}
		active.Add(1)
		mu.Unlock()
		defer active.Done()
		if cert != "" && r.Method == http.MethodGet && r.URL.Path == "/readyz" {
			pair, err := tls.LoadX509KeyPair(cert, key)
			if err != nil || !current(pair.Leaf) {
				unavailable(w)
				return
			}
		}
		// Close long-lived reads promptly. Give ordinary requests time to finish.
		if r.URL.Path == "/api/v1/events" || strings.HasSuffix(r.URL.Path, "/logs") || strings.HasSuffix(r.URL.Path, "/stream") {
			stream, cancel := context.WithCancel(r.Context())
			defer cancel()
			stop := context.AfterFunc(streams, cancel)
			defer stop()
			r = r.WithContext(stream)
		}
		h.ServeHTTP(w, r)
	})
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 8 * time.Second, IdleTimeout: 75 * time.Second, MaxHeaderBytes: 64 << 10}
	srv.BaseContext = func(net.Listener) context.Context { return base }
	if cert != "" {
		srv.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			pair, err := tls.LoadX509KeyPair(cert, key)
			return &pair, err
		}}
		if requestClient {
			srv.TLSConfig.ClientAuth = tls.RequestClientCert
		}
	}
	result := make(chan error, 1)
	go func() {
		if cert != "" {
			result <- srv.ServeTLS(ln, "", "")
		} else {
			result <- srv.Serve(ln)
		}
	}()
	var serveErr error
	select {
	case serveErr = <-result:
		// An accept failure can leave ordinary and hijacked handlers alive.
	case <-ctx.Done():
	}
	mu.Lock()
	draining = true
	stopIdle()
	mu.Unlock()
	stopStreams()

	// Reserve three seconds of the 20s shutdown budget for cancelled handlers
	// to finish their audit writes before the caller closes the stores.
	deadline, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	grace, endGrace := context.WithTimeout(deadline, 17*time.Second)
	defer endGrace()
	shutdownErr := srv.Shutdown(grace)
	if shutdownErr != nil {
		cancelRequests()
		_ = srv.Close()
	}
	if serveErr == nil {
		serveErr = <-result
	}
	if errors.Is(serveErr, http.ErrServerClosed) {
		serveErr = nil
	}
	done := make(chan struct{})
	go func() { active.Wait(); close(done) }()
	select {
	case <-done:
		return errors.Join(serveErr, shutdownErr)
	case <-deadline.Done():
		return errors.Join(serveErr, shutdownErr, deadline.Err())
	}
}

// interruptOnCancel unblocks stalled request or response I/O. The caller
// must defer the returned join before handing the writer back to net/http.
func interruptOnCancel(ctx context.Context, setDeadline func(time.Time) error) func() {
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(done)
		_ = setDeadline(time.Now())
	})
	return func() {
		if !stop() {
			<-done
		}
	}
}
