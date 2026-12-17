package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	starter "clusterdesk.local/clusterdesk/examples/marketplace"
	app "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	"go.yaml.in/yaml/v3"
)

type candidate struct {
	Reference     *app.ChartReference `json:"chartReference,omitempty"`
	Template      app.Template        `json:"template"`
	Lock          app.Lock            `json:"lock"`
	Documentation string              `json:"documentation"`
	Report        app.Report          `json:"report"`
	Plan          app.Plan            `json:"simulation"`
}

func applicationCommand(args []string) error {
	if len(args) < 2 || len(args) > 3 || (args[0] == "pack") != (len(args) == 3) {
		return errors.New(usage)
	}
	dir := args[1]
	if args[0] == "init" {
		return initApplication(dir)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	var c candidate
	var s app.Scenario
	for _, item := range []struct {
		name string
		dest any
	}{{"template.yaml", &c.Template}, {"chart.lock.json", &c.Lock}, {"scenario.json", &s}} {
		data, err := kitRead(root, item.name, app.MaxDocument)
		if err != nil {
			return err
		}
		if err = app.Decode(data, item.dest); err != nil {
			return fmt.Errorf("%s: %w", item.name, err)
		}
	}
	if err = c.Template.Validate(); err != nil {
		return fmt.Errorf("template.yaml: %w", err)
	}
	if err = c.Lock.Validate(c.Template); err != nil {
		return fmt.Errorf("chart.lock.json: %w", err)
	}
	var images []string
	for _, img := range c.Lock.Images {
		images = append(images, img.Ref)
	}
	slices.Sort(images)
	slices.Sort(s.Policy.RequiredImages)
	if !slices.Equal(images, s.Policy.RequiredImages) {
		return errors.New("scenario.json: image policy does not match lock")
	}
	switch args[0] {
	case "check":
		fmt.Println("Valid template and lock (offline, no render)", app.Digest(c.Template))
		return nil
	case "plan":
		return json.NewEncoder(os.Stdout).Encode(app.Evaluate(c.Template, s))
	case "render", "pack":
	default:
		return errors.New(usage)
	}
	if err := c.render(root, s); err != nil {
		return err
	}
	if args[0] == "render" {
		return json.NewEncoder(os.Stdout).Encode(c.Report)
	}
	docs, err := kitRead(root, "README.md", 64<<10)
	if err != nil {
		return err
	}
	c.Documentation = string(docs)
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if err = createFile(args[2], b); err != nil {
		return err
	}
	fmt.Printf("Unsigned simulation candidate sha256:%x\n", sha256.Sum256(b))
	return nil
}

func createFile(name string, b []byte) error {
	f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	return errors.Join(err, f.Close())
}
func kitRead(root *os.Root, name string, max int64) ([]byte, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > max {
		return nil, fmt.Errorf("%s: expected bounded regular file", name)
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil || int64(len(b)) > max {
		return nil, fmt.Errorf("%s: read failed", name)
	}
	return b, nil
}

func checkChart(b []byte, d app.Distribution) error { return inspectChart(b, d, nil) }

type chartInfo struct {
	fixed   map[string]any
	version string
	values  map[string]any
}

func inspectChart(b []byte, d app.Distribution, info *chartInfo) error {
	invalid := errors.New("chart.tgz: unsafe archive, unsupported dependency or mismatched Chart.yaml")
	gz, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return invalid
	}
	defer gz.Close()
	tr := tar.NewReader(io.LimitReader(gz, 32<<20))
	seen := map[string]bool{}
	var library libraryInspection
	if info != nil {
		library.fixed = info.fixed
	}
	meta := d.Name + "/Chart.yaml"
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil || h.Typeflag != tar.TypeReg || len(seen) >= 1024 || seen[h.Name] || !strings.HasPrefix(h.Name, d.Name+"/") || path.Clean(h.Name) != h.Name || strings.Contains(h.Name, "\\") || !library.inspect(strings.TrimPrefix(h.Name, d.Name+"/"), tr) {
			return invalid
		}
		seen[h.Name] = true
		if info != nil && h.Name == d.Name+"/values.yaml" && h.Size <= 1<<20 {
			if yaml.NewDecoder(tr).Decode(&info.values) != nil {
				return invalid
			}
		}
		if h.Name == meta {
			var chart struct {
				Name, Version string
				AppVersion    string `yaml:"appVersion"`
				Dependencies  []chartDependency
			}
			if yaml.NewDecoder(tr).Decode(&chart) != nil || chart.Name != d.Name || chart.Version != d.Version {
				return invalid
			}
			library.declared = chart.Dependencies
			if info != nil {
				info.version = chart.AppVersion
			}
		}
	}
	if !seen[meta] || !library.valid() {
		return invalid
	}
	return nil
}

