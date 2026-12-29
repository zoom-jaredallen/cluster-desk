package app

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

const configOperations = "/api/v1/namespaces/{ns}/operations/"
const configRollouts = configOperations + "config-rollouts/"

func (s *Server) registerConfigConsumers(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	route("GET "+configOperations+"config-consumers", false, s.configConsumers)
	route("GET "+configOperations+"config-revisions", false, s.configMapRevisions)
	route("POST "+configRollouts+"review", true, s.reviewConfigRollout)
	route("POST "+configRollouts+"apply", true, s.applyConfigRollout)
	route("GET "+configRollouts+"{requestId}", false, s.configRollout)
}

type configUse = client.ConfigUse

func collectConfigRefs(spec core.PodSpec) []configUse {
	uses := []configUse{}
	seen := map[configUse]bool{}
	add := func(kind, name, source, container, key, effect string, optional *bool) {
		if !kube.Name(name) {
			return
		}
		use := configUse{
			Configuration: client.ConfigReference{Kind: kind, Name: name, State: "unknown"},
			Source:        source, Container: container, Key: key, Effect: effect, Optional: optional != nil && *optional,
		}
		if !seen[use] {
			uses = append(uses, use)
			seen[use] = true
		}
	}

	for _, image := range spec.ImagePullSecrets {
		add("Secret", image.Name, "imagePull", "", "", "future", nil)
	}
	type binding struct {
		container, subPath string
		dynamic            bool
	}
	mountsByVolume := map[string][]binding{}
	container := func(name string, fields []core.EnvVar, sources []core.EnvFromSource, mounts []core.VolumeMount) {
		for _, variable := range fields {
			ref := variable.ValueFrom
			if ref == nil {
				continue
			}
			if s := ref.SecretKeyRef; s != nil {
				add("Secret", s.Name, "env", name, s.Key, "restart", s.Optional)
			}
			if c := ref.ConfigMapKeyRef; c != nil {
				add("ConfigMap", c.Name, "env", name, c.Key, "restart", c.Optional)
			}
		}
		for _, source := range sources {
			if s := source.SecretRef; s != nil {
				add("Secret", s.Name, "envFrom", name, "", "restart", s.Optional)
			}
			if c := source.ConfigMapRef; c != nil {
				add("ConfigMap", c.Name, "envFrom", name, "", "restart", c.Optional)
			}
		}
		for _, mount := range mounts {
			mountsByVolume[mount.Name] = append(mountsByVolume[mount.Name],
				binding{name, mount.SubPath, mount.SubPathExpr != ""})
		}
	}
	for _, c := range spec.Containers {
		container(c.Name, c.Env, c.EnvFrom, c.VolumeMounts)
	}
	for _, c := range spec.InitContainers {
		container(c.Name, c.Env, c.EnvFrom, c.VolumeMounts)
	}
	for _, c := range spec.EphemeralContainers {
		container(c.Name, c.Env, c.EnvFrom, c.VolumeMounts)
	}

	for _, volume := range spec.Volumes {
		mounts := mountsByVolume[volume.Name]
		owners := projectedPathCounts(volume.Projected)
		volumeRef := func(kind, name, source string, optional *bool, items []core.KeyToPath) {
			if len(mounts) == 0 {
				// Keep references from the Pod spec visible even without a mount.
				add(kind, name, source, "", "", "refresh", optional)
			}
			for _, mount := range mounts {
				switch {
				case mount.dynamic:
					add(kind, name, "subPath", mount.container, "", "manual", optional)
				case mount.subPath == "":
					add(kind, name, source, mount.container, "", "refresh", optional)
				default:
					if effect := subPathEffect(mount.subPath, items, owners); effect != "" {
						add(kind, name, "subPath", mount.container, "", effect, optional)
					}
				}
			}
		}
		if s := volume.Secret; s != nil {
			volumeRef("Secret", s.SecretName, "volume", s.Optional, s.Items)
		}
		if c := volume.ConfigMap; c != nil {
			volumeRef("ConfigMap", c.Name, "volume", c.Optional, c.Items)
		}
		if p := volume.Projected; p != nil {
			for _, source := range p.Sources {
				if s := source.Secret; s != nil {
					volumeRef("Secret", s.Name, "projected", s.Optional, s.Items)
				}
				if c := source.ConfigMap; c != nil {
					volumeRef("ConfigMap", c.Name, "projected", c.Optional, c.Items)
				}
			}
		}
	}
	return uses
}

