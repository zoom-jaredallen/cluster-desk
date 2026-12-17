package gitvm

import (
	"errors"
	"strings"
	"testing"
)

func TestLonghornSource(t *testing.T) {
	files := map[string]string{"infra/kustomization.yaml": "resources:\n- storage\n", "infra/storage/kustomization.yaml": "resources:\n- nodes.yaml\n", "infra/storage/nodes.yaml": "apiVersion: longhorn.io/v1beta2\nkind: Node\nmetadata:\n  name: edge\n  namespace: longhorn-system\nspec:\n  allowScheduling: true # schedule\n  future: unknown\n"}
	read := func(p string) (string, error) {
		if v, ok := files[p]; ok {
			return v, nil
		}
		return "", errors.New("missing")
	}
	plan := func(file string) (Change, error) {
		return Longhorn(read, "infra", file, "longhorn.io/v1beta2", "Node", "longhorn-system", "edge", map[string]any{"spec": map[string]any{"allowScheduling": false}})
	}
	file := "storage/nodes.yaml"
	path := "infra/" + file
	c, e := plan(file)
	if e != nil || c.Path != path || !strings.Contains(c.Content, "allowScheduling: false # schedule") || !strings.Contains(c.Content, "future: unknown") {
		t.Fatal(c, e)
	}
	orig := files[path]
	for _, v := range []string{orig + "---\nkind: Secret\n", strings.Replace(orig, "edge", "wrong", 1), strings.Replace(orig, "longhorn-system", "other", 1), orig + "  allowScheduling: true\n", strings.Replace(orig, "future: unknown", "future: &alias unknown", 1)} {
		files[path] = v
		if _, e := plan(file); e == nil {
			t.Fatal("accepted unsafe source")
		}
	}
	files[path] = orig
	files["infra/kustomization.yaml"] += "patches: []\n"
	if _, e := plan(file); e == nil {
		t.Fatal("accepted transformed source")
	}
	if _, e := plan("../nodes.yaml"); e == nil {
		t.Fatal("escaped root")
	}
}
