package app

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/catalog"
)

func terminalMarker(op string) string {
	return `{"metadata":{"uid":"marker-uid"},"data":{"operation":"` + op + `","markerUID":"marker-uid","namespaceUID":"changed","version":"v1.21.3","release":"cert-manager","chartSHA256":"9ec67938b2981d8b333af61b3fcf53e26b4f6f5deb7ccda3de4ea116bb373a17","valuesSHA256":"7ceb2d06c7aea1910122165fd4977bf738dd753391b1a2dcfca42f7296138bd2","state":"installed","revision":"1"}}`
}

func TestReconciliationRequiresOriginalInstallation(t *testing.T) {
	s, f, _ := installerFixture(t)
	f.changed.Store(true)
	f.installed.Store(true)
	c := s.Cluster.Client("")
	p, err := catalog.Preview(t.Context(), c, s.Cluster.Base, "cert-manager")
	if err != nil {
		t.Fatal(err)
	}
	target, err := s.target(t.Context(), c, p)
	if err != nil {
		t.Fatal(err)
	}
	e := ActivityEntry{Actor: "local", Namespace: "cert-manager", Resource: "cert-manager", Time: time.Now().UTC(), Action: "Marketplace installation started", Status: 202, RequestID: deskID()}
	s.Activity = &Activity{}
	if err := s.Activity.record(e); err != nil {
		t.Fatal(err)
	}
	s.Installer.pending = s.Activity.interruptedInstallation()
	ref := installationRef(e.RequestID, e.Actor, s.Mode, target)
	raw := terminalMarker(ref)
	wrongCluster := target
	wrongCluster.Cluster = "other"
	for _, bad := range []string{
		terminalMarker(""),
		terminalMarker(installationRef(e.RequestID, "someone-else", s.Mode, target)),
		terminalMarker(installationRef(e.RequestID, e.Actor, s.Mode, wrongCluster)),
		terminalMarker(installationRef(deskID(), e.Actor, s.Mode, target)),
		strings.Replace(raw, "marker-uid", "replacement", 1),
		strings.Replace(raw, "changed", "other-ns", 1),
		strings.Replace(raw, "v1.21.3", "v1.21.2", 1),
		strings.Replace(raw, `"revision":"1"`, `"revision":""`, 1),
		strings.Replace(raw, `"installed"`, `"installing"`, 1),
		strings.Replace(raw, "9ec67938", "00000000", 1),
	} {
		f.marker.Store(bad)
		plan, err := catalog.Preview(t.Context(), c, s.Cluster.Base, "cert-manager")
		if err != nil {
			t.Fatal(err)
		}
		s.reconcileInstallation(t.Context(), c, plan)
		if s.Installer.pending == nil {
			t.Fatal("unrelated or incomplete marker resolved history")
		}
	}
	f.marker.Store(raw)
	plan, err := catalog.Preview(t.Context(), c, s.Cluster.Base, "cert-manager")
	if err != nil {
		t.Fatal(err)
	}
	f.marker.Store(strings.Replace(raw, `"revision":"1"`, `"revision":"2"`, 1))
	s.reconcileInstallation(t.Context(), c, plan)
	f.installed.Store(false)
	f.marker.Store(raw)
	s.reconcileInstallation(t.Context(), c, plan)
	if len(s.Activity.list("local", false)) != 1 {
		t.Fatal("revision drift or missing APIs marked ready")
	}
	f.marker.Store(strings.Replace(raw, "installed", "failed", 1))
	plan, err = catalog.Preview(t.Context(), c, s.Cluster.Base, "cert-manager")
	if err != nil {
		t.Fatal(err)
	}
	s.reconcileInstallation(t.Context(), c, plan)
	items := s.Activity.list("local", false)
	if len(items) != 2 || items[0].Action != "Marketplace installation reconciled: failed" || items[0].Status != 502 || items[0].RequestID != e.RequestID {
		t.Fatal("worker failure was not reconciled")
	}
}

// Lose the real socket after dispatch, then start a new console using only
// durable history and the worker's observed marker. No installer is listening.
func TestInstallationHistoryReconciliation(t *testing.T) {
	for _, kind := range []string{"file", "database"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			db, file := "", ""
			if kind == "file" {
				file = filepath.Join(dir, "history.json")
			} else {
				db = filepath.Join(dir, "desk.db")
			}
			s, f, listener := installerFixture(t)
			var err error
			s.Desk, s.Activity, err = OpenDesk(db, file, "")
			if err != nil {
				t.Fatal(err)
			}
			h := s.Handler()
			w := installRequest(h, "POST", installPath, reviewedInstall(t, h))
			var job client.PackageInstallation
			if w.Code != 202 || json.Unmarshal(w.Body.Bytes(), &job) != nil {
				t.Fatal(w.Code)
			}
			listener.(*net.UnixListener).SetDeadline(time.Now().Add(3 * time.Second))
			conn, err := listener.Accept()
			if err != nil {
				t.Fatal(err)
			}
			var target map[string]any
			if err = json.NewDecoder(conn).Decode(&target); err != nil {
				t.Fatal(err)
			}
			conn.Close()
			listener.Close()
			s.Installer.Wait()
			if err = s.Desk.Close(); err != nil {
				t.Fatal(err)
			}
			op, _ := target["operation"].(string)
			if len(op) != 64 {
				t.Fatal("worker cannot correlate this install with its activity entry")
			}
			f.changed.Store(true)
			f.installed.Store(true)
			f.marker.Store(terminalMarker(op))
			for restart := range 2 {
				s.Desk, s.Activity, err = OpenDesk(db, file, "")
				if err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithCancel(t.Context())
				s.Installer = NewInstaller(ctx, filepath.Join(dir, "offline"))
				s.RunDesk(ctx)
				if kind == "database" && restart == 0 {
					// The database must converge even if nobody visits Marketplace.
					deadline := time.Now().Add(3 * time.Second)
					for s.Activity.interruptedInstallation() != nil {
						if time.Now().After(deadline) {
							cancel()
							s.Desk.Wait()
							s.Desk.Close()
							t.Fatal("startup did not resolve the interrupted installation")
						}
						time.Sleep(10 * time.Millisecond)
					}
					w := installRequest(s.Handler(), http.MethodGet, installationPath, nil)
					var recovered client.PackageInstallation
					if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &recovered) != nil || recovered.Id != job.Id || recovered.State != "ready" {
						cancel()
						s.Desk.Wait()
						s.Desk.Close()
						t.Fatal("status did not recover the original operation")
					}
				}
				h = s.Handler()
				var wg sync.WaitGroup
				for range 4 {
					wg.Go(func() { installRequest(h, http.MethodGet, "/api/v1/catalog/cert-manager/plan", nil) })
				}
				wg.Wait()
				cancel()
				s.Desk.Wait()
				s.Installer.Wait()
				found, unknown := 0, 0
				for _, e := range s.Activity.list("local", false) {
					if e.RequestID != job.Id {
						continue
					}
					switch e.Action {
					case "Marketplace installation reconciled: ready":
						if e.Status != 200 {
							t.Fatal(e.Status)
						}
						found++
					case "Marketplace installation unknown":
						unknown++
					}
				}
				if found != 1 || unknown != 1 {
					t.Fatalf("restart %d: got %d resolutions and %d original events", restart, found, unknown)
				}
				if err = s.Desk.Close(); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
