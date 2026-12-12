package app

import (
	"context"
	"errors"
	"log"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/accounts"
	"clusterdesk.local/clusterdesk/internal/kube"
)

// Built-in accounts replace the trusted ingress identity in managed mode.
// Role checks keep reading principal, so authorization is unchanged.

const sessionCookie = "__Host-cd-session"

type accountKey struct{}

func (s *Server) accountsEnabled() bool { return s.Mode == "managed" && s.Accounts != nil }

func (s *Server) registerAccounts(mux *http.ServeMux) {
	mux.HandleFunc("POST /auth/password", s.signIn)
	mux.HandleFunc("POST /auth/setup", s.completeSetup)
	mux.HandleFunc("POST /auth/password/change", s.changePassword)
	mux.HandleFunc("POST /auth/logout", s.signOut)
}

// accountRequest resolves the browser session and admits anonymous requests
// only to static assets, the session summary and the sign-in endpoints.
func (s *Server) accountRequest(w http.ResponseWriter, r *http.Request) *http.Request {
	if strings.TrimSuffix(s.PublicURL, "/") != "https://"+r.Host {
		fail(w, kube.E(403, "Unexpected origin"))
		return nil
	}
	id, ok := s.account(r)
	if ok {
		ctx := context.WithValue(r.Context(), accountKey{}, id)
		if !id.Account.MustChangePassword {
			ctx = context.WithValue(ctx, principalKey{}, principal{id.Account.Username, id.Role})
		}
		r = r.WithContext(ctx)
	}
	path := r.URL.Path
	static := (r.Method == http.MethodGet || r.Method == http.MethodHead) && !strings.HasPrefix(path, "/api/") && !strings.HasPrefix(path, "/auth/")
	if static || strings.HasPrefix(path, "/auth/") || r.Method == http.MethodGet && path == "/api/v1/session" {
		return r
	}
	if !ok {
		fail(w, kube.E(401, "Sign in to continue."))
		return nil
	}
	if id.Account.MustChangePassword {
		fail(w, kube.E(403, "Change your temporary password to continue."))
		return nil
	}
	return r
}

func (s *Server) account(r *http.Request) (accounts.Identity, bool) {
	if id, ok := r.Context().Value(accountKey{}).(accounts.Identity); ok {
		return id, true
	}
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return accounts.Identity{}, false
	}
	return s.Accounts.Lookup(c.Value)
}

func setSessionCookie(w http.ResponseWriter, value string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: value, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode, MaxAge: max(1, int(time.Until(expires).Seconds()))})
}

func clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode, MaxAge: -1})
}

// Behind an ingress every caller shares the controller's address. The
// per-account limit still applies, and the source limit then guards the whole route.
func clientAddress(r *http.Request) string {
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return h
	}
	return r.RemoteAddr
}

func accountFail(w http.ResponseWriter, err error) {
	var wait *accounts.ThrottleError
	switch {
	case errors.As(err, &wait):
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Retry.Seconds()))))
		fail(w, kube.E(429, "Too many attempts. Try again later."))
	case errors.Is(err, accounts.ErrInvalid):
		fail(w, kube.E(401, "Username or password is incorrect."))
	case errors.Is(err, accounts.ErrDisabled):
		fail(w, kube.E(403, "This account is disabled. Ask a Cluster Desk administrator to re-enable it."))
	case errors.Is(err, accounts.ErrToken):
		fail(w, kube.E(403, "That setup code is not valid or has expired. For a new link, run clusterdesk setup-code in the Cluster Desk pod."))
	case errors.Is(err, accounts.ErrSetupExpired):
		fail(w, kube.E(403, "Setup timed out. Restart Cluster Desk to open it again."))
	case errors.Is(err, accounts.ErrSetupClosed):
		fail(w, kube.E(409, "Setup is already complete. Sign in instead."))
	case errors.Is(err, accounts.ErrUsername):
		fail(w, kube.E(422, "Use the account named in the reset, or lowercase letters, digits and hyphens that start and end with a letter or digit."))
	case errors.Is(err, accounts.ErrWeak):
		fail(w, kube.E(422, "Use at least 12 characters. Avoid common words and your username."))
	case errors.Is(err, accounts.ErrSession):
		fail(w, kube.E(401, "Sign in to continue."))
	case errors.Is(err, accounts.ErrCapacity):
		fail(w, kube.E(503, "Too many active sessions. Try again later."))
	default:
		var k *kube.Error
		if errors.As(err, &k) {
			fail(w, err)
			return
		}
		log.Printf("Sign-in storage error: %v", err)
		fail(w, kube.E(503, "Cluster Desk can't check sign-in right now."))
	}
}

func (s *Server) signIn(w http.ResponseWriter, r *http.Request) {
	var in client.SignInRequest
	if err := decodeLimit(w, r, &in, 4<<10); err != nil {
		fail(w, err)
		return
	}
	id, err := s.Accounts.SignIn(in.Username, in.Password, clientAddress(r))
	if err != nil {
		accountFail(w, err)
		return
	}
	setSessionCookie(w, id.Handle, id.Expires)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) completeSetup(w http.ResponseWriter, r *http.Request) {
	var in client.SetupRequest
	if err := decodeLimit(w, r, &in, 4<<10); err != nil {
		fail(w, err)
		return
	}
	res, err := s.Accounts.Setup(in.Token, in.Username, in.Password)
	if err != nil {
		accountFail(w, err)
		return
	}
	log.Printf("Cluster Desk setup completed for account %q with %d imported accounts", res.Account.Username, len(res.Temporary))
	out := client.SetupResult{Username: res.Account.Username, TemporaryPasswords: []client.TemporaryPassword{}}
	for _, t := range res.Temporary {
		out.TemporaryPasswords = append(out.TemporaryPasswords, client.TemporaryPassword{Username: t.Username, Role: t.Role, Password: t.Password})
	}
	setSessionCookie(w, res.Handle, res.Expires)
	output(w, http.StatusCreated, out)
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	var in client.PasswordChange
	if err := decodeLimit(w, r, &in, 4<<10); err != nil {
		fail(w, err)
		return
	}
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		accountFail(w, accounts.ErrSession)
		return
	}
	if err = s.Accounts.ChangePassword(c.Value, in.Current, in.Next); errors.Is(err, accounts.ErrInvalid) {
		fail(w, kube.E(403, "Current password is incorrect."))
		return
	} else if err != nil {
		accountFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) signOut(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		s.Accounts.SignOut(c.Value)
	}
	clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

// accountSession adds the built-in account fields to the session summary.
func (s *Server) accountSession(r *http.Request, v map[string]any) {
	st := s.Accounts.State()
	v["authMethod"], v["setupRequired"] = "password", st.Required
	if st.Reset != "" {
		v["resetUsername"] = st.Reset
	}
	if st.Access != "" {
		v["setupAccess"] = st.Access
	}
	id, ok := s.account(r)
	v["authenticated"] = ok && !id.Account.MustChangePassword
	switch {
	case !ok:
		delete(v, "username")
		delete(v, "role")
		delete(v, "allNamespaceAdmin")
		v["writeNamespaces"] = []string{}
	case id.Account.MustChangePassword:
		v["username"], v["role"], v["mustChangePassword"], v["writeNamespaces"] = id.Account.Username, id.Role, true, []string{}
		delete(v, "allNamespaceAdmin")
	}
}
