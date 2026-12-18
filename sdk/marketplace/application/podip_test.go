package application

import (
	core "k8s.io/api/core/v1"
	"testing"
)

func TestDownwardAPIPodAddress(t *testing.T) {
	for _, tt := range []struct {
		version, path string
		ok            bool
	}{
		{"", "status.podIP", true}, {"v1", "status.podIP", true}, {"v2", "status.podIP", false}, {"", "status.hostIP", false}, {"v1", "metadata.name", true}, {"v1", "metadata.annotations", false},
	} {
		e := core.EnvVar{ValueFrom: &core.EnvVarSource{FieldRef: &core.ObjectFieldSelector{APIVersion: tt.version, FieldPath: tt.path}}}
		if (attachmentKeys{}).environment(e) != tt.ok {
			t.Errorf("unexpected result for %v", tt)
		}
		e.ValueFrom.SecretKeyRef = &core.SecretKeySelector{}
		if (attachmentKeys{}).environment(e) {
			t.Error("ambiguous reference")
		}
	}
}
