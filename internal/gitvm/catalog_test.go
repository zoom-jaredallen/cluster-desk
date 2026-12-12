package gitvm

import "testing"

func TestDirectControllerFile(t *testing.T) {
	ok := "apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources:\n  - cert-manager.yaml\n"
	if !DirectControllerFile(ok) {
		t.Fatal("missing direct resource")
	}
	for _, input := range []string{"", ok + "patches: []", ok + "  - ../outside.yaml", ok + "  - cert-manager.yaml", ok + "---\nkind: Secret", ok + "resources: []", ok + "namespace: other", ok + "components: [custom]"} {
		if DirectControllerFile(input) {
			t.Error("accepted unsafe kustomization", input)
		}
	}
}
