// Package accounts keeps built-in Cluster Desk accounts and sign-in sessions
// in the application database. Kubernetes access stays with the release
// service account, so a role never grants more than that identity holds.
package accounts

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
	"golang.org/x/crypto/argon2"
)

const (
	IdleLimit     = 12 * time.Hour
	AbsoluteLimit = 7 * 24 * time.Hour
	setupLimit    = 30 * time.Minute
	touchEvery    = time.Minute
	failureWindow = 15 * time.Minute
	maxSessions   = 2048
	maxFailures   = 4096
	// Sized for 256 MiB pods on small boards. At most two hashes run at once.
	hashMemory = 19 * 1024
	hashTime   = 2
	hashPrefix = "$argon2id$v=19$m=19456,t=2,p=1$"
)

// RoleNames lists the built-in roles in increasing order of authority.
var RoleNames = []string{"viewer", "operator", "administrator"}

var (
	ErrInvalid      = errors.New("username or password is incorrect")
	ErrDisabled     = errors.New("account is disabled")
	ErrToken        = errors.New("setup code is not valid or has expired")
	ErrSetupExpired = errors.New("open setup timed out")
	ErrSetupClosed  = errors.New("setup is already complete")
	ErrUsername     = errors.New("invalid username")
	ErrWeak         = errors.New("password does not meet the requirements")
	ErrSession      = errors.New("not signed in")
	ErrCapacity     = errors.New("too many active sessions")
)

// ThrottleError asks the caller to wait before another attempt.
type ThrottleError struct{ Retry time.Duration }

func (e *ThrottleError) Error() string { return "too many attempts" }

type Account struct {
	ID                 string    `json:"id"`
	Username           string    `json:"username"`
	DisplayName        string    `json:"displayName,omitempty"`
	PasswordHash       string    `json:"passwordHash,omitempty"`
	Status             string    `json:"status"`
	MustChangePassword bool      `json:"mustChangePassword,omitempty"`
	CreatedAt          time.Time `json:"createdAt"`
	PasswordChangedAt  time.Time `json:"passwordChangedAt"`
	Revision           string    `json:"revision"`
}

// Scope limits a binding. Phase 1 still applies the deployment's global
// write-namespace policy on top of it.
type Scope struct {
	All        bool     `json:"all,omitempty"`
	Namespaces []string `json:"namespaces,omitempty"`
}
type Binding struct {
	Role  string `json:"role"`
	Scope Scope  `json:"scope"`
}
type role struct {
	Builtin     bool     `json:"builtin"`
	Permissions []string `json:"permissions"`
}
type session struct {
	Account        string    `json:"account"`
	Method         string    `json:"method"`
	Created        time.Time `json:"createdAt"`
	LastSeen       time.Time `json:"lastSeen"`
	IdleExpiry     time.Time `json:"idleExpiry"`
	AbsoluteExpiry time.Time `json:"absoluteExpiry"`
}
type setup struct {
	Hash    string    `json:"hash"`
	Expires time.Time `json:"expires"`
	Reset   string    `json:"reset,omitempty"`
}

// Identity is a signed-in account. Handle is set only when a session is issued.
type Identity struct {
	Account Account
	Role    string
	Handle  string
	Expires time.Time
}

// Temporary is an imported account's first password. It is returned once.
type Temporary struct {
	Username string `json:"username"`
	Role     string `json:"role"`
	Password string `json:"password"`
}
type SetupResult struct {
	Identity
	Temporary []Temporary
}
type State struct {
	Required bool
	Reset    string
	// Access says how setup proceeds while Required: "open" needs no code,
	// "expired" means the open window closed, "code" needs a setup code.
	Access string
}

type failure struct {
	count       int
	last, until time.Time
}

type Service struct {
	Now      func() time.Time
	db       state.Store
	imports  map[string]string
	slots    chan struct{}
	mu       sync.Mutex
	failures map[string]*failure
	// openUntil ends the codeless setup window; zero when none was opened.
	openUntil time.Time
	dummy     string
}

