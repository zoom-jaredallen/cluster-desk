package accounts

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/internal/state"
)

const good = "correct horse battery"

type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }
func check[T any](v T, e error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
}
func noErr(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}

func service(t *testing.T, db state.Store, imports map[string]string) (*Service, *clock) {
	t.Helper()
	c := &clock{time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)}
	s := check(New(db, imports))(t)
	s.Now = c.now
	return s, c
}

func memory(t *testing.T) state.Store { return check(state.Open(""))(t) }

func admin(t *testing.T, s *Service) string {
	t.Helper()
	token := check(s.Prepare(""))(t)
	r := check(s.Setup(token, "admin", good))(t)
	return r.Handle
}

func TestSetupIsOneTimeAndTokenBound(t *testing.T) {
	s, c := service(t, memory(t), map[string]string{"ops": "operator", "reader": "viewer", "admin": "viewer"})
	if st := s.State(); !st.Required || st.Reset != "" {
		t.Fatal("empty database must require setup")
	}
	token := check(s.Prepare(""))(t)
	if !strings.HasPrefix(token, "cd-setup-") {
		t.Fatal("token format", token)
	}
	if _, e := s.Setup("cd-setup-wrong", "admin", good); !errors.Is(e, ErrToken) {
		t.Fatal("wrong token accepted", e)
	}
	if _, e := s.Setup(token, "Admin!", good); !errors.Is(e, ErrUsername) {
		t.Fatal("invalid username accepted", e)
	}
	for _, weak := range []string{"short", "kubernetes-lab-1", "admin-admin-admin"} {
		if _, e := s.Setup(token, "admin", weak); !errors.Is(e, ErrWeak) {
			t.Fatal("weak password accepted", weak, e)
		}
	}
	r := check(s.Setup(token, "admin", good))(t)
	if r.Handle == "" || r.Account.Username != "admin" || r.Role != "administrator" {
		t.Fatal("setup result", r)
	}
	// The setup user keeps administrator. Others get a temporary password shown once.
	if len(r.Temporary) != 2 || r.Temporary[0].Username != "ops" || r.Temporary[1].Role != "viewer" || len(r.Temporary[0].Password) < 16 {
		t.Fatal("imports", r.Temporary)
	}
	if _, e := s.Setup(token, "other", good); !errors.Is(e, ErrSetupClosed) {
		t.Fatal("second setup", e)
	}
	if st := s.State(); st.Required {
		t.Fatal("setup still required")
	}
	if check(s.Prepare(""))(t) != "" {
		t.Fatal("token issued with accounts present")
	}
	who := check(s.SignIn("ops", r.Temporary[0].Password, "10.0.0.1"))(t)
	if !who.Account.MustChangePassword || who.Role != "operator" {
		t.Fatal("imported account must change password", who.Account)
	}
	// An expired token is refused even before first use.
	s2, c2 := service(t, memory(t), nil)
	tok := check(s2.Prepare(""))(t)
	c2.advance(31 * time.Minute)
	if _, e := s2.Setup(tok, "admin", good); !errors.Is(e, ErrToken) {
		t.Fatal("expired token accepted", e)
	}
	_ = c
}

func TestFailuresAreUniformAndThrottled(t *testing.T) {
	s, c := service(t, memory(t), map[string]string{"retired": "viewer"})
	token := check(s.Prepare(""))(t)
	r := check(s.Setup(token, "admin", good))(t)
	noErr(t, s.SetStatus("retired", false))
	if _, e := s.SignIn("nobody", good, "a"); !errors.Is(e, ErrInvalid) {
		t.Fatal("unknown user", e)
	}
	if _, e := s.SignIn("retired", "wrong password", "a"); !errors.Is(e, ErrInvalid) {
		t.Fatal("disabled wrong password must look like any failure", e)
	}
	if _, e := s.SignIn("retired", r.Temporary[0].Password, "a"); !errors.Is(e, ErrDisabled) {
		t.Fatal("disabled", e)
	}
	for range 2 {
		if _, e := s.SignIn("admin", "wrong password", "b"); !errors.Is(e, ErrInvalid) {
			t.Fatal("wrong", e)
		}
	}
	_, e := s.SignIn("admin", "wrong password", "b")
	var th *ThrottleError
	if !errors.As(e, &th) || th.Retry < 25*time.Second {
		t.Fatal("third failure must throttle", e)
	}
	// Even the right password waits until the delay passes.
	if _, e := s.SignIn("admin", good, "c"); !errors.As(e, &th) {
		t.Fatal("throttle bypassed", e)
	}
	c.advance(th.Retry)
	check(s.SignIn("admin", good, "c"))(t)
	if _, e := s.SignIn("admin", "wrong password", "c"); !errors.Is(e, ErrInvalid) {
		t.Fatal("success must reset the account counter", e)
	}
}

