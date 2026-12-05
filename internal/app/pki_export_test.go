package app

import (
	"bytes"
	"context"
	"crypto/x509"
	"strings"
	"testing"
	"time"

	cm "github.com/cert-manager/cert-manager/pkg/apis/certmanager/v1"
)

func TestPKIExportSingleUse(t *testing.T) {
	state := newExportState()
	id, err := state.issue(exportTicket{expires: time.Now().Add(time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := state.take(id); !ok {
		t.Fatal("new review rejected")
	}
	if _, ok := state.take(id); ok {
		t.Fatal("review replay")
	}
	id, err = state.issue(exportTicket{expires: time.Now().Add(-time.Second)})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := state.take(id); ok {
		t.Fatal("expired review")
	}
}

func TestPKIExportInput(t *testing.T) {
	for _, bad := range []string{"", "password", "AAAAAAAAAAAAAAAA", "abcdefghijklmnop", string(bytes.Repeat([]byte("aB1!"), 40))} {
		if exportPassword(bad, bad) {
			t.Fatal("weak password accepted")
		}
	}
	if !exportPassword("file-Only-horse-725!", "file-Only-horse-725!") || exportPassword("file-Only-horse-725!", "wrong") {
		t.Fatal("password confirmation")
	}
	if _, err := exportCertificates([]byte("-----BEGIN PRIVATE KEY-----\nYQ==\n-----END PRIVATE KEY-----")); err == nil {
		t.Fatal("key accepted as public certificate")
	}
}

func TestPKIExportConcurrentReviewAndLimits(t *testing.T) {
	state := newExportState()
	ticket, err := state.issue(exportTicket{expires: time.Now().Add(time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan bool, 16)
	for range cap(results) {
		go func() { _, ok := state.take(ticket); results <- ok }()
	}
	accepted := 0
	for range cap(results) {
		if <-results {
			accepted++
		}
	}
	if accepted != 1 {
		t.Fatalf("accepted %d simultaneous attempts", accepted)
	}
	for range 60 {
		if !state.allow("alice") {
			t.Fatal("early rate limit")
		}
	}
	if state.allow("alice") || !state.allow("bob") {
		t.Fatal("incorrect actor limit")
	}
}

func TestPKIExportExcludesActualCA(t *testing.T) {
	for _, leaf := range []*x509.Certificate{{IsCA: true}, {KeyUsage: x509.KeyUsageCertSign}, {KeyUsage: x509.KeyUsageCRLSign}} {
		notice := exportPrivateNotice(context.Background(), nil, &cm.Certificate{}, &cm.CertificateRequest{}, exportMaterial{chain: []*x509.Certificate{leaf}})
		if !strings.Contains(notice, "signing authorities") {
			t.Fatal("actual signing constraints were ignored")
		}
	}
}
