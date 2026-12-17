package main

import (
	"archive/tar"
	"bytes"
	app "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	"compress/gzip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestApplicationKit(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "starter")
	if err := run([]string{"application", "init", dir}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"application", "init", dir}); err == nil {
		t.Fatal("overwrote starter")
	}
	for _, verb := range []string{"check", "plan"} {
		if err := run([]string{"application", verb, dir}); err != nil {
			t.Fatal(err)
		}
	}
	lock := filepath.Join(dir, "chart.lock.json")
	data, err := os.ReadFile(lock)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lock, bytes.ReplaceAll(data, []byte("arm64"), []byte("other")), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"application", "check", dir}); err == nil {
		t.Fatal("missing architecture accepted")
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../outside", lock); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"application", "check", dir}); err == nil {
		t.Fatal("symlink accepted")
	}
}

func TestApplicationReproducible(t *testing.T) {
	archive := os.Getenv("DESK_JELLYFIN_CHART")
	if archive == "" {
		t.Skip("provide the pinned local Jellyfin archive")
	}
	b, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	var previous []byte
	for range 2 {
		dir := filepath.Join(t.TempDir(), "application")
		if err := run([]string{"application", "init", dir}); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "chart.tgz")
		if err := os.WriteFile(path, append(bytes.Clone(b), 0), 0600); err != nil {
			t.Fatal(err)
		}
		if err := run([]string{"application", "render", dir}); err == nil || !strings.Contains(err.Error(), "digest") {
			t.Fatalf("altered chart: %v", err)
		}
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
		out := dir + ".json"
		if err := run([]string{"application", "pack", dir, out}); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		if previous != nil && !bytes.Equal(previous, data) {
			t.Fatal("nondeterministic package")
		}
		previous = data
	}
}

func TestApplicationRejectTraversal(t *testing.T) {
	for _, path := range []string{"helper/../../escape", "helper/templates/../app.yaml", "helper/charts/child.yaml", "/helper/app.yaml"} {
		var b bytes.Buffer
		gz := gzip.NewWriter(&b)
		tw := tar.NewWriter(gz)
		for _, name := range []string{"helper/Chart.yaml", path} {
			data := []byte("name: helper\nversion: 1.0.0\n")
			if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: int64(len(data))}); err != nil {
				t.Fatal(err)
			}
			if _, err := tw.Write(data); err != nil {
				t.Fatal(err)
			}
		}
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		if err := gz.Close(); err != nil {
			t.Fatal(err)
		}
		if err := checkChart(b.Bytes(), app.Distribution{Name: "helper", Version: "1.0.0"}); err == nil {
			t.Fatal(path)
		}
	}
}

func TestApplicationRejectUnsafeEffects(t *testing.T) {
	dir := "../../examples/marketplace/helper/"
	var s app.Scenario
	var tpl app.Template
	for file, dest := range map[string]any{"template.yaml": &tpl, "scenario.json": &s} {
		data, err := os.ReadFile(dir + file)
		if err != nil {
			t.Fatal(err)
		}
		if err = app.Decode(data, dest); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(dir + "chart/templates/apps.yaml")
	if err != nil {
		t.Fatal(err)
	}
	r, err := app.Inspect(data, tpl, s)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Objects) != 3 || len(r.Effects.Images) != 3 || len(r.Installer) != 2 {
		t.Fatal(r)
	}
	for _, pair := range [][2]string{
		{"serviceAccountName: fixture", "serviceAccountName: fixture\n      volumes: [{name: hidden, persistentVolumeClaim: {claimName: unrelated}}]"},
		{"automountServiceAccountToken: false", "automountServiceAccountToken: false\n---\napiVersion: v1\nkind: ServiceAccount\nmetadata: {name: extra}\nautomountServiceAccountToken: false"},
		{"name: init", "name: init\n          resources: {limits: {example.org/device: 1}}"},
		{"serviceAccountName: fixture", "serviceAccountName: fixture\n      resourceClaims: [{name: hw, resourceClaimName: hw}]"},
		{"serviceAccountName: fixture", "serviceAccountName: fixture\n      hostNetwork: true"},
		{"name: init", "name: init\n          securityContext: {privileged: true}"},
		{"name: init", "name: init\n          securityContext: {capabilities: {add: [SYS_ADMIN]}}"},
		{"automountServiceAccountToken: false", "automountServiceAccountToken: true"},
		{"kind: Deployment", "kind: DaemonSet"},
		{"fixture/app@", "fixture/other@"},
		{"name: init", "name: init\n          volumeDevices: [{name: device, devicePath: /dev/x}]"},
		{"name: fixture", "name: fixture\n  annotations: {helm.sh/hook: pre-install}"},
	} {
		raw := bytes.Replace(data, []byte(pair[0]), []byte(pair[1]), 1)
		if _, err = app.Inspect(raw, tpl, s); err == nil {
			t.Errorf("accepted %s", pair[1])
		}
	}
}

