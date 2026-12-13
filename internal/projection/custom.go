package projection

func nested(v any, path ...string) any {
	for _, k := range path {
		m, _ := v.(map[string]any)
		v = m[k]
	}
	return v
}

// Custom schemas may use case-distinct keys or unrelated types at familiar
// paths. Read exact keys. A missing or differently typed value is unavailable.
// Decoding the whole object into a Go struct would fold case and could expose
// an undeclared field. Only the selected columns leave the module reader.
func Custom(item map[string]any) Object {
	var o Object
	text := func(path ...string) string {
		value, _ := nested(item, path...).(string)
		return value
	}
	integer := func(path ...string) *int64 {
		value, found := nested(item, path...).(int64)
		if !found {
			return nil
		}
		return &value
	}
	o.Metadata.Name = text("metadata", "name")
	o.Metadata.Namespace = text("metadata", "namespace")
	o.Metadata.UID = text("metadata", "uid")
	if v := integer("metadata", "generation"); v != nil {
		o.Metadata.Generation = *v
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
	for _, ref := range objectRows(item, "metadata", "ownerReferences") {
		controller, _ := ref["controller"].(bool)
		kind, _ := ref["kind"].(string)
		name, _ := ref["name"].(string)
		o.Metadata.OwnerReferences = append(o.Metadata.OwnerReferences, ownerReference{Name: name, Kind: kind, Controller: controller})
	}
	for _, container := range objectRows(item, "spec", "containers") {
		if name, ok := container["name"].(string); ok {
			o.Spec.Containers = append(o.Spec.Containers, containerName{Name: name})
		}
	}
	for _, condition := range objectRows(item, "status", "conditions") {
		kind, _ := condition["type"].(string)
		status, _ := condition["status"].(string)
		reason, _ := condition["reason"].(string)
		o.Status.Conditions = append(o.Status.Conditions, resourceCondition{Type: kind, Status: status, Reason: reason})
	}
	return o
}

func objectRows(object map[string]any, path ...string) []map[string]any {
	value := nested(object, path...)
	rows, _ := value.([]any)
	var result []map[string]any
	for _, row := range rows {
		if obj, ok := row.(map[string]any); ok {
			result = append(result, obj)
		}
	}
	return result
}
