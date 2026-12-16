package application

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPresetScope(t *testing.T) {
	tpl, err := Parse(example(t))
	if err != nil {
		t.Fatal(err)
	}
	p := &tpl.Spec.Deployment.Profiles[0]
	p.Configuration.Inputs = append(p.Configuration.Inputs, Input{ID: "captions", Type: "boolean", Label: "Captions", Help: "Enable captions", ValuesPath: []string{"player", "captions"}})
	origin := Intent{Cluster: "private", Namespace: "source", Release: "installed", Profile: p.ID, Answers: map[string]any{"media": "library", "config": "original", "captions": true, "password": "secret"}, Audiences: map[string]string{"web": "lan"}}
	pin := Digest("reviewed-package")
	saved, err := SavePreferences(tpl, pin, origin, []string{"captions"})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(saved)
	for _, v := range []string{"private", "source", "installed", "library", "original", "secret", "lan", "password"} {
		if strings.Contains(string(b), v) {
			t.Fatal("leaked", v)
		}
	}
	restored, err := RestorePreferences(tpl, pin, b, "other", "destination", "fresh")
	if err != nil || restored.Namespace != "destination" || len(restored.Answers) != 1 || restored.Answers["captions"] != true || len(restored.Audiences) > 0 {
		t.Fatal(err, restored)
	}
	if _, err = RestorePreferences(tpl, Digest("different"), b, "other", "destination", "fresh"); err == nil {
		t.Fatal("wrong pin accepted")
	}
	saved.Settings["media"] = "library"
	raw, _ := json.Marshal(saved)
	if _, err = RestorePreferences(tpl, pin, raw, "other", "destination", "fresh"); err == nil {
		t.Fatal("injected reference accepted")
	}
}
