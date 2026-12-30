package app

import "net/http"

// Both HTTP registration and in-process permission checks use these definitions.
type domainRoute struct {
	pattern string
	access  routeAccess
	run     func(*Server, http.ResponseWriter, *http.Request, *http.Client) error
}

func proposalRoutes() []domainRoute {
	const root = "/api/v1/namespaces/{ns}/workload-proposals/"
	return []domainRoute{
		{"POST " + root + "review", proposalWrite, (*Server).reviewWorkloadProposal},
		{"POST " + root + "apply", proposalWrite, (*Server).applyWorkloadProposal},
		{"GET " + root + "{requestId}", readAccess, (*Server).getWorkloadProposal},
	}
}

func loadBalancerRoutes() []domainRoute {
	const root = "/api/v1/namespaces/{ns}/load-balancers"
	return []domainRoute{
		{"GET /api/v1/namespaces/{ns}/load-balancer-targets", readAccess, (*Server).lbTargets},
		{"POST " + root, serviceWrite, (*Server).lbChange},
		{"PATCH " + root + "/{name}", serviceWrite, (*Server).lbChange},
		{"DELETE " + root + "/{name}", serviceWrite, (*Server).lbChange},
		{"GET /api/v1/load-balancers", readAccess, (*Server).loadBalancers},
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

func domainAccess(pattern string) (routeAccess, bool) {
	for _, routes := range [][]domainRoute{proposalRoutes(), loadBalancerRoutes()} {
		for _, route := range routes {
			if pattern == route.pattern {
				return route.access, true
			}
		}
	}
	return 0, false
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
