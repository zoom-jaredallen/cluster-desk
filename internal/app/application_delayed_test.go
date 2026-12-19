package app

import (
	"testing"

	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	core "k8s.io/api/core/v1"
	storage "k8s.io/api/storage/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestApplicationDelayedClaim(t *testing.T) {
	name := "local-path"
	mode := storage.VolumeBindingWaitForFirstConsumer
	sc := &storage.StorageClass{ObjectMeta: meta.ObjectMeta{Name: name, UID: "class", ResourceVersion: "8"}, Provisioner: "rancher.io/local-path", VolumeBindingMode: &mode}
	c := &core.PersistentVolumeClaim{ObjectMeta: meta.ObjectMeta{Name: "db", Namespace: "lab", UID: "uid", ResourceVersion: "7"}, Spec: core.PersistentVolumeClaimSpec{StorageClassName: &name, AccessModes: []core.PersistentVolumeAccessMode{core.ReadWriteOnce}, Resources: core.VolumeResourceRequirements{Requests: core.ResourceList{core.ResourceStorage: resource.MustParse("2Gi")}}}, Status: core.PersistentVolumeClaimStatus{Phase: core.ClaimPending}}
	binding := applicationDelayedClaim{Class: name, ClassUID: "class", Provisioner: sc.Provisioner}
	mount := a.Mount{AccessMode: "ReadWriteOnce", MinimumCapacity: "1Gi"}
	if !binding.allowed(c, sc, mount) || acceptableClaim(c, mount) {
		t.Fatal("pending storage must require an explicit delayed binding grant")
	}
	for _, change := range []func(*core.PersistentVolumeClaim){
		func(x *core.PersistentVolumeClaim) { x.Spec.VolumeName = "adopt" },
		func(x *core.PersistentVolumeClaim) { x.Spec.Selector = &meta.LabelSelector{} },
		func(x *core.PersistentVolumeClaim) { x.Spec.DataSource = &core.TypedLocalObjectReference{} },
		func(x *core.PersistentVolumeClaim) { x.Spec.StorageClassName = nil },
		func(x *core.PersistentVolumeClaim) { x.Spec.Resources.Requests = nil },
		func(x *core.PersistentVolumeClaim) {
			x.Annotations = map[string]string{"volume.kubernetes.io/selected-node": "elsewhere"}
		},
		func(x *core.PersistentVolumeClaim) { x.OwnerReferences = []meta.OwnerReference{{Name: "other"}} },
	} {
		other := c.DeepCopy()
		change(other)
		if binding.allowed(other, sc, mount) {
			t.Fatal("unsafe pending claim")
		}
	}
	for _, change := range []func(*storage.StorageClass){
		func(x *storage.StorageClass) { x.UID = "replaced" },
		func(x *storage.StorageClass) { x.VolumeBindingMode = nil },
		func(x *storage.StorageClass) { x.AllowedTopologies = []core.TopologySelectorTerm{{}} },
		func(x *storage.StorageClass) { x.Provisioner = "other" },
	} {
		other := sc.DeepCopy()
		change(other)
		if binding.allowed(c, other, mount) {
			t.Fatal("unsafe storage class")
		}
	}

	mode = storage.VolumeBindingImmediate
	if !binding.templateClass(sc) || binding.allowed(c, sc, mount) {
		t.Fatal("immediate class applies only to a retained template")
	}
	mode = "unknown"
	if binding.templateClass(sc) || binding.templateClass(nil) {
		t.Fatal("unknown binding")
	}
}
