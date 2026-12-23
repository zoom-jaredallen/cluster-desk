package kube

import meta "k8s.io/apimachinery/pkg/apis/meta/v1"

// VMMetadata projects the identity and ownership evidence needed before a
// persistent edit. Runtime actions have separate authority and readiness rules.
type VMMetadata struct {
	UID               string                `json:"uid"`
	ResourceVersion   string                `json:"resourceVersion"`
	DeletionTimestamp string                `json:"deletionTimestamp"`
	Labels            map[string]string     `json:"labels"`
	Annotations       map[string]string     `json:"annotations"`
	OwnerReferences   []meta.OwnerReference `json:"ownerReferences"`
}

func (m VMMetadata) EditRestriction() string {
	if m.Labels["kustomize.toolkit.fluxcd.io/name"] != "" || m.Labels["helm.toolkit.fluxcd.io/name"] != "" {
		return "Flux manages this VM. Change its declaration in Git."
	}
	if m.Labels["app.kubernetes.io/managed-by"] == "Helm" || m.Annotations["meta.helm.sh/release-name"] != "" {
		return "Helm manages this VM. Change it through its release."
	}
	for _, owner := range m.OwnerReferences {
		if owner.Controller != nil && *owner.Controller {
			return "Manage this VM through its owning controller."
		}
	}
	return ""
}
