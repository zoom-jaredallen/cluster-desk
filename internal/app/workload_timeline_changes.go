package app

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/validation"
)

// Project only recognizable image references, numeric ports and resource
// names. Environment values, commands, keys and arbitrary annotations stay
// out of the comparison even when a retained ReplicaSet contains them.
var timelineImage = regexp.MustCompile(`^[A-Za-z0-9._-]+(:[0-9]+)?(/[A-Za-z0-9._-]+)*(:[A-Za-z0-9._-]+)?(@sha256:[a-fA-F0-9]{64})?$`)

type timelineConfigRef struct{ kind, name string }

func timelineConfigRefs(spec *core.PodSpec) []timelineConfigRef {
	keys := map[timelineConfigRef]bool{}
	add := func(kind, name string) {
		if storageValidName(name) {
			keys[timelineConfigRef{kind, name}] = true
		}
	}
	for _, set := range [][]core.Container{spec.Containers, spec.InitContainers} {
		for _, c := range set {
			for _, env := range c.Env {
				if env.ValueFrom == nil {
					continue
				}
				if ref := env.ValueFrom.SecretKeyRef; ref != nil {
					add("Secret", ref.Name)
				}
				if ref := env.ValueFrom.ConfigMapKeyRef; ref != nil {
					add("ConfigMap", ref.Name)
				}
			}
			for _, env := range c.EnvFrom {
				if ref := env.SecretRef; ref != nil {
					add("Secret", ref.Name)
				}
				if ref := env.ConfigMapRef; ref != nil {
					add("ConfigMap", ref.Name)
				}
			}
		}
	}
	for _, ref := range spec.ImagePullSecrets {
		add("Secret", ref.Name)
	}
	for _, volume := range spec.Volumes {
		if ref := volume.Secret; ref != nil {
			add("Secret", ref.SecretName)
		}
		if ref := volume.ConfigMap; ref != nil {
			add("ConfigMap", ref.Name)
		}
		if projection := volume.Projected; projection != nil {
			for _, source := range projection.Sources {
				if ref := source.Secret; ref != nil {
					add("Secret", ref.Name)
				}
				if ref := source.ConfigMap; ref != nil {
					add("ConfigMap", ref.Name)
				}
			}
		}
	}
	out := make([]timelineConfigRef, 0, len(keys))
	for ref := range keys {
		out = append(out, ref)
	}
	slices.SortFunc(out, func(a, b timelineConfigRef) int {
		return strings.Compare(a.kind+"/"+a.name, b.kind+"/"+b.name)
	})
	return out
}

func timelineTemplateChanges(previous, current *core.PodSpec) []client.TimelineChange {
	attrs := func(spec *core.PodSpec) map[string]string {
		fields := map[string]string{}
		for _, group := range []struct {
			kind  string
			items []core.Container
		}{{"Container", spec.Containers}, {"Init container", spec.InitContainers}} {
			for _, c := range group.items {
				if len(validation.IsDNS1123Label(c.Name)) != 0 {
					continue
				}
				prefix := group.kind + " " + c.Name
				if len(c.Image) <= 256 && timelineImage.MatchString(c.Image) {
					fields[prefix+" image"] = c.Image
				}
				var ports []string
				for _, p := range c.Ports {
					proto := string(p.Protocol)
					switch p.Protocol {
					case core.ProtocolTCP, core.ProtocolUDP, core.ProtocolSCTP:
					case "":
						proto = "TCP"
					default:
						continue
					}
					if p.ContainerPort > 0 && p.ContainerPort <= 65535 {
						ports = append(ports, fmt.Sprintf("%d/%s", p.ContainerPort, proto))
					}
				}
				slices.Sort(ports)
				if len(ports) > 8 {
					ports = append(ports[:8], "additional ports omitted")
				}
				if len(ports) > 0 {
					fields[prefix+" ports"] = strings.Join(ports, ", ")
				}
			}
		}
		for _, ref := range timelineConfigRefs(spec) {
			fields[ref.kind+" reference "+ref.name] = "Referenced"
		}
		return fields
	}
	b, c := attrs(previous), attrs(current)
	fields := make([]string, 0, len(b)+len(c))
	for key := range b {
		fields = append(fields, key)
	}
	for key := range c {
		if _, exists := b[key]; !exists {
			fields = append(fields, key)
		}
	}
	slices.Sort(fields)
	result := make([]client.TimelineChange, 0, min(8, len(fields)))
	for _, key := range fields {
		before, after := b[key], c[key]
		if before != after {
			result = append(result, client.TimelineChange{Field: key, Before: timelineValue(before), After: timelineValue(after)})
		}
		if len(result) == 8 {
			break
		}
	}
	return result
}

func timelineValue(v string) string {
	if v == "" {
		return "Not recorded"
	}
	return v
}

func timelineServiceRelated(svc, root *traceObject, pods *traceInventory, refs map[types.UID]client.TimelineReference) bool {
	if svc.DeletionTimestamp != nil || len(svc.Service.Selector) == 0 || svc.Service.Type == core.ServiceTypeExternalName {
		return false
	}
	if owner := traceOwner(svc); owner != nil && owner.Kind == "Deployment" {
		return traceOwnedBy(svc, root)
	}
	selector := labels.SelectorFromSet(svc.Service.Selector)
	if selector.Matches(labels.Set(root.Spec.Template.Metadata.Labels)) {
		return true
	}
	return slices.ContainsFunc(pods.objects, func(pod *traceObject) bool {
		return refs[pod.UID].Kind == "Pod" && selector.Matches(labels.Set(pod.Labels))
	})
}
