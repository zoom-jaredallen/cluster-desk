package viewer

import (
	"os/exec"
	"strings"
	"testing"
)

func TestLightweight(t *testing.T) {
	b, err := exec.Command("go", "list", "-deps", ".").Output()
	if err != nil {
		t.Fatal(err)
	}
	for p := range strings.Lines(string(b)) {
		if strings.HasPrefix(p, "k8s.io/") || strings.Contains(p, "/internal/kube") {
			t.Fatalf("unexpected cluster dependency %s", p)
		}
	}
}
