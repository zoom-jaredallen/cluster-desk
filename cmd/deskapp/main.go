// deskapp scaffolds signed resource viewers. It never loads cluster credentials.
package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"clusterdesk.local/clusterdesk/internal/modules"
)

//go:embed starter.md
var guide []byte

type resource struct {
	Group    string            `json:"group"`
	Version  string            `json:"version"`
	Resource string            `json:"resource"`
	Kind     string            `json:"kind"`
	Columns  map[string]string `json:"columns"`
}

var ready = map[string]string{"Ready": "condition.Ready", "Interval": "spec.interval"}
var templates = map[string][]resource{
	"flux-sources": {
		{"source.toolkit.fluxcd.io", "v1", "gitrepositories", "GitRepository", ready},
		{"source.toolkit.fluxcd.io", "v1", "ocirepositories", "OCIRepository", ready},
	},
	"cert-manager": {
		{"cert-manager.io", "v1", "certificates", "Certificate", map[string]string{"Ready": "condition.Ready", "Issuer": "spec.issuerRef.name", "Expires": "status.notAfter"}},
		{"cert-manager.io", "v1", "issuers", "Issuer", map[string]string{"Ready": "condition.Ready"}},
	},
	"custom": {{"example.org", "v1", "widgets", "Widget", map[string]string{"Ready": "condition.Ready"}}},
}

func read(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, limit+1))
}

func run(args []string) error {
	if len(args) == 3 && args[0] == "preview" {
		data, err := read(args[1], 64<<10)
		if err != nil {
			return err
		}
		samples, err := read(args[2], 1<<20)
		if err != nil {
			return err
		}
		out, err := modules.PreviewDraft(data, samples)
		if err != nil {
			return err
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(out)
	}
	if len(args) == 2 && args[0] == "check" {
		data, err := read(args[1], 64<<10)
		if err != nil {
			return err
		}
		return modules.CheckDraft(data)
	}
	if len(args) == 0 || args[0] != "new" {
		return errors.New("usage: deskapp new [-template flux-sources|cert-manager|custom] -name app-id directory | deskapp check manifest.json | deskapp preview manifest.json samples.json")
	}
	flags := flag.NewFlagSet("new", flag.ContinueOnError)
	name := flags.String("name", "", "unique app ID (lowercase DNS label)")
	template := flags.String("template", "custom", "flux-sources, cert-manager or custom")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 1 || *name == "" || templates[*template] == nil {
		return errors.New("provide -name, a supported template and one new directory")
	}
	data, err := json.MarshalIndent(map[string]any{"apiVersion": "clusterdesk.local/v2", "name": *name, "version": "1.0.0", "resources": templates[*template]}, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := modules.CheckDraft(data); err != nil {
		return err
	}
	var examples []map[string]any
	for i, r := range templates[*template] {
		state := "True"
		if i > 0 {
			state = "False"
		}
		examples = append(examples, map[string]any{
			"apiVersion": r.Group + "/" + r.Version, "kind": r.Kind,
			"metadata": map[string]string{"name": fmt.Sprintf("example-%d", i+1), "namespace": "lab"},
			"spec":     map[string]any{"interval": "5m", "issuerRef": map[string]string{"name": "lab-ca"}},
			"status":   map[string]any{"conditions": []map[string]string{{"type": "Ready", "status": state}}},
		})
	}
	samples, err := json.MarshalIndent(examples, "", "  ")
	if err != nil {
		return err
	}
	dir := flags.Arg(0)
	if err := os.Mkdir(dir, 0755); err != nil {
		return err
	}
	pkg := filepath.Join(dir, "package")
	if err := os.Mkdir(pkg, 0755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(pkg, "app.json"), data, 0644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "samples.json"), append(samples, '\n'), 0644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "README.md"), guide, 0644)
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if os.Args[1] != "preview" {
		fmt.Println("Draft valid. Sign the exact manifest bytes and verify with modulecheck before distribution.")
	}
}
