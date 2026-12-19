package app

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/util/validation"
)

// Keep only settings that affect source selection. In particular never project
// raw arguments, provider URLs, environment values or parser error text.
type externalController struct {
	ref, revision, namespace, provider, policy, prefix, problem string
	sources, domains, exclusions, types                         []string
	selector                                                    labels.Selector
	ignoreTLS, ignoreRules, internal, ready                     bool
}

func externalName(s string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), ".")
}
func externalWithin(name, zone string) bool {
	return name == zone || strings.HasSuffix(name, "."+zone)
}
func (x externalController) accepts(name string) bool {
	match := len(x.domains) == 0
	for _, d := range x.domains {
		match = match || externalWithin(name, d)
	}
	for _, d := range x.exclusions {
		if externalWithin(name, d) {
			return false
		}
	}
	return match
}
func (x externalController) watches(ns string, set map[string]string) bool {
	return (x.namespace == "" || x.namespace == ns) && x.selector != nil && x.selector.Matches(labels.Set(set))
}

func readExternalController(ctx context.Context, c *kube.Clients, ref string) externalController {
	x := externalController{ref: ref, provider: "ExternalDNS", problem: "Check the configured ExternalDNS Deployment and its read permission."}
	ns, name, ok := strings.Cut(ref, "/")
	api, err := c.AppsV1()
	if !ok || err != nil {
		return x
	}
	d, err := api.Deployments(ns).Get(ctx, name, meta.GetOptions{})
	if err != nil || d.Namespace != ns || d.Name != name || d.UID == "" || d.ResourceVersion == "" {
		return x
	}
	x.revision = ref + "/" + string(d.UID) + "/" + d.ResourceVersion
	n := int32(1)
	if d.Spec.Replicas != nil {
		n = *d.Spec.Replicas
	}
	x.ready = n > 0 && d.DeletionTimestamp == nil && d.Status.ObservedGeneration == d.Generation && d.Status.UpdatedReplicas == n && d.Status.AvailableReplicas == n && d.Status.Replicas == n
	x.problem = "Identify one ExternalDNS container with explicit source arguments."
	var container *core.Container
	for i := range d.Spec.Template.Spec.Containers {
		v := &d.Spec.Template.Spec.Containers[i]
		if !slices.ContainsFunc(append(slices.Clone(v.Command), v.Args...), func(a string) bool { return a == "--source" || strings.HasPrefix(a, "--source=") }) {
			continue
		}
		if container != nil {
			return x
		}
		container = v
	}
	if container == nil {
		return x
	}
	x.parse(container)
	return x
}