// An implicit source can supply any top-level key. Do not fetch Secret or
// ConfigMap values to disambiguate an overlapping projection.
func projectedPathCounts(projected *core.ProjectedVolumeSource) map[string]int {
	if projected == nil || len(projected.Sources) < 2 {
		return nil
	}
	counts := map[string]int{}
	for _, source := range projected.Sources {
		var items []core.KeyToPath
		switch {
		case source.Secret != nil:
			items = source.Secret.Items
		case source.ConfigMap != nil:
			items = source.ConfigMap.Items
		case source.DownwardAPI != nil:
			for _, item := range source.DownwardAPI.Items {
				counts[path.Clean(item.Path)]++
			}
			continue
		case source.ServiceAccountToken != nil:
			counts[path.Clean(source.ServiceAccountToken.Path)]++
			continue
		case source.ClusterTrustBundle != nil:
			counts[path.Clean(source.ClusterTrustBundle.Path)]++
			continue
		case source.PodCertificate != nil:
			cert := source.PodCertificate
			for _, name := range []string{cert.CredentialBundlePath, cert.KeyPath, cert.CertificateChainPath} {
				if name != "" {
					counts[path.Clean(name)]++
				}
			}
			continue
		}
		if len(items) == 0 {
			counts[""]++
		}
		for _, item := range items {
			counts[path.Clean(item.Path)]++
		}
	}
	return counts
}

func subPathEffect(subPath string, items []core.KeyToPath, owners map[string]int) string {
	subPath = path.Clean(subPath)
	if len(items) == 0 {
		if owners != nil || strings.Contains(subPath, "/") {
			return "manual"
		}
		return "restart"
	}
	effect := ""
	for _, item := range items {
		file := path.Clean(item.Path)
		if file != subPath && subPath != "." && !strings.HasPrefix(file, subPath+"/") {
			continue
		}
		if owners[file] > 1 || (owners[""] > 0 && !strings.Contains(file, "/")) {
			effect = "manual"
			continue
		}
		return "restart"
	}
	return effect
}

func configKindResource(kind string) string {
	switch kind {
	case "Secret":
		return "secrets"
	case "ConfigMap":
		return "configmaps"
	}
	return ""
}

// Use only Kubernetes' metadata media type, with no fallback to the full
// object. Never return annotations or labels, which can also contain values.
func readConfigReference(ctx context.Context, k *kube.Clients, ns, kind, name string) client.ConfigReference {
	out := client.ConfigReference{Kind: kind, Name: name, State: "unknown"}
	c, err := k.CoreV1()
	if err != nil {
		return out
	}
	resp, err := c.RESTClient().Get().Namespace(ns).Resource(configKindResource(kind)).Name(name).
		SetHeader("Accept", "application/json;as=PartialObjectMetadata;g=meta.k8s.io;v=v1").Stream(ctx)
	if err != nil {
		if resourceMissing(kube.SDKError(err)) {
			out.State = "missing"
		}
		return out
	}
	defer resp.Close()
	payload, err := io.ReadAll(io.LimitReader(resp, (512<<10)+1))
	if err != nil || len(payload) > 512<<10 {
		return out
	}
	var m meta.PartialObjectMetadata
	if json.Unmarshal(payload, &m) != nil || m.Kind != "PartialObjectMetadata" || m.APIVersion != "meta.k8s.io/v1" ||
		!rolloutIdentity(&m, ns, name) || m.DeletionTimestamp != nil || len(m.UID) > 128 || len(m.ResourceVersion) > 128 {
		return out
	}
	out.UID, out.ResourceVersion, out.State = string(m.UID), m.ResourceVersion, "present"
	for _, owner := range m.OwnerReferences {
		if owner.APIVersion == "external-secrets.io/v1" || owner.APIVersion == "external-secrets.io/v1beta1" {
			if owner.Kind == "ExternalSecret" && kube.Name(owner.Name) {
				out.Owner = "ExternalSecret/" + owner.Name
				out.OwnerUID = string(owner.UID)
				out.OwnerVersion = strings.TrimPrefix(owner.APIVersion, "external-secrets.io/")
				return out
			}
		}
	}
	if externallyManaged(m.ObjectMeta) || k3sManaged(m.ObjectMeta) || len(m.OwnerReferences) != 0 {
		out.Owner = "External"
	} else if m.Labels[ownerKey] == "true" {
		out.Owner = "Cluster Desk"
	} else {
		out.Owner = "Unmanaged"
	}
	return out
}

