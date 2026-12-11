package app

import (
	"crypto/x509"
	"encoding/pem"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

func unavailable(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	http.Error(w, "unavailable", http.StatusServiceUnavailable)
}

// Probe local prerequisites only. A slow API server or optional controller
// must not cause all pods to leave service or trigger a restart loop.
func (s *Server) readiness(w http.ResponseWriter, r *http.Request) {
	// Only the ingress identity profile trusts a client certificate. Built-in
	// accounts sign browsers in themselves.
	if s.Mode == "managed" && s.Accounts == nil && !s.Managed.peerReady() {
		unavailable(w)
		return
	}
	if s.Mode == "managed" || s.Mode == "proxy-viewer" {
		path := s.identityFile
		if path == "" {
			path = "/var/run/secrets/kubernetes.io/serviceaccount/token"
		}
		if !readable(path) {
			unavailable(w)
			return
		}
	}
	if !s.Activity.ready() {
		unavailable(w)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	io.WriteString(w, "ok\n")
}

func current(cert *x509.Certificate) bool {
	now := time.Now()
	return cert != nil && !now.Before(cert.NotBefore) && now.Before(cert.NotAfter)
}
func (m *Managed) peerReady() bool {
	if m == nil {
		return false
	}
	data, err := os.ReadFile(m.peerFile)
	if err != nil {
		return false
	}
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "CERTIFICATE" {
		return false
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	return err == nil && current(cert)
}
func readable(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}

// Avoid rewriting the entire activity file per probe on small storage.
// Recover failed writes from the bounded in-memory history on the next probe.
func (a *Activity) ready() bool {
	if a == nil || a.path == "" {
		return true
	}
	if !a.mu.TryLock() {
		return false
	}
	defer a.mu.Unlock()
	if a.dirty {
		if a.save() != nil {
			return false
		}
		a.dirty = false
	}
	if !readable(a.path) {
		return false
	}
	if time.Since(a.checked) < time.Minute {
		return true
	}
	f, err := os.CreateTemp(filepath.Dir(a.path), ".readiness-*")
	if err != nil {
		return false
	}
	_, writeErr := f.Write([]byte{0})
	closeErr := f.Close()
	if os.Remove(f.Name()) != nil || writeErr != nil || closeErr != nil {
		return false
	}
	a.checked = time.Now()
	return true
}
