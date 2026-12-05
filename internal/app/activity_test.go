package app

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStorageActivity(t *testing.T) {
	s := &Server{Mode: "local", Activity: &Activity{}}
	r := httptest.NewRequest("POST", "/", nil)
	name := "pvc-" + strings.Repeat("a", 64)
	const route = "POST /api/v1/storage/volumes/change"
	s.audit(&activityWriter{ResponseWriter: httptest.NewRecorder(), resource: name, action: "apply", storageOperation: "retain"}, r, route)
	if e := s.Activity.list("", true)[0]; e.Action != route+"/retain/apply" || e.Resource != name {
		t.Fatal(e)
	}
	s.audit(&activityWriter{ResponseWriter: httptest.NewRecorder(), resource: "invalid/path", action: "review", storageOperation: "unknown-sensitive-input"}, r, route)
	if e := s.Activity.list("", true)[0]; e.Action != route+"/review" || e.Resource != "" {
		t.Fatal(e)
	}
	if validRouteName("GET /api/v1/vms/{name}", name) || validRouteName(route, "../bad") {
		t.Fatal("invalid name accepted")
	}
}