func TestSessionsExpireAndRevoke(t *testing.T) {
	s, c := service(t, memory(t), nil)
	first := admin(t, s)
	if who, ok := s.Lookup(first); !ok || who.Account.Username != "admin" || who.Role != "administrator" {
		t.Fatal("lookup", who)
	}
	if _, ok := s.Lookup("forged"); ok {
		t.Fatal("forged handle")
	}
	second := check(s.SignIn("admin", good, "a"))(t).Handle
	// Activity extends the idle window up to the absolute limit.
	for range 15 {
		c.advance(11 * time.Hour)
		if _, ok := s.Lookup(second); !ok {
			t.Fatal("active session expired early")
		}
	}
	c.advance(11 * time.Hour)
	if _, ok := s.Lookup(second); ok {
		t.Fatal("absolute limit not enforced")
	}
	if _, ok := s.Lookup(first); ok {
		t.Fatal("idle limit not enforced")
	}
	a := check(s.SignIn("admin", good, "a"))(t).Handle
	b := check(s.SignIn("admin", good, "a"))(t).Handle
	if e := s.ChangePassword(a, "wrong password", "another long passphrase"); !errors.Is(e, ErrInvalid) {
		t.Fatal("wrong current", e)
	}
	if e := s.ChangePassword(a, good, "short"); !errors.Is(e, ErrWeak) {
		t.Fatal("weak next", e)
	}
	noErr(t, s.ChangePassword(a, good, "another long passphrase"))
	if _, ok := s.Lookup(a); !ok {
		t.Fatal("changing session ended")
	}
	if _, ok := s.Lookup(b); ok {
		t.Fatal("other session survived password change")
	}
	s.SignOut(a)
	if _, ok := s.Lookup(a); ok {
		t.Fatal("signed-out session")
	}
	c2 := check(s.SignIn("admin", "another long passphrase", "a"))(t).Handle
	noErr(t, s.db.Update(RevokeAll))
	if _, ok := s.Lookup(c2); ok {
		t.Fatal("restore must revoke sessions")
	}
}

func TestStoredSecretsAreHashedAndSurviveRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "desk.db")
	db := check(state.Open(path))(t)
	s, _ := service(t, db, nil)
	handle := admin(t, s)
	var raw bytes.Buffer
	db.View(func(tx state.Tx) error {
		for _, b := range []string{state.Accounts, state.Sessions, state.Setup} {
			tx.Each(b, func(k string, v []byte) error { raw.WriteString(k); raw.Write(v); return nil })
		}
		return nil
	})
	if bytes.Contains(raw.Bytes(), []byte(good)) || bytes.Contains(raw.Bytes(), []byte(handle)) || !bytes.Contains(raw.Bytes(), []byte("$argon2id$v=19$m=19456,t=2,p=1$")) {
		t.Fatal("secrets stored in plain text or wrong hash format")
	}
	db.Close()
	db = check(state.Open(path))(t)
	defer db.Close()
	s2, _ := service(t, db, nil)
	if _, ok := s2.Lookup(handle); !ok {
		t.Fatal("session lost on restart")
	}
}

func TestAdministratorReset(t *testing.T) {
	s, _ := service(t, memory(t), nil)
	old := admin(t, s)
	if _, e := s.Prepare("missing"); e == nil {
		t.Fatal("reset for unknown account")
	}
	token := check(s.Prepare("admin"))(t)
	if st := s.State(); !st.Required || st.Reset != "admin" {
		t.Fatal("reset state", st)
	}
	if _, e := s.Setup(token, "intruder", good); !errors.Is(e, ErrUsername) {
		t.Fatal("reset must target the named account", e)
	}
	r := check(s.Setup(token, "admin", "a new long passphrase"))(t)
	if len(r.Temporary) != 0 || r.Role != "administrator" {
		t.Fatal("reset result", r)
	}
	if _, ok := s.Lookup(old); ok {
		t.Fatal("reset kept old sessions")
	}
	if _, e := s.SignIn("admin", good, "a"); !errors.Is(e, ErrInvalid) {
		t.Fatal("old password still works")
	}
}

func TestRoleFollowsAccountState(t *testing.T) {
	s, _ := service(t, memory(t), map[string]string{"ops": "operator"})
	token := check(s.Prepare(""))(t)
	check(s.Setup(token, "admin", good))(t)
	if s.Role("admin") != "administrator" || s.Role("ops") != "" || s.Role("ghost") != "" {
		t.Fatal("role must require an active account without a pending password change")
	}
	noErr(t, s.SetStatus("admin", false))
	if s.Role("admin") != "" {
		t.Fatal("disabled account kept its role")
	}
}

func TestBuiltinRoleArchive(t *testing.T) {
	roles := map[string]json.RawMessage{}
	rows := map[string]map[string]json.RawMessage{state.Roles: roles}
	if ValidateArchive(rows) != nil {
		t.Fatal("legacy roles rejected")
	}
	canonical, _ := json.Marshal(builtinRole())
	for _, name := range RoleNames {
		roles[name] = canonical
	}
	if ValidateArchive(rows) != nil {
		t.Fatal("builtin roles rejected")
	}
	roles["viewer"] = json.RawMessage(`{"builtin":true,"permissions":["write"]}`)
	if ValidateArchive(rows) == nil {
		t.Fatal("modified roles accepted")
	}
	delete(roles, "viewer")
	if ValidateArchive(rows) == nil {
		t.Fatal("partial roles accepted")
	}
}
