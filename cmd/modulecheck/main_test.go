package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestModulecheckTrustOnly(t *testing.T) {
	var out, diagnostic bytes.Buffer
	args := []string{"-public-key", "../../examples/module-trust/example.pem"}
	if code := run(args, &out, &diagnostic); code != 0 || !strings.Contains(out.String(), "workloads") {
		t.Fatalf("trust-only validation failed: exit %d %s", code, diagnostic.String())
	}
	if code := run(nil, &out, &diagnostic); code != 2 {
		t.Fatalf("missing public key: got exit %d, want 2", code)
	}
}
