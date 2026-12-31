package app

import (
	"context"
	"io"
	"net/http"
	"net/url"

	"clusterdesk.local/clusterdesk/internal/inventory"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
)

func (s *Server) registerInventory(register, vmRoute, diskRoute registerAction, reviews *reviews) {
	register("GET /api/v1/capabilities", false, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		output(w, 200, map[string]any{"modules": s.Modules.Names(), "features": s.Modules.Features(), "writable": s.writable(r), "uploadConfigured": s.Proxy != nil})
		return nil
	})
	vmRoute("GET /api/v1/namespaces/{ns}/vms", false, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		result, err := inventory.VMPage(r.Context(), c, s.Cluster.Base, r.PathValue("ns"), r.URL.Query())
		if err == nil {
			s.Gateways.apply(result.Items)
			output(w, 200, result)
		}
		return err
	})
	diskRoute("GET /api/v1/namespaces/{ns}/disks", false, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		result, err := inventory.DiskPage(r.Context(), c, s.Cluster.Base, r.PathValue("ns"), r.URL.Query())
		if err == nil {
			output(w, 200, result)
		}
		return err
	})
	scrapes := make(chan struct{}, 2)
	register("GET /api/v1/metrics", false, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		select {
		case scrapes <- struct{}{}:
			defer func() { <-scrapes }()
		default:
			return kube.E(429, "Another inventory scrape is running")
		}
		data, err := inventory.ReadMetrics(r.Context(), c, s.Cluster.Base, r.URL.Query().Get("namespace"), s.Modules.Enabled)
		if err != nil {
			return err
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, err = io.WriteString(w, inventory.Metrics(data))
		return err
	})
	s.registerSectionReads(register, reviews)
}

func (s *Server) registerSectionReads(register registerAction, reviews *reviews) {
	reads := newInventoryReads()
	register("GET /api/v1/inventory", false, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		key := r.Context().Value(inventoryScopeKey{}).(readScope)
		snapshot, err := reads.load(r.Context(), key, func(ctx context.Context) (inventory.Snapshot, error) {
			data, err := inventory.ReadSection(ctx, c, s.Cluster.Base, key.namespace, s.Modules.Enabled, key.section)
			if err == nil {
				s.Gateways.apply(data.VMs)
			}
			return data, err
		})
		if err == nil {
			output(w, 200, snapshot)
		}
		return err
	})
	s.registerModuleReads(register, reviews)
}

func (s *Server) registerModuleReads(register registerAction, reviews *reviews) {
	var moduleReads activeReads[modules.Result]
	workloadSlots := make(chan struct{}, 2)
	register("GET /api/v1/modules/{module}/capabilities", false, s.moduleCapabilities(reviews))
	register("GET /api/v1/modules/{module}", false, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		module := r.PathValue("module")
		query, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil {
			return kube.E(400, "Invalid module query")
		}
		kind := query.Get("kind")
		if kind != "" && module != "workloads" {
			return kube.E(400, "Kind filter requires workloads")
		}
		key := r.Context().Value(inventoryScopeKey{}).(readScope)
		key.section = r.URL.RequestURI()
		restricted := module == "workloads" && key.namespace == "" && s.Mode == "managed" && !s.allNamespaceAdmin(r)
		page, cursor := query.Get("page"), query.Get("cursor")
		if query.Has("name") {
			if err := s.checkCertificateQuery(r, module, query, key.namespace); err != nil {
				return err
			}
		}
		if !restricted && (page != "" && page != "viewer" || cursor != "" && page == "") {
			return kube.E(400, "Invalid viewer page request")
		}
		result, err := moduleReads.load(r.Context(), key, func(ctx context.Context) (modules.Result, error) {
			if query.Has("name") {
				return s.Modules.ReadCertificate(ctx, c, s.Cluster.Base, key.namespace, query.Get("name"))
			}
			if restricted {
				return s.readManagedWorkloads(ctx, c, kind, workloadSlots)
			}
			if page == "viewer" {
				return s.Modules.ReadPage(ctx, c, s.Cluster.Base, key.namespace, module, cursor)
			}
			return s.Modules.ReadKind(ctx, c, s.Cluster.Base, key.namespace, module, kind)
		})
		if err == nil {
			output(w, 200, result)
		}
		return err
	})
}

func (s *Server) checkCertificateQuery(r *http.Request, module string, query url.Values, namespace string) error {
	if module != "certificates" || len(query["name"]) != 1 || len(query["namespace"]) != 1 ||
		query.Has("kind") || query.Has("page") || query.Has("cursor") || !kube.Label(namespace) || !kube.Name(query.Get("name")) {
		return kube.E(400, "Select one certificate by namespace and name")
	}
	if s.Mode == "managed" && (s.Managed == nil || !s.managesNamespace(r, namespace)) {
		return kube.E(403, "This namespace is outside the managed scope")
	}
	return nil
}
