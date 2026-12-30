package app

import (
	"net/http"
	"strings"
)

const (
	proposalPath     = "/api/v1/namespaces/{ns}/workload-proposals/"
	servicePath      = "/api/v1/namespaces/{ns}/load-balancers"
	serviceTargets   = "/api/v1/namespaces/{ns}/load-balancer-targets"
	serviceInventory = "/api/v1/load-balancers"
)

// Both HTTP registration and in-process permission checks use these definitions.
type domainRoute struct {
	pattern string
	access  routeAccess
	run     func(*Server, http.ResponseWriter, *http.Request, *http.Client) error
}

func proposalRoutes() []domainRoute {
	const root = proposalPath
	return []domainRoute{
		{"POST " + root + "review", proposalWrite, (*Server).reviewWorkloadProposal},
		{"POST " + root + "apply", proposalWrite, (*Server).applyWorkloadProposal},
		{"GET " + root + "{requestId}", readAccess, (*Server).getWorkloadProposal},
	}
}

func loadBalancerRoutes() []domainRoute {
	const root = servicePath
	return []domainRoute{
		{"GET " + serviceTargets, readAccess, (*Server).lbTargets},
		{"POST " + root, serviceWrite, (*Server).lbChange},
		{"PATCH " + root + "/{name}", serviceWrite, (*Server).lbChange},
		{"DELETE " + root + "/{name}", serviceWrite, (*Server).lbChange},
		{"GET " + serviceInventory, readAccess, (*Server).loadBalancers},
		{"GET " + root + "/{name}", readAccess, (*Server).loadBalancers},
	}
}

func (s *Server) registerProposals(mux routeRegistry) {
	s.bindDomain(mux, proposalRoutes(), false, "workloads", "gitops")
}

func (s *Server) registerLoadBalancers(mux routeRegistry, feature string) {
	s.bindDomain(mux, loadBalancerRoutes(), true, feature)
}

func (s *Server) bindDomain(mux routeRegistry, routes []domainRoute, console bool, features ...string) {
	for _, route := range routes {
		p := routePolicy{pattern: route.pattern, access: route.access, required: features, console: console, lifetime: requestDeadline, cache: noSharedRead}
		mux.bind(p, func(w http.ResponseWriter, r *http.Request, c *http.Client) error { return route.run(s, w, r, c) })
	}
}

// Direct permission checks must resolve the same method and pattern as
// ServeMux. Never fall through to legacy grants for an unknown domain verb.
func domainAccess(pattern string) (routeAccess, bool) {
	_, path, _ := strings.Cut(pattern, " ")
	var routes []domainRoute
	switch {
	case strings.HasPrefix(path, proposalPath):
		routes = proposalRoutes()
	case path == servicePath || strings.HasPrefix(path, servicePath+"/") || path == serviceInventory || path == serviceTargets:
		routes = loadBalancerRoutes()
	default:
		return 0, false
	}
	for _, r := range routes {
		if r.pattern == pattern && r.access != existingWrite {
			return r.access, true
		}
	}
	return 0, true
}

func (s *Server) auditRoute(w *activityWriter, r *http.Request, p routePolicy) {
	pattern := p.pattern
	if p.access == serviceWrite && w.action != "" {
		if w.action == "review Service" {
			pattern += "/review"
		} else {
			pattern += "/apply"
		}
	}
	s.audit(w, r, pattern)
}
