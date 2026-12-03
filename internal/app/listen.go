package app

import (
	"context"
	"crypto/tls"
	"errors"
	"log"
	"net"
	"net/http"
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
	var mu sync.Mutex
	var active sync.WaitGroup
	draining := false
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
			stop := context.AfterFunc(ctx, cancel)
			defer stop()
			r = r.WithContext(stream)
		}
		h.ServeHTTP(w, r)
	})
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 8 * time.Second, IdleTimeout: 75 * time.Second, MaxHeaderBytes: 64 << 10}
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
	select {
	case err := <-result:
		return err
	case <-ctx.Done():
	}
	mu.Lock()
	draining = true
	mu.Unlock()
	// Leave headroom under Kubernetes' 30-second termination budget.
	deadline, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := srv.Shutdown(deadline); err != nil {
		_ = srv.Close()
		return err
	}
	if err := <-result; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	done := make(chan struct{})
	go func() { active.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-deadline.Done():
		return deadline.Err()
	}
}
