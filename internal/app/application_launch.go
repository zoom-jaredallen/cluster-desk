package app

import (
	"context"
	"errors"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	networking "k8s.io/api/networking/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	strict "sigs.k8s.io/json"
)

// ApplicationRoute binds an operator-provided HTTPS ingress to an exact
// signed package. Neither chart values nor a catalog URL can opt into this.
type ApplicationRoute struct {
	Namespace     string `json:"namespace"`
	Release       string `json:"release"`
	PackageDigest string `json:"packageDigest"`
	Ingress       string `json:"ingress"`
	UID           string `json:"uid"`
	Generation    int64  `json:"generation"`
	Host          string `json:"host"`
}

func ParseApplicationRoutes(raw string) ([]ApplicationRoute, error) {
	if raw == "" {
		return nil, nil
	}
	var routes []ApplicationRoute
	invalid := errors.New("invalid CLUSTERDESK_APPLICATION_ROUTES: expected unique namespace/release bindings to pinned HTTPS ingresses")
	if issues, err := strict.UnmarshalStrict([]byte(raw), &routes); err != nil || len(issues) != 0 || routes == nil || len(routes) > 100 {
		return nil, invalid
	}
	seen := map[string]bool{}
	counts := map[string]int{}
	for _, v := range routes {
		key := v.Namespace + "/" + v.Release
		counts[v.Namespace]++
		last := v.Host[strings.LastIndexByte(v.Host, '.')+1:]
		if seen[key] || seen[v.Host] || counts[v.Namespace] > 4 || !kube.Label(v.Namespace) || reservedNamespace(v.Namespace) || !kube.Label(v.Release) || !kube.Label(v.Ingress) || v.UID == "" || v.Generation < 1 || !qualificationDigest.MatchString(v.PackageDigest) ||
			!validDNSHost(v.Host) || !strings.Contains(v.Host, ".") || !strings.ContainsAny(last, "abcdefghijklmnopqrstuvwxyz") || dnsWithin(v.Host, "localhost") || dnsWithin(v.Host, "svc") || dnsWithin(v.Host, "cluster.local") {
			return nil, invalid
		}
		seen[key], seen[v.Host] = true, true
	}
	return routes, nil
}

func (v ApplicationRoute) address(rec applicationRecord, in *networking.Ingress) string {
	op := rec.Operation
	if op.State != "endpointsReady" || op.UID == "" || op.Name != v.Release || op.Namespace != v.Namespace || rec.Scope.Namespace != v.Namespace || op.Package.Digest != v.PackageDigest || rec.observedService == "" || rec.UIDs["Service/"+rec.observedService] == "" || rec.HTTPPort < 1 {
		return ""
	}
	if in == nil || in.DeletionTimestamp != nil || in.Namespace != v.Namespace || in.Name != v.Ingress || string(in.UID) != v.UID || in.Generation != v.Generation || in.Spec.DefaultBackend != nil || len(in.Spec.Rules) != 1 || len(in.Spec.TLS) != 1 {
		return ""
	}
	tls, rule := in.Spec.TLS[0], in.Spec.Rules[0]
	if tls.SecretName == "" || len(tls.Hosts) != 1 || tls.Hosts[0] != v.Host || rule.Host != v.Host || rule.HTTP == nil || len(rule.HTTP.Paths) != 1 {
		return ""
	}
	path := rule.HTTP.Paths[0]
	svc := path.Backend.Service
	if path.Path != "/" || path.PathType == nil || *path.PathType != networking.PathTypePrefix || path.Backend.Resource != nil || svc == nil || svc.Name != rec.observedService || svc.Port.Name != "" || int(svc.Port.Number) != rec.HTTPPort {
		return ""
	}
	for _, lb := range in.Status.LoadBalancer.Ingress {
		if lb.IP != "" || lb.Hostname != "" {
			return "https://" + v.Host + "/"
		}
	}
	return ""
}