// New opens the account service. imports maps usernames to built-in roles and
// seeds additional accounts during first setup.
func New(db state.Store, imports map[string]string) (*Service, error) {
	for name, r := range imports {
		if !kube.Label(name) || !slices.Contains(RoleNames, r) {
			return nil, errors.New("invalid imported username or role")
		}
	}
	s := &Service{Now: time.Now, db: db, imports: maps.Clone(imports), slots: make(chan struct{}, 2), failures: map[string]*failure{}}
	// Unknown usernames still spend one hash so timing does not reveal them.
	s.dummy = s.hash(random(18))
	return s, db.Update(EnsureBuiltinRoles)
}

func builtinRole() role { return role{Builtin: true, Permissions: []string{}} }

// EnsureBuiltinRoles initializes trusted definitions in a live or scratch store.
func EnsureBuiltinRoles(t state.Tx) error {
	for _, name := range RoleNames {
		if t.Get(state.Roles, name) == nil {
			if err := put(t, state.Roles, name, builtinRole()); err != nil {
				return err
			}
		}
	}
	return nil
}

// CheckPassword applies the local password policy. No external lists are used.
func CheckPassword(username, password string) error {
	if utf8.RuneCountInString(password) < 12 || len(password) > 1024 {
		return ErrWeak
	}
	low := strings.ToLower(password)
	for _, w := range []string{"password", "passw0rd", "clusterdesk", "cluster-desk", "kubernetes", "changeme", "letmein", "qwerty", "123456", "administrator"} {
		if strings.Contains(low, w) {
			return ErrWeak
		}
	}
	if len(username) >= 4 && strings.Contains(low, strings.ToLower(username)) {
		return ErrWeak
	}
	return nil
}

func normalize(username string) string { return strings.ToLower(strings.TrimSpace(username)) }

// Prepare issues a setup token when no account exists, or a reset token for
// the named account. It returns "" when setup is closed. Keep the token out of logs.
func (s *Service) Prepare(reset string) (string, error) {
	reset = normalize(reset)
	token := "cd-setup-" + groups(16)
	issued := false
	err := s.db.Update(func(t state.Tx) error {
		if reset != "" {
			if t.Get(state.Usernames, reset) == nil {
				return fmt.Errorf("reset target %q has no account", reset)
			}
		} else if hasAccounts(t) {
			return t.Delete(state.Setup, "token")
		}
		issued = true
		return put(t, state.Setup, "token", setup{digest(token), s.Now().Add(setupLimit), reset})
	})
	if err != nil || !issued {
		return "", err
	}
	return token, nil
}

// OpenSetup lets the first administrator be created without a code until
// window has passed. The window lives only in this process, so a restart
// opens a fresh one while no account exists. Resets always need their code.
func (s *Service) OpenSetup(window time.Duration) {
	s.mu.Lock()
	s.openUntil = s.Now().Add(window)
	s.mu.Unlock()
}

func (s *Service) openWindow() (opened, open bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.openUntil.IsZero(), s.Now().Before(s.openUntil)
}

// Reissue replaces the open setup or reset code with a fresh one. It returns
// "" when setup is complete and no reset is pending.
func (s *Service) Reissue() (string, error) {
	return s.Prepare(s.State().Reset)
}

// State reports whether the sign-in surface should offer setup.
func (s *Service) State() State {
	var st State
	s.db.View(func(t state.Tx) error {
		var rec setup
		if get(t, state.Setup, "token", &rec) && rec.Reset != "" {
			st = State{true, rec.Reset, "code"}
			return nil
		}
		st.Required = !hasAccounts(t)
		return nil
	})
	if st.Required && st.Access == "" {
		switch opened, open := s.openWindow(); {
		case open:
			st.Access = "open"
		case opened:
			st.Access = "expired"
		default:
			st.Access = "code"
		}
	}
	return st
}

