package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	auth "k8s.io/api/authorization/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
)

const externalDestination = "clusterdesk.local/dns-destination"
const externalManager = "app.kubernetes.io/managed-by"

func externalObjectName(b DNSBinding, name, typ string) string {
	hash := sha256.Sum256([]byte(b.ID + "\x00" + name + "\x00" + typ))
	return fmt.Sprintf("clusterdesk-%x", hash[:12])
}
func externalLabels(b DNSBinding) map[string]string {
	out := map[string]string{externalManager: "clusterdesk"}
	maps.Copy(out, b.Labels)
	return out
}
func (s externalSource) enrolled(b DNSBinding) bool {
	r, o := s.record, s.object
	if !s.simple || r.SourceKind != "DNSEndpoint" || r.SourceName != externalObjectName(b, r.Name, r.Type) || !slices.Contains(b.Namespaces, r.Namespace) || o.GetAnnotations()[externalDestination] != b.ID {
		return false
	}
	if !labels.SelectorFromSet(externalLabels(b)).Matches(labels.Set(o.GetLabels())) {
		return false
	}
	if b.Mode == "git" {
		return r.Owner == "Direct" || r.Owner == "Flux"
	}
	return b.Mode == "direct" && r.Owner == "Direct" && s.managed
}

func dnsExternal(ctx context.Context, c *kube.Clients, b DNSBinding, all []DNSBinding, in *client.DNSIntent) (dnsSnapshot, error) {
	out := dnsSnapshot{Records: []client.DNSRecord{}}
	x := readExternalController(ctx, c, b.Controller)
	d := client.DNSDestination{Id: b.ID, Kind: b.Kind, Zone: b.Zone, Audience: b.Audience, Mode: b.Mode, Provider: x.provider, Policy: x.policy, GitURL: b.GitURL, Types: []string{}, Namespaces: slices.Clone(b.Namespaces), CanLookup: b.Resolver != "", Status: "blocked"}
	typesAllowed := b.Types
	if len(typesAllowed) == 0 {
		typesAllowed = []string{"A"}
	}
	for _, t := range typesAllowed {
		if slices.Contains(x.types, t) {
			d.Types = append(d.Types, t)
		}
	}
	inventory := externalInventory{controller: x, zone: b.Zone}
	inventory.scan(ctx, c)
	problems := slices.Clone(inventory.problems)
	if x.problem != "" {
		problems = append(problems, x.problem)
	}
	if !x.ready {
		problems = append(problems, "Wait for a healthy, fully rolled out Deployment.")
	}
	if !slices.Contains(x.sources, "crd") {
		problems = append(problems, "Add --source=crd alongside existing sources. Grant the controller get, list and watch on DNSEndpoints and update on their status.")
	}
	if len(d.Types) == 0 || !x.accepts(b.Zone) {
		problems = append(problems, "Check allowed record types and domain filters.")
	}
	if b.Mode == "observe" {
		problems = append(problems, "Observation only. Enroll a reviewed destination to make changes.")
	}
	if b.Mode == "direct" && !b.Exclusive {
		problems = append(problems, "Register every competing controller and dedicate the selector and zone before direct edits.")
	}
	if b.Audience == "public" && !b.AllowPublic {
		problems = append(problems, "Public publication is disabled.")
	}
	selected := externalLabels(b)
	if len(b.Labels) == 0 || selected[externalManager] != "clusterdesk" || x.selector == nil || x.selector.Empty() || len(b.Namespaces) == 0 {
		problems = append(problems, "Enroll dedicated selector labels and endpoint namespaces.")
	}
	for _, ns := range b.Namespaces {
		if !x.watches(ns, selected) {
			problems = append(problems, "Check enrolled namespaces and labels against the live controller selector.")
			break
		}
	}

	// Bind the review to every declared controller, including controllers that
	// do not select this destination today. A rollout can change the match.
	out.Bind = x.revision
	seen := map[string]bool{b.Controller: true}
	peers := []externalController{}
	claims := externalClaims{}
	for _, other := range all {
		if other.Kind != "external" || seen[other.Controller] {
			continue
		}
		seen[other.Controller] = true
		peer := readExternalController(ctx, c, other.Controller)
		out.Bind += "|" + peer.revision
		if peer.problem != "" || !peer.ready {
			problems = append(problems, "Verify all registered controllers and source filters.")
			continue
		}
		if slices.Contains(peer.sources, "crd") {
			peers = append(peers, peer)
			for _, ns := range b.Namespaces {
				if peer.watches(ns, selected) {
					problems = append(problems, "Another controller also selects the enrolled endpoints. Separate their selectors.")
					break
				}
			}
		}
		if other.Audience == b.Audience {
			competing := externalInventory{controller: peer, zone: b.Zone}
			competing.scan(ctx, c)
			problems = append(problems, competing.problems...)
			for _, s := range competing.rows {
				claims.add(s.record)
			}
		}
	}
	if ctx.Err() != nil {
		return out, ctx.Err()
	}
	d.CanReview = len(problems) == 0 && (b.Mode == "direct" || b.Mode == "git")
	if d.CanReview {
		d.Status = "ready"
	}
	d.Message = strings.Join(append([]string{x.description()}, problems...), " ")
	d.Message += " Controller permissions and provider access are unverified. Check existing records and TXT ownership before publishing."
	if len(b.AllowedNames) > 0 {
		d.Message += " Publication is restricted to " + strings.Join(b.AllowedNames, ", ") + "."
	}
	out.Destination = d
	out.Warnings = slices.Clone(inventory.problems)
	for _, s := range inventory.rows {
		claims.add(s.record)
	}
	var edit *client.DNSRecord
	var owner meta.Object
	for _, s := range inventory.rows {
		r := s.record
		if r.Type == "Other" {
			continue
		}
		r.Destination = b.ID
		if s.enrolled(b) {
			if r.Owner == "Direct" {
				r.Owner = "Cluster Desk"
			}
			r.Editable = d.CanReview && (len(b.AllowedNames) == 0 || slices.Contains(b.AllowedNames, r.Name)) && slices.Contains(d.Types, r.Type) && len(claims[r.Name]) == 1
			for _, peer := range peers {
				if peer.watches(r.Namespace, s.object.GetLabels()) {
					r.Editable = false
				}
			}
			if r.Editable {
				r.Message = "Requested DNSEndpoint. Check the resolver after reconciliation."
			}
		}
		if in != nil && r.Editable && r.Name == in.Name && r.Type == in.Type && r.SourceName == in.SourceName && r.Namespace == in.Namespace && r.UID == in.UID && r.Revision == in.Revision {
			edit = &r
			owner = s.object
		}
		out.Records = append(out.Records, r)
	}
	if in == nil {
		return out, nil
	}
	if !d.CanReview {
		return out, kube.E(409, d.Message)
	}
	if in.Destination != b.ID || !slices.Contains(d.Namespaces, in.Namespace) || !slices.Contains(d.Types, in.Type) || !externalWithin(in.Name, b.Zone) || !x.accepts(in.Name) {
		return out, kube.E(422, "Choose an enrolled namespace, name and record type allowed by this controller.")
	}
	switch in.Action {
	case "create":
		if len(claims[in.Name]) != 0 || in.UID != "" || in.Revision != "" || in.SourceName != "" {
			return out, kube.E(409, "The name is claimed or the request includes an existing source. Refresh before creating.")
		}
	case "update", "delete":
		if edit == nil {
			return out, kube.E(409, "The source, ownership, selection or revision changed. Refresh and review the owning source.")
		}
		if in.Action == "delete" && (!externalSameValues(edit.Values, in.Values) || edit.Ttl != in.Ttl) {
			return out, kube.E(409, "The original record changed. Refresh before removal.")
		}
	default:
		return out, kube.E(422, "Choose create, update or delete.")
	}
	if in.Action != "delete" && in.Type == "CNAME" && claims.cycle(in.Name, in.Values) {
		return out, kube.E(422, "The proposed alias forms a cycle in the enrolled sources.")
	}
	return externalReview(ctx, c, b, *in, edit, owner, out)
}
func externalSameValues(a, b []string) bool {
	a = slices.Clone(a)
	b = slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

func externalReview(ctx context.Context, c *kube.Clients, b DNSBinding, in client.DNSIntent, old *client.DNSRecord, owner meta.Object, out dnsSnapshot) (dnsSnapshot, error) {
	name := externalObjectName(b, in.Name, in.Type)
	api, err := c.Dynamic()
	if err != nil {
		return out, err
	}
	target := api.Resource(externalGVR).Namespace(in.Namespace)
	if in.Action == "create" {
		// An object with different labels will not appear in the filtered list.
		_, err := target.Get(ctx, name, meta.GetOptions{})
		if err == nil {
			return out, kube.E(409, "The generated endpoint name is already occupied. Review the existing object.")
		}
		var status *kube.Error
		if !errors.As(err, &status) || status.Code != 404 {
			return out, externalAPIError(err)
		}
	}
	ref := in.Namespace + "/" + name
	describe := func(values []string, ttl int) string {
		return fmt.Sprintf("%s %d %s %s", in.Name, ttl, in.Type, strings.Join(values, ", "))
	}
	r := client.DNSReview{Mode: b.Mode, GitURL: b.GitURL, Summary: fmt.Sprintf("%s %s DNSEndpoint %s through %s (%s, TXT ownership)", in.Action, b.Audience, ref, b.Controller, out.Destination.Policy), Before: "No matching Kubernetes source", After: describe(in.Values, in.Ttl), Warning: "Verify controller access, provider permissions and existing DNS and TXT ownership. Reconciliation and resolver caches can delay changes."}
	if old != nil {
		r.Before = fmt.Sprintf("%s (owner %s, live revision %s)", describe(old.Values, old.Ttl), old.Owner, old.Revision)
		out.Bind += "|" + old.UID + "/" + old.Revision
	}
	if in.Action == "delete" {
		r.Summary = "Remove source " + ref + " for " + in.Name + " (" + b.Audience + ", " + b.Controller + ", TXT ownership)"
		r.Confirm = in.Name
		r.After = "DNSEndpoint removed"
	}
	if out.Destination.Policy == "upsert-only" {
		r.Warning += " With upsert-only, remote records and TXT ownership can remain after source removal. Check the provider before cleanup."
	} else {
		r.Warning += " With sync, removing the source can delete owned provider records. Verify the provider and resolver."
	}
	values := make([]any, len(in.Values))
	for i, v := range in.Values {
		values[i] = v
	}
	ep := map[string]any{"dnsName": in.Name, "recordType": in.Type, "recordTTL": int64(in.Ttl), "targets": values}
	obj := &u.Unstructured{Object: map[string]any{"apiVersion": externalGVR.GroupVersion().String(), "kind": "DNSEndpoint", "spec": map[string]any{"endpoints": []any{ep}}}}
	obj.SetName(name)
	obj.SetNamespace(in.Namespace)
	obj.SetLabels(externalLabels(b))
	obj.SetAnnotations(map[string]string{externalDestination: b.ID})
	if b.Mode == "git" {
		if owner != nil && old.Owner == "Flux" {
			if revision := externalFluxRevision(ctx, c, owner); revision != "" {
				r.Before += ". Last observed Flux revision " + revision
			}
		}
		r.Warning += " Compare with the current Git source and pending changes before merging. Preserve unrelated fields. Locate the owning manifest through Flux if the repository path is unknown."
		data, err := json.MarshalIndent(obj.Object, "", "  ")
		if err != nil {
			return out, err
		}
		r.Fragment = "# Expected before: " + r.Before + "\n" + string(data)
		if in.Action == "delete" {
			r.Fragment = "# Remove only DNSEndpoint " + ref + " from its owning Git source.\n# Expected before: " + r.Before
		}
		out.Review = r
		return out, nil
	}
	verb := in.Action
	if verb == "update" {
		verb = "patch"
	}
	allowed, err := c.Review(ctx, auth.ResourceAttributes{Group: externalGVR.Group, Version: externalGVR.Version, Resource: externalGVR.Resource, Namespace: in.Namespace, Name: in.SourceName, Verb: verb})
	if err != nil {
		return out, externalAPIError(err)
	}
	if !allowed {
		return out, kube.E(403, "Kubernetes denied this endpoint change in the selected namespace.")
	}

	out.Review = r
	out.Execute = func(ctx context.Context) error {
		var err error
		switch in.Action {
		case "create":
			_, err = target.Create(ctx, obj, meta.CreateOptions{FieldManager: "clusterdesk-dns"})
		case "update":
			const base = "/spec/endpoints/0/"
			patch := []map[string]any{
				{"op": "test", "path": "/metadata/uid", "value": in.UID},
				{"op": "test", "path": "/metadata/resourceVersion", "value": in.Revision},
				{"op": "test", "path": base + "dnsName", "value": in.Name},
				{"op": "test", "path": base + "recordType", "value": in.Type},
				{"op": "test", "path": base + "targets", "value": old.Values},
				{"op": "test", "path": base + "recordTTL", "value": old.Ttl},
				{"op": "replace", "path": base + "targets", "value": in.Values},
				{"op": "replace", "path": base + "recordTTL", "value": in.Ttl},
			}
			data, e := json.Marshal(patch)
			if e != nil {
				return e
			}
			_, err = target.Patch(ctx, name, types.JSONPatchType, data, meta.PatchOptions{FieldManager: "clusterdesk-dns"})
		case "delete":
			uid := types.UID(in.UID)
			err = target.Delete(ctx, name, meta.DeleteOptions{Preconditions: &meta.Preconditions{UID: &uid, ResourceVersion: &in.Revision}})
		}
		return externalAPIError(err)
	}
	return out, nil
}

// Count every claim, including unprojected TXT records. Follow only aliases
// found in the authorized inventory, without issuing recursive DNS queries.
type externalClaims map[string][]client.DNSRecord

func (c externalClaims) add(r client.DNSRecord) { c[r.Name] = append(c[r.Name], r) }
func (c externalClaims) cycle(name string, targets []string) bool {
	seen := map[string]bool{}
	queue := slices.Clone(targets)
	for len(queue) > 0 {
		target := externalName(queue[0])
		queue = queue[1:]
		if target == name {
			return true
		}
		if seen[target] {
			continue
		}
		seen[target] = true
		for _, r := range c[target] {
			if r.Type == "CNAME" {
				queue = append(queue, r.Values...)
			}
		}
	}
	return false
}

// Admission errors can echo arbitrary object content. Keep actionable status
// codes, including failed JSON Patch tests, without forwarding response bodies.
func externalAPIError(err error) error {
	if err == nil {
		return nil
	}
	var status *kube.Error
	if errors.As(err, &status) {
		switch status.Code {
		case 401, 403:
			return kube.E(403, "Kubernetes denied access to this endpoint. Check namespace permissions.")
		case 404, 409, 422:
			return kube.E(409, "Kubernetes rejected the endpoint change. Refresh and check ownership, revision and admission rules.")
		}
	}
	return kube.E(503, "Could not verify the endpoint operation. Refresh the source before retrying.")
}

func externalFluxRevision(ctx context.Context, c *kube.Clients, o meta.Object) string {
	ns, name := o.GetLabels()[fluxLabel+"namespace"], o.GetLabels()[fluxLabel+"name"]
	if !kube.Label(ns) || !kube.Name(name) {
		return ""
	}
	kind, _ := deliveryKindFor("Kustomization")
	api, err := c.Dynamic()
	if err != nil {
		return ""
	}
	k, err := api.Resource(kind.resource).Namespace(ns).Get(ctx, name, meta.GetOptions{})
	if err != nil || !kind.hasIdentity(k, ns, name) {
		return ""
	}
	if _, remote, _ := u.NestedFieldNoCopy(k.Object, "spec", "kubeConfig"); remote {
		return ""
	}
	id := o.GetNamespace() + "_" + o.GetName() + "_externaldns.k8s.io_DNSEndpoint"
	for _, entry := range deliverySlice(k.Object, "status", "inventory", "entries") {
		m, _ := entry.(map[string]any)
		if m["id"] == id {
			return deliveryRevisionValue(k.Object, "status", "lastAppliedRevision")
		}
	}
	return ""
}