func TestRenderOutputLimit(t *testing.T) {
	if os.Getenv("TEST_RENDER_CHILD") == "1" {
		_, _ = os.Stdout.Write(make([]byte, 5<<20))
		os.Exit(0)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestRenderOutputLimit$")
	cmd.Env = []string{"TEST_RENDER_CHILD=1"}
	var out cappedOutput
	cmd.Stdout = &out
	if err := cmd.Run(); err == nil {
		t.Fatal("output limit bypassed")
	}
}

func TestVendoredTemplateLibrary(t *testing.T) {
	for _, mode := range []string{"library", "templates", "major", "missing", "application", "nested", "resources", "lock", "other", "undeclared"} {
		t.Run(mode, func(t *testing.T) {
			var b bytes.Buffer
			gz := gzip.NewWriter(&b)
			tw := tar.NewWriter(gz)
			add := func(name, data string) {
				if err := tw.WriteHeader(&tar.Header{Name: "demo/" + name, Mode: 0600, Size: int64(len(data))}); err != nil {
					t.Fatal(err)
				}
				if _, err := tw.Write([]byte(data)); err != nil {
					t.Fatal(err)
				}
			}
			dep := "dependencies:\n- name: common\n  version: 0.4.*\n  repository: oci://ghcr.io/example/charts\n"
			lock := strings.Replace(dep, "0.4.*", "0.4.5", 1)
			if mode == "templates" || mode == "major" {
				major := "0"
				if mode == "major" {
					major = "1"
				}
				dep = strings.Replace(dep, "0.4.*", major+".x.x", 1)
				add("charts/common/templates/validations/_checks.tpl", "")
			}
			if mode == "undeclared" {
				dep = ""
			}
			if mode == "lock" {
				lock = strings.Replace(lock, "0.4.5", "0.4.6", 1)
			}
			add("Chart.yaml", "name: demo\nversion: 1.0.0\n"+dep)
			add("Chart.lock", lock)
			child := "apiVersion: v2\ntype: library\nname: common\nversion: 0.4.5\n"
			if mode == "application" {
				child = strings.Replace(child, "library", "application", 1)
			}
			if mode == "nested" {
				child += dep
			}
			if mode != "missing" {
				add("charts/common/Chart.yaml", child)
			}
			add("charts/common/templates/_labels.tpl", "")
			if mode == "resources" {
				add("charts/common/templates/service.yaml", "kind: Service")
			}
			if mode == "other" {
				add("charts/other/Chart.yaml", child)
			}
			if tw.Close() != nil || gz.Close() != nil {
				t.Fatal("archive")
			}
			err := checkChart(b.Bytes(), app.Distribution{Name: "demo", Version: "1.0.0"})
			if (err == nil) != (mode == "library" || mode == "templates") {
				t.Fatal(mode, err)
			}
		})
	}
}

func TestDisabledChildCharts(t *testing.T) {
	for _, mode := range []string{"off", "omitted", "on", "string", "tags", "alias", "nested", "common", "common-enabled", "common-drift", "common-workload", "common-deeper", "common-tags", "common-unlocked", "common-alias", "wrong lock", "wrong directory", "wrong condition", "wrong range", "crd", "unlocked", "duplicate"} {
		t.Run(mode, func(t *testing.T) {
			var buf bytes.Buffer
			gz := gzip.NewWriter(&buf)
			tw := tar.NewWriter(gz)
			add := func(name, data string) {
				if err := tw.WriteHeader(&tar.Header{Name: "demo/" + name, Mode: 0600, Size: int64(len(data))}); err != nil {
					t.Fatal(err)
				}
				if _, err := tw.Write([]byte(data)); err != nil {
					t.Fatal(err)
				}
			}
			dep := "- name: addon\n  version: 1.0.0\n  repository: https://example.org\n"
			declared := dep + "  condition: addon.enabled\n"
			child := "apiVersion: v2\nname: addon\nversion: 1.0.0\n"
			dir := "charts/addon/"
			switch mode {
			case "common", "common-enabled", "common-drift", "common-workload", "common-deeper", "common-tags", "common-unlocked", "common-alias":
				helper := "- name: common\n  version: 2.31.4\n  repository: oci://registry-1.docker.io/bitnamicharts\n"
				child += "dependencies:\n" + strings.Replace(helper, "2.31.4", "2.x.x", 1) + "  tags: [bitnami-common]\n"
				if mode == "common-alias" {
					child += "  alias: other\n"
				}
				if mode == "common-tags" {
					child = strings.Replace(child, "bitnami-common", "other", 1)
				}
				if mode == "common-drift" {
					helper = strings.Replace(helper, "2.31.4", "2.31.5", 1)
				}
				if mode != "common-unlocked" {
					add(dir+"Chart.lock", "dependencies:\n"+helper)
				}
				base := dir + "charts/common/"
				add(base+"Chart.yaml", "apiVersion: v2\ntype: library\nname: common\nversion: 2.31.4\n")
				add(base+"templates/_helper.tpl", "{{/* helper */}}")
				if mode == "common-workload" {
					add(base+"templates/app.yaml", "kind: Deployment")
				}
				if mode == "common-deeper" {
					add(base+"charts/common/Chart.yaml", "name: common")
				}
			case "tags":
				declared += "  tags: [test]\n"
			case "alias":
				declared += "  alias: renamed\n"
			case "nested":
				child += "dependencies:\n" + dep
			case "wrong lock":
				dep = strings.Replace(dep, "1.0.0", "1.1.0", 1)
			case "wrong directory":
				dir = "charts/other/"
			case "wrong condition":
				declared = strings.Replace(declared, "addon.enabled", "other.enabled", 1)
			case "wrong range":
				declared = strings.Replace(declared, "1.0.0", ">=2.0.0", 1)
			case "crd":
				add(dir+"crds/crd.yaml", "kind: CustomResourceDefinition")
			case "duplicate":
				declared += declared
				dep += dep
			}
			add("Chart.yaml", "apiVersion: v2\nname: demo\nversion: 1.0.0\ndependencies:\n"+declared)
			if mode != "unlocked" {
				add("Chart.lock", "dependencies:\n"+dep)
			}
			add(dir+"Chart.yaml", child)
			add(dir+"templates/service.yaml", "kind: Service")
			if tw.Close() != nil || gz.Close() != nil {
				t.Fatal("archive")
			}
			inner := map[string]any{"enabled": false}
			switch mode {
			case "on", "common-enabled":
				inner["enabled"] = true
			case "string":
				inner["enabled"] = "false"
			case "omitted":
				delete(inner, "enabled")
			}
			info := chartInfo{fixed: map[string]any{"addon": inner}}
			err := inspectChart(buf.Bytes(), app.Distribution{Name: "demo", Version: "1.0.0"}, &info)
			if (err == nil) != (mode == "off" || mode == "common") {
				t.Fatal(mode, err)
			}
		})
	}
}

func TestChartSchemaReferences(t *testing.T) {
	for _, tc := range []struct {
		schema string
		valid  bool
	}{
		{`{"properties":{"port":{"$ref":"#/definitions/port"}}}`, true},
		{`{"oneOf":[{"$ref":"https://example.org/schema.json#/port"}]}`, false},
		{`{"$ref":"file:///tmp/schema"}`, false},
		{`{"$ref":"../schema.json"}`, false},
		{`{"\u0024ref":"https://example.org/other.json"}`, false},
		{`{"$ref":"https://example.org","$ref":"#/ok"}`, false},
		{`{"$ref":false}`, false},
		{`{"$ref":"#/local"}{}`, false},
	} {
		if localChartSchema(strings.NewReader(tc.schema)) != tc.valid {
			t.Error(tc.schema)
		}
	}
}
