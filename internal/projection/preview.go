package projection

import (
	"errors"
	"fmt"

	strictjson "sigs.k8s.io/json"
)

// PreviewDraft has no registry, Kubernetes client or transport. Only local
// examples matching the draft can reach the same projection used at runtime.
func PreviewDraft(data, fixture []byte) (Result, error) {
	m, err := draft(data)
	if err != nil {
		return Result{}, err
	}
	var objects []map[string]any
	if len(fixture) > 1<<20 {
		return Result{}, errors.New("fixture exceeds 1 MiB")
	}
	if problems, err := strictjson.UnmarshalStrict(fixture, &objects); err != nil || len(problems) > 0 || objects == nil || len(objects) > 500 {
		return Result{}, errors.New("expected a JSON array of up to 500 sample objects without duplicate fields")
	}
	out := Result{Module: m.Name, Items: []Item{}, Warnings: []string{}}
	for i, raw := range objects {
		obj := Custom(raw)
		if obj.Metadata.Name == "" || obj.Metadata.Namespace == "" {
			return Result{}, fmt.Errorf("sample %d needs a name and namespace", i+1)
		}
		matched := false
		for _, r := range m.Resources {
			if raw["apiVersion"] == r.Group+"/"+r.Version && raw["kind"] == r.Kind {
				if matched {
					return Result{}, fmt.Errorf("sample %d matches multiple declarations", i+1)
				}
				matched = true
				out.Items = append(out.Items, Project(r, obj, true))
			}
		}
		if !matched {
			return Result{}, fmt.Errorf("sample %d does not match a declared API version and kind", i+1)
		}
	}
	return out, nil
}
