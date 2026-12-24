package app

import (
	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"context"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"net/http"
	"slices"
)

func (s *Server) dnsReader(r *http.Request) bool {
	if s.dnsAdmin(r) {
		return true
	}
	if s.Mode != "managed" || s.Managed == nil || len(s.Managed.namespaces) == 0 {
		return false
	}
	role := s.principal(r).role
	return role == "operator" || role == "administrator"
}

// Restrict the upstream list itself. A filtered cluster-wide snapshot can leak
// unrelated sources through collision diagnostics, owner details or cursors.
func (s *Server) dnsScopedPage(r *http.Request, c *kube.Clients, b DNSBinding, query dnsRecordQuery) (client.DNSRecords, error) {
	ns := query.namespace
	var empty client.DNSRecords
	if !s.dnsReader(r) || b.Kind != "external" || !slices.Contains(b.Namespaces, ns) || !s.managesNamespace(r, ns) {
		return empty, kube.E(403, "Select an enrolled namespace you manage to view its DNS sources.")
	}
	x := readExternalController(r.Context(), c, b.Controller)
	if x.selector == nil || (x.namespace != "" && x.namespace != ns) {
		return empty, kube.E(403, "Source inventory is unavailable for this namespace.")
	}
	x.namespace = ns
	v := externalInventory{controller: x, zone: b.Zone}
	v.scan(r.Context(), c)
	if r.Context().Err() != nil {
		return empty, r.Context().Err()
	}
	out := dnsSnapshot{}
	if len(v.problems) > 0 || x.problem != "" {
		out.Warnings = []string{"Some sources could not be checked. Ask a cluster administrator to verify controller settings and read permissions."}
	}
	for _, source := range v.rows {
		row := source.record
		if row.Namespace != ns || row.Type == "Other" {
			continue
		}
		row.Destination = b.ID
		out.Records = append(out.Records, row)
	}
	return query.page(out, false)
}

func (s *Server) dnsScopedDestinations(r *http.Request, all []DNSBinding) client.DNSDestinations {
	out := client.DNSDestinations{Items: []client.DNSDestination{}}
	for _, b := range all {
		if b.Kind != "external" {
			continue
		}
		var namespaces []string
		for _, ns := range b.Namespaces {
			if s.managesNamespace(r, ns) {
				namespaces = append(namespaces, ns)
			}
		}
		if len(namespaces) == 0 {
			continue
		}
		out.Items = append(out.Items, client.DNSDestination{Id: b.ID, Kind: b.Kind, Zone: b.Zone, Audience: b.Audience, Mode: "observe", Status: "scoped", Types: append([]string{}, b.Types...), Namespaces: namespaces, Message: "Read-only sources. Select an enrolled namespace using the namespace filter."})
	}
	return out
}

// Installation hints are opt-in, bounded and never establish authority.
func dnsDiscover(ctx context.Context, c *kube.Clients) []string {
	api, err := c.AppsV1()
	if err != nil {
		return []string{"Deployment discovery is unavailable."}
	}
	hints := []string{}
	if _, err := api.Deployments("kube-system").Get(ctx, "coredns", meta.GetOptions{}); err == nil {
		hints = append(hints, "Found CoreDNS at kube-system/coredns. Check custom imports before enrolling a dedicated pod zone.")
	} else {
		hints = append(hints, "Could not confirm kube-system/coredns. Check installation and read access.")
	}
	list, err := api.Deployments("").List(ctx, meta.ListOptions{Limit: 100, LabelSelector: "app.kubernetes.io/name=external-dns"})
	if err != nil {
		return append(hints, "Cannot list labelled ExternalDNS deployments. You can still enroll a known controller.")
	}
	for _, item := range list.Items {
		hints = append(hints, "ExternalDNS candidate · "+item.Namespace+"/"+item.Name)
	}
	if len(list.Items) == 0 {
		hints = append(hints, "No deployments matched the standard ExternalDNS label. Check custom labels.")
	}
	if list.Continue != "" {
		hints = append(hints, "Only the first 100 deployments are shown.")
	}
	return hints
}
