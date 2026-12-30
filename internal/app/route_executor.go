package app

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
)

// One executor per Handler keeps generation, permission decisions and shared
// reads isolated between servers. Registration finishes before serving.
type apiExecutor struct {
	*http.ServeMux
	server          *Server
	reviews         *reviews
	allowedMethods  map[string][]string
	generation      atomic.Uint64
	namespaceChecks activeReads[applicationScope]
}

func (e *apiExecutor) bind(p routePolicy, a apiAction) {
	if !p.valid() || a == nil {
		panic("invalid API route policy: " + p.pattern)
	}
	s := e.server
	pattern := p.pattern
	write := p.access != readAccess
	method, path, _ := strings.Cut(pattern, " ")
	e.allowedMethods[path] = append(e.allowedMethods[path], method)
	e.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		// ServeMux also matches HEAD to GET. A shared handler may select
		// its write branch for any non-GET request, so require the exact
		// method whose access policy was registered.
		if r.Method != method {
			w.Header().Set("Allow", strings.Join(e.allowedMethods[path], ", "))
			fail(w, kube.E(http.StatusMethodNotAllowed, "Unsupported API method"))
			return
		}
		if p.peer && s.fleetAudience(r) == "" {
			fail(w, kube.E(403, "Peer authentication required."))
			return
		}
		token := s.Sessions.Token(r)
		if !s.authenticated(token) {
			fail(w, kube.E(401, "Authenticate with a Kubernetes bearer token or sign in"))
			return
		}
		for _, feature := range p.required {
			if !s.Modules.Enabled(feature) {
				fail(w, kube.E(404, "Feature disabled"))
				return
			}
		}
		if write {
			if s.Desk != nil && s.Desk.updates != nil && !p.upgrade {
				guard := &s.Desk.updates.writes
				if !guard.TryRLock() {
					fail(w, kube.E(409, "Cluster Desk is restarting. Try again after the upgrade."))
					return
				}
				defer guard.RUnlock()
			}
			defer e.generation.Add(1)
			recorder := &activityWriter{ResponseWriter: w}
			defer s.auditRoute(recorder, r, p)
			w = recorder
		}
		if write && !p.permitsWrite(s, r) {
			fail(w, kube.E(403, "This operation is not permitted for the current role or namespace"))
			return
		}
		if !validResourcePath(r, pattern) {
			fail(w, kube.E(400, "Invalid resource path"))
			return
		}
		e.execute(p, a, w, r, token)
	})
}

func (e *apiExecutor) execute(p routePolicy, a apiAction, w http.ResponseWriter, r *http.Request, token string) {
	s := e.server
	ctx := r.Context()
	switch p.cache {
	case namespaceRead:
		key := s.readKey(r, token, "")
		key.generation = e.generation.Load()
		ctx = context.WithValue(ctx, namespaceCheckKey{}, namespaceCheck{&e.namespaceChecks, key})
	case inventoryRead:
		// Bind the key to the exact credential used for the client, even
		// if the session expires while this request is in progress.
		key := s.readKey(r, token, r.URL.Query().Get("section"))
		key.generation = e.generation.Load()
		ctx = context.WithValue(ctx, inventoryScopeKey{}, key)
	}

	if p.lifetime == requestDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
	}

	if p.console && s.Mode == "proxy-viewer" {
		e.reviews.clear()
		fail(w, kube.E(403, "This workspace is unavailable in the proxy viewer."))
		return
	}
	if err := a(w, r.WithContext(ctx), s.Cluster.Client(token)); err != nil {
		var denied *kube.Error
		if errors.As(err, &denied) && denied.Code == http.StatusForbidden {
			e.reviews.clear()
		}
		if errors.Is(err, context.Canceled) {
			return
		}
		fail(w, err)
	}
}

func validResourcePath(r *http.Request, pattern string) bool {
	ns, name := r.PathValue("ns"), r.PathValue("name")
	return (ns == "" || kube.Label(ns)) && (name == "" || validRouteName(pattern, name))
}
