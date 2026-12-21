package main

import (
	"io"
	"strings"
	"testing"

	"helm.sh/helm/v3/pkg/action"
	"helm.sh/helm/v3/pkg/chart/loader"
	"helm.sh/helm/v3/pkg/chartutil"
	"helm.sh/helm/v3/pkg/kube/fake"
	"helm.sh/helm/v3/pkg/release"
	"helm.sh/helm/v3/pkg/storage"
	"helm.sh/helm/v3/pkg/storage/driver"
)

// Exercise real chart rendering, history and rollback with a fake Kubernetes transport.
func TestHelmRoundTrip(t *testing.T) {
	cfg := &action.Configuration{Releases: storage.Init(driver.NewMemory()), KubeClient: &fake.PrintingKubeClient{Out: io.Discard}, Capabilities: chartutil.DefaultCapabilities, Log: func(string, ...interface{}) {}}
	old := "sha256:" + strings.Repeat("1", 64)
	next := "sha256:" + strings.Repeat("2", 64)
	chart, e := loader.Load("../../deploy/chart")
	if e != nil {
		t.Fatal(e)
	}
	install := action.NewInstall(cfg)
	install.ReleaseName = "desk"
	install.Namespace = "lab"
	first, e := install.Run(chart, fixtureValues(old))
	if e != nil {
		t.Fatal(e)
	}
	target, e := loader.Load("../../deploy/chart")
	if e != nil {
		t.Fatal(e)
	}
	target.Metadata.AppVersion = "1.5.1"
	target.Metadata.Version = "1.5.1"
	up := action.NewUpgrade(cfg)
	up.PostRenderer = guard{"desk", "lab", "repo", old, next, first.Manifest}
	upgraded, e := up.Run("desk", target, fixtureValues(next))
	if e != nil {
		t.Fatal(e)
	}
	if upgraded.Version != 2 || !strings.Contains(upgraded.Manifest, "repo@"+next) {
		t.Fatal("missing upgraded image")
	}
	rb := action.NewRollback(cfg)
	rb.Version = 1
	rb.DisableHooks = true
	if e = rb.Run("desk"); e != nil {
		t.Fatal(e)
	}
	current, e := cfg.Releases.Last("desk")
	if e != nil || current.Version != 3 || current.Info.Status != release.StatusDeployed || current.Manifest != first.Manifest {
		t.Fatal("previous revision not restored")
	}
}

func fixtureValues(digest string) map[string]any {
	return map[string]any{
		"image":          map[string]any{"repository": "repo", "digest": digest},
		"persistence":    map[string]any{"enabled": true},
		"backup":         map[string]any{"existingSecret": "backup-key"},
		"managed":        map[string]any{"enabled": true, "authentication": "accounts", "administratorScope": "all"},
		"allowWrites":    true,
		"env":            []any{map[string]any{"name": "CLUSTERDESK_PUBLIC_URL", "value": "https://desk.example"}},
		"consoleUpdates": map[string]any{"url": "https://example.org/stable.json", "publicKey": strings.Repeat("A", 43) + "=", "owner": "helm", "enrolled": true},
	}
}
