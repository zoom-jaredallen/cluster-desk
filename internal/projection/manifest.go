package projection

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	strictjson "sigs.k8s.io/json"
)

const (
	manifestV1  = "clusterdesk.local/v1"
	manifestV2  = "clusterdesk.local/v2"
	maxManifest = 64 << 10

	maxPackageVersion = 64
)

var packageVersion = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

type Manifest struct {
	APIVersion string     `json:"apiVersion"`
	Name       string     `json:"name"`
	Resources  []Resource `json:"resources"`
	Version    string     `json:"-"`
}

type Resource struct {
	Group    string            `json:"group"`
	Version  string            `json:"version"`
	Resource string            `json:"resource"`
	Kind     string            `json:"kind"`
	ListKind ListKind          `json:"listKind,omitempty"`
	Columns  map[string]string `json:"columns"`
}

// ListKind is an optional kind declaration on a signed v2 viewer resource.
type ListKind string

func (kind *ListKind) UnmarshalJSON(raw []byte) error {
	var value string
	if json.Unmarshal(raw, &value) != nil || !listKindName.MatchString(value) {
		return errors.New("listKind must be a valid Kubernetes kind")
	}
	*kind = ListKind(value)
	return nil
}

var (
	Label        = regexp.MustCompile(`^[a-z][a-z0-9-]{0,61}[a-z0-9]$|^[a-z]$`)
	DNSLabel     = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)
	plural       = regexp.MustCompile(`^[a-z][a-z0-9]{0,62}$`)
	kindName     = regexp.MustCompile(`^[A-Z][A-Za-z0-9]{0,62}$`)
	listKindName = regexp.MustCompile(`^[A-Za-z]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)
	columnName   = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9 ]{0,30}$`)
)

// CheckDraft validates an unpublished v2 manifest. This never returns a
// loadable package: startup and review still require parsePackage.
func CheckDraft(data []byte) error {
	_, err := draft(data)
	return err
}

func draft(data []byte) (*Manifest, error) {
	if len(data) > maxManifest {
		return nil, errors.New("manifest exceeds 64 KiB")
	}
	m, err := Decode(data)
	if err != nil {
		return nil, err
	}
	if m.APIVersion != manifestV2 {
		return nil, errors.New("new apps require clusterdesk.local/v2")
	}

	if Reserved(m.Name) {
		return nil, errors.New("app name is reserved")
	}
	return m, nil
}

func Decode(data []byte) (*Manifest, error) {
	if !utf8.Valid(data) {
		return nil, errors.New("manifest must be valid UTF-8 JSON")
	}
	var input struct {
		Manifest
		Version json.RawMessage `json:"version"`
	}
	if strictErrors, err := strictjson.UnmarshalStrict(data, &input); err != nil || len(strictErrors) != 0 {
		return nil, errors.New("manifest must be one JSON object with no duplicate, unknown, or incorrectly typed fields")
	}
	m := input.Manifest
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
	if !Label.MatchString(m.Name) {
		return nil, errors.New("set a valid viewer name: a lowercase DNS label starting with a letter")
	}
	if len(m.Resources) < 1 || len(m.Resources) > 4 {
		return nil, errors.New("declare one to four resources")
	}
	if err := validateResources(m.Resources, m.APIVersion); err != nil {
		return nil, err
	}
	return &m, nil
}

func validateResources(resources []Resource, apiVersion string) error {
	seen := map[string]bool{}
	for i, res := range resources {
		group := strings.Split(res.Group, ".")
		if len(group) < 2 || len(res.Group) > 253 || res.Group == "k8s.io" || strings.HasSuffix(res.Group, ".k8s.io") || res.Group == "kubernetes.io" || strings.HasSuffix(res.Group, ".kubernetes.io") {
			return fmt.Errorf("resource %d requires a non-reserved DNS group", i+1)
		}
		for _, part := range group {
			if len(part) > 63 || !DNSLabel.MatchString(part) {
				return fmt.Errorf("resource %d has an invalid DNS group", i+1)
			}
		}
		if !plural.MatchString(res.Version) || !plural.MatchString(res.Resource) || !kindName.MatchString(res.Kind) || res.Resource == "secrets" || strings.EqualFold(res.Kind, "Secret") {
			return fmt.Errorf("resource %d has an invalid or reserved version, resource or kind", i+1)
		}
		if res.ListKind != "" && (apiVersion != manifestV2 || string(res.ListKind) == res.Kind) {
			return fmt.Errorf("resource %d can only declare a distinct listKind in a v2 viewer", i+1)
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
			if !columnName.MatchString(title) || Fields[path] == nil {
				return fmt.Errorf("resource %d has an invalid column title or unsupported field projection", i+1)
			}
		}
	}
	return nil
}

func Reserved(name string) bool {
	return slices.Contains([]string{"workloads", "certificates", "gitops", "dashboard", "nodes", "vms", "disks", "marketplace"}, name)
}
