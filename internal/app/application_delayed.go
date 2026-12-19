package app

import (
	"context"

	"clusterdesk.local/clusterdesk/internal/kube"
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	core "k8s.io/api/core/v1"
	storage "k8s.io/api/storage/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// Separate local approval for a fresh, operator-provisioned claim. The signed
// ClaimUIDs map still pins the actual PVC. Never infer this from a class name.
type applicationDelayedClaim struct {
	Class       string `json:"class"`
	ClassUID    string `json:"classUID"`
	Provisioner string `json:"provisioner"`
}

type observedDelayedClaim struct {
	Grant applicationDelayedClaim
	Mount a.Mount
}

func (g applicationDelayedClaim) class(ctx context.Context, k *kube.Clients) (*storage.StorageClass, error) {
	d, err := k.Dynamic()
	if err != nil {
		return nil, err
	}
	obj, err := d.Resource(storage.SchemeGroupVersion.WithResource("storageclasses")).Get(ctx, g.Class, meta.GetOptions{})
	if err != nil {
		return nil, err
	}
	var sc storage.StorageClass
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(obj.Object, &sc); err != nil {
		return nil, err
	}
	return &sc, nil
}

func (g applicationDelayedClaim) matches(sc *storage.StorageClass) bool {
	return g.templateClass(sc) && *sc.VolumeBindingMode == storage.VolumeBindingWaitForFirstConsumer
}

func (g applicationDelayedClaim) templateClass(sc *storage.StorageClass) bool {
	return sc != nil && kube.Name(g.Class) && g.ClassUID != "" && g.Provisioner != "" && g.Provisioner != "kubernetes.io/no-provisioner" &&
		sc.Name == g.Class && string(sc.UID) == g.ClassUID && sc.ResourceVersion != "" && sc.DeletionTimestamp == nil &&
		sc.Provisioner == g.Provisioner && sc.VolumeBindingMode != nil && (*sc.VolumeBindingMode == storage.VolumeBindingWaitForFirstConsumer || *sc.VolumeBindingMode == storage.VolumeBindingImmediate) && len(sc.AllowedTopologies) == 0
}

func (g applicationDelayedClaim) allowed(c *core.PersistentVolumeClaim, sc *storage.StorageClass, m a.Mount) bool {
	s := c.Spec
	if !g.matches(sc) || c.UID == "" || c.ResourceVersion == "" || c.DeletionTimestamp != nil || len(c.OwnerReferences) != 0 ||
		c.Status.Phase != core.ClaimPending || s.VolumeName != "" || s.StorageClassName == nil || *s.StorageClassName != g.Class ||
		c.Annotations["volume.kubernetes.io/selected-node"] != "" || s.DataSource != nil || s.DataSourceRef != nil || s.Selector != nil ||
		s.VolumeMode != nil && *s.VolumeMode != core.PersistentVolumeFilesystem || s.VolumeAttributesClassName != nil || m.ReadOnly || len(s.AccessModes) != 1 || s.AccessModes[0] != core.ReadWriteOnce {
		return false
	}
	// Apply the same access, filesystem and capacity checks to the request.
	// A bound claim is checked again using actual capacity before opening.
	q := s.Resources.Requests[core.ResourceStorage]
	return q.Sign() > 0 && claimResources(s.Resources.Requests, s.AccessModes, m)
}
