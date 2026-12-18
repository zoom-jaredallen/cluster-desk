package app

import (
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"

	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/validation"
)

var placementSegment = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,62}$`)

// Only a local operator can opt a reviewed release into a reserved pool.
// The signed package and user answers cannot supply this grant.
type applicationPlacement struct {
	ValuesPrefix []string `json:"valuesPrefix,omitempty"`
	Architecture string   `json:"architecture"`
	TaintKey     string   `json:"taintKey"`
	TaintValue   string   `json:"taintValue"`
}

func (r *applicationPlacement) apply(values map[string]any, pod core.PodSpec, architectures []string) bool {
	if r == nil {
		return true
	}
	if r.Architecture != "amd64" && r.Architecture != "arm64" || !slices.Contains(architectures, r.Architecture) {
		return false
	}
	if len(validation.IsQualifiedName(r.TaintKey)) != 0 || r.TaintValue == "" || len(validation.IsValidLabelValue(r.TaintValue)) != 0 {
		return false
	}
	domain, _, ok := strings.Cut(r.TaintKey, "/")
	if !ok || domain == "kubernetes.io" || strings.HasSuffix(domain, ".kubernetes.io") || domain == "k8s.io" || strings.HasSuffix(domain, ".k8s.io") {
		return false
	}
	selector := map[string]string{core.LabelArchStable: r.Architecture}
	t := core.Toleration{Key: r.TaintKey, Value: r.TaintValue, Operator: core.TolerationOpEqual, Effect: core.TaintEffectNoSchedule}
	if pod.NodeName != "" || !maps.Equal(pod.NodeSelector, selector) || len(pod.Tolerations) != 1 || pod.Tolerations[0] != t {
		return false
	}
	// Only create missing parents after proving placement in the approved
	// render. Never replace fixed values, typed answers or a sibling map.
	if values == nil || len(r.ValuesPrefix) > 10 {
		return false
	}
	for _, part := range r.ValuesPrefix {
		if !placementSegment.MatchString(part) || slices.Contains([]string{"constructor", "prototype", "nodeSelector", "tolerations"}, part) {
			return false
		}
	}
	for _, part := range r.ValuesPrefix {
		v, exists := values[part]
		if !exists {
			v = map[string]any{}
			values[part] = v
		}
		child, ok := v.(map[string]any)
		if !ok || child == nil {
			return false
		}
		values = child
	}
	for _, key := range []string{"nodeSelector", "tolerations"} {
		if _, exists := values[key]; exists {
			return false
		}
	}
	values["nodeSelector"] = selector
	values["tolerations"] = []map[string]string{{"key": t.Key, "value": t.Value, "operator": string(t.Operator), "effect": string(t.Effect)}}
	return true
}

// Admission may append the standard eviction grace periods to a Pod.
// Neither additional NoSchedule tolerations nor a changed selector are defaults.
func matchesApplicationPlacement(want, got core.PodSpec) bool {
	if !maps.Equal(want.NodeSelector, got.NodeSelector) {
		return false
	}
	remaining := slices.Clone(want.Tolerations)
	for _, t := range got.Tolerations {
		i := slices.IndexFunc(remaining, func(w core.Toleration) bool {
			return reflect.DeepEqual(w, t)
		})
		if i >= 0 {
			remaining = slices.Delete(remaining, i, i+1)
			continue
		}
		if t.Effect != core.TaintEffectNoExecute || t.Operator != core.TolerationOpExists || t.Value != "" ||
			t.TolerationSeconds == nil || *t.TolerationSeconds != 300 || (t.Key != core.TaintNodeNotReady && t.Key != core.TaintNodeUnreachable) {
			return false
		}
	}
	return len(remaining) == 0
}
