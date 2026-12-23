package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/accounts"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
)

const longPassword = "correct horse battery"

type signInIdentity struct {
	Authenticated, Writable, SetupRequired, MustChangePassword bool
	AuthMethod, Username, Role, ResetUsername, SetupAccess     string
}

func accountServer(t *testing.T) (http.Handler, *accounts.Service, string) {
	t.Helper()
	db, err := state.Open("")
	if err != nil {
		t.Fatal(err)
	}
	svc, err := accounts.New(db, map[string]string{"ops": "operator"})
	if err != nil {
		t.Fatal(err)
	}
	token, err := svc.Prepare("")
	if err != nil {
		t.Fatal(err)
	}
	s := Server{Cluster: &kube.Connection{Base: "http://127.0.0.1:1"}, Mode: "managed", Managed: &Managed{namespaces: []string{"lab"}}, Accounts: svc, PublicURL: "https://desk.example", Writes: true}
	return s.Handler(), svc, token
}

func accountCall(t *testing.T, h http.Handler, method, path string, body any, cookie string, want int, headers ...string) *httptest.ResponseRecorder {
	t.Helper()
	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	r := httptest.NewRequest(method, "https://desk.example"+path, bytes.NewReader(raw))
	r.Header.Set("X-ClusterDesk-Request", "1")
	r.Header.Set("Origin", "https://desk.example")
	if cookie != "" {
		r.AddCookie(&http.Cookie{Name: "__Host-cd-session", Value: cookie})
	}
	for i := 0; i < len(headers); i += 2 {
		if headers[i+1] == "" {
			r.Header.Del(headers[i])
		} else {
			r.Header.Set(headers[i], headers[i+1])
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != want {
		t.Fatalf("%s %s got %d want %d: %s", method, path, w.Code, want, w.Body.String())
	}
	return w
}

func cookieFrom(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	for _, c := range w.Result().Cookies() {
		if c.Name == "__Host-cd-session" {
			if !c.HttpOnly || !c.Secure || c.Path != "/" || c.SameSite != http.SameSiteLaxMode || c.MaxAge <= 0 {
				t.Fatalf("insecure session cookie %+v", c)
			}
			return c.Value
		}
	}
	t.Fatal("no session cookie")
	return ""
}

func whoami(t *testing.T, h http.Handler, cookie string) signInIdentity {
	t.Helper()
	var v signInIdentity
	if err := json.Unmarshal(accountCall(t, h, "GET", "/api/v1/session", nil, cookie, 200).Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestBuiltInSignInJourney(t *testing.T) {
	h, _, token := accountServer(t)
	if v := whoami(t, h, ""); v.Authenticated || !v.SetupRequired || v.AuthMethod != "password" || v.Writable || v.Username != "" {
		t.Fatalf("anonymous session %+v", v)
	}
	// The trusted-ingress header is not an identity in this profile.
	accountCall(t, h, "GET", "/api/v1/namespaces", nil, "", 401, "X-ClusterDesk-User", "admin")
	accountCall(t, h, "POST", "/auth/setup", client.SetupRequest{Token: "cd-setup-nope", Username: "admin", Password: longPassword}, "", 403)
	accountCall(t, h, "POST", "/auth/setup", client.SetupRequest{Token: token, Username: "admin", Password: "short"}, "", 422)
	w := accountCall(t, h, "POST", "/auth/setup", client.SetupRequest{Token: token, Username: "admin", Password: longPassword}, "", 201)
	var setup client.SetupResult
	if json.Unmarshal(w.Body.Bytes(), &setup) != nil || setup.Username != "admin" || len(setup.TemporaryPasswords) != 1 || setup.TemporaryPasswords[0].Username != "ops" {
		t.Fatalf("setup result %s", w.Body.String())
	}
	admin := cookieFrom(t, w)
	accountCall(t, h, "POST", "/auth/setup", client.SetupRequest{Token: token, Username: "admin", Password: longPassword}, "", 409)
	if v := whoami(t, h, admin); !v.Authenticated || v.SetupRequired || v.Role != "administrator" || v.Username != "admin" || !v.Writable {
		t.Fatalf("administrator session %+v", v)
	}

	// Failures are indistinguishable and the request guard still applies.
	unknown := accountCall(t, h, "POST", "/auth/password", client.SignInRequest{Username: "ghost", Password: longPassword}, "", 401).Body.String()
	wrong := accountCall(t, h, "POST", "/auth/password", client.SignInRequest{Username: "admin", Password: "wrong password!"}, "", 401).Body.String()
	strip := func(s string) string { return s[:strings.Index(s, `"requestId"`)] }
	if strip(unknown) != strip(wrong) {
		t.Fatalf("enumeration: %s vs %s", unknown, wrong)
	}
	accountCall(t, h, "POST", "/auth/password", client.SignInRequest{Username: "admin", Password: longPassword}, "", 403, "X-ClusterDesk-Request", "")
	accountCall(t, h, "POST", "/auth/password", client.SignInRequest{Username: "admin", Password: longPassword}, "", 403, "Origin", "https://evil.example")
	accountCall(t, h, "POST", "/auth/password", map[string]any{"username": "admin", "password": longPassword, "extra": 1}, "", 400)
	accountCall(t, h, "POST", "/auth/password", client.SignInRequest{Username: "admin", Password: "wrong password!"}, "", 401)
	w = accountCall(t, h, "POST", "/auth/password", client.SignInRequest{Username: "admin", Password: "wrong password!"}, "", 429)
	if w.Header().Get("Retry-After") == "" {
		t.Fatal("throttle without Retry-After")
	}

	// A temporary password unlocks only the password change.
	ops := cookieFrom(t, accountCall(t, h, "POST", "/auth/password", client.SignInRequest{Username: "ops", Password: setup.TemporaryPasswords[0].Password}, "", 204))
	if v := whoami(t, h, ops); v.Authenticated || !v.MustChangePassword || v.Username != "ops" || v.Writable {
		t.Fatalf("temporary session %+v", v)
	}
	accountCall(t, h, "GET", "/api/v1/namespaces", nil, ops, 403)
	accountCall(t, h, "POST", "/auth/password/change", client.PasswordChange{Current: "wrong password!", Next: "a fresh long passphrase"}, ops, 403)
	accountCall(t, h, "POST", "/auth/password/change", client.PasswordChange{Current: setup.TemporaryPasswords[0].Password, Next: "a fresh long passphrase"}, ops, 204)
	if v := whoami(t, h, ops); !v.Authenticated || v.MustChangePassword || v.Role != "operator" {
		t.Fatalf("changed session %+v", v)
	}
	accountCall(t, h, "POST", "/auth/password/change", client.PasswordChange{Current: "x", Next: "y"}, "", 401)

	w = accountCall(t, h, "POST", "/auth/logout", nil, admin, 204)
	if c := w.Result().Cookies(); len(c) != 1 || c[0].MaxAge >= 0 {
		t.Fatal("logout must expire the cookie")
	}
	if v := whoami(t, h, admin); v.Authenticated {
		t.Fatal("signed-out cookie still valid")
	}
	accountCall(t, h, "GET", "/api/v1/namespaces", nil, admin, 401)
}

// A restore brings back the archived accounts and ends every session.
func TestRestoreRevokesSessionsAndCarriesAccounts(t *testing.T) {
	s := deskFixture(t)
	h := s.Handler()
	svc, err := accounts.New(s.Desk.db, map[string]string{"ops": "viewer"})
	deskOK(t, err)
	token, err := svc.Prepare("")
	deskOK(t, err)
	before, err := svc.Setup(token, "admin", longPassword)
	deskOK(t, err)
	var file client.DeskBackup
	deskOK(t, json.Unmarshal(deskCall(t, h, "POST", "backups", nil, 201), &file))
	data := deskCall(t, h, "GET", "backups/"+file.Name, nil, 200)
	if bytes.Contains(data, []byte(before.Handle)) || bytes.Contains(data, []byte("argon2id")) {
		t.Fatal("backup leaked a session or plaintext hash")
	}
	deskOK(t, svc.SetStatus("ops", false))
	later, err := svc.SignIn("admin", longPassword, "x")
	deskOK(t, err)
	var g client.RestoreReview
	deskOK(t, json.Unmarshal(deskCall(t, h, "POST", "restore/review", data, 200), &g))
	if g.Accounts == nil || *g.Accounts != 2 {
		t.Fatalf("review must count archived accounts: %+v", g.Accounts)
	}
	deskCall(t, h, "POST", "restore/apply", data, 200, "X-Desk-Review", g.Ticket, "X-Desk-Confirm", "RESTORE")
	for _, handle := range []string{before.Handle, later.Handle} {
		if _, ok := svc.Lookup(handle); ok {
			t.Fatal("session survived restore")
		}
	}
	if _, err := svc.SignIn("ops", before.Temporary[0].Password, "x"); err != nil {
		t.Fatal("archived account state not restored", err)
	}
}

// Quickstart: the first visitor creates the administrator without a code
// while the window is open. The session says which form to show.
func TestOpenSetupWindowOverHTTP(t *testing.T) {
	h, svc, _ := accountServer(t)
	if v := whoami(t, h, ""); v.SetupAccess != "code" {
		t.Fatalf("setup without a window %+v", v)
	}
	now := time.Now()
	svc.Now = func() time.Time { return now }
	svc.OpenSetup(30 * time.Minute)
	if v := whoami(t, h, ""); !v.SetupRequired || v.SetupAccess != "open" {
		t.Fatalf("open window %+v", v)
	}
	now = now.Add(31 * time.Minute)
	if v := whoami(t, h, ""); v.SetupAccess != "expired" {
		t.Fatalf("closed window %+v", v)
	}
	w := accountCall(t, h, "POST", "/auth/setup", client.SetupRequest{Username: "admin", Password: longPassword}, "", 403)
	if !strings.Contains(w.Body.String(), "Setup timed out") {
		t.Fatalf("timeout message %s", w.Body.String())
	}
	svc.OpenSetup(30 * time.Minute)
	accountCall(t, h, "POST", "/auth/setup", client.SetupRequest{Username: "admin", Password: longPassword}, "", 201)
	if v := whoami(t, h, ""); v.SetupRequired || v.SetupAccess != "" {
		t.Fatalf("after setup %+v", v)
	}
}

func TestRemoteRecoveryBuiltinRoles(t *testing.T) {
	s, b, now := remoteFixture(t)
	svc, err := accounts.New(s.Desk.db, map[string]string{"ops": "viewer"})
	deskOK(t, err)
	token, err := svc.Prepare("")
	deskOK(t, err)
	_, err = svc.Setup(token, "admin", longPassword)
	deskOK(t, err)
	file, err := s.Desk.saveBackup(now)
	deskOK(t, err)
	st := remoteRun(t, s.Desk, now, false, true)
	if st.VerifiedFile != file.Name || b.reads != 1 {
		t.Fatal("expected verified account archive")
	}
	remoteRun(t, s.Desk, now.Add(5*time.Minute), false, true)
	if b.reads != 1 {
		t.Fatal("unnecessary repeat verification")
	}
}

func TestRestoreRejectsChangedAccounts(t *testing.T) {
	s := deskFixture(t)
	h := s.Handler()
	svc, err := accounts.New(s.Desk.db, map[string]string{"ops": "viewer"})
	deskOK(t, err)
	token, err := svc.Prepare("")
	deskOK(t, err)
	_, err = svc.Setup(token, "admin", longPassword)
	deskOK(t, err)
	var file client.DeskBackup
	deskOK(t, json.Unmarshal(deskCall(t, h, "POST", "backups", nil, 201), &file))
	data := deskCall(t, h, "GET", "backups/"+file.Name, nil, 200)
	var g client.RestoreReview
	deskOK(t, json.Unmarshal(deskCall(t, h, "POST", "restore/review", data, 200), &g))
	deskOK(t, svc.SetStatus("ops", false))
	for range 2 {
		deskCall(t, h, "POST", "restore/apply", data, 409, "X-Desk-Review", g.Ticket, "X-Desk-Confirm", "RESTORE")
	}
}

func TestRestoreDigestScope(t *testing.T) {
	db := deskFixture(t).Desk.db
	withAccounts := state.Snapshot{Rows: map[string]map[string]json.RawMessage{state.Accounts: {"id": json.RawMessage("{}")}}}
	deskOK(t, db.Update(func(tx state.Tx) error {
		digest := func(s state.Snapshot) string {
			d, err := configDigest(tx, s)
			if err != nil {
				t.Error(err)
			}
			return d
		}
		legacy := state.Snapshot{}
		for _, bucket := range []string{state.Accounts, state.Usernames, state.Identities, state.Bindings, state.Sessions} {
			old, full := digest(legacy), digest(withAccounts)
			if err := tx.Put(bucket, "row", []byte("{}")); err != nil {
				return err
			}
			if digest(legacy) != old || (digest(withAccounts) == full) != (bucket == state.Sessions) {
				t.Errorf("wrong revision scope for %s", bucket)
			}
		}
		return nil
	}))
}
