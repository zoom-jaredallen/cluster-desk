package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestManifestGuard(t *testing.T) {
	before := "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: desk\nspec:\n  template:\n    spec:\n      containers:\n      - name: cluster-desk\n        image: repo@old\n        env:\n        - name: CLUSTERDESK_UPDATE_IMAGE\n          value: old\n"
	after := strings.ReplaceAll(before, "old", "new")
	g := guard{"desk", "lab", "repo", "old", "new", before}
	if _, e := g.Run(bytes.NewBufferString(after)); e != nil {
		t.Fatal(e)
	}
	for _, bad := range []string{before, after + "      hostNetwork: true\n", after + "---\nkind: Secret\nmetadata: {name: x}\n", strings.ReplaceAll(after, "repo", "evil"), after + "---\n" + after} {
		if _, e := g.Run(bytes.NewBufferString(bad)); e == nil {
			t.Fatal("accepted changed scope")
		}
	}
}
