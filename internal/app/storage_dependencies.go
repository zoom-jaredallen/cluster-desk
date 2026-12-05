package app

import (
	"context"
	"net/http"
	"strings"

	"clusterdesk.local/clusterdesk/internal/kube"
	snapshot "github.com/kubernetes-csi/external-snapshotter/client/v8/apis/volumesnapshot/v1"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	virt "kubevirt.io/api/core/v1"
	pool "kubevirt.io/api/pool/v1beta1"
	cdi "kubevirt.io/containerized-data-importer-api/pkg/apis/core/v1beta1"
)

// Only report a conflict to the caller. Other namespaces' consumers must
// never appear in a scoped response. Bound clones can still be copying.
type storageSource struct {
	ns, name string
	snapshot bool
}

func (s storageSource) matches(owner, ns, name string) bool {
	if ns == "" {
		ns = owner
	}
	return ns == s.ns && name == s.name
}
func (s storageSource) cdi(owner string, p *cdi.DataVolumeSourcePVC, v *cdi.DataVolumeSourceSnapshot) bool {
	if s.snapshot {
		return v != nil && s.matches(owner, v.Namespace, v.Name)
	}
	return p != nil && s.matches(owner, p.Namespace, p.Name)
}
func (s storageSource) templates(ns string, vm *virt.VirtualMachineSpec) bool {
	for _, t := range vm.DataVolumeTemplates {
		if src := t.Spec.Source; src != nil && s.cdi(ns, src.PVC, src.Snapshot) {
			return true
		}
	}
	return false
}
func (s storageSource) references(item runtime.Object) bool {
	switch v := item.(type) {
	case *core.PersistentVolumeClaim:
		match := func(ns string, g *string, k, n string) bool {
			if !s.matches(v.Namespace, ns, n) {
				return false
			}
			if s.snapshot {
				return recoveryReferencesSnapshot(g, k, n, s.name)
			}
			return k == "PersistentVolumeClaim" && (g == nil || *g == "")
		}
		if r := v.Spec.DataSourceRef; r != nil {
			ns := ""
			if r.Namespace != nil {
				ns = *r.Namespace
			}
			if match(ns, r.APIGroup, r.Kind, r.Name) {
				return true
			}
		}
		r := v.Spec.DataSource
		return r != nil && match("", r.APIGroup, r.Kind, r.Name)
	case *cdi.DataVolume:
		src := v.Spec.Source
		return src != nil && s.cdi(v.Namespace, src.PVC, src.Snapshot)
	case *cdi.DataSource:
		return s.cdi(v.Namespace, v.Spec.Source.PVC, v.Spec.Source.Snapshot)
	case *virt.VirtualMachine:
		return s.templates(v.Namespace, &v.Spec)
	case *pool.VirtualMachinePool:
		t := v.Spec.VirtualMachineTemplate
		return t != nil && s.templates(v.Namespace, &t.Spec)
	}
	return false
}

func (s storageSource) check(ctx context.Context, base string, h *http.Client) error {
	coreClient, err := kube.NewClients(base, h).CoreV1()
	if err != nil {
		return err
	}
	d, err := kube.CDI(base, h)
	if err != nil {
		return err
	}
	k, err := kube.Core(base, h)
	if err != nil {
		return err
	}
	p, err := kube.Pools(base, h)
	if err != nil {
		return err
	}
	visit := func(obj runtime.Object) error {
		m, err := meta.Accessor(obj)
		if err != nil || !kube.Label(m.GetNamespace()) || !storageIdentity(m, m.GetNamespace(), "") {
			return kube.E(502, "Unexpected dependency identity.")
		}
		if s.references(obj) {
			return kube.E(409, "A storage source is still referenced.")
		}
		return nil
	}
	opts := v1.ListOptions{}
	if err = storageScan(ctx, coreClient.PersistentVolumeClaims(""), opts, false, visit); err == nil {
		err = storageScan(ctx, d.DataVolumes(""), opts, true, visit)
	}
	if err == nil {
		err = storageScan(ctx, d.DataSources(""), opts, true, visit)
	}
	if err == nil {
		err = storageScan(ctx, k.VirtualMachines(""), opts, true, visit)
	}
	if err == nil {
		err = storageScan(ctx, p.VirtualMachinePools(""), opts, true, visit)
	}
	if err != nil {
		return storageError(err, "A claim, data source or VM template may still reference this resource. Check dependencies across namespaces and permissions to list them.")
	}
	return nil
}

