package app

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	apps "k8s.io/api/apps/v1"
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
		"shared/subPath/web": "manual", "settings/subPath/web": "manual", "mounted-secret/volume/": "refresh",
	}
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("uses = %#v, want %#v", got, want)
	}
}

func TestConfigProjectedMountAttribution(t *testing.T) {
	var spec core.PodSpec
	if err := json.Unmarshal([]byte(`{
	  "containers":[{"name":"only-alpha","volumeMounts":[{"name":"both","subPath":"a"}]},
		{"name":"whole","volumeMounts":[{"name":"both"}]},
		{"name":"dynamic","volumeMounts":[{"name":"both","subPathExpr":"$(PART)"}]},
		{"name":"nested","volumeMounts":[{"name":"both","subPath":"dir"}]},
		{"name":"direct","volumeMounts":[{"name":"one","subPath":"a"}]}],
	  "volumes":[{"name":"both","projected":{"sources":[
		{"configMap":{"name":"alpha","items":[{"key":"x","path":"a"},{"key":"y","path":"dir/b"}]}},
		{"secret":{"name":"bravo","items":[{"key":"secret","path":"ab"}]}}]}},
		{"name":"one","configMap":{"name":"plain"}}]
	}`), &spec); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, use := range collectConfigRefs(spec) {
		got[use.Configuration.Name+"/"+use.Source+"/"+use.Container] = use.Effect
	}
	want := map[string]string{
		"alpha/subPath/only-alpha": "restart", "alpha/projected/whole": "refresh",
		"alpha/subPath/dynamic": "manual", "alpha/subPath/nested": "restart",
		"bravo/projected/whole": "refresh", "bravo/subPath/dynamic": "manual",
		"plain/subPath/direct": "restart",
	}
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("mounts = %#v, want %#v", got, want)
	}
}

func TestConfigProjectedOverlap(t *testing.T) {
	projected := &core.ProjectedVolumeSource{Sources: []core.VolumeProjection{
		{Secret: &core.SecretProjection{Items: []core.KeyToPath{{Key: "key", Path: "same"}}}},
		{ConfigMap: &core.ConfigMapProjection{Items: []core.KeyToPath{{Key: "setting", Path: "same"}}}},
	}}
	owners := projectedPathCounts(projected)
	if got := subPathEffect("same", projected.Sources[0].Secret.Items, owners); got != "manual" {
		t.Fatalf("ambiguous projected source got %q", got)
	}
	uses := []configUse{{Effect: "refresh"}, {Effect: "manual"}}
	if got := configUseState(uses); got != "manual" {
		t.Fatalf("ambiguous and directory state = %q", got)
	}
	if got := configUseState(append(uses, configUse{Effect: "restart"})); got != "restart" {
		t.Fatalf("explicit consumer state = %q", got)
	}
}

func TestConfigFutureUseReason(t *testing.T) {
	uses := []configUse{{Source: "imagePull", Effect: "future"}}
	for _, tc := range []struct {
		kind     string
		count    int32
		expected string
	}{
		{"CronJob", 0, "scheduled Jobs"},
		{"Deployment", 0, "New replicas"},
		{"Deployment", 2, "image pulls"},
	} {
		d := &apps.Deployment{Spec: apps.DeploymentSpec{Replicas: &tc.count}}
		row := configConsumerSummary(configWorkload{kind: tc.kind, deployment: d}, uses, true)
		if row.State != "future" || row.Eligible || !strings.Contains(row.Reason, tc.expected) {
			t.Errorf("%s with %d replicas: %s", tc.kind, tc.count, row.Reason)
		}
	}
}
