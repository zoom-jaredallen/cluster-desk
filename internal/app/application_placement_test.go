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
