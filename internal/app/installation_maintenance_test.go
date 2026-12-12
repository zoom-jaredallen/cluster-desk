package app

import (
	"clusterdesk.local/clusterdesk/api/client"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

func maintenanceFixture(t *testing.T) (*Server, *installationCluster, net.Listener) {
	t.Helper()
	s, c, l := installerFixture(t)
	c.installed.Store(true)
	c.changed.Store(true)
	c.marker.Store(maintenanceMarker("", "1", "installed", false))
	return s, c, l
}

func maintenanceMarker(op, revision, state string, previous bool) string {
	raw := strings.NewReplacer(`"metadata":{`, `"metadata":{"resourceVersion":"8",`, `"revision":"1"`, `"revision":"`+revision+`"`, `"installed"`, `"`+state+`"`).Replace(terminalMarker(op))
	if previous {
		raw = strings.NewReplacer("v1.21.3", "v1.21.2", "9ec67938b2981d8b333af61b3fcf53e26b4f6f5deb7ccda3de4ea116bb373a17", "73a56e1728edd6c99f1f31082618c3259d279a76b7ebd3d4bdc5475c2442d34a", "7ceb2d06c7aea1910122165fd4977bf738dd753391b1a2dcfca42f7296138bd2", "d791725599efa4506aebf677a982e514feebd5bc6ebb92cfcacd53f9bb02e5cb").Replace(raw)
	}
	return raw
}
func maintenanceReview(t *testing.T, h http.Handler, action string) map[string]any {
	t.Helper()
	w := installRequest(h, "GET", "/api/v1/catalog/cert-manager/plan?action="+action, nil)
	var p client.PackagePlan
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &p) != nil || p.StandaloneAvailable || p.MaintenanceAvailable == nil || !*p.MaintenanceAvailable || p.Installation == nil || p.Installation.Review == "" || !strings.Contains(w.Body.String(), `"action":"`+action+`"`) {
		t.Fatalf("no maintenance review %d %+v", w.Code, p)
	}
	name := "cert-manager"
	if action == "remove" {
		name = "remove cert-manager"
	}
	return map[string]any{"review": p.Installation.Review, "approveClusterScope": true, "confirmName": name, "action": action}
}
func TestMaintenanceReviewGuards(t *testing.T) {
	s, c, _ := maintenanceFixture(t)
	h := s.Handler()
	check := func(req map[string]any, code int) {
		t.Helper()
		if w := installRequest(h, "POST", installPath, req); w.Code != code {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	req := maintenanceReview(t, h, "rollback")
	req["action"] = "remove"
	req["confirmName"] = "remove cert-manager"
	check(req, 409)
	req = maintenanceReview(t, h, "remove")
	req["confirmName"] = "cert-manager"
	check(req, 400)
	req["confirmName"] = "remove cert-manager"
	s.Writes = false
	check(req, 403)
	s.Writes = true
	c.dependent.Store(true)
	check(req, 409)
	c.dependent.Store(false)
	check(req, 409)
	req = maintenanceReview(t, h, "rollback")
	c.marker.Store(strings.ReplaceAll(maintenanceMarker("", "1", "installed", false), "marker-uid", "replacement"))
	check(req, 409)
	req = maintenanceReview(t, h, "rollback")
	c.flux.Store(true)
	check(req, 409)
}
func TestMaintenanceOutcome(t *testing.T) {
	for _, action := range []string{"rollback", "upgrade", "remove"} {
		t.Run(action, func(t *testing.T) {
			s, c, l := maintenanceFixture(t)
			if action == "upgrade" {
				c.marker.Store(maintenanceMarker("", "1", "installed", true))
			}
			h := s.Handler()
			req := maintenanceReview(t, h, action)
			if w := installRequest(h, "POST", installPath, req); w.Code != 202 {
				t.Fatal(w.Code, w.Body.String())
			}
			if w := installRequest(h, "POST", installPath, req); w.Code != 409 {
				t.Fatal("replay allowed")
			}
			l.(*net.UnixListener).SetDeadline(time.Now().Add(3 * time.Second))
			conn, err := l.Accept()
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			var target map[string]any
			if err := json.NewDecoder(conn).Decode(&target); err != nil || target["marker"] != "marker-uid" || target["markerRevision"] != "8" || target["helmRevision"] != "1" || target["action"] != action {
				t.Fatal(target, err)
			}
			state, rev := "installed", "2"
			if action == "remove" {
				state, rev = "retained", "1"
			}
			c.marker.Store(maintenanceMarker(target["operation"].(string), rev, state, action == "rollback"))
			fmt.Fprintln(conn, "ready")
			s.Installer.Wait()
			w := installRequest(h, "GET", installPath, nil)
			var job client.PackageInstallation
			if json.Unmarshal(w.Body.Bytes(), &job) != nil || job.State != "ready" {
				t.Fatal(w.Body.String())
			}
			if e := s.Activity.list("local", false)[0]; e.Action != "Marketplace "+action+" ready" {
				t.Fatal(e)
			}
		})
	}
}

func TestMaintenanceRecovery(t *testing.T) {
	for _, action := range []string{"upgrade", "rollback", "remove"} {
		t.Run(action, func(t *testing.T) {
			s, c, _ := maintenanceFixture(t)
			if action == "upgrade" {
				c.marker.Store(maintenanceMarker("", "1", "installed", true))
			}
			req := maintenanceReview(t, s.Handler(), action)
			target := s.Installer.grants[req["review"].(string)].target
			event := ActivityEntry{Actor: "local", Namespace: "cert-manager", Resource: "cert-manager", Time: time.Now().UTC(), Action: marketplaceEvent(action, "started"), Status: 202, RequestID: deskID()}
			op := installationRef(event.RequestID, event.Actor, s.Mode, target)
			s.Activity = &Activity{}
			if err := s.Activity.record(event); err != nil {
				t.Fatal(err)
			}
			s.Installer.pending = s.Activity.interruptedInstallation()
			h := s.Handler()
			observe := func(marker string) client.PackagePlan {
				t.Helper()
				c.marker.Store(marker)
				w := installRequest(h, "GET", "/api/v1/catalog/cert-manager/plan", nil)
				var result client.PackagePlan
				if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil {
					t.Fatal(w.Code)
				}
				return result
			}
			state, revision := "installed", "2"
			if action == "remove" {
				state, revision = "retained", "1"
			}
			observe(maintenanceMarker(op, "3", state, action == "rollback"))
			if s.Installer.pending == nil {
				t.Fatal("wrong revision accepted")
			}
			observe(maintenanceMarker(op, revision, state, action == "rollback"))
			if s.Installer.pending != nil || s.Installer.last.Action != action || s.Installer.last.State != "ready" {
				t.Fatal(s.Installer.last)
			}
			if result := observe(maintenanceMarker("replaced", revision, state, action == "rollback")); result.Installation != nil {
				t.Fatal("old result shown on replacement", result.Installation)
			}
		})
	}
}
