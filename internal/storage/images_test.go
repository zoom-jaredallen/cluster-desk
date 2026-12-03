package storage

import (
	"strings"
	"testing"
)

func TestImageSource(t *testing.T) {
	for _, tc := range []struct {
		kind, url string
		ok        bool
	}{
		{"registry", "docker://registry.example:5000/org/os@sha256:" + strings.Repeat("a", 64), true},
		{"registry", "docker://registry.example/os:release", true},
		{"http", "http://images.example:8080/disk.qcow2", true},
		{"registry", "docker://registry.example/os", false},
		{"registry", "docker://registry.example/os@sha256:abc", false},
		{"registry", "docker://user:password@registry.example/os:latest", false},
		{"http", "https://example.org/img?signature=private", false},
		{"http", "https://example.org/img#fragment", false},
		{"http", "https://example.org:90000/img", false},
		{"http", "file:///tmp/image", false},
		{"http", "https://example.org", false},
		{"registry", "https://example.org/img", false},
	} {
		_, err := imageSource(tc.kind, tc.url)
		if (err == nil) != tc.ok {
			t.Errorf("unexpected result for %s source", tc.kind)
		}
	}
}
