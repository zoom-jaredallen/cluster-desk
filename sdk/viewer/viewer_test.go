package viewer_test

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"

	"testing"

	"clusterdesk.local/clusterdesk/sdk/viewer"
)

func widgets() viewer.Manifest {
	return viewer.Manifest{APIVersion: viewer.APIVersion, Name: "lab-widgets", Version: "1.0.0", Resources: []viewer.Resource{{
		Group: "example.org", Version: "v1", Resource: "widgets", Kind: "Widget",
		Columns: map[string]string{"Phase": "status.phase"},
	}}}
}

func ExampleInspect() {
	data, err := viewer.Encode(widgets())
	if err != nil {
		panic(err)
	}
	report, err := viewer.Inspect(data)
	if err != nil {
		panic(err)
	}
	first := report.Requirements[0]
	fmt.Println(first.Verb, first.Resource, first.Scope, report.ClusterAccess)
	// Output: list widgets namespaced unknown
}

func TestPreviewUsesHostProjection(t *testing.T) {
	data, err := viewer.Encode(widgets())
	if err != nil {
		t.Fatal(err)
	}
	report, err := viewer.Inspect(data)
	if err != nil || report.Name != "lab-widgets" || len(report.SHA256) != 64 || report.ClusterAccess != "unknown" || len(report.Requirements) != 1 {
		t.Fatalf("inspect: %+v %v", report, err)
	}
	got, err := viewer.Preview(data, []byte(`[{"apiVersion":"example.org/v1","kind":"Widget","metadata":{"name":"one","namespace":"lab","annotations":{"ignored":"omit"}},"status":{"phase":"Active","message":"omit"}}]`))
	if err != nil || len(got.Items) != 1 || got.Items[0].Fields["Phase"] != "Active" {
		t.Fatalf("preview: %+v %v", got, err)
	}
	wire, _ := json.Marshal(got)
	if bytes.Contains(wire, []byte("omit")) {
		t.Fatal("projection leaked data")
	}
	if _, err := viewer.Preview(data, []byte(`[{"kind":"Secret"}]`)); err == nil {
		t.Fatal("accepted unrelated sample")
	}
	if _, err := viewer.Inspect(bytes.Replace(data, []byte(`"name":`), []byte(`"name":"lab","name":`), 1)); err == nil {
		t.Fatal("accepted duplicate key")
	}
	m := widgets()
	m.Resources[0].Columns["Phase"] = "status.message"
	if _, err := viewer.Encode(m); err == nil {
		t.Fatal("accepted arbitrary field")
	}
}

func TestSignForHost(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	privBytes := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	key, err = viewer.ParsePrivateKey(privBytes)
	if err != nil {
		t.Fatal(err)
	}
	der, err = x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	pubBytes := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})
	pub, err = viewer.ParsePublicKey(pubBytes)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := viewer.Encode(widgets())
	sig, err := viewer.Sign(data, key)
	if err != nil {
		t.Fatal(err)
	}
	if err := viewer.Verify(data, sig, pub); err != nil {
		t.Fatal(err)
	}
	if viewer.Verify(append(data, ' '), sig, pub) == nil || viewer.Verify(data, sig, nil) == nil {
		t.Fatal("invalid signature accepted")
	}
	if _, err := viewer.Sign(data, key[:15]); err == nil {
		t.Fatal("accepted truncated private key")
	}
	if _, err := viewer.Sign([]byte("{}"), key); err == nil {
		t.Fatal("signed invalid manifest")
	}
	if viewer.Verify([]byte("{}"), base64.StdEncoding.EncodeToString(ed25519.Sign(key, []byte("{}"))), pub) == nil {
		t.Fatal("signature bypassed manifest checks")
	}
	if _, err := viewer.ParsePublicKey(privBytes); err == nil {
		t.Fatal("accepted private as public")
	}
	if _, err := viewer.ParsePrivateKey(append(privBytes, privBytes...)); err == nil {
		t.Fatal("accepted concatenated keys")
	}
}

func TestListKindChangesEnvelopeOnly(t *testing.T) {
	m := widgets()
	ordinary, err := viewer.Encode(m)
	if err != nil || bytes.Contains(ordinary, []byte("listKind")) {
		t.Fatalf("default manifest changed: %v", err)
	}
	for _, kind := range []string{"WidgetCollection", "widgetCollection"} {
		t.Run(kind, func(t *testing.T) {
			m.Resources[0].ListKind = kind
			wire, err := viewer.Encode(m)
			if err != nil {
				t.Fatal(err)
			}
			var decoded viewer.Manifest
			if err := json.Unmarshal(wire, &decoded); err != nil || decoded.Resources[0].ListKind != kind {
				t.Fatalf("lost explicit list kind: %v", err)
			}
			report, err := viewer.Inspect(wire)
			want := viewer.Requirement{Group: "example.org", Version: "v1", Resource: "widgets",
				Kind: "Widget", Scope: "namespaced", Verb: "list"}
			if err != nil || len(report.Requirements) != 1 || report.Requirements[0] != want {
				t.Fatalf("unexpected permissions: %+v, %v", report.Requirements, err)
			}
		})
	}
}
