// deskapp authors application candidates and signed resource viewers. It never loads cluster credentials.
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

	"clusterdesk.local/clusterdesk/api"
	"clusterdesk.local/clusterdesk/sdk/viewer"
)

//go:embed starter.md
var guide []byte

//go:embed agent-guide.md
var agentGuide []byte

const usage = `deskapp new [-template flux-sources|cert-manager|custom] [-name app-id] DIRECTORY
deskapp dev [-port 0] [DIRECTORY]
deskapp check MANIFEST
deskapp preview MANIFEST SAMPLES
deskapp test [DIRECTORY]
deskapp compatibility [DIRECTORY]
deskapp permissions [DIRECTORY]
deskapp benchmark [-iterations 100] [DIRECTORY]
deskapp package -key SIGNING.pem -out VIEWER.zip [DIRECTORY]
deskapp verify -public-key TRUSTED.pem VIEWER.zip
deskapp application init|check|plan|render DIRECTORY
deskapp application pack DIRECTORY OUTPUT.json
deskapp registry sign INDEX PRIVATE.pem
deskapp registry verify INDEX SIGNATURE POLICY
deskapp registry git DIRECTORY COMMIT SIGNATURE POLICY
deskapp registry oci DIRECTORY LAYER-DIGEST SIGNATURE POLICY`

var ready = map[string]string{"Ready": "condition.Ready", "Interval": "spec.interval"}
var templates = map[string][]viewer.Resource{
	"flux-sources": {
		{Group: "source.toolkit.fluxcd.io", Version: "v1", Resource: "gitrepositories", Kind: "GitRepository", Columns: ready},
		{Group: "source.toolkit.fluxcd.io", Version: "v1", Resource: "ocirepositories", Kind: "OCIRepository", Columns: ready},
	},
	"cert-manager": {
		{Group: "cert-manager.io", Version: "v1", Resource: "certificates", Kind: "Certificate", Columns: map[string]string{"Ready": "condition.Ready", "Issuer": "spec.issuerRef.name", "Expires": "status.notAfter"}},
		{Group: "cert-manager.io", Version: "v1", Resource: "issuers", Kind: "Issuer", Columns: map[string]string{"Ready": "condition.Ready"}},
	},
	"custom": {{Group: "example.org", Version: "v1", Resource: "widgets", Kind: "Widget", Columns: map[string]string{"Ready": "condition.Ready"}}},
}

func read(path string, limit int64) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, fmt.Errorf("%s must be a regular file up to %d bytes", path, limit)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s exceeds %d bytes", path, limit)
	}
	return data, err
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	switch args[0] {
	case "help", "-h", "--help":
		fmt.Println(usage)
		return nil
	case "test", "benchmark", "compatibility":
		return runChecks(args[0], args[1:])
	case "permissions":
		if len(args) > 2 {
			return errors.New(usage)
		}
		if len(args) == 2 {
			return printPermissions(args[1])
		}
		return printPermissions(".")
	case "application":
		return applicationCommand(args[1:])
	case "registry":
		return registry(args[1:])
	case "dev":
		return runDev(args[1:])
	case "package", "verify":
		return runArchive(args[0], args[1:])
	}
	if len(args) == 3 && args[0] == "preview" {
		data, err := read(args[1], 64<<10)
		if err != nil {
			return err
		}
		samples, err := read(args[2], 1<<20)
		if err != nil {
			return err
		}
		out, err := viewer.Preview(data, samples)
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
		return viewer.Check(data)
	}
	if args[0] != "new" {
		return errors.New(usage)
	}
	flags := flag.NewFlagSet("new", flag.ContinueOnError)
	name := flags.String("name", "", "unique app ID (lowercase DNS label)")
	template := flags.String("template", "custom", "flux-sources, cert-manager or custom")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 1 || templates[*template] == nil {
		return errors.New("provide a supported template and one new directory")
	}
	if *name == "" {
		*name = filepath.Base(flags.Arg(0))
	}
	data, err := viewer.Encode(viewer.Manifest{APIVersion: viewer.APIVersion, Name: *name, Version: "1.0.0", Resources: templates[*template]})
	if err != nil {
		return err
	}
	permissions, err := permissionReport(data)
	if err != nil {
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
	examples[0]["status"] = map[string]any{"conditions": []map[string]string{{"type": "Ready", "status": "False"}}}
	notReady, err := json.MarshalIndent(examples[:1], "", "  ")
	if err != nil {
		return err
	}
	for name, contents := range map[string][]byte{
		"permissions.yaml": permissions, "package/app.json": data, "samples.json": append(samples, '\n'),
		"samples-empty.json": []byte("[]\n"), "samples-not-ready.json": append(notReady, '\n'),
		"README.md": guide, "AGENTS.md": agentGuide, "module-v2.schema.json": api.ViewerSchema,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), contents, 0644); err != nil {
			return err
		}
	}
	return nil
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if os.Args[1] == "new" || os.Args[1] == "check" {
		fmt.Println("Draft valid. Run deskapp test in the project directory before signing.")
	}
}
