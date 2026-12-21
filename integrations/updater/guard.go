package main

import (
	"bytes"
	"errors"
	"io"
	"reflect"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/yaml"
)

var blocked = errors.New("release outside approved profile")

type guard struct{ name, namespace, repository, before, after, manifest string }

// Compare both full renders. Only the chart label, index pin and its status
// projection may change. Even an otherwise legitimate new resource needs review.
func (g guard) normalize(src, digest string) (map[string]any, error) {
	docs := map[string]any{}
	dec := yaml.NewYAMLOrJSONDecoder(strings.NewReader(src), 4096)
	for {
		var o unstructured.Unstructured
		err := dec.Decode(&o)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if len(o.Object) == 0 {
			continue
		}
		k := o.GetKind()
		if docs[k] != nil || o.GetNamespace() != "" && o.GetNamespace() != g.namespace || o.GetName() != g.name && !(k == "PersistentVolumeClaim" && o.GetName() == g.name+"-data") {
			return nil, blocked
		}
		labels := o.GetLabels()
		delete(labels, "helm.sh/chart")
		if labels != nil {
			o.SetLabels(labels)
		}
		switch k {
		case "Service", "ServiceAccount", "PersistentVolumeClaim", "NetworkPolicy":
		case "Deployment":
			path := []string{"spec", "template", "spec", "containers"}
			cs, ok, e := unstructured.NestedSlice(o.Object, path...)
			if e != nil || !ok || len(cs) != 1 {
				return nil, blocked
			}
			c, ok := cs[0].(map[string]any)
			if !ok || c["name"] != "cluster-desk" || c["image"] != g.repository+"@"+digest {
				return nil, blocked
			}
			c["image"] = "pinned"
			env, _ := c["env"].([]any)
			found := false
			for _, v := range env {
				m, ok := v.(map[string]any)
				if !ok {
					return nil, blocked
				}
				if m["name"] == "CLUSTERDESK_UPDATE_IMAGE" {
					if found || m["value"] != digest {
						return nil, blocked
					}
					found = true
					m["value"] = "pinned"
				}
			}
			if !found {
				return nil, blocked
			}
			if e = unstructured.SetNestedSlice(o.Object, cs, path...); e != nil {
				return nil, e
			}
		default:
			return nil, blocked
		}
		docs[k] = o.Object
	}
	if docs["Deployment"] == nil {
		return nil, blocked
	}
	return docs, nil
}
func (g guard) Run(buf *bytes.Buffer) (*bytes.Buffer, error) {
	a, e := g.normalize(g.manifest, g.before)
	if e != nil {
		return nil, e
	}
	b, e := g.normalize(buf.String(), g.after)
	if e != nil || !reflect.DeepEqual(a, b) {
		return nil, blocked
	}
	return buf, nil
}
