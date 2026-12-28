package app

import (
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

const (
	stackNameKey      = "clusterdesk.local/stack"
	stackComponentKey = "clusterdesk.local/stack-component"
	stackDependsKey   = "clusterdesk.local/stack-dependencies"
	stackSlotsKey     = "clusterdesk.local/stack-volumes"
	stackMountsKey    = "clusterdesk.local/stack-mount-slots"
	stackRegistryKey  = "clusterdesk.local/stack-registry"
	stackOwnerKey     = "clusterdesk.local/stack-owner"
	stackOperationKey = "clusterdesk.local/stack-operation"
)

func stackOrder(d stackDraft) ([]string, error) {
	components := make(map[string]client.ComponentSpec, len(d.Components))
	names := make(map[string]bool, len(d.Components))
	for _, c := range d.Components {
		if !kube.Label(c.Id) || !validServiceName(c.Name) || len(c.Name) > 52 || names[c.Name] || components[c.Id].Id != "" {
			return nil, kube.E(400, "Use distinct component IDs and unique Service names up to 52 characters.")
		}
		names[c.Name], components[c.Id] = true, c
	}
	colors := map[string]uint8{}
	order := make([]string, 0, len(d.Components))
	var visit func(string) bool
	visit = func(id string) bool {
		c, exists := components[id]
		switch {
		case !exists || colors[id] == 1:
			return false
		case colors[id] == 2:
			return true
		}
		colors[id] = 1
		for i, dependency := range c.DependsOn {
			if i >= stackComponentLimit || slices.Contains(c.DependsOn[:i], dependency) || !visit(dependency) {
				return false
			}
		}
		colors[id] = 2
		order = append(order, id)
		return true
	}
	for _, c := range d.Components {
		if !visit(c.Id) {
			return nil, kube.E(400, "Choose distinct prerequisites from this stack with no dependency cycles.")
		}
	}
	return order, nil
}

func normalizeStack(in stackDraft, ns string) (stackDraft, error) {
	if in.Version != 1 || !kube.Label(in.Name) || !kube.Label(ns) || in.Namespace != "" && in.Namespace != ns ||
		len(in.Components) < 1 || len(in.Components) > stackComponentLimit || len(in.Volumes) > stackVolumeLimit {
		return stackDraft{}, kube.E(400, "Use a version 1 stack with valid names, destination and between one and 20 components.")
	}
	in.Namespace = ns
	in.Components = slices.Clone(in.Components)
	if in.Volumes == nil {
		in.Volumes = []client.StackVolume{}
	}
	for i := range in.Components {
		c := &in.Components[i]
		if c.Deployment == nil || c.Kind != "Deployment" || c.Container != "main" || c.UID != "" || c.ResourceVersion != "" ||
			c.Owner != "" || c.Digest != "" || c.Repository != "" || len(c.Platforms) != 0 {
			return stackDraft{}, kube.E(400, "Use standalone, single-container Deployment drafts.")
		}
		d := *c.Deployment
		if d.Name != c.Name || d.Namespace != "" && d.Namespace != ns {
			return stackDraft{}, kube.E(400, "A component and its Deployment must use the same name and namespace.")
		}
		d.Namespace = ns
		if d.Environment == nil {
			d.Environment = []client.ImageEnvironmentRef{}
		}
		if d.Mounts == nil {
			d.Mounts = []client.ImageClaimMount{}
		}
		if d.Ports == nil {
			d.Ports = []int{}
		}
		c.Deployment, c.Image = &d, d.Image
	}
	return in, nil
}

type stackObjects struct {
	deployments map[string]*apps.Deployment
	services    map[string]*core.Service
	claims      map[string]*core.PersistentVolumeClaim
	order       []string
}

func planStack(d stackDraft, live bool) (stackObjects, error) {
	out := stackObjects{deployments: map[string]*apps.Deployment{}, services: map[string]*core.Service{}, claims: map[string]*core.PersistentVolumeClaim{}}
	var err error
	if out.order, err = stackOrder(d); err != nil {
		return out, err
	}
	bindings := map[string]client.StackVolume{}
	names := map[string]bool{}
	for _, v := range d.Volumes {
		if !kube.Label(v.Slot) || bindings[v.Slot].Slot != "" || v.Claim != "" && (!kube.Name(v.Claim) || names[v.Claim]) || v.StorageClass != "" && !kube.Name(v.StorageClass) {
			return out, kube.E(400, "Choose distinct storage slots and distinct claim names.")
		}
		if live && v.Claim == "" {
			return out, kube.E(422, "Bind each storage slot to a destination claim.")
		}
		if !v.Create && (v.StorageClass != "" || v.Size != "") {
			return out, kube.E(400, "Choose storage class and size only when creating an empty claim.")
		}
		bindings[v.Slot] = v
		if v.Claim != "" {
			names[v.Claim] = true
		}
		if !v.Create {
			continue
		}
		size, err := resource.ParseQuantity(v.Size)
		if err != nil || len(v.Size) > 32 || size.Cmp(resource.MustParse("1Mi")) < 0 ||
			size.Cmp(resource.MustParse("100Ti")) > 0 || size.Cmp(*resource.NewQuantity(size.Value(), resource.BinarySI)) != 0 {
			return out, kube.E(422, "Choose an explicit claim size of 1 MiB–100 TiB.")
		}
		claim := &core.PersistentVolumeClaim{TypeMeta: meta.TypeMeta{APIVersion: "v1", Kind: "PersistentVolumeClaim"},
			ObjectMeta: meta.ObjectMeta{Name: v.Claim, Namespace: d.Namespace, Labels: map[string]string{stackNameKey: d.Name}},
			Spec: core.PersistentVolumeClaimSpec{AccessModes: []core.PersistentVolumeAccessMode{core.ReadWriteOnce},
				Resources: core.VolumeResourceRequirements{Requests: core.ResourceList{core.ResourceStorage: size}}}}
		if v.StorageClass != "" {
			claim.Spec.StorageClassName = &v.StorageClass
		}
		if v.Claim != "" {
			out.claims[v.Slot] = claim
		}
	}
	mounted := map[string]bool{}
	for _, c := range d.Components {
		in := *c.Deployment
		if len(in.Command) > 0 || len(in.Args) > 0 {
			return out, kube.E(422, "Use the image entrypoint and existing key references for its configuration.")
		}
		if in.Image != "" && !validWorkImage(in.Image) {
			return out, kube.E(400, "Choose a syntactically valid image without credentials or interpolation.")
		}
		if !live {
			// The existing Deployment validator requires immutable images and
			// bound references. Keep unfinished editor fields offline.
			in.Image = "preview@sha256:" + strings.Repeat("0", 64)
			in.Environment = slices.Clone(in.Environment)
			for i, ref := range in.Environment {
				if ref.Source == "" {
					in.Environment[i].Source = "unbound"
				}
				if ref.Key == "" {
					in.Environment[i].Key = "unbound"
				}
			}
		}
		in.Mounts = slices.Clone(in.Mounts)
		for i, m := range in.Mounts {
			v, exists := bindings[m.Claim]
			if !exists {
				return out, kube.E(422, "Each mount must reference a declared storage slot.")
			}
			if live && v.Create && (in.Replicas > 1 || mounted[m.Claim]) {
				return out, kube.E(422, "A new ReadWriteOnce claim must be used by one component with one replica.")
			}
			if v.Claim != "" {
				in.Mounts[i].Claim = v.Claim
			}
			mounted[m.Claim] = true
		}
		deploy, err := imageWorkload(in)
		if err != nil {
			return out, err
		}
		deploy.TypeMeta = meta.TypeMeta{APIVersion: "apps/v1", Kind: "Deployment"}
		selectors := map[string]string{stackNameKey: d.Name, stackComponentKey: c.Id}
		deploy.Labels = selectors
		deploy.Annotations = nil
		deploy.Spec.Selector.MatchLabels = selectors
		deploy.Spec.Template.Labels = selectors
		if len(in.Mounts) > 0 {
			// Avoid a surge across nodes using the same filesystem claim.
			deploy.Spec.Strategy.Type = apps.RecreateDeploymentStrategyType
		}
		if !live {
			ctr := &deploy.Spec.Template.Spec.Containers[0]
			ctr.Image = c.Deployment.Image
			for i, ref := range c.Deployment.Environment {
				if ref.Kind == "Secret" {
					ctr.Env[i].ValueFrom.SecretKeyRef.Name, ctr.Env[i].ValueFrom.SecretKeyRef.Key = ref.Source, ref.Key
				} else {
					ctr.Env[i].ValueFrom.ConfigMapKeyRef.Name, ctr.Env[i].ValueFrom.ConfigMapKeyRef.Key = ref.Source, ref.Key
				}
			}
		}
		out.deployments[c.Id] = deploy
		if in.ServicePort != nil {
			out.services[c.Id] = &core.Service{TypeMeta: meta.TypeMeta{APIVersion: "v1", Kind: "Service"},
				ObjectMeta: meta.ObjectMeta{Name: c.Name, Namespace: d.Namespace, Labels: selectors},
				Spec: core.ServiceSpec{Type: core.ServiceTypeClusterIP, Selector: selectors,
					Ports: []core.ServicePort{{Port: int32(*in.ServicePort), TargetPort: intstr.FromInt(*in.TargetPort), Protocol: core.ProtocolTCP}}}}
		}
	}
	for _, v := range d.Volumes {
		if live && !mounted[v.Slot] {
			return out, kube.E(422, "Remove unused storage slots before deployment.")
		}
	}
	return out, nil
}

func stackTemplate(d stackDraft, ns string) stackDraft {
	d.Namespace = ns
	d.Components = slices.Clone(d.Components)
	d.Volumes = slices.Clone(d.Volumes)
	for i := range d.Volumes {
		d.Volumes[i] = client.StackVolume{Slot: d.Volumes[i].Slot}
	}
	for i := range d.Components {
		c := &d.Components[i]
		dep := *c.Deployment
		dep.Namespace, dep.PullSecret, dep.Selection = ns, "", nil
		dep.Tolerations, dep.WorkersOnly, dep.Architecture = nil, nil, ""
		dep.Environment = slices.Clone(dep.Environment)
		for j := range dep.Environment {
			dep.Environment[j].Source, dep.Environment[j].Key = "", ""
		}
		c.Deployment = &dep
	}
	return d
}