// Only resolve signed releases on a scoped launcher read. Do not rely on
// the last journal state or issue HTTP requests to a workload-provided URL.
func (s *Server) appendApplicationRoutes(r *http.Request, k *kube.Clients, ns string, out *client.LauncherInventory) {
	include := r.URL.Query().Get("includeInstallations") == "true" && s.Modules.Enabled("workloads") && (s.Mode == "local" || s.Mode == "managed")
	if !include && (out.Partial || len(s.ApplicationRoutes) == 0) {
		return
	}
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	routes := map[string]ApplicationRoute{}
	for _, v := range s.ApplicationRoutes {
		if (ns == "" || v.Namespace == ns) && !strings.EqualFold(strings.TrimSuffix(host, "."), v.Host) && !strings.EqualFold(strings.TrimSuffix(s.PublicURL, "/"), "https://"+v.Host) {
			routes[v.Namespace+"/"+v.Release] = v
		}
	}
	if !include && len(routes) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	engine := installationEngine{server: s}
	// Count conflicting current owners before filtering out pending or stale
	// records. A recreated namespace has a different scope.
	type release struct {
		scope applicationScope
		name  string
	}
	owners := make(map[release]int)
	wanted := func(rec applicationRecord) bool {
		op := rec.Operation
		route, ok := routes[op.Namespace+"/"+op.Name]
		if !ok {
			return false
		}
		owners[release{rec.Scope, op.Name}]++
		return op.State == "endpointsReady" && op.UID != "" && op.Package.Digest == route.PackageDigest && rec.HTTPPort > 0 && rec.HTTPPort <= 65535
	}
	// Combined clients need every authorized installation, including releases
	// with no browser address. Verify their namespaces once, then join routes.
	var rows []applicationRecord
	var partial bool
	var err error
	switch {
	case include && ns == "cluster-desk-lab":
		// Legacy launches are allowed here, signed installations are not.
		// Never look up the journal or weaken the signed namespace check.
		out.Installations = engine.presentInstallations(nil, false)
		return
	case include && ns != "":
		rows, err = engine.scopedInstallations(r.WithContext(ctx), k, ns)
	case include:
		rows, partial, err = engine.accessibleApplications(r.WithContext(ctx), k, nil)
	default:
		rows, partial, err = engine.accessibleApplications(r.WithContext(ctx), k, wanted)
	}
	if err != nil {
		out.Partial = true
		return
	}
	out.Partial = out.Partial || partial
	if include {
		out.Installations = engine.presentInstallations(rows, partial)
		rows = slices.DeleteFunc(rows, func(rec applicationRecord) bool { return !wanted(rec) })
	}
	if out.Partial || len(rows) == 0 {
		return
	}
	network, err := k.NetworkingV1()
	if err != nil {
		return
	}
	checks := checkLaunchRoutes(ctx, len(rows), func(i int) client.LauncherApp {
		rec := rows[i]
		ns := rec.Scope.Namespace
		v := routes[ns+"/"+rec.Operation.Name]
		if owners[release{rec.Scope, rec.Operation.Name}] != 1 {
			return client.LauncherApp{}
		}
		live, err := observeApplication(ctx, k, rec)
		if err != nil || live.observedService == "" {
			return client.LauncherApp{}
		}
		ingress, err := network.Ingresses(ns).Get(ctx, v.Ingress, meta.GetOptions{})
		if err != nil {
			return client.LauncherApp{}
		}
		if url := v.address(live, ingress); url != "" {
			return client.LauncherApp{Namespace: ns, Name: v.Release, UID: live.Operation.UID, Chart: live.Operation.Package.Id, Status: "Ready", Address: url}
		}

		return client.LauncherApp{}
	})
	for _, app := range checks {
		if app.Address == "" {
			continue
		}
		if len(out.Items) >= maxLauncherItems {
			out.Partial = true
			break
		}
		out.Items = append(out.Items, app)
	}
	if ctx.Err() != nil {
		out.Partial = true
	}
}

// Preserve namespace/release order, even when later checks finish first.
// A slow controller shares one deadline with its peers. Never start one
// goroutine per registered application.
func checkLaunchRoutes(ctx context.Context, count int, check func(int) client.LauncherApp) []client.LauncherApp {
	results := make([]client.LauncherApp, count)
	var next atomic.Int64
	var workers sync.WaitGroup
	for range min(2, count) {
		workers.Go(func() {
			for ctx.Err() == nil {
				i := int(next.Add(1) - 1)
				if i >= count {
					return
				}
				results[i] = check(i)
			}
		})
	}
	workers.Wait()
	return results
}
