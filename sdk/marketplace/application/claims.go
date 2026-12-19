package application

import (
	"slices"

	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/validation"
)

// TemplateClaim describes a single retained ordinal-zero PVC. The host must
// check absence before installation and bind the live claim and volume UIDs.
type TemplateClaim struct {
	Template string
	Class    string
	Size     string
}

// StatefulClaims reconstructs the pod volume references that the StatefulSet
// controller creates. Leave the reviewed template untouched for hashing.
func StatefulClaims(d *apps.StatefulSet) (core.PodSpec, map[string]TemplateClaim, bool) {
	s := d.Spec
	fail := func() (core.PodSpec, map[string]TemplateClaim, bool) { return core.PodSpec{}, nil, false }
	if len(s.VolumeClaimTemplates) == 0 {
		return s.Template.Spec, nil, true
	}
	if s.Replicas != nil && *s.Replicas != 1 || s.Ordinals != nil && s.Ordinals.Start != 0 || !id(d.Name) {
		return fail()
	}
	if r := s.PersistentVolumeClaimRetentionPolicy; r != nil && (r.WhenDeleted != "" && r.WhenDeleted != apps.RetainPersistentVolumeClaimRetentionPolicyType || r.WhenScaled != "" && r.WhenScaled != apps.RetainPersistentVolumeClaimRetentionPolicyType) {
		return fail()
	}
	pod := s.Template.Spec.DeepCopy()
	claims := map[string]TemplateClaim{}
	for _, v := range s.VolumeClaimTemplates {
		x := v.Spec
		q := x.Resources.Requests[core.ResourceStorage]
		if !id(v.Name) || v.Namespace != "" || len(v.OwnerReferences)+len(v.Finalizers)+len(v.Annotations) != 0 ||
			v.UID != "" || v.GenerateName != "" || v.DeletionTimestamp != nil ||
			x.StorageClassName == nil || len(validation.IsDNS1123Subdomain(*x.StorageClassName)) != 0 || x.VolumeName != "" ||
			x.Selector != nil || x.DataSourceRef != nil || x.DataSource != nil || x.VolumeAttributesClassName != nil ||
			x.VolumeMode != nil && *x.VolumeMode != core.PersistentVolumeFilesystem ||
			len(x.AccessModes) != 1 || x.AccessModes[0] != core.ReadWriteOnce || q.Sign() <= 0 ||
			len(x.Resources.Requests) != 1 || len(x.Resources.Limits) != 0 ||
			slices.ContainsFunc(pod.Volumes, func(other core.Volume) bool { return other.Name == v.Name }) {
			return fail()
		}
		name := v.Name + "-" + d.Name + "-0"
		if len(validation.IsDNS1123Subdomain(name)) != 0 {
			return fail()
		}
		claims[name] = TemplateClaim{v.Name, *x.StorageClassName, q.String()}
		pod.Volumes = append(pod.Volumes, core.Volume{Name: v.Name, VolumeSource: core.VolumeSource{PersistentVolumeClaim: &core.PersistentVolumeClaimVolumeSource{ClaimName: name}}})
	}
	return *pod, claims, true
}