type configWorkloadKind struct {
	kind string
	gvr  schema.GroupVersionResource
	path []string
}

var configWorkloadKinds = []configWorkloadKind{
	{"Deployment", apps.SchemeGroupVersion.WithResource("deployments"), []string{"spec", "template", "spec"}},
	{"StatefulSet", apps.SchemeGroupVersion.WithResource("statefulsets"), []string{"spec", "template", "spec"}},
	{"DaemonSet", apps.SchemeGroupVersion.WithResource("daemonsets"), []string{"spec", "template", "spec"}},
	{"ReplicaSet", apps.SchemeGroupVersion.WithResource("replicasets"), []string{"spec", "template", "spec"}},
	{"CronJob", schema.GroupVersionResource{Group: "batch", Version: "v1", Resource: "cronjobs"}, []string{"spec", "jobTemplate", "spec", "template", "spec"}},
	{"Job", schema.GroupVersionResource{Group: "batch", Version: "v1", Resource: "jobs"}, []string{"spec", "template", "spec"}},
	{"Pod", core.SchemeGroupVersion.WithResource("pods"), []string{"spec"}},
}

type configWorkload struct {
	kind, version string
	metadata      meta.ObjectMeta
	uses          []configUse
	deployment    *apps.Deployment
	started       time.Time
}

func readConfigWorkload(o *u.Unstructured, k configWorkloadKind, ns string) (configWorkload, error) {
	if !rolloutIdentity(o, ns, "") || o.GetKind() != "" && o.GetKind() != k.kind ||
		o.GetAPIVersion() != "" && o.GetAPIVersion() != k.gvr.GroupVersion().String() {
		return configWorkload{}, kube.E(502, "Kubernetes returned conflicting workload identity.")
	}
	raw, found, err := u.NestedMap(o.Object, k.path...)
	if err != nil || !found {
		return configWorkload{}, kube.E(502, "Kubernetes did not return a Pod specification.")
	}
	var spec core.PodSpec
	if runtime.DefaultUnstructuredConverter.FromUnstructured(raw, &spec) != nil {
		return configWorkload{}, kube.E(502, "Kubernetes returned an invalid Pod specification.")
	}
	v := configWorkload{kind: k.kind, version: k.gvr.GroupVersion().String(), uses: collectConfigRefs(spec)}
	metaRaw, _, _ := u.NestedMap(o.Object, "metadata")
	if runtime.DefaultUnstructuredConverter.FromUnstructured(metaRaw, &v.metadata) != nil {
		return configWorkload{}, kube.E(502, "Kubernetes returned invalid workload metadata.")
	}
	if k.kind == "Pod" {
		start, _, _ := u.NestedString(o.Object, "status", "startTime")
		v.started, _ = time.Parse(time.RFC3339Nano, start)
	}
	if k.kind == "Deployment" {
		v.deployment = new(apps.Deployment)
		if runtime.DefaultUnstructuredConverter.FromUnstructured(o.Object, v.deployment) != nil {
			return configWorkload{}, kube.E(502, "Kubernetes returned an invalid Deployment.")
		}
	}
	return v, nil
}

func configUses(uses []configUse, ref client.ConfigReference) []configUse {
	out := []configUse{}
	for _, use := range uses {
		if use.Configuration.Kind == ref.Kind && use.Configuration.Name == ref.Name {
			use.Configuration = ref
			out = append(out, use)
		}
	}
	return out
}

func configUseState(uses []configUse) string {
	for _, u := range uses {
		if u.Effect == "restart" {
			return "restart"
		}
	}
	for _, u := range uses {
		if u.Effect == "manual" {
			return "manual"
		}
	}
	for _, u := range uses {
		if u.Effect == "refresh" {
			return "refresh"
		}
	}
	return "future"
}

func configDeploymentReplicas(d *apps.Deployment) int {
	if d.Spec.Replicas == nil {
		return 1
	}
	return int(*d.Spec.Replicas)
}

