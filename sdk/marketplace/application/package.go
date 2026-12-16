package application

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

type Image struct {
	Ref       string            `json:"ref"`
	Platforms map[string]string `json:"platforms"`
}
type Lock struct {
	ArchiveDigest string  `json:"archiveDigest"`
	Helm          string  `json:"helm"`
	Kubernetes    string  `json:"kubernetes"`
	Images        []Image `json:"images"`
}

func (l Lock) Validate(t Template) error {
	if l.ArchiveDigest != t.Spec.Distribution.ArchiveDigest || l.Helm != "v3.19.0" || l.Kubernetes != "1.34.0" || len(l.Images) == 0 {
		return fmt.Errorf("unsupported chart or renderer pin")
	}
	seen := map[string]bool{}
	for _, i := range l.Images {
		name, digest, ok := strings.Cut(i.Ref, "@")
		if !ok || name == "" || !sha.MatchString(digest) || seen[i.Ref] || len(i.Platforms) != 2 || !sha.MatchString(i.Platforms["amd64"]) || !sha.MatchString(i.Platforms["arm64"]) || i.Platforms["amd64"] == i.Platforms["arm64"] {
			return fmt.Errorf("invalid image or Linux platform pins")
		}
		seen[i.Ref] = true
	}
	return nil
}

// Values builds a new Helm tree from validated, visible answers. Never apply
// generic merge patches or pass an operator-supplied values file to Helm.
func Values(t Template, s Scenario) (map[string]any, error) {
	plan := Evaluate(t, s)
	if plan.Status != Eligible {
		return nil, fmt.Errorf("simulation is %s", plan.Status)
	}
	prof, _ := t.Profile(s.Intent.Profile)
	var out map[string]any
	if err := json.Unmarshal(canonical(prof.Configuration.FixedValues), &out); err != nil || out == nil {
		return nil, fmt.Errorf("invalid fixed values")
	}
	// The path is part of the validated template. Only an existing,
	// fixed list index may be traversed. Neither indices nor the surrounding
	// object structure are supplied by the installer.
	put := func(keys []string, val any) error {
		var cur any = out
		for _, k := range keys[:len(keys)-1] {
			switch v := cur.(type) {
			case map[string]any:
				if _, exists := v[k]; !exists {
					v[k] = map[string]any{}
				}
				cur = v[k]
			case []any:
				idx, err := strconv.Atoi(k)
				if err != nil || idx < 0 || idx >= len(v) || strconv.Itoa(idx) != k {
					return fmt.Errorf("invalid fixed list index")
				}
				cur = v[idx]
			default:
				return fmt.Errorf("invalid binding parent")
			}
		}
		m, ok := cur.(map[string]any)
		if !ok {
			return fmt.Errorf("binding requires an object")
		}
		last := keys[len(keys)-1]
		if _, exists := m[last]; exists {
			return fmt.Errorf("binding overlaps fixed settings")
		}
		m[last] = val
		return nil
	}
	answers := plan.bind(prof, s.Intent, s.Snapshot)
	for _, f := range prof.Configuration.Inputs {
		if val, ok := answers[f.ID]; ok {
			if err := put(f.ValuesPath, val); err != nil {
				return nil, err
			}
		}
	}
	for _, c := range prof.Credentials {
		if err := put(c.SecretNamePath, answers[c.ID]); err != nil {
			return nil, err
		}
	}
	for _, e := range prof.Networking.Endpoints {
		if len(e.ServiceTypePath) == 0 {
			continue
		}
		idx := slices.IndexFunc(e.Options, func(o Option) bool { return o.ID == plan.Selected[e.ID] })
		if err := put(e.ServiceTypePath, e.Options[idx].ServiceType); err != nil {
			return nil, err
		}
	}
	return out, nil
}
