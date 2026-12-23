package app

import (
	"context"
	"net/http"

	"clusterdesk.local/clusterdesk/internal/kube"
	v1 "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

// Removing a replica can collect detached disks and discard live attachments.
// Check dependents before reconciliation. Kubernetes cannot lock a collection
// of guests and claims together with the pool revision.
func checkPoolStorage(ctx context.Context, base, ns string, c *http.Client, members map[types.UID]bool) error {
	blocked := kube.E(409, "A pool member has persistent storage or a live volume change. Review its disks before scaling or resuming.")
	core, err := kube.Core(base, c)
	if err != nil {
		return err
	}
	err = runtimePages(ctx, func(opts meta.ListOptions) (string, error) {
		list, err := core.VirtualMachineInstances(ns).List(ctx, opts)
		if err != nil {
			return "", err
		}
		if list.Items == nil || int64(len(list.Items)) > opts.Limit {
			return "", kube.E(502, "Incomplete instance inventory")
		}
		for i := range list.Items {
			vm := &list.Items[i]
			owner := meta.GetControllerOf(vm)
			if owner == nil || !members[owner.UID] {
				continue
			}
			members[vm.UID] = true
			for _, v := range vm.Spec.Volumes {
				if v.PersistentVolumeClaim != nil || v.DataVolume != nil || v.MemoryDump != nil || v.Ephemeral != nil {
					return "", blocked
				}
			}
			for _, v := range vm.Status.VolumeStatus {
				if v.HotplugVolume != nil {
					return "", blocked
				}
			}
		}
		return list.Continue, nil
	})
	if err != nil {
		return err
	}
	owned := func(refs []meta.OwnerReference) bool {
		for _, o := range refs {
			if members[o.UID] {
				return true
			}
		}
		return false
	}
	importer, err := kube.CDI(base, c)
	if err != nil {
		return err
	}
	err = runtimePages(ctx, func(opts meta.ListOptions) (string, error) {
		list, err := importer.DataVolumes(ns).List(ctx, opts)
		if err != nil {
			return "", err
		}
		if list.Items == nil || int64(len(list.Items)) > opts.Limit {
			return "", kube.E(502, "Incomplete DataVolume inventory")
		}
		for i := range list.Items {
			if owned(list.Items[i].OwnerReferences) {
				return "", blocked
			}
		}
		return list.Continue, nil
	})
	if err != nil {
		return err
	}
	found := false
	q := runtimeReview{base: base, http: c}
	if err := corePages(ctx, &q, "/api/v1/namespaces/"+ns+"/persistentvolumeclaims", func(p *v1.PersistentVolumeClaim) {
		if owned(p.OwnerReferences) {
			found = true
		}
	}); err != nil {
		return err
	}
	if found {
		return blocked
	}
	return nil
}
