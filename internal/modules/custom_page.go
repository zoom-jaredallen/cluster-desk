package modules

import (
	"context"

	"clusterdesk.local/clusterdesk/internal/kube"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

type resourcePage struct {
	Metadata struct{ Continue string }
	Items    []resourceObject
}

func listPage(ctx context.Context, c *kube.Clients, res resource, custom bool, namespace, cursor string) (resourcePage, error) {
	const limit = 100
	var page resourcePage
	if !custom {
		err := c.ListPage(ctx, res.gvr(), namespace, cursor, limit, &page)
		return page, err
	}
	api, err := c.Dynamic()
	if err != nil {
		return page, err
	}
	objects, err := api.Resource(res.gvr()).Namespace(namespace).List(ctx, metav1.ListOptions{Limit: limit, Continue: cursor})
	if err != nil {
		return page, kube.SDKError(err)
	}
	page.Metadata.Continue = objects.GetContinue()
	for _, item := range objects.Items {
		page.Items = append(page.Items, customObject(item))
	}
	return page, nil
}

// Custom schemas may use case-distinct keys or unrelated types at familiar
// paths. Read exact keys. A missing or differently typed value is unavailable.
// Decoding the whole object into a Go struct would fold case and could expose
// an undeclared field. Only the selected columns leave the module reader.
func customObject(item unstructured.Unstructured) resourceObject {
	var o resourceObject
	o.Metadata.Name = item.GetName()
	o.Metadata.Namespace = item.GetNamespace()
	o.Metadata.UID = string(item.GetUID())
	o.Metadata.Generation = item.GetGeneration()
	text := func(path ...string) string {
		value, _, _ := unstructured.NestedString(item.Object, path...)
		return value
	}
	integer := func(path ...string) *int64 {
		value, found, err := unstructured.NestedInt64(item.Object, path...)
		if err != nil || !found {
			return nil
		}
		return &value
	}
	o.Metadata.CreationTimestamp = text("metadata", "creationTimestamp")
	o.Spec.Interval = text("spec", "interval")
	o.Spec.IssuerRef.Name = text("spec", "issuerRef", "name")
	o.Spec.Replicas = integer("spec", "replicas")
	o.Status.Phase = text("status", "phase")
	o.Status.NotAfter = text("status", "notAfter")
	o.Status.RenewalTime = text("status", "renewalTime")
	o.Status.LastAppliedRevision = text("status", "lastAppliedRevision")
	o.Status.CurrentRevision = text("status", "currentRevision")
	o.Status.UpdateRevision = text("status", "updateRevision")
	o.Status.UpdatedReplicas = integer("status", "updatedReplicas")
	o.Status.ReadyReplicas = integer("status", "readyReplicas")
	o.Status.ObservedGeneration = integer("status", "observedGeneration")
	for _, ref := range objectRows(item.Object, "metadata", "ownerReferences") {
		controller, _ := ref["controller"].(bool)
		kind, _ := ref["kind"].(string)
		name, _ := ref["name"].(string)
		o.Metadata.OwnerReferences = append(o.Metadata.OwnerReferences, ownerReference{Name: name, Kind: kind, Controller: controller})
	}
	for _, container := range objectRows(item.Object, "spec", "containers") {
		if name, ok := container["name"].(string); ok {
			o.Spec.Containers = append(o.Spec.Containers, containerName{Name: name})
		}
	}
	for _, condition := range objectRows(item.Object, "status", "conditions") {
		kind, _ := condition["type"].(string)
		status, _ := condition["status"].(string)
		reason, _ := condition["reason"].(string)
		o.Status.Conditions = append(o.Status.Conditions, resourceCondition{Type: kind, Status: status, Reason: reason})
	}
	return o
}

func objectRows(object map[string]any, path ...string) []map[string]any {
	value, _, _ := unstructured.NestedFieldNoCopy(object, path...)
	rows, _ := value.([]any)
	var result []map[string]any
	for _, row := range rows {
		if obj, ok := row.(map[string]any); ok {
			result = append(result, obj)
		}
	}
	return result
}