// Setup creates the first administrator, or replaces the password of the
// account named by a reset token. Imported accounts receive temporary passwords.
func (s *Service) Setup(token, username, password string) (SetupResult, error) {
	username = normalize(username)
	if e := s.allow("setup"); e != nil {
		return SetupResult{}, e
	}
	var rec setup
	var exists, found bool
	s.db.View(func(t state.Tx) error {
		found = get(t, state.Setup, "token", &rec)
		exists = hasAccounts(t)
		return nil
	})
	if (!found || rec.Reset == "") && exists {
		return SetupResult{}, ErrSetupClosed
	}
	// Without a code, only the open window creates the first administrator.
	opened, open := s.openWindow()
	codeless := strings.TrimSpace(token) == "" && opened && (!found || rec.Reset == "")
	if codeless && !open {
		return SetupResult{}, ErrSetupExpired
	}
	if codeless {
		rec = setup{}
	} else if !found || !s.Now().Before(rec.Expires) || subtle.ConstantTimeCompare([]byte(rec.Hash), []byte(digest(strings.TrimSpace(token)))) != 1 {
		if e := s.fail("setup"); e != nil {
			return SetupResult{}, e
		}
		return SetupResult{}, ErrToken
	}
	if rec.Reset != "" && username != rec.Reset || !kube.Label(username) {
		return SetupResult{}, ErrUsername
	}
	if CheckPassword(username, password) != nil {
		return SetupResult{}, ErrWeak
	}
	hash := s.hash(password)
	type pending struct {
		Temporary
		hash string
	}
	var imports []pending
	if rec.Reset == "" {
		for _, name := range slices.Sorted(maps.Keys(s.imports)) {
			if name != username {
				pw := groups(16)
				imports = append(imports, pending{Temporary{name, s.imports[name], pw}, s.hash(pw)})
			}
		}
	}
	var out SetupResult
	now := s.Now()
	err := s.db.Update(func(t state.Tx) error {
		var cur setup
		had := get(t, state.Setup, "token", &cur)
		if codeless {
			if had && cur.Reset != "" {
				return ErrToken
			}
			cur = setup{}
		} else if !had || cur.Hash != rec.Hash {
			return ErrToken
		}
		var acct Account
		if cur.Reset != "" {
			var ok bool
			if acct, ok = byName(t, cur.Reset); !ok {
				return ErrToken
			}
			acct.PasswordHash, acct.MustChangePassword, acct.PasswordChangedAt, acct.Revision = hash, false, now, random(12)
			if e := put(t, state.Accounts, acct.ID, acct); e != nil {
				return e
			}
			if e := revoke(t, acct.ID, ""); e != nil {
				return e
			}
		} else {
			if hasAccounts(t) {
				return ErrSetupClosed
			}
			var e error
			if acct, e = create(t, username, hash, false, Binding{"administrator", Scope{All: true}}, now); e != nil {
				return e
			}
			for _, p := range imports {
				if _, e = create(t, p.Username, p.hash, true, Binding{Role: p.Role}, now); e != nil {
					return e
				}
				out.Temporary = append(out.Temporary, p.Temporary)
			}
		}
		if e := t.Delete(state.Setup, "token"); e != nil {
			return e
		}
		id, e := s.issue(t, acct, now)
		out.Identity = id
		return e
	})
	if err != nil {
		return SetupResult{}, err
	}
	s.clear("setup")
	return out, nil
}

// SignIn checks a password. Unknown users, wrong passwords and wrong passwords
// for disabled accounts return the same error.
func (s *Service) SignIn(username, password, source string) (Identity, error) {
	username = normalize(username)
	user, src := "u:"+username, "s:"+source
	if e := s.allow(user, src); e != nil {
		return Identity{}, e
	}
	var acct Account
	var found bool
	s.db.View(func(t state.Tx) error { acct, found = byName(t, username); return nil })
	hash := s.dummy
	if found && acct.PasswordHash != "" {
		hash = acct.PasswordHash
	}
	if !s.verify(hash, password) || !found {
		if e := s.fail(user, src); e != nil {
			return Identity{}, e
		}
		return Identity{}, ErrInvalid
	}
	if acct.Status != "active" {
		return Identity{}, ErrDisabled
	}
	s.clear(user)
	var id Identity
	err := s.db.Update(func(t state.Tx) error {
		cur, ok := byName(t, username)
		if !ok || cur.ID != acct.ID || cur.Status != "active" {
			return ErrInvalid
		}
		if !strings.HasPrefix(cur.PasswordHash, hashPrefix) {
			cur.PasswordHash = s.hash(password)
			if e := put(t, state.Accounts, cur.ID, cur); e != nil {
				return e
			}
		}
		var e error
		id, e = s.issue(t, cur, s.Now())
		return e
	})
	return id, err
}

