package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/state"
)

func TestBackupBodyDeadline(t *testing.T) {
	s, _, _ := remoteFixture(t)
	h := s.Handler()
	for _, tc := range []struct{ method, path string }{
		{"PUT", "settings"}, {"PUT", "remote"}, {"POST", "restore/review"}, {"POST", "restore/apply"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			done := make(chan struct{})
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				defer close(done)
				ctx, cancel := context.WithTimeout(r.Context(), 100*time.Millisecond)
				defer cancel()
				h.ServeHTTP(w, r.WithContext(ctx))
			}))
			defer srv.Close()
			c, err := net.DialTimeout("tcp", srv.Listener.Addr().String(), time.Second)
			deskOK(t, err)
			defer c.Close()
			// The client keeps its socket open without completing the declared body.
			_, err = fmt.Fprintf(c, "%s /api/v1/desk/%s HTTP/1.1\r\nHost: localhost\r\nX-ClusterDesk-Request: 1\r\nContent-Length: 10\r\n\r\n{", tc.method, tc.path)
			deskOK(t, err)
			select {
			case <-done:
				entries := s.Activity.list("local", false)
				if len(entries) == 0 || entries[0].Status != http.StatusGatewayTimeout {
					t.Fatal("request deadline was not recorded as a timeout")
				}
			case <-time.After(time.Second):
				t.Fatal("handler still reading the socket after the request deadline")
			}
		})
	}
}

type backupBodyProbe struct {
	io.Reader
	before func()
}

func (p *backupBodyProbe) Read(b []byte) (int, error) {
	if p.before != nil {
		p.before()
		p.before = nil
	}
	return p.Reader.Read(b)
}

func TestBackupBodyLeavesMaintenanceAvailable(t *testing.T) {
	s, _, _ := remoteFixture(t)
	h := s.Handler()
	for _, tc := range []struct {
		method, path string
		lock         *sync.Mutex
	}{
		{"PUT", "settings", &s.Desk.backupMu}, {"PUT", "remote", &s.Desk.remote.mu},
		{"POST", "restore/review", &s.Desk.backupMu}, {"POST", "restore/apply", &s.Desk.backupMu},
	} {
		t.Run(tc.path, func(t *testing.T) {
			body := &backupBodyProbe{Reader: bytes.NewReader([]byte("{")), before: func() {
				if !tc.lock.TryLock() {
					t.Error("maintenance locked while reading request body")
				} else {
					tc.lock.Unlock()
				}
				if tc.method == "POST" {
					deskCall(t, h, "POST", "restore/review", []byte("bad"), 409)
				}
			}}
			r := httptest.NewRequest(tc.method, "http://localhost/api/v1/desk/"+tc.path, body)
			r.Header.Set("X-ClusterDesk-Request", "1")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if body.before != nil || w.Code != 400 {
				t.Fatalf("body probe skipped or wrong status %d", w.Code)
			}
		})
	}
}

func TestCancelledBackupBodyCannotCommit(t *testing.T) {
	s, _, _ := remoteFixture(t)
	h := s.Handler()
	var status client.DeskStatus
	deskOK(t, json.Unmarshal(deskCall(t, h, "GET", "settings", nil, 200), &status))
	local, err := json.Marshal(status.Policy)
	deskOK(t, err)
	remote, err := json.Marshal(status.Remote.Policy)
	deskOK(t, err)
	var file client.DeskBackup
	deskOK(t, json.Unmarshal(deskCall(t, h, "POST", "backups", nil, 201), &file))
	data := deskCall(t, h, "GET", "backups/"+file.Name, nil, 200)
	var review client.RestoreReview
	deskOK(t, json.Unmarshal(deskCall(t, h, "POST", "restore/review", data, 200), &review))
	for _, tc := range []struct {
		method, path string
		data         []byte
	}{
		{"POST", "restore/apply", data}, {"POST", "restore/review", data},
		{"PUT", "settings", local}, {"PUT", "remote", remote},
	} {
		t.Run(tc.path, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			body := &backupBodyProbe{Reader: bytes.NewReader(tc.data), before: cancel}
			r := httptest.NewRequestWithContext(ctx, tc.method, "http://localhost/api/v1/desk/"+tc.path, body)
			r.Header.Set("X-ClusterDesk-Request", "1")
			r.Header.Set("X-Desk-Review", review.Ticket)
			r.Header.Set("X-Desk-Confirm", "RESTORE")
			h.ServeHTTP(httptest.NewRecorder(), r)
			var after client.DeskStatus
			deskOK(t, json.Unmarshal(deskCall(t, h, "GET", "settings", nil, 200), &after))
			if body.before != nil || after.Policy.Revision != status.Policy.Revision ||
				after.Remote.Policy.Revision != status.Remote.Policy.Revision || len(after.Backups) != 1 ||
				len(s.Desk.reviews) != 1 || s.Desk.reviews[review.Ticket].digest == "" {
				t.Error("cancelled request changed backup state")
			}
		})
	}
}

// Cancel after the update has staged a value but before the transaction commits.
func TestCancelledBackupUpdateRollsBack(t *testing.T) {
	d := deskFixture(t).Desk
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err := d.updateBackup(ctx, func(tx state.Tx) error {
		if err := tx.Put(state.Meta, "probe", []byte("staged")); err != nil {
			return err
		}
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("update returned %v", err)
	}
	deskOK(t, d.db.View(func(tx state.Tx) error {
		if tx.Get(state.Meta, "probe") != nil {
			return errors.New("cancelled update committed")
		}
		return nil
	}))
}

func TestRejectedBackupBodyDoesNotBlockResponse(t *testing.T) {
	for _, tc := range []struct{ reason, method, path string }{
		{"busy", "POST", "restore/review"},
		{"missing key", "POST", "restore/apply"},
		{"no destination", "PUT", "remote"},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			s := deskFixture(t)
			switch tc.reason {
			case "busy":
				s.Desk.restoreMu.Lock()
				defer s.Desk.restoreMu.Unlock()
			case "missing key":
				s.Desk.keyFile = ""
			}
			srv := httptest.NewServer(s.Handler())
			defer srv.Close()
			c, err := net.DialTimeout("tcp", srv.Listener.Addr().String(), time.Second)
			deskOK(t, err)
			defer c.Close()
			// net/http may drain a short body after ServeHTTP returns. Require
			// both the error response and connection close without sending more.
			deskOK(t, c.SetDeadline(time.Now().Add(2*time.Second)))
			_, err = fmt.Fprintf(c, "%s /api/v1/desk/%s HTTP/1.1\r\nHost: localhost\r\nX-ClusterDesk-Request: 1\r\nContent-Length: 10\r\n\r\n{", tc.method, tc.path)
			deskOK(t, err)
			reply, err := io.ReadAll(c)
			deskOK(t, err)
			if !bytes.HasPrefix(reply, []byte("HTTP/1.1 409 ")) {
				t.Fatalf("missing rejection response: %q", reply)
			}
		})
	}
}
