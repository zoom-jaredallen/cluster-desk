package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestStackReferenceEvidence(t *testing.T) {
	for _, tc := range []struct {
		name string
		kind core.SecretType
		pull bool
		key  string
		want int
	}{
		{"shared", core.SecretTypeDockerConfigJson, true, "user", 200},
		{"missing", core.SecretTypeDockerConfigJson, true, "missing", 422},
		{"unusable pull", core.SecretTypeOpaque, true, "user", 422},
		{"service account", core.SecretTypeServiceAccountToken, false, "user", 422},
		{"ordinary reference", core.SecretTypeOpaque, false, "user", 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var secrets, configs atomic.Int32
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				m := meta.ObjectMeta{Name: "one", Namespace: "lab", UID: "first", ResourceVersion: "2"}
				switch r.URL.Path {
				case "/api/v1/namespaces/lab/secrets/one":
					secrets.Add(1)
					json.NewEncoder(w).Encode(core.Secret{ObjectMeta: m, Type: tc.kind, Data: map[string][]byte{"user": []byte("fixture-secret"), core.DockerConfigJsonKey: []byte("{}")}})
				case "/api/v1/namespaces/lab/configmaps/one":
					configs.Add(1)
					json.NewEncoder(w).Encode(core.ConfigMap{ObjectMeta: m, Data: map[string]string{"user": "fixture-config"}})
				default:
					t.Errorf("unexpected request to %s", r.URL.Path)
					w.WriteHeader(400)
				}
			}))
			defer up.Close()
			api, err := kube.NewClients(up.URL, up.Client()).CoreV1()
			if err != nil {
				t.Fatal(err)
			}
			q := stackRequest{workloadRequest: workloadRequest{ctx: t.Context(), ns: "lab"}, core: api, permissions: map[string]bool{"/secrets/get/one": true, "/configmaps/get/one": true}}
			q.run.Bindings = map[string]string{}
			d := &client.ImageDeploymentDraftV1{Environment: []client.ImageEnvironmentRef{
				{Kind: "Secret", Source: "one", Key: "user"}, {Kind: "ConfigMap", Source: "one", Key: "user"}, {Kind: "Secret", Source: "one", Key: tc.key},
			}}
			if tc.pull {
				d.PullSecret = "one"
			}
			q.run.Draft.Components = []client.ComponentSpec{{Deployment: d}, {Deployment: d}}
			err = q.references()
			if stackStatus(err) != tc.want || secrets.Load() != 1 || configs.Load() > 1 || (tc.want == 200 && (configs.Load() != 1 || len(q.evidence) != 2)) {
				t.Fatalf("status %d, secrets %d configs %d", stackStatus(err), secrets.Load(), configs.Load())
			}
			wire, _ := json.Marshal(q.run)
			if strings.Contains(fmt.Sprint(string(wire), q.evidence, err), "fixture-") {
				t.Fatal("retained a reference value")
			}
		})
	}
}
