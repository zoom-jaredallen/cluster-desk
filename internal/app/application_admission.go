package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"maps"

	"clusterdesk.local/clusterdesk/internal/kube"
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	kyaml "k8s.io/apimachinery/pkg/util/yaml"
	"sigs.k8s.io/yaml"
)

// Submit each reviewed object separately. A HelmChart dry run never causes
// admission of the children. This preflight runs as the caller, so the
// observer must still check the actual controller-owned inventory.
func admitApplication(ctx context.Context, k *kube.Clients, rec applicationRecord, spec map[string]any, render []byte) error {
	changed := kube.E(409, "Admission changed the reviewed application. Check the namespace policies.")
	unavailable := kube.E(503, "Cannot verify application admission. Retry after checking API access.")
	d, err := k.Dynamic()
	if err != nil {
		return unavailable
	}
	ns := rec.Scope.Namespace
	check := func(gvr schema.GroupVersionResource, obj *u.Unstructured) (*u.Unstructured, error) {
		got, err := d.Resource(gvr).Namespace(ns).Create(ctx, obj, meta.CreateOptions{DryRun: []string{meta.DryRunAll}, FieldValidation: "Strict"})
		if err != nil {
			if applicationDiscoveryFailure(err).State == a.Denied {
				return nil, kube.E(403, "Admission denied. Check installation permissions and namespace policies.")
			}
			return nil, unavailable
		}
		if got.GetName() != obj.GetName() || got.GetNamespace() != ns || got.GroupVersionKind() != obj.GroupVersionKind() || got.GetDeletionTimestamp() != nil ||
			!maps.Equal(got.GetLabels(), obj.GetLabels()) || !maps.Equal(got.GetAnnotations(), obj.GetAnnotations()) || len(got.GetOwnerReferences()) != 0 || len(got.GetFinalizers()) != 0 {
			return nil, changed
		}
		return got, nil
	}
	resources := map[string]schema.GroupVersionResource{
		"batch/v1/CronJob":    {Group: "batch", Version: "v1", Resource: "cronjobs"},
		"v1/ConfigMap":        {Version: "v1", Resource: "configmaps"},
		"v1/ServiceAccount":   {Version: "v1", Resource: "serviceaccounts"},
		"v1/Service":          {Version: "v1", Resource: "services"},
		"apps/v1/Deployment":  {Group: "apps", Version: "v1", Resource: "deployments"},
		"apps/v1/StatefulSet": {Group: "apps", Version: "v1", Resource: "statefulsets"},
	}
	if rec.Flux != nil && rec.Flux.Git || len(rec.Fingerprints) == 0 || rec.SpecDigest != a.Digest(spec) {
		return changed
	}
	remaining := maps.Clone(rec.Fingerprints)
	reader := kyaml.NewYAMLReader(bufio.NewReader(bytes.NewReader(render)))
	for {
		raw, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return changed
		}
		if len(bytes.TrimSpace(raw)) == 0 {
			continue
		}
		data, err := yaml.YAMLToJSONStrict(raw)
		var obj u.Unstructured
		if err != nil || json.Unmarshal(data, &obj) != nil {
			return changed
		}
		gvr, ok := resources[obj.GetAPIVersion()+"/"+obj.GetKind()]
		id := obj.GetKind() + "/" + obj.GetName()
		if !ok || remaining[id] == "" || obj.GetNamespace() != "" && obj.GetNamespace() != ns {
			return changed
		}
		obj.SetNamespace(ns)
		labels := obj.GetLabels()
		if labels == nil {
			labels = map[string]string{}
		}
		labels["app.kubernetes.io/managed-by"] = "Helm"
		obj.SetLabels(labels)
		obj.SetAnnotations(map[string]string{"meta.helm.sh/release-name": rec.Operation.Name, "meta.helm.sh/release-namespace": ns})
		got, err := check(gvr, &obj)
		if err != nil {
			return err
		}
		b, err := json.Marshal(got)
		if err != nil {
			return changed
		}
		fp, err := runtimeFingerprints(b)
		if err != nil || fp[id] != remaining[id] {
			return changed
		}
		delete(remaining, id)
	}
	if len(remaining) != 0 {
		return changed
	}
	owner, err := check(rec.resource(), controllerObject(rec, spec))
	if err != nil {
		return err
	}
	if a.Digest(owner.Object["spec"]) != rec.SpecDigest {
		return changed
	}
	return nil
}
