package app

import (
	"context"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"clusterdesk.local/clusterdesk/internal/kube"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/validation"
	virt "kubevirt.io/api/core/v1"
)

// Pointer fields distinguish an omitted setting from a deliberate clear.
type administrationChange struct {
	ResourceVersion   string            `json:"resourceVersion"`
	RunStrategy       *string           `json:"runStrategy"`
	PriorityClassName *string           `json:"priorityClassName"`
	Labels            map[string]string `json:"labels"`
	Annotations       map[string]string `json:"annotations"`
}

func editableKey(key string, annotation bool) bool {
	if len(validation.IsQualifiedName(key)) > 0 {
		return false
	}
	lower := strings.ToLower(key)
	for _, private := range []string{"password", "secret", "token", "credential", "private-key", "private_key", "privatekey", "api-key", "apikey", "access-key", "userdata", "user-data", "cloud-init"} {
		if strings.Contains(lower, private) {
			return false
		}
	}
	if annotation {
		// Unknown annotations often contain full resource manifests or controller
		// inputs. Do not return those values or grant edits to arbitrary controllers.
		return strings.HasPrefix(key, "user.clusterdesk.io/") || slices.Contains([]string{"description", "notes", "owner", "environment", "purpose"}, key)
	}
	domain, _, prefixed := strings.Cut(lower, "/")
	if !prefixed {
		return true
	}
	for _, reserved := range []string{"kubernetes.io", "k8s.io", "kubevirt.io", "clusterdesk.local", "fluxcd.io", "helm.sh", "argoproj.io", "openshift.io"} {
		if domain == reserved || strings.HasSuffix(domain, "."+reserved) {
			return false
		}
	}
	return true
}

func editableMetadata(fields map[string]string, annotation bool) map[string]string {
	out := map[string]string{}
	for key, value := range fields {
		if editableKey(key, annotation) {
			out[key] = value
		}
	}
	return out
}

type adminPatch []map[string]any

func (p *adminPatch) add(op, path string, value any) {
	item := map[string]any{"op": op, "path": path}
	if op != "remove" {
		item["value"] = value
	}
	*p = append(*p, item)
}

// Modify individual keys so hidden controller metadata is never sent back.
func (p *adminPatch) metadata(field string, all, previous, next map[string]string) error {
	if next == nil {
		return nil
	}
	for key, value := range next {
		if !editableKey(key, field == "annotations") {
			return kube.E(400, "Unsupported "+field+" key. Leave controller and sensitive metadata unchanged.")
		}
		if len(value) > 4096 || !utf8.ValidString(value) || strings.ContainsRune(value, 0) || field == "labels" && len(validation.IsValidLabelValue(value)) > 0 {
			return kube.E(400, "Invalid "+field+" value.")
		}
	}
	base := "/metadata/" + field
	if len(all) == 0 && len(next) > 0 {
		p.add("add", base, next)
		return nil
	}
	escape := strings.NewReplacer("~", "~0", "/", "~1")
	for _, key := range slices.Sorted(maps.Keys(previous)) {
		if _, ok := next[key]; !ok {
			p.add("remove", base+"/"+escape.Replace(key), nil)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(next)) {
		if old, ok := previous[key]; !ok || old != next[key] {
			p.add("add", base+"/"+escape.Replace(key), next[key])
		}
	}
	return nil
}

func (a *adminReview) edit(ctx context.Context, change administrationChange) error {
	q, v := &a.q, a.report
	if change.ResourceVersion == "" {
		return kube.E(400, "A reviewed VM revision is required.")
	}
	if change.ResourceVersion != v.ResourceVersion {
		return kube.E(409, "The VM changed. Review the current settings.")
	}
	if v.EditReason != "" {
		return kube.E(409, v.EditReason)
	}
	patch := adminPatch{}
	patch.add("test", "/metadata/uid", q.uid)
	patch.add("test", "/metadata/resourceVersion", v.ResourceVersion)
	if change.RunStrategy != nil && *change.RunStrategy != v.RunStrategy {
		switch virt.VirtualMachineRunStrategy(*change.RunStrategy) {
		case virt.RunStrategyHalted, virt.RunStrategyManual, virt.RunStrategyAlways, virt.RunStrategyOnce, virt.RunStrategyRerunOnFailure:
		default:
			return kube.E(400, "Choose a supported run strategy.")
		}
		if q.vm.Spec.Running != nil {
			patch.add("remove", "/spec/running", nil)
		}
		patch.add("add", "/spec/runStrategy", *change.RunStrategy)
	}
	if change.PriorityClassName != nil && *change.PriorityClassName != v.PriorityClassName {
		const field = "/spec/template/spec/priorityClassName"
		priority := *change.PriorityClassName
		switch {
		case priority == "":
			patch.add("remove", field, nil)
		case !kube.Name(priority) || strings.HasPrefix(priority, "system-"):
			return kube.E(400, "Choose a valid non-system priority class.")
		default:
			patch.add("add", field, priority)
		}
	}
	if err := patch.metadata("labels", q.vm.Labels, v.Labels, change.Labels); err != nil {
		return err
	}
	if err := patch.metadata("annotations", q.vm.Annotations, v.Annotations, change.Annotations); err != nil {
		return err
	}
	if len(patch) == 2 {
		return kube.E(400, "Choose at least one change before saving.")
	}
	return kube.PatchVM(ctx, q.http, q.base, q.ns, q.name, types.JSONPatchType, patch)
}