type cappedOutput struct{ data bytes.Buffer }

func (b *cappedOutput) Write(p []byte) (int, error) {
	if b.data.Len()+len(p) > 4<<20 {
		return 0, errors.New("render too large")
	}
	return b.data.Write(p)
}

// Only the local author CLI invokes Helm. No dependency update, plugins,
// post-render command, ambient config, kubeconfig or inherited credentials.
func offlineHelm(b []byte, l app.Lock, i app.Intent, values map[string]any) ([]byte, error) {
	dir, err := os.MkdirTemp("", "deskapp-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	helm, err := exec.LookPath("helm")
	if err != nil {
		return nil, err
	}
	v, err := json.Marshal(values)
	if err != nil {
		return nil, err
	}
	if err = createFile(filepath.Join(dir, "chart.tgz"), b); err != nil {
		return nil, err
	}
	if err = createFile(filepath.Join(dir, "values.json"), v); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	run := func(args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, helm, args...)
		cmd.Dir = dir
		cmd.Env = []string{"HOME=" + dir, "KUBECONFIG=" + filepath.Join(dir, "unused"), "HELM_PLUGINS=" + filepath.Join(dir, "empty")}
		var out cappedOutput
		cmd.Stdout = &out
		if cmd.Run() != nil {
			return nil, errors.New("offline Helm failed or exceeded limits")
		}
		return out.data.Bytes(), nil
	}
	ver, err := run("version", "--template", "{{.Version}}")
	if err != nil || strings.TrimSpace(string(ver)) != l.Helm {
		return nil, fmt.Errorf("require Helm %s", l.Helm)
	}
	render := func() ([]byte, error) {
		return run("template", i.Release, "./chart.tgz", "--namespace", i.Namespace, "--kube-version", l.Kubernetes, "--include-crds", "-f", "values.json")
	}
	first, err := render()
	if err != nil {
		return nil, err
	}
	second, err := render()
	if err != nil || !bytes.Equal(first, second) {
		return nil, errors.New("render is not reproducible")
	}
	return first, nil
}

func initApplication(dir string) error {
	if err := os.Mkdir(dir, 0700); err != nil {
		return err
	}
	files, err := starter.Starter.ReadDir("jellyfin")
	if err != nil {
		return err
	}
	for _, f := range files {
		b, err := starter.Starter.ReadFile("jellyfin/" + f.Name())
		if err != nil {
			return err
		}
		if err := createFile(filepath.Join(dir, f.Name()), b); err != nil {
			return err
		}
	}
	return nil
}

func (c *candidate) render(root *os.Root, s app.Scenario) error {
	data, err := kitRead(root, "chart.tgz", 8<<20)
	if err != nil {
		return err
	}
	if fmt.Sprintf("sha256:%x", sha256.Sum256(data)) != c.Lock.ArchiveDigest {
		return errors.New("chart.tgz: archive digest mismatch")
	}
	profile, ok := c.Template.Profile(s.Intent.Profile)
	if !ok {
		return errors.New("missing chart profile")
	}
	info := chartInfo{fixed: profile.Configuration.FixedValues}
	if err = inspectChart(data, c.Template.Spec.Distribution, &info); err != nil {
		return err
	}
	ref := app.PublicReference(c.Template, info.version, info.values)
	c.Reference = &ref
	values, err := app.Values(c.Template, s)
	if err != nil {
		return err
	}
	manifests, err := offlineHelm(data, c.Lock, s.Intent, values)
	if err != nil {
		return err
	}
	if s.Snapshot.Reconciler == "flux" && slices.Equal(c.Template.Spec.Compatibility.Reconcilers, []string{"flux"}) && c.Template.Spec.Distribution.ManifestDigest != "" {
		manifests, err = app.FluxInstallObjects(manifests, c.Template.Spec.Distribution)
		if err != nil {
			return err
		}
	}
	if s.Snapshot.Reconciler == "k3s" && len(profile.Credentials) > 0 {
		manifests, err = app.PrivateInstallObjects(manifests)
		if err != nil {
			return err
		}
	}
	c.Report, err = app.Inspect(manifests, c.Template, s)
	if err != nil {
		return fmt.Errorf("render: %w", err)
	}
	s.Snapshot.Rendered = c.Report.Effects
	c.Plan = app.Evaluate(c.Template, s)
	if c.Plan.Status != app.Eligible {
		return fmt.Errorf("render: %s", c.Plan.Status)
	}
	return nil
}