// Lookup resolves a session handle and extends its idle window.
func (s *Service) Lookup(handle string) (Identity, bool) {
	if handle == "" {
		return Identity{}, false
	}
	key, now := digest(handle), s.Now()
	var rec session
	var id Identity
	valid, touch := false, false
	s.db.View(func(t state.Tx) error {
		if !get(t, state.Sessions, key, &rec) {
			return nil
		}
		if !now.Before(rec.IdleExpiry) || !now.Before(rec.AbsoluteExpiry) {
			touch = true
			return nil
		}
		var acct Account
		if !get(t, state.Accounts, rec.Account, &acct) || acct.Status != "active" {
			return nil
		}
		id = Identity{Account: acct, Role: roleOf(t, acct.ID), Expires: rec.AbsoluteExpiry}
		valid = true
		touch = now.Sub(rec.LastSeen) >= touchEvery
		return nil
	})
	if touch {
		s.db.Update(func(t state.Tx) error {
			var cur session
			if !get(t, state.Sessions, key, &cur) {
				return nil
			}
			if !valid {
				return t.Delete(state.Sessions, key)
			}
			cur.LastSeen, cur.IdleExpiry = now, now.Add(IdleLimit)
			if cur.IdleExpiry.After(cur.AbsoluteExpiry) {
				cur.IdleExpiry = cur.AbsoluteExpiry
			}
			return put(t, state.Sessions, key, cur)
		})
	}
	return id, valid
}

// ChangePassword replaces the signed-in account's password and ends its other sessions.
func (s *Service) ChangePassword(handle, current, next string) error {
	id, ok := s.Lookup(handle)
	if !ok {
		return ErrSession
	}
	user := "u:" + id.Account.Username
	if e := s.allow(user); e != nil {
		return e
	}
	if !s.verify(id.Account.PasswordHash, current) {
		if e := s.fail(user); e != nil {
			return e
		}
		return ErrInvalid
	}
	if next == current || CheckPassword(id.Account.Username, next) != nil {
		return ErrWeak
	}
	s.clear(user)
	hash := s.hash(next)
	return s.db.Update(func(t state.Tx) error {
		var acct Account
		if !get(t, state.Accounts, id.Account.ID, &acct) || acct.Revision != id.Account.Revision {
			return ErrSession
		}
		acct.PasswordHash, acct.MustChangePassword, acct.PasswordChangedAt, acct.Revision = hash, false, s.Now(), random(12)
		if e := put(t, state.Accounts, acct.ID, acct); e != nil {
			return e
		}
		return revoke(t, acct.ID, digest(handle))
	})
}

// Role returns the role of an active account that needs no password change,
// or "" so queued work stops when an account is disabled or demoted.
func (s *Service) Role(username string) string {
	r := ""
	s.db.View(func(t state.Tx) error {
		if a, ok := byName(t, normalize(username)); ok && a.Status == "active" && !a.MustChangePassword {
			r = roleOf(t, a.ID)
		}
		return nil
	})
	return r
}

// SignOut ends one session.
func (s *Service) SignOut(handle string) {
	if handle != "" {
		s.db.Update(func(t state.Tx) error { return t.Delete(state.Sessions, digest(handle)) })
	}
}

// SetStatus enables or disables an account. Disabling ends its sessions.
func (s *Service) SetStatus(username string, active bool) error {
	return s.db.Update(func(t state.Tx) error {
		acct, ok := byName(t, normalize(username))
		if !ok {
			return ErrUsername
		}
		acct.Status, acct.Revision = map[bool]string{true: "active", false: "disabled"}[active], random(12)
		if e := put(t, state.Accounts, acct.ID, acct); e != nil {
			return e
		}
		if active {
			return nil
		}
		return revoke(t, acct.ID, "")
	})
}

// RevokeAll ends every session, for example after a restore.
func RevokeAll(t state.Tx) error { return revoke(t, "", "") }

