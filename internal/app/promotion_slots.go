package app

import (
	"encoding/hex"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
)

const promotionSlotLimit = 64

// Slots describe where the application expects data, without revealing
// Kubernetes object names, keys, referenced values or access details.
type promotionBinding struct {
	Kind string `json:"kind"`
	Slot string `json:"slot"`
}

var promotionSlotLabels = map[string]string{
	"secret-env":            "Secret environment variable",
	"config-env":            "ConfigMap environment variable",
	"secret-env-from":       "Secret environment import",
	"config-env-from":       "ConfigMap environment import",
	"secret-mount":          "Secret mount",
	"config-mount":          "ConfigMap mount",
	"claim-mount":           "persistent claim mount",
	"claim-device":          "persistent claim device",
	"service-account-mount": "projected service account mount",
}

func promotionBindingOrder(a, b promotionBinding) int {
	if order := strings.Compare(a.Kind, b.Kind); order != 0 {
		return order
	}
	return strings.Compare(a.Slot, b.Slot)
}

func validPromotionBindings(slots []promotionBinding) bool {
	if len(slots) > promotionSlotLimit || !slices.IsSortedFunc(slots, promotionBindingOrder) {
		return false
	}
	for i, item := range slots {
		if _, err := hex.DecodeString(item.Slot); err != nil || len(item.Slot) != 64 ||
			strings.ToLower(item.Slot) != item.Slot || promotionSlotLabels[item.Kind] == "" ||
			i > 0 && slots[i-1] == item {
			return false
		}
	}
	return true
}

func requiredPromotionBindings(dep *apps.Deployment, name string) ([]promotionBinding, error) {
	pod := dep.Spec.Template.Spec
	idx := slices.IndexFunc(pod.Containers, func(c core.Container) bool { return c.Name == name })
	if idx == -1 {
		return nil, kube.E(409, "The selected container's binding requirements are unavailable.")
	}
	c := pod.Containers[idx]
	volumes := make(map[string]core.Volume, len(pod.Volumes))
	for _, volume := range pod.Volumes {
		volumes[volume.Name] = volume
	}
	slots := make(map[promotionBinding]bool)
	add := func(kind, where string, index int) {
		slots[promotionBinding{Kind: kind, Slot: sgDigest([]any{"promotion-binding-slot-v1", kind, where, index})}] = true
	}
	ordinal := map[[2]string]int{}
	addRepeated := func(kind, where string) {
		key := [2]string{kind, where}
		add(kind, where, ordinal[key])
		ordinal[key]++
	}
	for _, env := range c.Env {
		if env.ValueFrom == nil {
			continue
		}
		if ref := env.ValueFrom.SecretKeyRef; ref != nil && promotionRequired(ref.Optional) {
			add("secret-env", env.Name, 0)
		}
		if ref := env.ValueFrom.ConfigMapKeyRef; ref != nil && promotionRequired(ref.Optional) {
			add("config-env", env.Name, 0)
		}
	}
	for _, from := range c.EnvFrom {
		if from.SecretRef != nil && promotionRequired(from.SecretRef.Optional) {
			addRepeated("secret-env-from", from.Prefix)
		}
		if from.ConfigMapRef != nil && promotionRequired(from.ConfigMapRef.Optional) {
			addRepeated("config-env-from", from.Prefix)
		}
	}
	for _, mount := range c.VolumeMounts {
		volume := volumes[mount.Name]
		path := mount.MountPath
		switch {
		case volume.PersistentVolumeClaim != nil:
			add("claim-mount", path, 0)
		case volume.Secret != nil:
			if promotionRequired(volume.Secret.Optional) {
				add("secret-mount", path, 0)
			}
		case volume.ConfigMap != nil:
			if promotionRequired(volume.ConfigMap.Optional) {
				add("config-mount", path, 0)
			}
		case volume.Projected != nil:
			for _, source := range volume.Projected.Sources {
				switch {
				case source.Secret != nil && promotionRequired(source.Secret.Optional):
					addRepeated("secret-mount", path)
				case source.ConfigMap != nil && promotionRequired(source.ConfigMap.Optional):
					addRepeated("config-mount", path)
				case source.ServiceAccountToken != nil:
					addRepeated("service-account-mount", path)
				case source.Secret != nil, source.ConfigMap != nil, source.DownwardAPI != nil:
				default:
					return nil, kube.E(409, "A mounted volume projection uses an unsupported promotion binding.")
				}
			}
		case volume.EmptyDir != nil, volume.DownwardAPI != nil:
		default:
			return nil, kube.E(409, "A container mount uses an unsupported promotion binding.")
		}
	}
	for _, device := range c.VolumeDevices {
		if volumes[device.Name].PersistentVolumeClaim == nil {
			return nil, kube.E(409, "A container device uses an unsupported storage binding.")
		}
		add("claim-device", device.DevicePath, 0)
	}
	if len(slots) > promotionSlotLimit {
		return nil, kube.E(409, "The selected container exceeds the limit for portable binding evidence.")
	}
	out := make([]promotionBinding, 0, len(slots))
	for slot := range slots {
		out = append(out, slot)
	}
	slices.SortFunc(out, promotionBindingOrder)
	return out, nil
}

func promotionRequired(optional *bool) bool {
	return optional == nil || !*optional
}
