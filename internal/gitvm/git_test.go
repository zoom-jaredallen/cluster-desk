package gitvm

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	seal "github.com/bitnami/sealed-secrets/pkg/crypto"
	"strings"
	"testing"
)

func TestScopedSeal(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	b, err := sealed(&key.PublicKey, "desk", "example-private-token")
	if err != nil || strings.Contains(b, "example-private-token") {
		t.Fatal("plaintext or seal failure")
	}
	var obj struct {
		Spec struct{ EncryptedData map[string]string }
	}
	if json.Unmarshal([]byte(b), &obj) != nil {
		t.Fatal("manifest")
	}
	raw, _ := base64.StdEncoding.DecodeString(obj.Spec.EncryptedData["token"])
	keys := map[string]*rsa.PrivateKey{"key": key}
	for _, ns := range []string{"desk", "other"} {
		plain, e := seal.HybridDecrypt(rand.Reader, keys, raw, []byte(ns+"/"+Secret))
		if (e == nil && string(plain) == "example-private-token") != (ns == "desk") {
			t.Fatal("scope")
		}
	}
}
func TestPlan(t *testing.T) {
	files := map[string]string{"root/kustomization.yaml": "resources:\n  - apps\n", "root/apps/kustomization.yaml": "namespace: lab\nresources:\n  - disk.yaml\n  - vm.yaml\n  - network.yaml\n", "root/apps/vm.yaml": "apiVersion: kubevirt.io/v1\nkind: VirtualMachine\nmetadata:\n  name: guest\nspec:\n  runStrategy: Always\n"}
	read := func(p string) (string, error) { return files[p], nil }
	build := func(op string) (Change, error) { return Plan(read, "root", "apps/vm.yaml", "lab", "guest", op) }
	if _, e := build("delete"); e == nil {
		t.Fatal("removing a source that still requests power")
	}
	original := files["root/apps/vm.yaml"]
	files["root/apps/vm.yaml"] = strings.Replace(original, "Always", "Halted", 1)
	c, e := build("delete")
	if e != nil || c.Path != "root/apps/kustomization.yaml" || c.Content != "namespace: lab\nresources:\n  - disk.yaml\n  - network.yaml\n" {
		t.Fatal(c, e)
	}
	files["root/apps/vm.yaml"] = original
	c, e = build("stop")
	if e != nil || !strings.Contains(c.Content, "runStrategy: Halted") {
		t.Fatal(c, e)
	}
	files["root/apps/vm.yaml"] = strings.Replace(original, "Always", "Halted", 1)
	for p, bad := range map[string][]string{"root/apps/kustomization.yaml": {"resources: [vm.yaml]", "namespace: other\nresources:\n- vm.yaml", "namespace: lab\nresources:\n- vm.yaml\n- vm.yaml", "namespace: lab\nresources:\n- vm.yaml\nnamePrefix: other-"}, "root/apps/vm.yaml": {files["root/apps/vm.yaml"] + "---\nkind: Secret", strings.Replace(files["root/apps/vm.yaml"], "guest", "other", 1)}} {
		old := files[p]
		for _, s := range bad {
			files[p] = s
			if _, err := build("delete"); err == nil {
				t.Error("unsafe plan accepted", p)
			}
		}
		files[p] = old
	}
	if _, e := Plan(read, "root", "../apps/vm.yaml", "lab", "guest", "delete"); e == nil {
		t.Fatal("traversal")
	}
}