func configConsumerSummary(v configWorkload, uses []configUse, writable bool) client.ConfigConsumer {
	out := client.ConfigConsumer{Kind: v.kind, Name: v.metadata.Name, UID: string(v.metadata.UID), ResourceVersion: v.metadata.ResourceVersion, Uses: uses}
	out.State = configUseState(uses)
	switch v.kind {
	case "CronJob":
		out.State, out.Reason = "future", "New scheduled Jobs will read the current configuration."
	case "Deployment":
		d := v.deployment
		out.Replicas = new(configDeploymentReplicas(d))
		out.ReadyReplicas = new(int(d.Status.ReadyReplicas))
		ref := uses[0].Configuration
		switch {
		case *out.Replicas == 0 && d.Status.Replicas == 0:
			out.State, out.Reason = "future", "New replicas will read the current configuration."
		case *out.Replicas == 0:
			out.State, out.Reason = "unknown", "Old replicas are still terminating."
		case ref.State == "present" && configRestartSubmitted(d, ref):
			if !configDeploymentReady(d) {
				out.State, out.Reason = "unknown", "Restart submitted. Waiting for all updated replicas to become available."
				break
			}
			out.State, out.Reason = "updated", "The controller reports all replicas available after the recorded restart."
		case out.State == "manual":
			out.Reason = "Check the subPath mount manually. Its source could not be verified."
		case out.State == "future":
			out.Reason = "New Pods can use the updated Secret for future image pulls."
		case out.State != "restart":
			out.Reason = "Check whether the application reloads projected settings."
		case ref.State != "present":
			out.State, out.Reason = "unknown", "The configuration revision could not be confirmed."
		default:
			out.Reason = "No verified restart for this revision. Review a restart if needed."
			out.Eligible = writable && configRestartAllowed(d) == ""
			if reason := configRestartAllowed(d); reason != "" {
				out.Reason = reason
			}
		}
	default:
		out.State, out.Reason = "manual", "Use the workload owner to review changes."
	}
	return out
}

