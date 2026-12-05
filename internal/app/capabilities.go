package app

import (
	"context"
	"errors"
	"net/http"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
	auth "k8s.io/api/authorization/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// Discovery and authorization are separate. A denial on discovery does not
// prove that listing is forbidden. Never fetch objects to test permission.
func (s *Server) moduleCapabilities(cache *reviews) func(http.ResponseWriter, *http.Request, *http.Client) error {
	return func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		w.Header().Set("Cache-Control", "private, no-store")
		module, ns := r.PathValue("module"), r.URL.Query().Get("namespace")
		if ns != "" && !kube.Label(ns) {
			return kube.E(400, "Invalid namespace")
		}
		resources := s.Modules.InventoryResources(module)
		if len(resources) == 0 {
			return kube.E(404, "Unknown or disabled module")
		}
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		report, err := s.checkModuleAccess(ctx, r, c, cache, resources, ns, r.URL.Query().Get("refresh") == "1")
		if err != nil {
			return err
		}
		report.Module = module
		output(w, 200, report)
		return nil
	}
}

func (s *Server) checkModuleAccess(ctx context.Context, r *http.Request, c *http.Client, cache *reviews, resources []modules.InventoryResource, ns string, refresh bool) (client.ModuleCapabilities, error) {
	select {
	case cache.discovery <- struct{}{}:
		defer func() { <-cache.discovery }()
	case <-ctx.Done():
		return client.ModuleCapabilities{}, kube.E(503, "Discovery is busy. Try again.")
	}
	clients := kube.NewClients(s.Cluster.Base, c)
	report := client.ModuleCapabilities{Namespace: ns}
	for _, res := range resources {
		gvr := schema.GroupVersionResource{Group: res.Group, Version: res.Version, Resource: res.Resource}
		row := client.ResourceCapability{Group: res.Group, Version: res.Version, Resource: res.Resource, Kind: res.Kind, Verb: "list"}
		if err := clients.CheckList(ctx, gvr, res.Kind); err != nil {
			var status *kube.Error
			row.State, row.Reason = "unknown", "Could not verify this API."
			if errors.As(err, &status) {
				switch status.Code {
				case 401:
					return client.ModuleCapabilities{}, kube.E(401, "Kubernetes rejected the credential")
				case 403:
					row.Reason = "Kubernetes denied API discovery."
				case 404:
					row.State, row.Reason = "missing", "This API version or resource is not served."
				case 422:
					row.State, row.Reason = "incompatible", "Expected a namespaced, listable resource of this kind."
				}
			}
		} else {
			a := auth.ResourceAttributes{Namespace: ns, Verb: "list", Group: res.Group, Version: res.Version, Resource: res.Resource}
			allowed, err := cache.check(ctx, s.reviewKey(r, a), refresh, clients)
			switch {
			case err != nil:
				row.State, row.Reason = "unknown", "Kubernetes could not verify list access."
			case !allowed:
				row.State, row.Reason = "denied", "Kubernetes denies listing this resource in the selected scope."
			default:
				row.State = "allowed"
			}
		}
		report.Resources = append(report.Resources, row)
	}
	return report, nil
}
