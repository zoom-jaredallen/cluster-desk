package modules

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSignedPackageAndTampering(t *testing.T) {
	trust := "../../examples/module-trust/example.pem"
	dir := t.TempDir()
	for _, suffix := range []string{"", ".sig"} {
		data, err := os.ReadFile("../../examples/modules/backups.json" + suffix)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, "backups.json"+suffix), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := NewVerified(dir, trust); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "backups.json")
	data, _ := os.ReadFile(p)
	if err := os.WriteFile(p, append(data, ' '), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewVerified(dir, trust); err == nil {
		t.Fatal("accepted modified bytes")
	}
	if err := os.Remove(p + ".sig"); err != nil {
		t.Fatal(err)
	}
	if _, err := NewVerified(dir, trust); err == nil {
		t.Fatal("accepted unsigned bytes")
	}
}
func TestSchemaFieldSet(t *testing.T) {
	var schema struct {
		Properties struct {
			Resources struct {
				Items struct {
					Properties struct {
						Columns struct{ AdditionalProperties struct{ Enum []string } }
					}
				}
			}
		}
	}
	for _, v := range []string{"v1", "v2"} {
		t.Run(v, func(t *testing.T) {
			data, err := os.ReadFile("../../api/module-" + v + ".schema.json")
			if err != nil {
				t.Fatal(err)
			}
			if err = json.Unmarshal(data, &schema); err != nil {
				t.Fatal(err)
			}
			paths := schema.Properties.Resources.Items.Properties.Columns.AdditionalProperties.Enum
			if len(paths) != len(fields) {
				t.Fatal("schema field count differs from server")
			}
			for _, p := range paths {
				if fields[p] == nil {
					t.Errorf("unrecognized schema path %s", p)
				}
			}
		})
	}
}
func TestWorkloadRolloutAndOwner(t *testing.T) {
	var obj resourceObject
	err := json.NewDecoder(strings.NewReader(`{"metadata":{"generation":3,"ownerReferences":[{"kind":"Deployment","name":"api","controller":true}]},"spec":{"replicas":2},"status":{"observedGeneration":3,"readyReplicas":2,"updatedReplicas":1}}`)).Decode(&obj)
	if err != nil {
		t.Fatal(err)
	}
	status, _ := summarize(builtins()["workloads"].resources[0], obj, nil)
	if status != "Updating" || fields["metadata.controller"](obj) != "Deployment/api" {
		t.Fatal(status)
	}
	obj.Status.ObservedGeneration = nil
	obj.Status.UpdatedReplicas = nil
	status, _ = summarize(builtins()["workloads"].resources[0], obj, nil)
	if status != "Ready" {
		t.Fatal(status)
	}
}
