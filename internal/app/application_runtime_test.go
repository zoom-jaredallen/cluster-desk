package app

import (
	"bytes"
	"testing"
)

func TestApplicationRuntimeFingerprint(t *testing.T) {
	f := applicationFixture(t)
	hashes, err := runtimeFingerprints(f.render)
	if err != nil || len(hashes) != 3 {
		t.Fatal("private inventory", err)
	}
	for _, test := range []struct{ before, after, object string }{
		{"readOnly: true", "readOnly: false", "Deployment/test"},
		{"ClusterIP", "NodePort", "Service/test"},
		{"Token: false", "Token: true", "ServiceAccount/test"},
	} {
		changed, err := runtimeFingerprints(bytes.ReplaceAll(f.render, []byte(test.before), []byte(test.after)))
		if err != nil || hashes[test.object] == changed[test.object] {
			t.Fatal("missed drift", test.object)
		}
	}
}
