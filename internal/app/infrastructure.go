package app

import (
	"context"
	"errors"
	"net/http"
	"os"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// These are discovery targets, never authority to adopt, overwrite or remove a release.
func infrastructureTargets() []client.InfrastructurePackage {
	return []client.InfrastructurePackage{
		{Id: "cert-manager", Name: "cert-manager", Namespace: "cert-manager", Workload: "cert-manager", Dependencies: []string{}},
		{Id: "longhorn", Name: "Longhorn", Namespace: longhornNamespace(), Workload: "longhorn-driver-deployer", Dependencies: []string{}},
		{Id: "kubevirt", Name: "KubeVirt", Namespace: "kubevirt", Workload: "virt-operator", Dependencies: []string{"cdi"}},
		{Id: "cdi", Name: "Containerized Data Importer", Namespace: "cdi", Workload: "cdi-operator", Dependencies: []string{}},
		{Id: "flux", Name: "Flux", Namespace: "flux-system", Workload: "source-controller", Dependencies: []string{}},
	}
}
func (s *Server) infrastructure(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	if s.Mode == "managed" && !s.allNamespaceAdmin(r) {
		return kube.E(403, "Cluster administrator access is required to inspect infrastructure.")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	clients := kube.NewClients(s.Cluster.Base, h)
	apps, e := clients.AppsV1()
	if e != nil {
		return e
	}
	dyn, e := clients.Dynamic()
	if e != nil {
		return e
	}
	data := client.Infrastructure{Items: infrastructureTargets()}
	var wg sync.WaitGroup
	for i := range data.Items {
		p := &data.Items[i]
		wg.Add(1)
		go func() {
			defer wg.Done()
			p.Owner = "Unconfirmed"
			d, err := apps.Deployments(p.Namespace).Get(ctx, p.Workload, meta.GetOptions{})
			var status *kube.Error
			code := 0
			if errors.As(err, &status) {
				code = status.Code
			}
			switch {
			case apierrors.IsNotFound(err) || code == 404:
				p.State = "Not found"
				return
			case code == 403 || code == 401 || apierrors.IsForbidden(err) || apierrors.IsUnauthorized(err):
				p.State = "Access denied"
				return
			case err != nil:
				p.State = "Unknown"
				return
			}
			p.State = "Check deployment"
			p.UID = string(d.UID)
			if d.DeletionTimestamp == nil && d.Generation == d.Status.ObservedGeneration && d.Spec.Replicas != nil && *d.Spec.Replicas > 0 && d.Status.AvailableReplicas >= *d.Spec.Replicas && d.Status.UpdatedReplicas >= *d.Spec.Replicas {
				p.State = "Available"
			}
			if len(d.Spec.Template.Spec.Containers) > 0 {
				p.Image = d.Spec.Template.Spec.Containers[0].Image
			}
			if name := d.Labels["kustomize.toolkit.fluxcd.io/name"]; name != "" {
				p.Owner = "Flux · " + name
				return
			}
			if name := d.Labels["helm.toolkit.fluxcd.io/name"]; name != "" {
				p.Owner = "Flux · " + name
				return
			}
			if name := d.Annotations["meta.helm.sh/release-name"]; name != "" {
				p.Owner = "Helm · " + name
				if d.Annotations["meta.helm.sh/release-namespace"] == p.Namespace {
					hr, err := dyn.Resource(schema.GroupVersionResource{Group: helmGroup, Version: "v2", Resource: "helmreleases"}).Namespace(p.Namespace).Get(ctx, name, meta.GetOptions{})
					if err == nil && hr.GetDeletionTimestamp() == nil {
						release, _, _ := unstructured.NestedString(hr.Object, "spec", "releaseName")
						target, _, _ := unstructured.NestedString(hr.Object, "spec", "targetNamespace")
						if (target == "" || target == p.Namespace) && (release == name || release == "" && target == "") {
							p.Owner = "Flux · " + name
						}
					}
				}
			}
		}()
	}
	wg.Wait()
	w.Header().Set("Cache-Control", "no-store")
	output(w, 200, data)
	return nil
}

func longhornNamespace() string {
	if ns := os.Getenv("CLUSTERDESK_LONGHORN_NAMESPACE"); kube.Label(ns) {
		return ns
	}
	return "longhorn-system"
}
