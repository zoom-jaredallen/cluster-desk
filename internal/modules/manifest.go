package modules

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	strictjson "sigs.k8s.io/json"
)

const (
	manifestV1        = "clusterdesk.local/v1"
	manifestV2        = "clusterdesk.local/v2"
	maxManifest       = 64 << 10
	maxSignature      = 256
	maxPackageVersion = 64
)

var packageVersion = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

type manifest struct {
	APIVersion string     `json:"apiVersion"`
	Name       string     `json:"name"`
	Resources  []resource `json:"resources"`
	Version    string     `json:"-"`
}

type viewerPackage struct {
	manifest
	data      string
	signature string
	digest    string
}

func loadManifest(path string, key ed25519.PublicKey) (*viewerPackage, error) {
	data, err := smallFile(path, maxManifest)
	if err != nil {
		return nil, fmt.Errorf("read manifest (limit 64 KiB): %w", err)
	}
	var signature []byte
	if key != nil {
		signature, err = smallFile(path+".sig", maxSignature)
		if err != nil {
			return nil, fmt.Errorf("read detached signature: %w", err)
		}
	}
	return parsePackage(key, data, string(signature))
}

// parsePackage is shared by startup and review. Errors describe how to correct
// the package without echoing user-controlled values or raw decoder messages.
func parsePackage(key ed25519.PublicKey, data []byte, signature string) (*viewerPackage, error) {
	if key != nil && !validSignature(key, data, signature) {
		return nil, errors.New("signature verification failed; sign the exact manifest bytes with the configured Ed25519 key")
	}
	m, err := decodeManifest(data)
	if err != nil {
		return nil, err
	}
	if m.APIVersion == manifestV2 && key == nil {
		return nil, errors.New("v2 viewers require a configured Ed25519 public key and detached signature")
	}
	return &viewerPackage{manifest: *m, data: string(data), signature: signature, digest: digest(data)}, nil
}

// CheckDraft validates an unpublished v2 manifest. This never returns a
// loadable package: startup and review still require parsePackage.
func CheckDraft(data []byte) error {
	_, err := draft(data)
	return err
}

func draft(data []byte) (*manifest, error) {
	if len(data) > maxManifest {
		return nil, errors.New("manifest exceeds 64 KiB")
	}
	m, err := decodeManifest(data)
	if err != nil {
		return nil, err
	}
	if m.APIVersion != manifestV2 {
		return nil, errors.New("new apps require clusterdesk.local/v2")
	}
	r := Registry{modules: builtins()}
	if r.reservedName(m.Name) {
		return nil, errors.New("app name is reserved")
	}
	return m, nil
}

func decodeManifest(data []byte) (*manifest, error) {
	if !utf8.Valid(data) {
		return nil, errors.New("manifest must be valid UTF-8 JSON")
	}
	var input struct {
		manifest
		Version json.RawMessage `json:"version"`
	}
	if strictErrors, err := strictjson.UnmarshalStrict(data, &input); err != nil || len(strictErrors) != 0 {
		return nil, errors.New("manifest must be one JSON object with no duplicate, unknown, or incorrectly typed fields")
	}
	m := input.manifest
	switch m.APIVersion {
	case manifestV1:
		if input.Version != nil {
			return nil, errors.New("v1 manifests cannot declare a package version; use clusterdesk.local/v2 for a versioned viewer")
		}
	case manifestV2:
		if json.Unmarshal(input.Version, &m.Version) != nil || len(m.Version) > maxPackageVersion || !packageVersion.MatchString(m.Version) {
			return nil, errors.New("set a canonical numeric package version X.Y.Z without leading zeroes (at most 64 ASCII characters)")
		}
	default:
		return nil, errors.New("set apiVersion to clusterdesk.local/v1 or clusterdesk.local/v2")
	}
	if !label.MatchString(m.Name) {
		return nil, errors.New("set a valid viewer name: a lowercase DNS label starting with a letter")
	}
	if len(m.Resources) < 1 || len(m.Resources) > 4 {
		return nil, errors.New("declare one to four resources")
	}
	if err := validateResources(m.Resources); err != nil {
		return nil, err
	}
	return &m, nil
}

func validateResources(resources []resource) error {
	seen := map[string]bool{}
	for i, res := range resources {
		group := strings.Split(res.Group, ".")
		if len(group) < 2 || len(res.Group) > 253 || res.Group == "k8s.io" || strings.HasSuffix(res.Group, ".k8s.io") || res.Group == "kubernetes.io" || strings.HasSuffix(res.Group, ".kubernetes.io") {
			return fmt.Errorf("resource %d requires a non-reserved DNS group", i+1)
		}
		for _, part := range group {
			if len(part) > 63 || !dnsLabel.MatchString(part) {
				return fmt.Errorf("resource %d has an invalid DNS group", i+1)
			}
		}
		if !plural.MatchString(res.Version) || !plural.MatchString(res.Resource) || !kindName.MatchString(res.Kind) || res.Resource == "secrets" || strings.EqualFold(res.Kind, "Secret") {
			return fmt.Errorf("resource %d has an invalid or reserved version, resource or kind", i+1)
		}
		key := res.Group + "/" + res.Version + "/" + res.Resource
		if seen[key] {
			return fmt.Errorf("resource %d repeats a group, version and resource", i+1)
		}
		seen[key] = true
		if len(res.Columns) == 0 || len(res.Columns) > 8 {
			return fmt.Errorf("resource %d must declare one to eight columns", i+1)
		}
		for title, path := range res.Columns {
			if !columnName.MatchString(title) || fields[path] == nil {
				return fmt.Errorf("resource %d has an invalid column title or unsupported field projection", i+1)
			}
		}
	}
	return nil
}
