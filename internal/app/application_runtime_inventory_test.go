package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

// A missing archive can still be materialising. Losing a previously pinned
// object is drift, and inspecting a new UID must never rewrite the input pins.
func TestPrivateInventoryStopsBeforeWorkloads(t *testing.T) {
	const chart = "ConfigMap/chart-content-media"
	for _, tc := range []struct{ mode, state, detail string }{
		{"secret", "investigate", "Secret/keys"},
		{"claim", "investigate", "PersistentVolumeClaim/data"},
		{"creating", "reconciling", ""},
		{"removed", "investigate", chart},
		{"archive", "investigate", chart},
		{"verified", "investigate", "unrecognised/object"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			rec := applicationRecord{Scope: applicationScope{Namespace: "lab"}, Operation: client.ApplicationOperation{State: "reconciling", Name: "media", UID: "release"}, UIDs: map[string]string{}, Objects: []string{"unrecognised/object"}, ArchiveDigest: "sha256:" + deskDigest([]byte("chart"))}
			switch tc.mode {
			case "secret":
				rec.Attachments = map[string]applicationAttachment{"auth": {Kind: "Secret", Name: "keys", UID: "original", Revision: "1", Keys: []string{"key"}}}
			case "claim":
				rec.ClaimUIDs = map[string]string{"data": "original"}
			case "removed":
				rec.UIDs[chart] = "original"
			case "archive":
				rec.ArchiveDigest = "sha256:" + deskDigest([]byte("different"))
			}
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				const ns = "/api/v1/namespaces/lab/"
				switch r.Method + " " + r.URL.Path {
				case "GET " + ns + "secrets/keys":
					fmt.Fprint(w, `{"metadata":{"name":"keys","uid":"different","namespace":"lab","resourceVersion":"1"},"type":"Opaque","immutable":true,"data":{"key":"eA=="}}`)
				case "GET " + ns + "persistentvolumeclaims/data":
					fmt.Fprint(w, `{"metadata":{"uid":"different"},"status":{"phase":"Bound"}}`)
				case "GET " + ns + "configmaps/chart-content-media":
					if tc.mode == "removed" || tc.mode == "creating" {
						w.WriteHeader(404)
						fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","reason":"NotFound","code":404}`)
						return
					}
					fmt.Fprint(w, `{"metadata":{"namespace":"lab","name":"chart-content-media","uid":"cm","ownerReferences":[{"apiVersion":"helm.cattle.io/v1","kind":"HelmChart","name":"media","uid":"release"}]},"data":{"media.tgz.base64":"Y2hhcnQ="}}`)
				default:
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
					w.WriteHeader(500)
				}
			}))
			defer upstream.Close()
			got, err := observePrivateInventory(t.Context(), kube.NewClients(upstream.URL, upstream.Client()), rec, nil)
			if err != nil || got.Operation.State != tc.state || !strings.Contains(got.Operation.NextCheck, tc.detail) {
				t.Fatalf("state=%s next=%q err=%v", got.Operation.State, got.Operation.NextCheck, err)
			}
			if tc.mode == "verified" && (got.UIDs[chart] != "cm" || rec.UIDs[chart] != "") {
				t.Fatal("new evidence must remain separate from journal pins")
			}
		})
	}
}