func contentUses(c *snapshot.VolumeSnapshotContent, driver, handle string) bool {
	if c.Spec.Driver != driver {
		return false
	}
	if h := c.Spec.Source.VolumeHandle; h != nil && *h == handle {
		return true
	}
	local := func(h *string) bool {
		return driver == longhornDriver && h != nil && strings.HasPrefix(*h, "snap://"+handle+"/")
	}
	return local(c.Spec.Source.SnapshotHandle) || c.Status != nil && local(c.Status.SnapshotHandle)
}

func (a storageAPI) checkSnapshotContents(ctx context.Context, src *core.CSIPersistentVolumeSource) error {
	api, err := kube.CSISnapshots(a.base, a.caller)
	if err != nil {
		return err
	}
	err = storageScan(ctx, api.VolumeSnapshotContents(), v1.ListOptions{}, true, func(obj runtime.Object) error {
		c := obj.(*snapshot.VolumeSnapshotContent)
		if !storageIdentity(c, "", "") || src.VolumeHandle == "" {
			return kube.E(502, "Unverified snapshot content.")
		}
		if contentUses(c, src.Driver, src.VolumeHandle) {
			return kube.E(409, "Snapshot content depends on the volume.")
		}
		return nil
	})
	if err != nil {
		return storageError(err, "Check retained snapshot contents and permission to list them before removing this claim.")
	}
	return nil
}

// CSI content names and retention policies are independent of the provider
// object. Imported content in a second namespace may share the same bytes.
func physicalSnapshot(driver, handle string) string {
	if driver != longhornDriver {
		return handle
	}
	kind, id, ok := strings.Cut(handle, "://")
	if !ok {
		return handle
	}
	if kind == "bs" {
		kind = "bak"
	}
	// Longhorn's controller decodes the first two path components.
	parts := strings.SplitN(id, "/", 3)
	if len(parts) < 2 {
		return handle
	}
	return kind + "://" + parts[0] + "/" + parts[1]
}

func (c recoveryClients) checkSnapshotAliases(ctx context.Context, target *snapshot.VolumeSnapshotContent) error {
	if target.Spec.DeletionPolicy != snapshot.VolumeSnapshotContentDelete {
		return nil
	}
	driver := target.Spec.Driver
	id := physicalSnapshot(driver, recoverySnapshotHandle(target))
	if id == "" {
		return kube.E(409, "Wait for a verified provider snapshot identity before removal.")
	}
	err := storageScan(ctx, c.snapshots.VolumeSnapshotContents(), v1.ListOptions{}, false, func(obj runtime.Object) error {
		other := obj.(*snapshot.VolumeSnapshotContent)
		if !storageIdentity(other, "", "") {
			return kube.E(502, "Unexpected snapshot content identity.")
		}
		if other.UID == target.UID || other.Spec.Driver != driver {
			return nil
		}
		if physicalSnapshot(driver, recoverySnapshotHandle(other)) == id || other.Status != nil && other.Status.SnapshotHandle != nil && physicalSnapshot(driver, *other.Status.SnapshotHandle) == id {
			return kube.E(409, "Shared provider snapshot.")
		}
		return nil
	})
	if err != nil {
		return storageError(err, "Another content may share this provider snapshot. Check imported recovery points and permission to list snapshot contents.")
	}
	return nil
}
