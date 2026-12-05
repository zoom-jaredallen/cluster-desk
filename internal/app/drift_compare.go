package app

import (
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"go.yaml.in/yaml/v3"
	"k8s.io/apimachinery/pkg/api/resource"
)

var (
	driftQuantity = regexp.MustCompile(`^[+]?([0-9]+([.][0-9]*)?|[.][0-9]+)([numkMGTPE]|[KMGTPE]i|[eE][-+]?[0-9]{1,2})?$`)
	driftKind     = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]{0,62}$`)
	driftDisplay  = regexp.MustCompile(`^[a-zA-Z0-9_./:@+*^~=<> -]{1,256}$`)
	driftBad      = kube.E(400, "Use one rendered YAML or JSON object with a supported API, metadata.name, metadata.namespace and explicit settings. Remove aliases, duplicates and nonstandard tags.")
)

// A positive list keeps arbitrary values, annotations, commands and credentials
// out of both differences and fingerprints. Match containers by name, never index.
var driftPaths = func() map[string]map[string]bool {
	paths := map[string]map[string]bool{}
	add := func(k, fields string) {
		if paths[k] == nil {
			paths[k] = map[string]bool{}
		}
		for _, p := range strings.Fields(fields) {
			paths[k]["spec."+p] = true
		}
	}
	for _, k := range []string{"Deployment", "DaemonSet", "StatefulSet"} {
		add(k, "minReadySeconds revisionHistoryLimit template.spec.serviceAccountName template.spec.nodeSelector.kubernetes\\.io/arch template.spec.nodeName template.spec.runtimeClassName template.spec.terminationGracePeriodSeconds")
		for _, group := range []string{"containers", "initContainers"} {
			for _, f := range strings.Fields("image imagePullPolicy resources.requests.cpu resources.requests.memory resources.limits.cpu resources.limits.memory") {
				add(k, "template.spec."+group+".*."+f)
			}
		}
	}
	add("Deployment", "replicas paused progressDeadlineSeconds strategy.type strategy.rollingUpdate.maxSurge strategy.rollingUpdate.maxUnavailable")
	add("DaemonSet", "updateStrategy.type updateStrategy.rollingUpdate.maxUnavailable updateStrategy.rollingUpdate.maxSurge")
	add("StatefulSet", "replicas serviceName podManagementPolicy updateStrategy.type updateStrategy.rollingUpdate.partition")
	add("Service", "type externalTrafficPolicy internalTrafficPolicy sessionAffinity clusterIP allocateLoadBalancerNodePorts loadBalancerClass")
	add("PersistentVolumeClaim", "storageClassName volumeMode resources.requests.storage")
	for _, k := range []string{"Kustomization", "HelmRelease", "GitRepository", "HelmRepository", "OCIRepository", "HelmChart"} {
		add(k, "interval suspend timeout")
	}
	add("Kustomization", "path prune wait force targetNamespace serviceAccountName sourceRef.kind sourceRef.name sourceRef.namespace retryInterval")
	add("HelmRelease", "releaseName targetNamespace storageNamespace serviceAccountName chartRef.kind chartRef.name chartRef.namespace chart.spec.chart chart.spec.version chart.spec.sourceRef.kind chart.spec.sourceRef.name chart.spec.sourceRef.namespace driftDetection.mode install.remediation.retries upgrade.remediation.retries upgrade.remediation.strategy maxHistory")
	add("GitRepository", "ref.branch ref.tag ref.semver ref.commit ref.name recurseSubmodules")
	add("OCIRepository", "ref.tag ref.semver ref.digest")
	add("HelmRepository", "type provider")
	add("HelmChart", "chart version sourceRef.name sourceRef.kind reconcileStrategy")
	return paths
}()

func safeDriftYAML(n *yaml.Node, depth int) bool {
	if depth > 32 || n.Anchor != "" || n.Kind == yaml.AliasNode || n.Style&yaml.TaggedStyle != 0 {
		return false
	}
	if n.Kind == yaml.MappingNode {
		seen := map[string]bool{}
		for i := 0; i < len(n.Content); i += 2 {
			k := n.Content[i]
			if k.Kind != yaml.ScalarNode || k.Tag != "!!str" || seen[k.Value] {
				return false
			}
			seen[k.Value] = true
		}
	}
	for _, child := range n.Content {
		if !safeDriftYAML(child, depth+1) {
			return false
		}
	}
	return true
}

func driftProjection(obj map[string]any) (map[string]string, bool, error) {
	allowed := driftPaths[field(obj, "kind")]
	result := map[string]string{}
	skipped := false
	var visit func(any, string, string) error
	visit = func(value any, pattern, path string) error {
		if allowed[pattern] {
			switch value.(type) {
			case string, int, int64, float64, bool:
			default:
				return driftBad
			}
			v := fmt.Sprint(value)
			if len(v) > 256 {
				return driftBad
			}
			if strings.Contains(pattern, ".resources.") {
				if !driftQuantity.MatchString(v) {
					return driftBad
				}
				q, err := resource.ParseQuantity(v)
				if err != nil || q.Sign() < 0 {
					return driftBad
				}
				v = q.AsDec().String()
				if strings.Contains(v, ".") {
					v = strings.TrimRight(strings.TrimRight(v, "0"), ".")
				}
			}
			if len(result) >= 512 {
				return driftBad
			}
			result[path] = v
			return nil
		}
		known := pattern == "spec"
		for p := range allowed {
			if strings.HasPrefix(p, pattern+".") {
				known = true
				break
			}
		}
		if !known {
			skipped = true
			return nil
		}
		switch node := value.(type) {
		case map[string]any:
			if pattern == "spec.template.spec.containers" || pattern == "spec.template.spec.initContainers" {
				return driftBad
			}
			for k, v := range node {
				if strings.Contains(k, "\\") {
					skipped = true
					continue
				}
				if err := visit(v, pattern+"."+strings.ReplaceAll(k, ".", "\\."), path+"."+k); err != nil {
					return err
				}
			}
		case []any:
			if pattern != "spec.template.spec.containers" && pattern != "spec.template.spec.initContainers" {
				return driftBad
			}
			seen := map[string]bool{}
			for _, v := range node {
				m, _ := v.(map[string]any)
				name := field(m, "name")
				if !kube.Label(name) || seen[name] {
					return driftBad
				}
				seen[name] = true
				for k, x := range m {
					if k == "name" {
						continue
					}
					if strings.ContainsAny(k, ".\\") {
						skipped = true
						continue
					}
					if err := visit(x, pattern+".*."+k, path+"["+name+"]."+k); err != nil {
						return err
					}
				}
			}
		default:
			return driftBad
		}
		return nil
	}
	err := visit(obj["spec"], "spec", "spec")
	return result, skipped, err
}

func driftVisible(value string) string {
	if !driftDisplay.MatchString(value) || strings.Contains(value, "://") || strings.Contains(value, "@") && !strings.Contains(value, "@sha256:") {
		return "Value hidden"
	}
	return value
}

func (s *Server) compareDrift(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	var in client.DriftInput
	if err := decodeLimit(w, r, &in, 256<<10); err != nil {
		return err
	}
	if len(in.Manifest) > 128<<10 {
		return driftBad
	}
	var doc yaml.Node
	dec := yaml.NewDecoder(strings.NewReader(in.Manifest))
	if dec.Decode(&doc) != nil || !safeDriftYAML(&doc, 0) || dec.Decode(new(yaml.Node)) != io.EOF {
		return driftBad
	}
	var desired map[string]any
	if doc.Decode(&desired) != nil {
		return driftBad
	}
	kind, ns, name := field(desired, "kind"), field(desired, "metadata", "namespace"), field(desired, "metadata", "name")
	g, ok := driftResources[kind]
	if !ok || field(desired, "apiVersion") != g.GroupVersion().String() || !kube.Label(ns) || !storageValidName(name) {
		return driftBad
	}
	if in.Namespace != "" && in.Namespace != ns || in.Kind != "" && in.Kind != kind || in.Name != "" && in.Name != name {
		return kube.E(409, "The manifest does not match the selected resource.")
	}
	if _, err := s.operationsAccess(r, ns); err != nil {
		return err
	}
	want, skipped, err := driftProjection(desired)
	if err != nil || len(want) == 0 {
		return driftBad
	}
	api, err := kube.NewClients(s.Cluster.Base, h).Dynamic()
	if err != nil {
		return kube.E(502, "The Kubernetes client is unavailable.")
	}
	live, err := driftRead(r.Context(), api, kind, ns, name, in.UID)
	if err != nil {
		return err
	}
	current, _, err := driftProjection(live.Object)
	if err != nil {
		return kube.E(422, "The live settings cannot be compared safely.")
	}
	out := client.DriftComparison{Namespace: ns, Name: name, Kind: kind, UID: string(live.GetUID()), ResourceVersion: live.GetResourceVersion(), Skipped: skipped}
	for path, v := range want {
		got, found := current[path]
		row := client.DriftField{Path: path, Desired: driftVisible(v), Live: driftVisible(got), State: "different"}
		switch {
		case !found:
			row.Live = "Not set"
			row.State = "absent"
			out.Different++
		case got == v:
			row.State = "matched"
			out.Matched++
		default:
			out.Different++
		}
		out.Fields = append(out.Fields, row)
	}
	slices.SortFunc(out.Fields, func(a, b client.DriftField) int {
		if a.State == b.State {
			return strings.Compare(a.Path, b.Path)
		}
		return strings.Compare(a.State, b.State)
	})
	output(w, 200, out)
	return nil
}
