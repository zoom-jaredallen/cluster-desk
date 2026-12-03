package client

import (
	"encoding/json"
	"testing"
)

func TestAdministrationClear(t *testing.T) {
	change := VMAdministrationChange{ResourceVersion: "42"}
	check := func(want string) {
		t.Helper()
		got, err := json.Marshal(change)
		if err != nil || string(got) != want {
			t.Fatalf("got %s (%v), want %s", got, err, want)
		}
	}
	check(`{"resourceVersion":"42"}`)
	empty := ""
	change.PriorityClassName = &empty
	change.Labels = map[string]string{}
	change.Annotations = map[string]string{}
	check(`{"resourceVersion":"42","priorityClassName":"","labels":{},"annotations":{}}`)
}
