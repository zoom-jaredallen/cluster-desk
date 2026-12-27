package app

import (
	"encoding/json"
	"reflect"
	"testing"

	core "k8s.io/api/core/v1"
)

func TestConfigConsumers(t *testing.T) {
	var spec core.PodSpec
	err := json.Unmarshal([]byte(`{
	  "imagePullSecrets":[{"name":"pull"}],
	  "initContainers":[{"name":"init","envFrom":[{"configMapRef":{"name":"settings","optional":true}}]}],
	  "containers":[{"name":"web","env":[{"name":"TOKEN","valueFrom":{"secretKeyRef":{"name":"shared","key":"token"}}},{"name":"PRIVATE","value":"private-sentinel"}],
	  "volumeMounts":[{"name":"mounted","mountPath":"/etc","subPath":"config"}]}],
	  "volumes":[{"name":"mounted","projected":{"sources":[{"secret":{"name":"shared","optional":true}},{"configMap":{"name":"settings"}}]}},
	             {"name":"ordinary","secret":{"secretName":"mounted-secret"}}]
	}`), &spec)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, use := range collectConfigRefs(spec) {
		got[use.Configuration.Name+"/"+use.Source+"/"+use.Container] = use.Effect
	}
	want := map[string]string{
		"pull/imagePull/": "future", "settings/envFrom/init": "restart", "shared/env/web": "restart",
		"shared/subPath/web": "restart", "settings/subPath/web": "restart", "mounted-secret/volume/": "refresh",
	}
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("uses = %#v, want %#v", got, want)
	}
}
