package application

import (
	"strings"
	"testing"
)

func TestFluxTestPod(t *testing.T) {
	const work = "---\napiVersion: v1\nkind: Service\nmetadata:\n  name: app\n"
	const hook = "---\napiVersion: v1\nkind: Pod\nmetadata:\n  name: test\n  annotations:\n    helm.sh/hook: test\n"
	d := Distribution{Name: "demo", Version: "1.0.0", ManifestDigest: "sha256:" + strings.Repeat("a", 64)}
	result, err := FluxInstallObjects([]byte(work+hook), d)
	if err != nil || !strings.Contains(string(result), `"kind":"Service"`) || strings.Contains(string(result), "Pod") {
		t.Fatal("unexpected resources", err)
	}
	for _, v := range []string{hook, work + strings.Replace(hook, "Pod", "Job", 1), work + strings.Replace(hook, "hook: test", "hook: test,pre-install", 1), work + hook + "    helm.sh/hook: pre-install\n"} {
		if _, err := FluxInstallObjects([]byte(v), d); err == nil {
			t.Error("invalid hook accepted")
		}
	}
}

func TestFluxChartRevision(t *testing.T) {
	d := Distribution{Name: "demo", Version: "1.0.0", ManifestDigest: "sha256:0123456789ab" + strings.Repeat("c", 52)}
	raw := []byte("apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  labels: {helm.sh/chart: demo-1.0.0}\nspec:\n  template:\n    metadata:\n      labels: {helm.sh/chart: demo-1.0.0}\n")
	result, err := FluxInstallObjects(raw, d)
	if err != nil || strings.Count(string(result), "demo-1.0.0_0123456789ab") != 2 {
		t.Fatal(err, string(result))
	}
	d.Version = "1.0.1"
	if _, err := FluxInstallObjects(raw, d); err == nil {
		t.Fatal("changed version accepted")
	}
}
