package app

import (
	"encoding/json"
	"testing"

	core "k8s.io/api/core/v1"
)

func TestReservedPlacement(t *testing.T) {
	rule := &applicationPlacement{Architecture: "amd64", TaintKey: "lab.example/worker", TaintValue: "media"}
	spec := core.PodSpec{NodeSelector: map[string]string{"kubernetes.io/arch": "amd64"}, Tolerations: []core.Toleration{{Operator: "Equal", Effect: "NoSchedule", Key: rule.TaintKey, Value: rule.TaintValue}}, Containers: []core.Container{{Name: "main"}}, ServiceAccountName: "app"}
	values := map[string]any{}
	if !rule.apply(values, spec, []string{"amd64", "arm64"}) {
		t.Fatal("matching operator grant")
	}
	b, _ := json.Marshal(values)
	if string(b) != `{"nodeSelector":{"kubernetes.io/arch":"amd64"},"tolerations":[{"effect":"NoSchedule","key":"lab.example/worker","operator":"Equal","value":"media"}]}` {
		t.Fatal("unexpected controller settings", string(b))
	}
	if rule.apply(values, spec, []string{"amd64"}) || rule.apply(map[string]any{"tolerations": nil}, spec, []string{"amd64"}) || rule.apply(map[string]any{}, spec, []string{"arm64"}) {
		t.Fatal("conflicting or unsupported placement")
	}
	for _, change := range []func(*core.PodSpec){
		func(p *core.PodSpec) { p.NodeSelector = nil },
		func(p *core.PodSpec) { p.Tolerations[0].Operator = "Exists" },
		func(p *core.PodSpec) { p.Tolerations = append(p.Tolerations, core.Toleration{Operator: "Exists"}) },
		func(p *core.PodSpec) { p.Tolerations[0].Value = "other" },
		func(p *core.PodSpec) { p.Tolerations[0].Effect = "NoExecute" },
	} {
		other := spec.DeepCopy()
		change(other)
		if rule.apply(map[string]any{}, *other, []string{"amd64"}) || matchesPrivateExecution(spec, *other) {
			t.Error("accepted placement drift")
		}
	}
	for _, key := range []string{"", "bad key", "node-role.kubernetes.io/control-plane", "node.kubernetes.io/disk-pressure", "kubernetes.io/role"} {
		r := *rule
		r.TaintKey = key
		mutated := spec.DeepCopy()
		mutated.Tolerations[0].Key = key
		if r.apply(map[string]any{}, *mutated, []string{"amd64"}) {
			t.Error("reserved or invalid key", key)
		}
	}
}

func TestNestedReservedPlacement(t *testing.T) {
	r := applicationPlacement{Architecture: "amd64", TaintKey: "lab.example/worker", TaintValue: "media", ValuesPrefix: []string{"server", "pod"}}
	selector := map[string]string{core.LabelArchStable: r.Architecture}
	pod := core.PodSpec{NodeSelector: selector, Tolerations: []core.Toleration{{Key: r.TaintKey, Value: r.TaintValue, Effect: core.TaintEffectNoSchedule, Operator: core.TolerationOpEqual}}}
	values := map[string]any{"server": map[string]any{"enabled": true}}
	if !r.apply(values, pod, []string{"amd64"}) || values["nodeSelector"] != nil || values["server"].(map[string]any)["pod"].(map[string]any)["nodeSelector"] == nil {
		t.Fatal("nested upstream paths")
	}
	if r.apply(values, pod, []string{"amd64"}) {
		t.Fatal("overwrite")
	}
	for _, path := range [][]string{{"__proto__"}, {"constructor"}, {"server.pod"}, {"a", ""}, {"server", "enabled"}, {"nodeSelector"}} {
		r.ValuesPrefix = path
		if r.apply(values, pod, []string{"amd64"}) {
			t.Fatal(path)
		}
	}
}
