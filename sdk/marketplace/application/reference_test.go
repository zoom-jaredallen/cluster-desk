package application

import "testing"

func TestPublicChartReference(t *testing.T) {
	template, err := Parse(example(t))
	if err != nil {
		t.Fatal(err)
	}
	p := template.Spec.Deployment.Profiles[0]
	f := p.Configuration.Inputs[0]
	ref := PublicReference(template, "10.11.0", map[string]any{"persistence": map[string]any{"config": map[string]any{"existingClaim": ""}, "media": map[string]any{"existingClaim": "private"}}})
	if len(ref.Defaults[p.ID]) != 1 || ref.PublicDefault(p.ID, f) != `""` {
		t.Fatal(ref)
	}
	for _, bad := range []string{`"private"`, `{}`, `[]`, `1`, `null`} {
		ref.Defaults[p.ID][f.ID] = bad
		if ref.PublicDefault(p.ID, f) != "" {
			t.Errorf("leaked %s", bad)
		}
	}
	f.Type = "enum"
	f.Choices = []string{"Low"}
	for _, value := range []string{`"Low"`, `"High"`, `true`} {
		ref.Defaults[p.ID][f.ID] = value
		if (ref.PublicDefault(p.ID, f) != "") != (value == `"Low"`) {
			t.Errorf("wrong enum result %s", value)
		}
	}
}
