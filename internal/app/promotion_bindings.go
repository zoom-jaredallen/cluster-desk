package app

import (
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	network "k8s.io/api/networking/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

func (q *promotionSession) destination(dep *apps.Deployment, image string) (destinationSnapshot, error) {
	var dst destinationSnapshot
	var nodes []*core.Node
	if q.access.coverage == "cluster" {
		visible, more, err := imageObservationPage[core.Node](q.ctx, q.updates.clients, "", "", "nodes", "Node")
		if err != nil || more {
			return dst, kube.E(409, "Destination node inventory is unavailable or incomplete.")
		}
		nodes = visible
	}
	dst.Required = updateRequiredPlatforms(dep, nodes)
	dst.Retained = []string{fmt.Sprintf("%d destination replicas and existing placement and resource settings.", *dep.Spec.Replicas)}
	b := promotionBindings{session: q, observed: map[string]string{}, secrets: map[string]promotionSecretEvidence{}, configs: map[string]map[string]bool{}}
	if err := b.pod(dep, image); err != nil {
		return dst, err
	}
	if err := b.routes(dep, &dst); err != nil {
		return dst, err
	}
	if len(b.secrets) > 0 || len(b.configs) > 0 {
		dst.Retained = append(dst.Retained, "Existing destination Secret and ConfigMap bindings, including credential slots.")
	}
	for _, volume := range dep.Spec.Template.Spec.Volumes {
		if volume.PersistentVolumeClaim != nil {
			dst.Persistent = true
			break
		}
	}
	if dst.Persistent {
		dst.Retained = append(dst.Retained, "Existing destination claims and storage classes. No volume contents are transferred.")
	}
	// Preserve only a digest of identity and revision evidence. Do not
	// retain Secret bodies, Pod environment or provider configuration.
	dst.Binding = sgDigest([]any{b.observed, dst.Probes})
	surge := adviceSurge(dep)
	if surge < 0 {
		dst.Policy = append(dst.Policy, "The destination rollout strategy or surge cannot be verified.")
	} else {
		dst.Policy = append(dst.Policy, adviceNamespacePolicy(q.ctx, q.updates.core, dep, dep, surge)...)
		dst.Policy = append(dst.Policy, q.placement(dep, surge, nodes)...)
	}
	return dst, nil
}

// Cache key presence and verification outcomes only. Neither values nor
// Kubernetes metadata should survive the individual binding check.
type promotionSecretEvidence struct {
	kind                 core.SecretType
	keys                 map[string]bool
	certificate, matches bool
}

func promotionKeys[V any](b *promotionBindings, data map[string]V) (map[string]bool, error) {
	if len(data) > 4096-b.keyCount {
		return nil, kube.E(409, "The destination has too many binding keys for one review.")
	}
	b.keyCount += len(data)
	keys := make(map[string]bool, len(data))
	for key := range data {
		if len(key) > 253 {
			return nil, kube.E(409, "Invalid binding key.")
		}
		keys[key] = true
	}
	return keys, nil
}

type promotionBindings struct {
	keyCount int
	ref      updateImageReference
	session  *promotionSession
	observed map[string]string
	secrets  map[string]promotionSecretEvidence
	configs  map[string]map[string]bool
}

func (b *promotionBindings) bind(kind string, obj meta.Object, scope, name string, spec any) error {
	if !diagnosticIdentity(obj, scope, name) || obj.GetDeletionTimestamp() != nil || len(b.observed) >= 128 {
		return kube.E(409, "Destination binding identity is stale or evidence exceeded the inspection limit.")
	}
	b.observed[kind+"/"+name] = sgDigest([]any{obj.GetUID(), spec})
	return nil
}

func (b *promotionBindings) secret(name, key string, pull, certificate bool) error {
	q := b.session
	v, ok := b.secrets[name]
	if !ok {
		if err := q.updates.require("", "secrets", "get", name); err != nil {
			return err
		}
		raw, err := q.updates.core.Secrets(q.ns).Get(q.ctx, name, meta.GetOptions{})
		if err != nil {
			return diagnosticReadError(err, "A destination Secret binding could not be read.")
		}
		if err := b.bind("secret", raw, q.ns, name, raw.ResourceVersion); err != nil {
			return err
		}
		keys, err := promotionKeys(b, raw.Data)
		if err != nil {
			return err
		}
		v = promotionSecretEvidence{kind: raw.Type, keys: keys, certificate: raw.Type == core.SecretTypeTLS && len(raw.Data[core.TLSCertKey]) > 0 && len(raw.Data[core.TLSPrivateKeyKey]) > 0,
			matches: pull && promotionPullSecretMatches(raw, b.ref)}
		b.secrets[name] = v
	}
	if v.kind == core.SecretTypeServiceAccountToken {
		return kube.E(409, "An explicit service account token Secret cannot be used as a promotion binding.")
	}
	if pull {
		switch v.kind {
		case core.SecretTypeDockerConfigJson:
			key = core.DockerConfigJsonKey
		case core.SecretTypeDockercfg:
			key = core.DockerConfigKey
		default:
			return kube.E(409, "An existing destination pull Secret has an unsupported type.")
		}
	}
	if certificate {
		if !v.certificate {
			return kube.E(409, "A destination route's TLS binding cannot be verified.")
		}
	}
	if key != "" && !v.keys[key] {
		return kube.E(409, "An existing destination Secret is missing a required key.")
	}
	return nil
}

func (b *promotionBindings) config(name, key string) error {
	q := b.session
	v, ok := b.configs[name]
	if !ok {
		if err := q.updates.require("", "configmaps", "get", name); err != nil {
			return err
		}
		raw, err := q.updates.core.ConfigMaps(q.ns).Get(q.ctx, name, meta.GetOptions{})
		if err != nil {
			return diagnosticReadError(err, "A destination ConfigMap binding could not be read.")
		}
		if err := b.bind("config", raw, q.ns, name, raw.ResourceVersion); err != nil {
			return err
		}
		v, err = promotionKeys(b, raw.Data)
		if err != nil {
			return err
		}
		b.configs[name] = v
	}
	if key != "" && !v[key] {
		return kube.E(409, "An existing destination ConfigMap is missing a required key.")
	}
	return nil
}

func (b *promotionBindings) claim(name string) error {
	q := b.session
	claim, err := q.updates.core.PersistentVolumeClaims(q.ns).Get(q.ctx, name, meta.GetOptions{})
	if err != nil {
		return diagnosticReadError(err, "An existing destination claim could not be verified.")
	}
	if claim.Status.Phase != core.ClaimBound || claim.Spec.VolumeName == "" {
		return kube.E(409, "Wait for the retained destination claim to bind before promotion.")
	}
	if err := b.bind("claim", claim, q.ns, name, claim.ResourceVersion); err != nil {
		return err
	}
	if claim.Spec.StorageClassName == nil || *claim.Spec.StorageClassName == "" {
		return nil
	}
	storage, err := q.updates.clients.Metadata()
	if err != nil {
		return diagnosticReadError(err, "Destination storage class API unavailable.")
	}
	class, err := storage.Resource(schema.GroupVersionResource{Group: "storage.k8s.io", Version: "v1", Resource: "storageclasses"}).Get(q.ctx, *claim.Spec.StorageClassName, meta.GetOptions{})
	if err != nil {
		return diagnosticReadError(err, "The destination claim's storage class could not be verified.")
	}
	return b.bind("storage-class", class, "", *claim.Spec.StorageClassName, class.ResourceVersion)
}

func (b *promotionBindings) volume(v core.Volume) error {
	switch {
	case v.PersistentVolumeClaim != nil:
		return b.claim(v.PersistentVolumeClaim.ClaimName)
	case v.ConfigMap != nil:
		for _, item := range v.ConfigMap.Items {
			if err := b.config(v.ConfigMap.Name, item.Key); err != nil {
				return err
			}
		}
		return b.config(v.ConfigMap.Name, "")
	case v.Secret != nil:
		for _, item := range v.Secret.Items {
			if err := b.secret(v.Secret.SecretName, item.Key, false, false); err != nil {
				return err
			}
		}
		return b.secret(v.Secret.SecretName, "", false, false)
	case v.Projected != nil:
		for _, src := range v.Projected.Sources {
			var err error
			switch {
			case src.ConfigMap != nil:
				err = b.volume(core.Volume{VolumeSource: core.VolumeSource{ConfigMap: &core.ConfigMapVolumeSource{
					LocalObjectReference: src.ConfigMap.LocalObjectReference, Items: src.ConfigMap.Items, Optional: src.ConfigMap.Optional}}})
			case src.Secret != nil:
				err = b.volume(core.Volume{VolumeSource: core.VolumeSource{Secret: &core.SecretVolumeSource{
					SecretName: src.Secret.Name, Items: src.Secret.Items, Optional: src.Secret.Optional}}})
			case src.ServiceAccountToken != nil, src.DownwardAPI != nil:
			default:
				err = kube.E(409, "Review the unsupported destination volume projection with its owner.")
			}
			if err != nil {
				return err
			}
		}
		return nil
	case v.EmptyDir != nil, v.DownwardAPI != nil:
		return nil
	default:
		return kube.E(409, "Review the unsupported destination storage binding with its owner.")
	}
}

func (b *promotionBindings) environment(c core.Container) error {
	for _, from := range c.EnvFrom {
		if from.SecretRef != nil {
			if err := b.secret(from.SecretRef.Name, "", false, false); err != nil {
				return err
			}
		}
		if from.ConfigMapRef != nil {
			if err := b.config(from.ConfigMapRef.Name, ""); err != nil {
				return err
			}
		}
	}
	for _, env := range c.Env {
		if env.ValueFrom == nil {
			continue
		}
		if ref := env.ValueFrom.SecretKeyRef; ref != nil {
			if err := b.secret(ref.Name, ref.Key, false, false); err != nil {
				return err
			}
		}
		if ref := env.ValueFrom.ConfigMapKeyRef; ref != nil {
			if err := b.config(ref.Name, ref.Key); err != nil {
				return err
			}
		}
	}
	return nil
}

func (b *promotionBindings) pod(dep *apps.Deployment, image string) error {
	q := b.session
	p := dep.Spec.Template.Spec
	account := p.ServiceAccountName
	if account == "" {
		account = "default"
	}
	sa, err := q.updates.core.ServiceAccounts(q.ns).Get(q.ctx, account, meta.GetOptions{})
	if err != nil {
		return diagnosticReadError(err, "The destination ServiceAccount could not be verified.")
	}
	if err := b.bind("service-account", sa, q.ns, account, sa.ResourceVersion); err != nil {
		return err
	}
	ref, known := parseUpdateImage(image)
	if !known {
		return kube.E(409, "Destination pull access could not be checked for this image reference.")
	}
	b.ref = ref
	pull := p.ImagePullSecrets
	if len(pull) == 0 {
		pull = sa.ImagePullSecrets
	}
	for _, r := range pull {
		if err := b.secret(r.Name, "", true, false); err != nil {
			return err
		}
	}
	if err := b.pullAccess(ref, pull); err != nil {
		return err
	}
	for _, c := range slices.Concat(p.Containers, p.InitContainers) {
		if err := b.environment(c); err != nil {
			return err
		}
	}
	for _, v := range p.Volumes {
		if err := b.volume(v); err != nil {
			return err
		}
	}
	return q.updates.updateDataRecovery(dep, dep.Generation)
}

func (b *promotionBindings) routes(dep *apps.Deployment, dst *destinationSnapshot) error {
	q := b.session
	api := q.updates.core
	services := map[string]bool{}
	budget := rolloutMaxPages
	err := rolloutList(q.ctx, &budget, meta.ListOptions{}, func(opts meta.ListOptions) ([]core.Service, string, error) {
		l, err := api.Services(q.ns).List(q.ctx, opts)
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.Continue, nil
	}, func(s *core.Service) error {
		if len(s.Spec.Selector) == 0 || !labels.SelectorFromSet(s.Spec.Selector).Matches(labels.Set(dep.Spec.Template.Labels)) {
			return nil
		}
		if services[s.Name] {
			return kube.E(409, "The destination returned duplicate Service identities.")
		}
		services[s.Name] = true
		return b.bind("service", s, q.ns, s.Name, s.Spec)
	})
	if err != nil {
		return diagnosticReadError(err, "Destination Service routes could not be verified.")
	}
	dst.Probes = promotionChecks(q.engine.server.RouteProbes, q.ns, services)
	if len(services) == 0 {
		return nil
	}
	dst.Retained = append(dst.Retained, "Existing destination Services and their routing configuration.")
	networking, err := q.updates.clients.NetworkingV1()
	if err != nil {
		return diagnosticReadError(err, "Destination Ingress API unavailable.")
	}
	err = rolloutList(q.ctx, &budget, meta.ListOptions{}, func(opts meta.ListOptions) ([]network.Ingress, string, error) {
		l, err := networking.Ingresses(q.ns).List(q.ctx, opts)
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.Continue, nil
	}, func(in *network.Ingress) error {
		if !promotionIngressTargets(in, services) {
			return nil
		}
		if err := b.bind("ingress", in, q.ns, in.Name, in.Spec); err != nil {
			return err
		}
		dst.Routes = true
		for _, tls := range in.Spec.TLS {
			if tls.SecretName == "" {
				return kube.E(409, "The destination Ingress TLS binding could not be resolved.")
			}
			if err := b.secret(tls.SecretName, "", false, true); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return diagnosticReadError(err, "Destination Ingress routes or TLS bindings could not be verified.")
	}
	if dst.Routes {
		dst.Retained = append(dst.Retained, "Existing Ingress hosts and local TLS bindings.")
	}
	return nil
}

func promotionIngressTargets(in *network.Ingress, services map[string]bool) bool {
	use := func(back *network.IngressBackend) bool {
		return back != nil && back.Service != nil && services[back.Service.Name]
	}
	if use(in.Spec.DefaultBackend) {
		return true
	}
	for _, rule := range in.Spec.Rules {
		if rule.HTTP != nil && slices.ContainsFunc(rule.HTTP.Paths, func(path network.HTTPIngressPath) bool { return use(&path.Backend) }) {
			return true
		}
	}
	return false
}

// The receipt retains only digests of the reviewed probe definitions. A
// changed Service, Ingress, address or marker cannot silently drop a check.
func promotionChecks(probes []RouteProbe, ns string, services map[string]bool) []string {
	var expected []string
	for _, p := range probes {
		if p.Namespace == ns && services[p.Service] {
			expected = append(expected, sgDigest(p))
		}
	}
	slices.Sort(expected)
	return expected
}

func promotionRouteMatches(expected []string, probes []RouteProbe, ns string, routes []diagnosedRoute) map[string]RouteProbe {
	matches := make(map[string]RouteProbe)
	for _, p := range probes {
		if !slices.Contains(expected, sgDigest(p)) {
			continue
		}
		for _, row := range routes {
			if routeProbeMatches(p, ns, row) {
				matches[p.ID] = p
				break
			}
		}
	}
	if len(matches) != len(expected) {
		return nil
	}
	return matches
}

func (q *promotionSession) routeVerification(dep *apps.Deployment, expected []string) (string, bool) {
	s := q.engine.server
	if len(expected) == 0 {
		return "Route reachability: no check configured for this destination.", true
	}
	root := routeRoot{"Deployment", dep.Name, string(dep.UID)}
	result, routes, err := s.diagnoseRoutes(q.r, q.http, q.ns, root)
	if err != nil || result.State != "complete" {
		return "Route reachability: authorized route evidence is unavailable or incomplete.", false
	}
	matched := promotionRouteMatches(expected, s.RouteProbes, q.ns, routes)
	if len(matched) != len(expected) {
		return "Route reachability: a reviewed Service, Ingress or check is missing or changed.", false
	}
	for _, probe := range matched {
		for _, row := range routes {
			if !routeProbeMatches(probe, q.ns, row) {
				continue
			}
			select {
			case routeSlots <- struct{}{}:
			default:
				return "Route reachability: check is busy.", false
			}
			check := runRouteProbe(q.ctx, row.path.Id, probe, s.routeProbeIO)
			<-routeSlots
			if check.Status != "passed" {
				return "Route reachability: a reviewed check did not pass.", false
			}
			break
		}
	}
	return "Route reachability: all reviewed destination checks passed.", true
}

func (q *promotionSession) placement(dep *apps.Deployment, surge int, visible []*core.Node) []string {
	block := []string{"Could not verify sufficient destination placement and rollout capacity."}
	if q.access.coverage != "cluster" || len(visible) == 0 || len(visible) > 100 ||
		*dep.Spec.Replicas > adviceMaxPods {
		return block
	}
	pod := core.Pod{Spec: dep.Spec.Template.Spec}
	if pod.Spec.NodeName != "" || slices.ContainsFunc(diagnosticPodFindings(&pod), func(f client.OperationFinding) bool { return f.Code != "storage" }) {
		return block
	}
	plan := placementPlan{pod: pod, requests: diagnosticRequests(&pod)}
	for _, v := range pod.Spec.Volumes {
		if v.PersistentVolumeClaim != nil {
			plan.claims = append(plan.claims, v.PersistentVolumeClaim.ClaimName)
		}
	}
	volume := client.CapacityReport{}
	plan.checkVolumes(q.ctx, q.updates.core, q.ns, true, &volume)
	if volume.VolumeState != "available" {
		return block
	}
	assigned := assignedPodPages(q.ctx, q.updates.core, diagnosticAccess{coverage: "cluster", scopes: []string{""}}, capacityDemand)
	if assigned.state != "available" {
		return block
	}
	nodes := make([]core.Node, len(visible))
	known := make(map[string]bool, len(visible))
	for i, n := range visible {
		known[n.Name], nodes[i] = true, *n
	}
	seen := map[string]bool{}
	for _, demand := range assigned.items {
		if seen[demand.uid] || !known[demand.node] {
			return block
		}
		seen[demand.uid] = true
	}
	if surge > 0 && adviceFit(&plan, nodes, assigned.items, surge) < surge {
		return block
	}
	appsAPI, err := q.updates.clients.AppsV1()
	selector, selectorErr := meta.LabelSelectorAsSelector(dep.Spec.Selector)
	if err != nil || selectorErr != nil || selector.Empty() {
		return block
	}
	owner := rolloutOwner{"Deployment", dep.Name, dep.UID}
	owned := map[string]string{}
	budget := rolloutMaxPages
	err = rolloutList(q.ctx, &budget, meta.ListOptions{LabelSelector: selector.String()}, func(o meta.ListOptions) ([]apps.ReplicaSet, string, error) {
		page, err := appsAPI.ReplicaSets(q.ns).List(q.ctx, o)
		if err != nil {
			return nil, "", err
		}
		return page.Items, page.Continue, nil
	}, func(rs *apps.ReplicaSet) error {
		yes, ambiguous := owner.owns(rs)
		if ambiguous || yes && (!rolloutIdentity(rs, q.ns, "") || owned[rs.Name] != "") {
			return kube.E(409, block[0])
		}
		if yes {
			owned[rs.Name] = string(rs.UID)
		}
		return nil
	})
	if err != nil {
		return block
	}
	retained := slices.DeleteFunc(assigned.items, func(p capacityPodDemand) bool {
		o := p.owner
		return o.namespace == q.ns && o.kind == "ReplicaSet" && owned[o.name] == o.uid
	})
	replicas := int(*dep.Spec.Replicas)
	if adviceFit(&plan, nodes, retained, replicas) < replicas {
		return block
	}
	return nil
}

func (b *promotionBindings) pullAccess(ref updateImageReference, pull []core.LocalObjectReference) error {
	profile, err := b.session.registryProfile(ref)
	if err != nil {
		return err
	}
	if profile.TokenFile == "" {
		// The independent digest request must still pass with the
		// anonymous profile before this can enter a review.
		return nil
	}
	for _, secret := range pull {
		if b.secrets[secret.Name].matches {
			return nil
		}
	}
	return kube.E(409, "The reviewed repository needs an existing destination pull credential for its host and repository.")
}

func promotionPullSecretMatches(s *core.Secret, ref updateImageReference) bool {
	if s == nil {
		return false
	}
	var entries map[string]struct {
		Auth, Username, Password, IdentityToken, RegistryToken string
	}
	if s.Type == core.SecretTypeDockerConfigJson {
		doc := struct{ Auths json.RawMessage }{}
		if json.Unmarshal(s.Data[core.DockerConfigJsonKey], &doc) != nil || json.Unmarshal(doc.Auths, &entries) != nil {
			return false
		}
	} else if json.Unmarshal(s.Data[core.DockerConfigKey], &entries) != nil {
		return false
	}
	for address, credential := range entries {
		if !strings.Contains(address, "://") {
			address = "https://" + address
		}
		u, err := url.Parse(address)
		if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || canonicalUpdateRegistry(u.Host) != ref.host {
			continue
		}
		repo := strings.Trim(u.Path, "/")
		if repo != "" && !(ref.host == "docker.io" && repo == "v1") && ref.repository != repo && !strings.HasPrefix(ref.repository, repo+"/") {
			continue
		}
		if credential.Auth != "" || credential.IdentityToken != "" || credential.RegistryToken != "" || credential.Username != "" && credential.Password != "" {
			return true
		}
	}
	return false
}