func (s *Server) configConsumers(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	ns := r.PathValue("ns")
	if _, err := s.operationsAccess(r, ns); err != nil {
		return err
	}
	query := r.URL.Query()
	kind, name, uid := query.Get("kind"), query.Get("name"), query.Get("uid")
	if !kube.Name(name) || len(uid) > 128 || kind != "Deployment" && configKindResource(kind) == "" || kind == "Deployment" && uid == "" {
		return kube.E(400, "Choose a configuration reference or identify the current Deployment.")
	}
	ctx := r.Context()
	k := kube.NewClients(s.Cluster.Base, h)
	dyn, err := k.Dynamic()
	if err != nil {
		return rolloutReadError(err, "Workload inventory unavailable.")
	}
	out := client.ConfigConsumerReport{
		References: []client.ConfigReference{}, Consumers: []client.ConfigConsumer{}, Warnings: []string{},
		Coverage: "complete", ObservedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
	writable := s.configCanWrite(r)
	if kind == "Deployment" {
		release, err := dyn.Resource(configWorkloadKinds[0].gvr).Namespace(ns).Get(ctx, name, meta.GetOptions{})
		if err != nil {
			return rolloutReadError(err, "Could not read the selected Deployment.")
		}
		if string(release.GetUID()) != uid || release.GetName() != name {
			return kube.E(409, "The selected Deployment was replaced.")
		}
		v, err := readConfigWorkload(release, configWorkloadKinds[0], ns)
		if err != nil {
			return err
		}
		seen := map[[2]string]bool{}
		for _, use := range v.uses {
			ref := use.Configuration
			key := [2]string{ref.Kind, ref.Name}
			if seen[key] {
				continue
			}
			seen[key] = true
			if len(out.References) >= 40 {
				out.Warnings = append(out.Warnings, "Configuration references exceeded the display limit.")
				break
			}
			ref = readConfigReference(ctx, k, ns, ref.Kind, ref.Name)
			ref.ChangedAt = s.configEditTime(ns, ref)
			out.References = append(out.References, ref)
			out.Consumers = append(out.Consumers, configConsumerSummary(v, configUses(v.uses, ref), writable))
			if ref.State == "unknown" {
				out.Warnings = append(out.Warnings, fmt.Sprintf("%s %s metadata unavailable.", ref.Kind, ref.Name))
			}
		}
	} else {
		ref := readConfigReference(ctx, k, ns, kind, name)
		ref.ChangedAt = s.configEditTime(ns, ref)
		if uid != "" && uid != ref.UID {
			return kube.E(409, "The configuration identity could not be verified.")
		}
		out.Reference = &ref
		if ref.State == "unknown" {
			out.Warnings = append(out.Warnings, "Configuration metadata unavailable.")
		}
		var inventory []configWorkload
		budget := 24
		for _, kind := range configWorkloadKinds {
			api := dyn.Resource(kind.gvr).Namespace(ns)
			err := rolloutList(ctx, &budget, meta.ListOptions{}, func(opts meta.ListOptions) ([]u.Unstructured, string, error) {
				l, err := api.List(ctx, opts)
				if err != nil {
					return nil, "", err
				}
				return l.Items, l.GetContinue(), nil
			}, func(o *u.Unstructured) error {
				v, err := readConfigWorkload(o, kind, ns)
				if err == nil {
					v.uses = configUses(v.uses, ref)
					inventory = append(inventory, v)
				}
				return err
			})
			if err != nil {
				out.Warnings = append(out.Warnings, kind.kind+" inventory incomplete.")
			}
		}
		out.Consumers = summarizeConfigConsumers(inventory, writable)
	}
	if len(out.Warnings) != 0 {
		out.Coverage = "partial"
	}
	if len(out.Consumers) > 100 {
		out.Consumers = out.Consumers[:100]
		out.Coverage = "partial"
		out.Warnings = append(out.Warnings, "Only the first 100 consumer rows are shown.")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	for len(out.Consumers) > 0 {
		raw, _ := json.Marshal(out)
		if len(raw) <= 512<<10 {
			break
		}
		out.Consumers = out.Consumers[:len(out.Consumers)/2]
		if out.Coverage == "complete" {
			out.Coverage = "partial"
			out.Warnings = append(out.Warnings, "Some consumers exceeded the response size limit.")
		}
	}
	output(w, 200, out)
	return nil
}

func summarizeConfigConsumers(inventory []configWorkload, writable bool) []client.ConfigConsumer {
	byUID := make(map[string]*configWorkload, len(inventory))
	for i, row := range inventory {
		byUID[string(row.metadata.UID)] = &inventory[i]
	}
	owner := func(row configWorkload) *configWorkload {
		if len(row.metadata.OwnerReferences) != 1 {
			return nil
		}
		ref := row.metadata.OwnerReferences[0]
		p := byUID[string(ref.UID)]
		if ref.Controller == nil || !*ref.Controller || p == nil || p.kind != ref.Kind || p.version != ref.APIVersion || p.metadata.Name != ref.Name {
			return nil
		}
		return p
	}
	// Fold matching owned Pods into their consumer row. Keep a child visible
	// when it uses a reference differently or an older revision still uses it.
	started := map[string]time.Time{}
	covered := map[string]bool{}
	for _, row := range inventory {
		if len(row.uses) == 0 {
			continue
		}
		for p, depth := owner(row), 0; p != nil && depth < 4; p, depth = owner(*p), depth+1 {
			if len(p.uses) != 0 {
				if slices.ContainsFunc(row.uses, func(use configUse) bool { return !slices.Contains(p.uses, use) }) {
					break
				}
				uid := string(p.metadata.UID)
				if row.started.After(started[uid]) {
					started[uid] = row.started
				}
				covered[string(row.metadata.UID)] = true
			}
		}
	}
	out := []client.ConfigConsumer{}
	for _, row := range inventory {
		if len(row.uses) != 0 && !covered[string(row.metadata.UID)] {
			summary := configConsumerSummary(row, row.uses, writable)
			if at := started[string(row.metadata.UID)]; !at.IsZero() {
				summary.StartedAt = at.Format(time.RFC3339Nano)
			}
			out = append(out, summary)
		}
	}
	slices.SortFunc(out, func(a, b client.ConfigConsumer) int {
		if order := cmp.Compare(a.Kind, b.Kind); order != 0 {
			return order
		}
		return cmp.Compare(a.Name, b.Name)
	})
	return out
}
