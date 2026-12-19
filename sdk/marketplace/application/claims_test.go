package application

import (
	"testing"

	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestStatefulClaims(t *testing.T) {
	class := "local-path"
	d := &apps.StatefulSet{ObjectMeta: meta.ObjectMeta{Name: "db"}}
	d.Spec.VolumeClaimTemplates = []core.PersistentVolumeClaim{{ObjectMeta: meta.ObjectMeta{Name: "data"}, Spec: core.PersistentVolumeClaimSpec{StorageClassName: &class, AccessModes: []core.PersistentVolumeAccessMode{core.ReadWriteOnce}, Resources: core.VolumeResourceRequirements{Requests: core.ResourceList{core.ResourceStorage: resource.MustParse("1Gi")}}}}}
	pod, claims, ok := StatefulClaims(d)
	if !ok || claims["data-db-0"].Class != class || pod.Volumes[0].PersistentVolumeClaim.ClaimName != "data-db-0" || len(d.Spec.Template.Spec.Volumes) != 0 {
		t.Fatal("retained template")
	}
	for _, change := range []func(*apps.StatefulSet){
		func(x *apps.StatefulSet) { x.Spec.VolumeClaimTemplates[0].Spec.VolumeName = "mine" },
		func(x *apps.StatefulSet) { x.Spec.VolumeClaimTemplates[0].Spec.StorageClassName = nil },
		func(x *apps.StatefulSet) { x.Spec.Template.Spec.Volumes = []core.Volume{{Name: "data"}} },
		func(x *apps.StatefulSet) {
			x.Spec.PersistentVolumeClaimRetentionPolicy = &apps.StatefulSetPersistentVolumeClaimRetentionPolicy{WhenDeleted: "Delete"}
		},
		func(x *apps.StatefulSet) { n := int32(2); x.Spec.Replicas = &n },
	} {
		x := d.DeepCopy()
		change(x)
		if _, _, ok := StatefulClaims(x); ok {
			t.Fatal("unsafe template")
		}
	}
}
