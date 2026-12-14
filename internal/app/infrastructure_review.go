package app

import (
	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"context"
	"fmt"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"net/http"
	"strings"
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
	case "kubevirt", "cdi":
		p.virtualization()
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

func (p *controllerReport) virtualization() {
	if p.Id == "kubevirt" {
		p.architectures()
		p.daemon("kubevirt", "virt-handler")
		for _, v := range []string{"kubevirts", "virtualmachines", "virtualmachineinstances"} {
			p.presence(v, "", schema.GroupVersionResource{Group: "kubevirt.io", Version: "v1", Resource: v})
		}
	}
	for _, v := range []string{"cdis", "datavolumes", "dataimportcrons"} {
		p.presence(v, "", schema.GroupVersionResource{Group: "cdi.kubevirt.io", Version: "v1beta1", Resource: v})
	}
	apps, e := p.clients.AppsV1()
	if e != nil {
		p.unavailable("CDI upload proxy", e)
		return
	}
	d, e := apps.Deployments("cdi").Get(p.ctx, "cdi-uploadproxy", meta.GetOptions{})
	if e != nil {
		p.unavailable("CDI upload proxy", e)
		return
	}
	state := "Check rollout"
	if d.DeletionTimestamp == nil && d.Generation == d.Status.ObservedGeneration && d.Status.AvailableReplicas > 0 {
		state = "Available"
	}
	p.add("CDI upload proxy", state, "Required for local disk uploads.")
}
func (p *controllerReport) architectures() {
	api, e := p.clients.CoreV1()
	if e != nil {
		p.unavailable("Node inventory", e)
		return
	}
	nodes, e := api.Nodes().List(p.ctx, meta.ListOptions{Limit: 100})
	if e != nil {
		p.unavailable("Node inventory", e)
		return
	}
	if nodes.Continue != "" {
		p.add("Node inventory", "Incomplete", "Check node placement separately for more than 100 nodes.")
		return
	}
	for _, arch := range []string{"arm64", "amd64"} {
		ready, kvm, cpu := 0, 0, 0
		for i := range nodes.Items {
			n := &nodes.Items[i]
			if n.DeletionTimestamp != nil || n.Spec.Unschedulable || n.Status.NodeInfo.Architecture != arch || n.Status.NodeInfo.OperatingSystem != "linux" {
				continue
			}
			for _, c := range n.Status.Conditions {
				if c.Type != core.NodeReady || c.Status != core.ConditionTrue {
					continue
				}
				ready++
				q := n.Status.Allocatable["devices.kubevirt.io/kvm"]
				if q.Sign() > 0 && n.Labels["kubevirt.io/schedulable"] == "true" {
					kvm++
					if n.Labels["kubevirt.io/cpumanager"] == "true" {
						cpu++
					}
				}
				break
			}
		}
		state := "No ready nodes"
		if ready > 0 {
			state = "KVM unconfirmed"
		}
		if kvm > 0 {
			state = "KVM advertised"
		}
		p.add(strings.ToUpper(arch), state, fmt.Sprintf("%d ready Linux nodes · %d KubeVirt KVM candidates · %d with CPU Manager", ready, kvm, cpu))
	}
}
