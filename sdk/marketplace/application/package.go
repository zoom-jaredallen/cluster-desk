package application

import (
	"encoding/json"
	"fmt"
	"slices"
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
	put := func(keys []string, val any) {
		cur := out
		for _, k := range keys[:len(keys)-1] {
			if cur[k] == nil {
				cur[k] = map[string]any{}
			}
			cur = cur[k].(map[string]any)
		}
		cur[keys[len(keys)-1]] = val
	}
	answers := plan.bind(prof, s.Intent, s.Snapshot)
	for _, f := range prof.Configuration.Inputs {
		if val, ok := answers[f.ID]; ok {
			put(f.ValuesPath, val)
		}
	}
	for _, c := range prof.Credentials {
		put(c.SecretNamePath, answers[c.ID])
	}
	for _, e := range prof.Networking.Endpoints {
		if len(e.ServiceTypePath) == 0 {
			continue
		}
		idx := slices.IndexFunc(e.Options, func(o Option) bool { return o.ID == plan.Selected[e.ID] })
		put(e.ServiceTypePath, e.Options[idx].ServiceType)
	}
	return out, nil
}
