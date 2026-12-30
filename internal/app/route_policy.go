package app

import (
	"net/http"
	"strings"
)

type apiAction = func(http.ResponseWriter, *http.Request, *http.Client) error
type registerAction = func(string, bool, apiAction)

type directRoutes interface {
	HandleFunc(string, func(http.ResponseWriter, *http.Request))
	Handle(string, http.Handler)
}
type routeRegistry interface {
	directRoutes
	bind(routePolicy, apiAction)
}

// The verb alone cannot determine access. Console upgrades are audited GETs,
// and several POSTs only calculate a preview.
type routeAccess uint8

const (
	readAccess routeAccess = iota + 1
	existingWrite
	proposalWrite
	serviceWrite
)

type routeLifetime uint8

const (
	requestDeadline routeLifetime = iota + 1
	handlerDeadline
)

type routeCache uint8

const (
	noSharedRead routeCache = iota + 1
	namespaceRead
	inventoryRead
)

type routePolicy struct {
	pattern                string // The registered method and path also identify the Activity action.
	required               []string
	access                 routeAccess
	lifetime               routeLifetime
	cache                  routeCache
	console, peer, upgrade bool
}

func (p routePolicy) valid() bool {
	method, path, ok := strings.Cut(p.pattern, " ")
	if !ok || !strings.HasPrefix(path, "/api/v1/") {
		return false
	}
	switch method {
	case "GET", "POST", "PUT", "PATCH", "DELETE":
	default:
		return false
	}
	switch p.access {
	case readAccess, existingWrite, proposalWrite, serviceWrite:
	default:
		return false
	}
	if p.lifetime != requestDeadline && p.lifetime != handlerDeadline {
		return false
	}
	switch p.cache {
	case noSharedRead:
		return true
	case namespaceRead, inventoryRead:
		return p.access == readAccess
	default:
		return false
	}
}

func (p routePolicy) permitsWrite(s *Server, r *http.Request) bool {
	switch p.access {
	case existingWrite:
		return s.permitWrite(r, p.pattern)
	case proposalWrite:
		return s.gitAdmin(r)
	case serviceWrite:
		return s.writable(r) && (s.Mode != "managed" || s.principal(r).role == "administrator" && s.managesNamespace(r, r.PathValue("ns")))
	default:
		return false
	}
}

// Existing registrars still pass a write bit. Resolve their exceptions once,
// before dispatch. New domains bind a complete policy directly.
func existingRoutes(mux routeRegistry, console bool, required ...string) registerAction {
	return func(pattern string, write bool, action apiAction) {
		p := routePolicy{pattern: pattern, required: required, access: readAccess, lifetime: requestDeadline, cache: noSharedRead, console: console}
		if write {
			p.access = existingWrite
		}
		_, path, _ := strings.Cut(pattern, " ")
		p.peer = strings.HasPrefix(path, "/api/v1/federation/")
		p.upgrade = write && strings.HasPrefix(path, "/api/v1/desk/updates")
		switch pattern {
		case "GET /api/v1/launcher", "GET /api/v1/management/app-installs", "GET " + installationBase:
			p.cache = namespaceRead
		case "GET /api/v1/inventory", "GET /api/v1/modules/{module}":
			p.cache = inventoryRead
		case lhChangeRoute, "GET /api/v1/namespaces/{ns}/pods/{name}/logs", "GET /api/v1/pki/logs",
			"POST /api/v1/namespaces/{ns}/uploads/{name}/content", "GET /api/v1/namespaces/{ns}/vms/{name}/consoles/{consoleMode}/stream",
			"GET /api/v1/namespaces/{ns}/pods/{name}/terminal/stream":
			p.lifetime = handlerDeadline
		}
		mux.bind(p, action)
	}
}