func (x *externalController) parse(c *core.Container) {
	unsupported := len(c.EnvFrom) != 0
	for _, e := range c.Env {
		if strings.HasPrefix(e.Name, "EXTERNAL_DNS_") {
			unsupported = true
		}
	}
	args := append(slices.Clone(c.Command), c.Args...)
	flags := map[string][]string{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "--") {
			continue
		}
		key, v, eq := strings.Cut(arg[2:], "=")
		if !eq {
			v = "true"
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				v = args[i]
			}
		}
		if strings.Contains(v, "$(") {
			unsupported = true
		}
		switch key {
		case "provider", "registry", "policy", "namespace", "label-filter", "annotation-prefix", "crd-source-apiversion", "crd-source-kind", "ignore-ingress-tls-spec", "ignore-ingress-rules-spec", "publish-internal-services", "txt-owner-id", "txt-prefix", "txt-suffix":
			if len(flags[key]) != 0 {
				unsupported = true
			}
		case "source", "domain-filter", "exclude-domains", "managed-record-types", "exclude-record-types":
		case "dry-run", "once", "create-ptr", "ignore-hostname-annotation", "enable-legacy-annotation-prefix", "resolve-service-load-balancer-hostname":
			unsupported = unsupported || v != "false"
		case "annotation-filter", "regex-domain-filter", "regex-domain-exclusion", "fqdn-template", "fqdn-target-template", "target-template", "default-targets", "target-net-filter", "exclude-target-net", "nat64-networks", "compatibility", "service-type-filter", "ingress-class", "kubeconfig", "master", "config", "source-namespace", "zone-name-filter":
			unsupported = unsupported || v != ""
		default:
			if strings.Contains(key, "filter") && key != "zone-id-filter" {
				unsupported = true
			}
			continue
		}
		flags[key] = append(flags[key], v)
	}
	get := func(k, d string) string {
		if len(flags[k]) == 1 {
			return flags[k][0]
		}
		return d
	}
	x.problem = ""
	x.namespace = get("namespace", "")
	if x.namespace != "" && !kube.Label(x.namespace) {
		x.problem = "Unsupported controller namespace."
		x.namespace = ""
		return
	}
	x.prefix = get("annotation-prefix", "external-dns.kubernetes.io/")
	if x.prefix != "external-dns.kubernetes.io/" && x.prefix != "external-dns.alpha.kubernetes.io/" {
		unsupported = true
	}
	x.ignoreTLS = get("ignore-ingress-tls-spec", "false") == "true"
	x.ignoreRules = get("ignore-ingress-rules-spec", "false") == "true"
	x.internal = get("publish-internal-services", "false") == "true"
	switch get("provider", "") {
	case "cloudflare":
		x.provider = "Cloudflare"
	case "aws":
		x.provider = "Route 53"
	case "webhook":
		x.provider = "Webhook"
	case "":
		unsupported = true
	default:
		x.provider = "ExternalDNS provider"
	}
	switch p := get("policy", ""); p {
	case "upsert-only", "sync":
		x.policy = p
	default:
		unsupported = true
	}
	for _, s := range flags["source"] {
		switch s {
		case "service", "ingress", "crd":
			x.sources = append(x.sources, s)
		default:
			unsupported = true
		}
	}
	for k, out := range map[string]*[]string{"domain-filter": &x.domains, "exclude-domains": &x.exclusions} {
		for _, d := range flags[k] {
			if d == "" {
				continue
			}
			d = externalName(d)
			if len(validation.IsDNS1123Subdomain(d)) != 0 {
				unsupported = true
				continue
			}
			*out = append(*out, d)
		}
	}
	managed := flags["managed-record-types"]
	if len(managed) == 0 {
		managed = []string{"A", "AAAA", "CNAME"}
	}
	for _, t := range []string{"A", "AAAA", "CNAME"} {
		if t == "CNAME" && get("txt-prefix", "") == "" && get("txt-suffix", "") == "" {
			continue
		}
		if slices.Contains(managed, t) && !slices.Contains(flags["exclude-record-types"], t) {
			x.types = append(x.types, t)
		}
	}
	sel, err := labels.Parse(get("label-filter", ""))
	if err != nil {
		x.problem = "Check the controller label selector."
		return
	}
	x.selector = sel
	if get("registry", "txt") != "txt" || get("txt-owner-id", "default") == "" || get("crd-source-apiversion", externalGVR.GroupVersion().String()) != externalGVR.GroupVersion().String() || get("crd-source-kind", "DNSEndpoint") != "DNSEndpoint" {
		unsupported = true
	}
	if unsupported {
		x.problem = "Unsupported controller configuration. Verify sources, filters, TXT ownership and policy in the deployment."
	}
}
func (x externalController) description() string {
	ns := x.namespace
	if ns == "" {
		ns = "all namespaces"
	}
	status := "not ready"
	if x.ready {
		status = "ready"
	}
	label := "all"
	if x.selector != nil && !x.selector.Empty() {
		label = x.selector.String()
	}
	domains := strings.Join(x.domains, ", ")
	if domains == "" {
		domains = "all"
	}
	if len(x.exclusions) > 0 {
		domains += " excluding " + strings.Join(x.exclusions, ", ")
	}
	return fmt.Sprintf("%s is %s. Watching %s for %s. Labels %s. Domains %s.", x.ref, status, ns, strings.Join(x.sources, ", "), label, domains)
}
