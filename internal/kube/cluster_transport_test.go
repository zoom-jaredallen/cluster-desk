package kube

import (
	"context"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestClusterProtocols(t *testing.T) {
	for _, h2 := range []bool{false, true} {
		name := "http1"
		if h2 {
			name = "http2"
		}
		t.Run(name, func(t *testing.T) {
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if (r.ProtoMajor == 2) != h2 {
					t.Errorf("negotiated %s", r.Proto)
				}
				if r.Header.Get("Authorization") != "Bearer "+r.URL.Path[1:] {
					t.Error("caller changed")
				}
				w.Header().Set("Port", r.RemoteAddr)
				if r.URL.Path == "/watch" {
					w.(http.Flusher).Flush()
					<-r.Context().Done()
					return
				}
				_, _ = io.WriteString(w, "ready")
			}))
			server.EnableHTTP2 = h2
			server.StartTLS()
			defer server.Close()
			path := filepath.Join(t.TempDir(), "ca.crt")
			if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600); err != nil {
				t.Fatal(err)
			}
			tr, err := clusterTransport(path)
			if err != nil {
				t.Fatal(err)
			}
			defer tr.CloseIdleConnections()
			conn := Connection{Base: server.URL, Transport: tr}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			get := func(ctx context.Context, who string) *http.Response {
				req, err := http.NewRequestWithContext(ctx, "GET", server.URL+"/"+who, nil)
				if err != nil {
					t.Fatal(err)
				}
				resp, err := conn.Client(who).Do(req)
				if err != nil {
					t.Fatal(err)
				}
				return resp
			}
			watchCtx, stop := context.WithCancel(ctx)
			defer stop()
			stream := get(watchCtx, "watch")
			defer stream.Body.Close()
			check := func() {
				r := get(ctx, "list")
				defer r.Body.Close()
				body, err := io.ReadAll(r.Body)
				if err != nil || string(body) != "ready" {
					t.Fatal("list failed", err)
				}
				if h2 && r.Header.Get("Port") != stream.Header.Get("Port") {
					t.Error("watch and list did not share a connection")
				}
			}
			check()
			stop()
			check()
			console, headers, err := conn.ConsoleTransport("console")
			if err != nil || headers.Get("Authorization") != "Bearer console" || console.TLSClientConfig == tr.TLSClientConfig || len(console.TLSClientConfig.NextProtos) != 1 || console.TLSClientConfig.NextProtos[0] != "http/1.1" {
				t.Fatal("WebSocket must use a separate HTTP/1.1 handshake")
			}
			check()
		})
	}
}
