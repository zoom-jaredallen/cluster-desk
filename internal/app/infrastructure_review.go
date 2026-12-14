package app

import (
	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"context"
	"fmt"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"net/http"
	"time"
)

type controllerReport struct {
	client.InfrastructureReview
	ctx     context.Context
	clients *kube.Clients
}

func (p *controllerReport) add(name, state, detail string) {
	p.Checks = append(p.Checks, client.InfrastructureCheck{Name: name, State: state, Detail: detail})
}
func (p *controllerReport) unavailable(name string, e error) {
	state := "Unknown"
	switch longhornHTTPCode(e) {
	case 403, 401:
		state = "Access denied"
	case 404:
		state = "Not found"
	}
	p.add(name, state, "Check access and API availability before making changes.")
}

// Only presence matters. Avoid returning resource names, spec or status to the browser.
func (p *controllerReport) presence(label, ns string, gvr schema.GroupVersionResource) {
	api, e := p.clients.Metadata()
	if e != nil {
		p.unavailable(label, e)
		return
	}
	v, e := api.Resource(gvr).Namespace(ns).List(p.ctx, meta.ListOptions{Limit: 1})
	if e != nil {
		p.unavailable(label, e)
		return
	}
	if len(v.Items) > 0 {
		p.add(label, "In use", "Existing objects prevent a clean removal.")
		return
	}
	if v.Continue != "" {
		p.add(label, "Unknown", "Incomplete resource inventory.")
		return
	}
	p.add(label, "Empty", "No objects returned.")
}
func (p *controllerReport) daemon(ns, name string) {
	api, e := p.clients.AppsV1()
	if e != nil {
		p.unavailable(name, e)
		return
	}
	d, e := api.DaemonSets(ns).Get(p.ctx, name, meta.GetOptions{})
	if e != nil {
		p.unavailable(name, e)
		return
	}
	state := "Check rollout"
	if d.DeletionTimestamp == nil && d.Status.ObservedGeneration == d.Generation && d.Status.DesiredNumberScheduled > 0 && d.Status.NumberReady == d.Status.DesiredNumberScheduled && d.Status.UpdatedNumberScheduled == d.Status.DesiredNumberScheduled {
		state = "Available"
	}
	p.add(name, state, fmt.Sprintf("%d of %d desired nodes ready", d.Status.NumberReady, d.Status.DesiredNumberScheduled))
}
func (s *Server) infrastructureReview(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	if s.Mode == "managed" && !s.allNamespaceAdmin(r) || s.Mode == "proxy-viewer" {
		return kube.E(403, "Cluster administrator access required.")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	p := controllerReport{ctx: ctx, clients: kube.NewClients(s.Cluster.Base, h)}
	p.Id = r.PathValue("package")
	switch p.Id {
	case "longhorn":
		ns := longhornNamespace()
		for _, name := range []string{"longhorn-manager", "longhorn-csi-plugin"} {
			p.daemon(ns, name)
		}
		for _, res := range []string{"volumes", "replicas", "backups", "backingimages", "volumeattachments", "recurringjobs"} {
			p.presence(res, ns, longhornGV.WithResource(res))
		}
	default:
		return kube.E(404, "Unknown infrastructure plan.")
	}
	w.Header().Set("Cache-Control", "no-store")
	output(w, 200, p.InfrastructureReview)
	return nil
}
