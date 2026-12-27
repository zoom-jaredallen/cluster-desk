package kube

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"

	auth "k8s.io/api/authorization/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// CustomResourceRule is a server-side approval for a single namespaced API.
// Conditions allows full-object transport, never full-object presentation.
type CustomResourceRule struct {
	Group, Resource string
	Conditions      bool
}

func (r CustomResourceRule) valid() bool {
	return Label(r.Resource) && r.Resource != "secrets" && Name(r.Group) && Name(r.Resource+"."+r.Group)
}

func ParseCustomResources(value string) ([]CustomResourceRule, error) {
	if value == "" {
		return nil, nil
	}
	var rules []CustomResourceRule
	seen := map[string]bool{}
	for _, entry := range strings.Split(value, ",") {
		name, conditions := strings.CutSuffix(strings.TrimSpace(entry), ":conditions")
		resource, group, _ := strings.Cut(name, ".")
		rule := CustomResourceRule{Group: group, Resource: resource, Conditions: conditions}
		if !rule.valid() || seen[name] || len(rules) >= 8 {
			return nil, errors.New("expected up to eight unique resource.group approvals with optional :conditions")
		}
		seen[name] = true
		rules = append(rules, rule)
	}
	return rules, nil
}

type CustomResourceDefinition struct {
	CustomResourceRule
	Kind, ListKind, PreferredVersion, DefinitionUID string
	Versions                                        []string
}

var customKind = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]{0,62}$`)

func (c *Clients) customReadAccess(ctx context.Context, a auth.ResourceAttributes) (bool, error) {
	for _, verb := range []string{"list", "get"} {
		a.Verb = verb
		ok, err := c.Review(ctx, a)
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

// ResolveCustomResource visits only the configured group. Fail closed on an
// inconsistent mapping. Group discovery alone is not proof of a CRD.
func (c *Clients) ResolveCustomResource(ctx context.Context, rule CustomResourceRule, ns string) (CustomResourceDefinition, error) {
	var d CustomResourceDefinition
	invalid := E(409, "The resource definition changed. Refresh discovery.")
	if !rule.valid() || !Label(ns) {
		return d, invalid
	}
	d.CustomResourceRule = rule
	api, err := c.discovery()
	if err != nil {
		return d, err
	}
	raw, err := api.RESTClient().Get().AbsPath("/apis/" + rule.Group).DoRaw(ctx)
	if err != nil {
		return d, SDKError(err)
	}
	var group meta.APIGroup
	if json.Unmarshal(raw, &group) != nil || group.Name != rule.Group || len(group.Versions) > 8 {
		return d, invalid
	}
	denied := false
	for _, v := range group.Versions {
		gv := schema.GroupVersion{Group: rule.Group, Version: v.Version}
		if !Label(v.Version) || v.GroupVersion != gv.String() || slices.Contains(d.Versions, v.Version) {
			return d, invalid
		}
		resources, err := c.Discover(ctx, gv)
		if err != nil {
			return d, err
		}
		for _, res := range resources.APIResources {
			if res.Name != rule.Resource {
				continue
			}
			if !res.Namespaced || !customKind.MatchString(res.Kind) || d.Kind != "" && d.Kind != res.Kind || res.Group != "" && res.Group != rule.Group || res.Version != "" && res.Version != v.Version {
				return d, invalid
			}
			if !slices.Contains(res.Verbs, "list") || !slices.Contains(res.Verbs, "get") {
				continue
			}
			ok, err := c.customReadAccess(ctx, auth.ResourceAttributes{Namespace: ns, Group: rule.Group, Version: v.Version, Resource: rule.Resource})
			if err != nil {
				return d, err
			}
			if !ok {
				denied = true
				continue
			}
			d.Kind = res.Kind
			d.Versions = append(d.Versions, v.Version)
		}
	}
	if len(d.Versions) == 0 {
		if denied {
			return d, E(403, "Custom resource access denied.")
		}
		return d, invalid
	}
	d.PreferredVersion = group.PreferredVersion.Version
	if !slices.Contains(d.Versions, d.PreferredVersion) {
		d.PreferredVersion = d.Versions[0]
	}
	err = c.confirmDefinition(ctx, &d)
	return d, err
}

// Discovery may also describe an aggregated API. Only grant the confirmed
// label after checking the exact named CRD and its served versions.
func (c *Clients) confirmDefinition(ctx context.Context, d *CustomResourceDefinition) error {
	const group = "apiextensions.k8s.io"
	const resource = "customresourcedefinitions"
	allowed, err := c.customReadAccess(ctx, auth.ResourceAttributes{Group: group, Resource: resource, Version: "v1"})
	if err != nil || !allowed {
		return ctx.Err()
	}
	api, err := c.CoreV1()
	if err != nil {
		return err
	}
	name := d.Resource + "." + d.Group
	raw, err := api.RESTClient().Get().AbsPath("/apis/" + group + "/v1").Resource(resource).Name(name).DoRaw(ctx)
	if err != nil {
		var status *Error
		if errors.As(SDKError(err), &status) && (status.Code == 403 || status.Code == 404) {
			return nil
		}
		return SDKError(err)
	}
	var def struct {
		meta.TypeMeta
		Metadata struct{ Name, UID string }
		Spec     struct {
			Group, Scope string
			Names        struct{ Plural, Kind, ListKind string }
			Versions     []struct {
				Name   string
				Served bool
			}
		}
	}
	invalid := E(409, "The resource definition changed. Refresh discovery.")
	if json.Unmarshal(raw, &def) != nil || def.APIVersion != group+"/v1" || def.Kind != "CustomResourceDefinition" ||
		def.Metadata.Name != name || def.Metadata.UID == "" || def.Spec.Scope != "Namespaced" ||
		def.Spec.Names.Kind != d.Kind || def.Spec.Names.Plural != d.Resource || def.Spec.Group != d.Group {
		return invalid
	}
	for _, v := range d.Versions {
		served := false
		for _, ver := range def.Spec.Versions {
			if ver.Name == v && ver.Served {
				served = true
			}
		}
		if !served {
			return invalid
		}
	}
	if name := def.Spec.Names.ListKind; name != "" {
		if !customKind.MatchString(name) {
			return invalid
		}
		d.ListKind = name
	}
	d.DefinitionUID = def.Metadata.UID
	return nil
}
