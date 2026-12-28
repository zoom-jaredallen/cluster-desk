package app

import (
	"reflect"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
)

func TestStackRoundTrip(t *testing.T) {
	t.Run("M7-F17-B/portable Kubernetes YAML", func(t *testing.T) {
		raw := []byte(`name: fieldnotes
services:
  web:
    image: web:2.3.4
    ports: [8080]
    depends_on: [db]
  db:
    image: db:16.4.1
    environment: [PASSWORD]
    volumes: [data:/data:ro]
volumes:
  data:
`)
		d, _, err := parseStack(raw)
		if err != nil {
			t.Fatal(err)
		}
		d.Namespace = "garden"
		d.Components[0].Deployment.Namespace = "garden"
		d.Components[1].Deployment.Namespace = "garden"
		d.Components[1].Deployment.Environment[0] = client.ImageEnvironmentRef{Name: "PASSWORD", Kind: "Secret", Source: "db-auth", Key: "password"}
		d.Volumes[0] = client.StackVolume{Slot: "data", Claim: "data-one", Create: true, Size: "1Gi", StorageClass: "local-path"}
		doc, err := stackYAML(d)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range []string{"apiVersion: apps/v1", "kind: Deployment", "kind: Service", "kind: PersistentVolumeClaim", "claimName: data-one"} {
			if !strings.Contains(doc, s) {
				t.Fatalf("missing Kubernetes semantics %q", s)
			}
		}
		round, err := parseStackYAML(doc, "garden")
		if err != nil || !reflect.DeepEqual(round, d) {
			t.Fatalf("round trip changed the draft: %#v, %v", round, err)
		}
		changed, err := parseStackYAML(strings.Replace(doc, "replicas: 1", "replicas: 2", 1), "garden")
		if err != nil || changed.Components[0].Deployment.Replicas != 2 || changed.Components[0].Id != "web" {
			t.Fatalf("replica edit lost component identity: %#v, %v", changed, err)
		}
		if _, err := parseStackYAML(strings.Replace(doc, "containers:", "hostNetwork: true\n      containers:", 1), "garden"); err == nil {
			t.Fatal("accepted a direct host-network change")
		}
	})
	t.Run("M7-F17-B/cycle and duplicate identities", func(t *testing.T) {
		a := client.ComponentSpec{Id: "a", Name: "web", DependsOn: []string{"b"}}
		b := client.ComponentSpec{Id: "b", Name: "db", DependsOn: []string{"a"}}
		d := stackDraft{Components: []client.ComponentSpec{a, b}}
		if _, err := stackOrder(d); err == nil {
			t.Fatal("accepted a dependency cycle")
		}
		d.Components[1].DependsOn, d.Components[1].Name = nil, "web"
		if _, err := stackOrder(d); err == nil {
			t.Fatal("accepted a duplicate workload name")
		}
	})
}
