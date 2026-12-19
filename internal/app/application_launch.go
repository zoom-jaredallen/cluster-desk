package app

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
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
	if out.Partial || len(s.ApplicationRoutes) == 0 {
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
	if len(routes) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	engine := installationEngine{server: s}
	rows, partial, err := engine.accessibleApplications(r.WithContext(ctx), k, func(rec applicationRecord) bool {
		op := rec.Operation
		_, ok := routes[op.Namespace+"/"+op.Name]
		return ok
	})
	if err != nil {
		return
	}
	out.Partial = partial
	network, err := k.NetworkingV1()
	if err != nil {
		return
	}
	for i, rec := range rows {
		if len(out.Items) >= 100 || ctx.Err() != nil {
			out.Partial = true
			return
		}
		ns := rec.Scope.Namespace
		v := routes[ns+"/"+rec.Operation.Name]
		// Never choose between conflicting current records for a release.
		matches := func(other applicationRecord) bool {
			return other.Scope == rec.Scope && other.Operation.Name == rec.Operation.Name
		}
		if i > 0 && matches(rows[i-1]) || i+1 < len(rows) && matches(rows[i+1]) {
			continue
		}
		if rec.Operation.Package.Digest != v.PackageDigest || rec.Operation.UID == "" || rec.Operation.State != "endpointsReady" {
			continue
		}
		live, err := observeApplication(ctx, k, rec)
		if err != nil || live.observedService == "" {
			continue
		}
		ingress, err := network.Ingresses(ns).Get(ctx, v.Ingress, meta.GetOptions{})
		if err != nil {
			continue
		}
		if url := v.address(live, ingress); url != "" {
			out.Items = append(out.Items, client.LauncherApp{Namespace: ns, Name: v.Release, UID: live.Operation.UID, Chart: live.Operation.Package.Id, Status: "Ready", Address: url})
		}
	}
}