// ValidateArchive checks account rows from a backup before a restore.
func ValidateArchive(rows map[string]map[string]json.RawMessage) error {
	// Older backups omitted roles. When present they must match the host
	// definitions exactly. Never install role definitions from a backup.
	if roles := rows[state.Roles]; len(roles) > 0 {
		canonical, err := json.Marshal(builtinRole())
		if err != nil || len(roles) != len(RoleNames) {
			return state.ErrArchive
		}
		for _, name := range RoleNames {
			if !bytes.Equal(canonical, roles[name]) {
				return state.ErrArchive
			}
		}
	}
	names := map[string]bool{}
	for id, raw := range rows[state.Accounts] {
		var a Account
		if json.Unmarshal(raw, &a) != nil || a.ID != id || !kube.Label(a.Username) || (a.Status != "active" && a.Status != "disabled") || names[a.Username] {
			return state.ErrArchive
		}
		names[a.Username] = true
		var b []Binding
		if string(rows[state.Usernames][a.Username]) != fmt.Sprintf("%q", id) || json.Unmarshal(rows[state.Bindings][id], &b) != nil || len(b) == 0 {
			return state.ErrArchive
		}
		for _, x := range b {
			if !slices.Contains(RoleNames, x.Role) {
				return state.ErrArchive
			}
		}
	}
	if len(rows[state.Usernames]) != len(names) || len(rows[state.Bindings]) != len(names) {
		return state.ErrArchive
	}
	return nil
}

// RestoredBuckets lists the account data a restore would overwrite.
// Sessions are always revoked and their routine updates do not stale a review.
func RestoredBuckets(rows map[string]map[string]json.RawMessage) []string {
	if len(rows[state.Accounts]) == 0 {
		return nil
	}
	return []string{state.Accounts, state.Usernames, state.Identities, state.Bindings}
}

// Restore replaces accounts with those in a backup when it carries any, and
// always ends every session. Archives without accounts keep the current set.
func Restore(t state.Tx, rows map[string]map[string]json.RawMessage) error {
	for _, b := range RestoredBuckets(rows) {
		if e := clearBucket(t, b); e != nil {
			return e
		}
		for k, v := range rows[b] {
			if e := t.Put(b, k, v); e != nil {
				return e
			}
		}
	}
	return RevokeAll(t)
}

func (s *Service) issue(t state.Tx, acct Account, now time.Time) (Identity, error) {
	n := 0
	var expired []string
	t.Each(state.Sessions, func(k string, v []byte) error {
		var rec session
		if json.Unmarshal(v, &rec) != nil || !now.Before(rec.IdleExpiry) || !now.Before(rec.AbsoluteExpiry) {
			expired = append(expired, k)
		} else {
			n++
		}
		return nil
	})
	for _, k := range expired {
		if e := t.Delete(state.Sessions, k); e != nil {
			return Identity{}, e
		}
	}
	if n >= maxSessions {
		return Identity{}, ErrCapacity
	}
	handle := random(32)
	rec := session{acct.ID, "password", now, now, now.Add(IdleLimit), now.Add(AbsoluteLimit)}
	if e := put(t, state.Sessions, digest(handle), rec); e != nil {
		return Identity{}, e
	}
	return Identity{Account: acct, Role: roleOf(t, acct.ID), Handle: handle, Expires: rec.AbsoluteExpiry}, nil
}

func create(t state.Tx, username, hash string, mustChange bool, b Binding, now time.Time) (Account, error) {
	if t.Get(state.Usernames, username) != nil {
		return Account{}, ErrUsername
	}
	a := Account{ID: random(16), Username: username, PasswordHash: hash, Status: "active", MustChangePassword: mustChange, CreatedAt: now, PasswordChangedAt: now, Revision: random(12)}
	for _, e := range []error{put(t, state.Accounts, a.ID, a), put(t, state.Usernames, username, a.ID), put(t, state.Bindings, a.ID, []Binding{b})} {
		if e != nil {
			return Account{}, e
		}
	}
	return a, nil
}

// revoke ends the sessions of one account, or all accounts when id is empty,
// except the session whose key is keep.
func revoke(t state.Tx, id, keep string) error {
	var keys []string
	t.Each(state.Sessions, func(k string, v []byte) error {
		var rec session
		if k != keep && (id == "" || json.Unmarshal(v, &rec) != nil || rec.Account == id) {
			keys = append(keys, k)
		}
		return nil
	})
	for _, k := range keys {
		if e := t.Delete(state.Sessions, k); e != nil {
			return e
		}
	}
	return nil
}

func clearBucket(t state.Tx, bucket string) error {
	var keys []string
	t.Each(bucket, func(k string, _ []byte) error { keys = append(keys, k); return nil })
	for _, k := range keys {
		if e := t.Delete(bucket, k); e != nil {
			return e
		}
	}
	return nil
}

