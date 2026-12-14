package catalog

import (
	_ "embed"
	"encoding/json"
	"reflect"
)

const previousDigest = "sha256:634dce9c13b56677a2c05e2ab76c312d0be2664022d5dd05815da67e1fd5f610"
const previousArchive = "73a56e1728edd6c99f1f31082618c3259d279a76b7ebd3d4bdc5475c2442d34a"
const previousHash = "d791725599efa4506aebf677a982e514feebd5bc6ebb92cfcacd53f9bb02e5cb"
const emptyRetention = "No dependents observed · verify ownership and CRD retention before removal"

//go:embed standalone/values-v1.21.2.json
var previousValues []byte

func (p *Plan) canChange() bool {
	for _, c := range p.Checks {
		if c.Resource == "Removal preflight" {
			return c.State == emptyRetention
		}
	}
	return false
}

// Only an exact managed pair qualifies. Generate guarded Kustomize patches
// against the Git source. Never export the observed object or its metadata.
func (p *Plan) fluxChange(rel, src *observed, idx *Index) {
	entry := idx.Entries[0]
	if p.State != "ready" || src == nil || !p.canChange() || entry.Version != "v1.21.3" ||
		hash(previousValues) != "sha256:"+previousHash || rel.Spec.ReleaseName != "cert-manager" ||
		rel.Spec.TargetNamespace != "cert-manager" || rel.Spec.ChartRef.Kind != "OCIRepository" ||
		rel.Spec.ChartRef.Name != "cert-manager" || (rel.Spec.ChartRef.Namespace != "" && rel.Spec.ChartRef.Namespace != "flux-system") ||
		len(rel.Spec.ValuesFrom) > 0 || len(rel.Spec.PostRenderers) > 0 || src.Spec.URL != "oci://quay.io/jetstack/charts/cert-manager" ||
		len(src.Spec.Ref) != 1 {
		return
	}
	from, to := previousDigest, entry.ChartDigest
	before, after := previousValues, idx.values
	action := "upgrade"
	if src.Spec.Ref["digest"] == to {
		before, after = after, before
		from, to = to, from
		action = "rollback"
	}
	var desired, live any
	if src.Spec.Ref["digest"] != from || json.Unmarshal(before, &desired) != nil || json.Unmarshal(rel.Spec.Values, &live) != nil || !reflect.DeepEqual(live, desired) {
		return
	}
	type op struct {
		Op    string `json:"op"`
		Path  string `json:"path"`
		Value any    `json:"value"`
	}
	patch := func(group, version, kind string, ops []op) map[string]any {
		data, _ := json.MarshalIndent(ops, "", "  ")
		return map[string]any{"target": map[string]string{"group": group, "version": version, "kind": kind, "name": "cert-manager", "namespace": "flux-system"}, "patch": string(data)}
	}
	patches := []any{
		patch("source.toolkit.fluxcd.io", "v1", "OCIRepository", []op{
			{"test", "/spec/url", src.Spec.URL}, {"test", "/spec/ref", map[string]string{"digest": from}}, {"replace", "/spec/ref/digest", to}}),
		patch("helm.toolkit.fluxcd.io", "v2", "HelmRelease", []op{
			{"test", "/spec/releaseName", "cert-manager"}, {"test", "/spec/targetNamespace", "cert-manager"},
			{"test", "/spec/chartRef/name", "cert-manager"}, {"test", "/spec/chartRef/kind", "OCIRepository"},
			{"test", "/spec/values", desired}, {"replace", "/spec/values", json.RawMessage(after)}}),
	}
	data, err := json.MarshalIndent(map[string]any{"patches": patches}, "", "  ")
	if err != nil {
		return
	}
	p.Change = action
	p.PinnedVersion = entry.Version
	if action == "upgrade" {
		p.PinnedVersion = "v1.21.2"
	}
	p.Manifest = string(data) + "\n"
	p.Filename = "cert-manager-" + action + "-patches.json"
}
