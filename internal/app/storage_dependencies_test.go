package app

import (
	snapshot "github.com/kubernetes-csi/external-snapshotter/client/v8/apis/volumesnapshot/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	cdi "kubevirt.io/containerized-data-importer-api/pkg/apis/core/v1beta1"
	"testing"
)

func TestStorageRemoteReferences(t *testing.T) {
	ns, group := "source", recoveryGroup
	claim := storageSource{ns: ns, name: "data"}
	snap := storageSource{ns: ns, name: "saved", snapshot: true}
	dv := &cdi.DataVolume{ObjectMeta: meta.ObjectMeta{Namespace: "other"}}
	dv.Spec.Source = &cdi.DataVolumeSource{PVC: &cdi.DataVolumeSourcePVC{Namespace: ns, Name: "data"}}
	if !claim.references(dv) || snap.references(dv) {
		t.Fatal("cross-namespace clone")
	}
	dv.Spec.Source = &cdi.DataVolumeSource{Snapshot: &cdi.DataVolumeSourceSnapshot{Namespace: ns, Name: "saved"}}
	if !snap.references(dv) || claim.references(dv) {
		t.Fatal("cross-namespace restore")
	}
	pvc := &core.PersistentVolumeClaim{ObjectMeta: meta.ObjectMeta{Namespace: "other"}}
	pvc.Spec.DataSourceRef = &core.TypedObjectReference{APIGroup: &group, Kind: "VolumeSnapshot", Name: "saved", Namespace: &ns}
	if !snap.references(pvc) {
		t.Fatal("remote restore")
	}
	pvc.Spec.DataSourceRef.Namespace = nil
	if snap.references(pvc) {
		t.Fatal("unrelated namespace")
	}
}
func TestStorageRetainedSnapshotSources(t *testing.T) {
	c := &snapshot.VolumeSnapshotContent{}
	c.Spec.Driver = longhornDriver
	ptr := func(s string) *string { return &s }
	c.Spec.Source.SnapshotHandle = ptr("snap://disk-1/point")
	if !contentUses(c, longhornDriver, "disk-1") || contentUses(c, longhornDriver, "disk") {
		t.Fatal("pre-provisioned Longhorn snapshot")
	}
	c.Spec.Source.SnapshotHandle = nil
	c.Spec.Source.VolumeHandle = ptr("disk-1")
	if !contentUses(c, longhornDriver, "disk-1") || contentUses(c, "other", "disk-1") {
		t.Fatal("retained dynamic snapshot")
	}
}