func hasAccounts(t state.Tx) bool {
	found := false
	t.Newest(state.Accounts, func(string, []byte) bool { found = true; return false })
	return found
}

func byName(t state.Tx, username string) (Account, bool) {
	var id string
	var a Account
	if !get(t, state.Usernames, username, &id) || !get(t, state.Accounts, id, &a) {
		return Account{}, false
	}
	return a, true
}

func roleOf(t state.Tx, id string) string {
	var b []Binding
	if !get(t, state.Bindings, id, &b) || len(b) == 0 || !slices.Contains(RoleNames, b[0].Role) {
		return ""
	}
	return b[0].Role
}

func get(t state.Tx, bucket, key string, v any) bool {
	raw := t.Get(bucket, key)
	return raw != nil && json.Unmarshal(raw, v) == nil
}

func put(t state.Tx, bucket, key string, v any) error {
	raw, e := json.Marshal(v)
	if e != nil {
		return e
	}
	return t.Put(bucket, key, raw)
}

func (s *Service) hash(password string) string {
	s.slots <- struct{}{}
	defer func() { <-s.slots }()
	salt := make([]byte, 16)
	rand.Read(salt)
	key := argon2.IDKey([]byte(password), salt, hashTime, hashMemory, 1, 32)
	return hashPrefix + b64.EncodeToString(salt) + "$" + b64.EncodeToString(key)
}

func (s *Service) verify(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" || parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return false
	}
	var m, t uint32
	var p uint8
	if _, e := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); e != nil || m == 0 || m > 256*1024 || t == 0 || t > 10 || p == 0 || p > 4 {
		return false
	}
	salt, e1 := b64.DecodeString(parts[4])
	want, e2 := b64.DecodeString(parts[5])
	if e1 != nil || e2 != nil || len(want) < 16 || len(want) > 64 {
		return false
	}
	s.slots <- struct{}{}
	defer func() { <-s.slots }()
	return subtle.ConstantTimeCompare(argon2.IDKey([]byte(password), salt, t, m, p, uint32(len(want))), want) == 1
}

func (s *Service) allow(keys ...string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.Now()
	var wait time.Duration
	for _, k := range keys {
		if f := s.failures[k]; f != nil && f.until.After(now) {
			wait = max(wait, f.until.Sub(now))
		}
	}
	if wait > 0 {
		return &ThrottleError{wait}
	}
	return nil
}

// fail records a failed attempt. Accounts slow down after 3 failures, sources
// after 20 and setup after 5, doubling from 30 seconds up to 15 minutes.
func (s *Service) fail(keys ...string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.Now()
	if len(s.failures) > maxFailures {
		for k, f := range s.failures {
			if now.Sub(f.last) > failureWindow && !f.until.After(now) {
				delete(s.failures, k)
			}
		}
	}
	var wait time.Duration
	for _, k := range keys {
		f := s.failures[k]
		if f == nil || now.Sub(f.last) > failureWindow {
			f = &failure{}
			s.failures[k] = f
		}
		f.count++
		f.last = now
		limit := 3
		if strings.HasPrefix(k, "s:") {
			limit = 20
		} else if k == "setup" {
			limit = 5
		}
		if f.count >= limit {
			d := min(30*time.Second<<min(f.count-limit, 5), failureWindow)
			f.until = now.Add(d)
			wait = max(wait, d)
		}
	}
	if wait > 0 {
		return &ThrottleError{wait}
	}
	return nil
}

func (s *Service) clear(key string) {
	s.mu.Lock()
	delete(s.failures, key)
	s.mu.Unlock()
}

var b64 = base64.RawStdEncoding

func digest(v string) string {
	sum := sha256.Sum256([]byte(v))
	return hex.EncodeToString(sum[:])
}

func random(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// groups returns n characters from an unambiguous alphabet in groups of four.
func groups(n int) string {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, n)
	rand.Read(b)
	var out strings.Builder
	for i, c := range b {
		if i > 0 && i%4 == 0 {
			out.WriteByte('-')
		}
		out.WriteByte(alphabet[int(c)%len(alphabet)])
	}
	return out.String()
}
