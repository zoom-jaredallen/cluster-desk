package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	auth "k8s.io/api/authorization/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

type coreState struct {
	zone     coreZone
	custom   *core.ConfigMap
	snapshot dnsSnapshot
}

// Admission and API errors may quote arbitrary ConfigMap values.
func coreAPIError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	var status *kube.Error
	if errors.As(err, &status) {
		switch status.Code {
		case 401, 403:
			return kube.E(status.Code, "Access denied. Check named CoreDNS permissions.")
		case 404:
			return kube.E(404, "A required CoreDNS object is missing.")
		case 409, 422:
			return kube.E(409, "The DNS change was rejected. Refresh the source and review its revision and admission policy.")
		}
	}
	return kube.E(503, "Could not confirm the CoreDNS request. Check the cluster and refresh before retrying.")
}

func coreMissing(err error) bool {
	var status *kube.Error
	return errors.As(err, &status) && status.Code == 404
}

func coreOwner(cm *core.ConfigMap) string {
	if owner := pkiOwner(cm); owner != "Direct" {
		return owner
	}
	if k3sManaged(cm.ObjectMeta) {
		return "External"
	}
	return "Direct"
}

func k3sManaged(m meta.ObjectMeta) bool {
	for _, fields := range []map[string]string{m.Labels, m.Annotations} {
		for key := range fields {
			if strings.HasPrefix(key, "helm.cattle.io/") || strings.HasPrefix(key, "objectset.rio.cattle.io/") {
				return true
			}
		}
	}
	return false
}

func readCore(ctx context.Context, c *kube.Clients, b DNSBinding) (coreState, error) {
	s := coreState{zone: coreZone{binding: b, serial: 1}}
	d := &s.snapshot.Destination
	*d = client.DNSDestination{
		Id: b.ID, Kind: b.Kind, Audience: b.Audience, Zone: b.Zone, Mode: b.Mode,
		GitURL: b.GitURL, Provider: "CoreDNS", Types: []string{"A", "AAAA", "CNAME"},
		Namespaces: []string{}, Status: "blocked",
	}
	api, err := c.CoreV1()
	if err != nil {
		return s, coreAPIError(err)
	}
	deployments, err := c.AppsV1()
	if err != nil {
		return s, coreAPIError(err)
	}
	opts := meta.GetOptions{}
	maps := api.ConfigMaps(coreNS)
	cm, err := maps.Get(ctx, coreCustom, opts)
	absent := coreMissing(err)
	if absent {
		cm = &core.ConfigMap{ObjectMeta: meta.ObjectMeta{Name: coreCustom, Namespace: coreNS}}
	} else if err != nil {
		return s, coreAPIError(err)
	}
	s.custom = cm
	owner := coreOwner(cm)
	if d.Mode == "direct" && (owner != "Direct" || b.GitURL != "") {
		d.Mode = "git"
	}
	if owner == "Direct" && d.Mode == "git" {
		owner = "Git"
	}
	svc, err := api.Services(coreNS).Get(ctx, "kube-dns", opts)
	if coreMissing(err) {
		d.Message = "Check the kube-system/kube-dns Service."
		return s, nil
	}
	if err != nil {
		return s, coreAPIError(err)
	}
	z := &s.zone
	z.ip, err = netip.ParseAddr(svc.Spec.ClusterIP)
	if err != nil || !z.ip.IsGlobalUnicast() || z.ip.Is4In6() || z.ip.Zone() != "" {
		d.Message = "Check the cluster IP of kube-system/kube-dns."
		return s, nil
	}
	raw, hasZone := cm.Data[z.zoneKey()]
	server, hasServer := cm.Data[z.serverKey()]
	if hasZone {
		if err := z.parse(raw); err != nil {
			d.Message = err.Error()
			return s, nil
		}
		for _, r := range z.records {
			r.Destination = b.ID
			r.SourceKind = "ConfigMap"
			r.SourceName = coreCustom
			r.UID = string(cm.UID)
			r.Revision = cm.ResourceVersion
			r.Owner = owner
			s.snapshot.Records = append(s.snapshot.Records, r)
		}
	}
	if hasZone != hasServer || hasServer && server != z.server() {
		d.Message = "The managed key pair is incomplete or the server block has changed. Restore both keys through the setup source."
		return s, nil
	}
	main, err := maps.Get(ctx, "coredns", opts)
	if coreMissing(err) {
		d.Message = "Check the kube-system/coredns Corefile."
		return s, nil
	}
	if err != nil {
		return s, coreAPIError(err)
	}
	dep, err := deployments.Deployments(coreNS).Get(ctx, "coredns", opts)
	if coreMissing(err) {
		d.Message = "Check the kube-system/coredns Deployment."
		return s, nil
	}
	if err != nil {
		return s, coreAPIError(err)
	}
	// Include every named dependency in replay, even when the visible diff
	// happens to be identical. The patch separately guards the writable object.
	s.snapshot.Bind = fmt.Sprintf("%s/%s %s/%s %s/%s %s/%s",
		cm.UID, cm.ResourceVersion, main.UID, main.ResourceVersion,
		dep.UID, dep.ResourceVersion, svc.UID, svc.ResourceVersion)
	switch {
	case !coreMounts(dep.Spec.Template.Spec):
		d.Message = "Verify the stock CoreDNS command, Corefile mount and coredns-custom directory projection."
	case !coreService(svc, dep):
		d.Message = "Verify that kube-dns selects CoreDNS and serves TCP and UDP on cluster port 53."
	case !z.imports(main, cm):
		d.Message = "Check the cluster domain, NodeHosts, custom imports and forwarding rules for overlap or unsupported syntax."
	case dep.Status.ReadyReplicas < 1 || dep.DeletionTimestamp != nil || svc.DeletionTimestamp != nil || main.DeletionTimestamp != nil || cm.DeletionTimestamp != nil:
		d.Message = "Wait for a ready CoreDNS deployment and stable configuration."
	case !absent && (cm.UID == "" || cm.ResourceVersion == ""):
		d.Message = "Refresh the custom ConfigMap identity and revision."
	case cm.Immutable != nil && *cm.Immutable:
		d.CanLookup = hasZone
		d.Message = "The custom ConfigMap is immutable. Review its setup with the owner."
	case !hasZone:
		d.Message = "Review setup before adding records. The entire suffix will shadow matching upstream names."
		d.Policy = "bootstrap"
		d.CanReview = b.Mode == "direct" || b.Mode == "git"
		if d.CanReview {
			d.Mode = "git"
		}
	case z.serial == math.MaxUint32:
		d.CanLookup = true
		d.Message = "The SOA serial cannot be incremented safely. Plan a manual rollover."
	default:
		d.Status = "ready"
		d.Message = "The zone is configured for cluster DNS. Use Lookup to check propagation."
		d.CanReview = d.Mode == "direct" || d.Mode == "git"
		d.CanLookup = true
		for i := range s.snapshot.Records {
			s.snapshot.Records[i].Editable = d.CanReview
		}
	}
	return s, nil
}

func dnsCoreAuthority(ctx context.Context, c *kube.Clients, b DNSBinding) (string, uint32, error) {
	s, err := readCore(ctx, c, b)
	if err != nil {
		return "", 0, err
	}
	if !s.snapshot.Destination.CanLookup {
		return "", 0, kube.E(503, s.snapshot.Destination.Message)
	}
	return s.zone.ip.String(), s.zone.serial, nil
}

func (z *coreZone) change(cm *core.ConfigMap, in *client.DNSIntent) error {
	i := slices.IndexFunc(z.records, func(r client.DNSRecord) bool { return r.Name == in.Name && r.Type == in.Type })
	updated := client.DNSRecord{Name: in.Name, Type: in.Type, Values: slices.Clone(in.Values), Ttl: in.Ttl}
	switch in.Action {
	case "create":
		if i >= 0 {
			return kube.E(409, "This record set already exists. Refresh the zone.")
		}
		z.records = append(z.records, updated)
	case "update", "delete":
		if i < 0 || in.UID != string(cm.UID) || in.Revision != cm.ResourceVersion || in.SourceName != "" && in.SourceName != coreCustom {
			return kube.E(409, "The selected record or its source has changed. Refresh the zone.")
		}
		same := z.records[i].Ttl == in.Ttl && slices.Equal(z.records[i].Values, in.Values)
		if in.Action == "delete" {
			if !same {
				return kube.E(409, "Check the current values before removing this record.")
			}
			z.records = slices.Delete(z.records, i, i+1)
		} else {
			if same {
				return kube.E(422, "Change a value or the TTL before reviewing.")
			}
			z.records[i] = updated
		}
	default:
		return kube.E(422, "Choose a supported record action.")
	}
	z.serial++
	return nil
}

func dnsCore(ctx context.Context, c *kube.Clients, b DNSBinding, in *client.DNSIntent) (dnsSnapshot, error) {
	state, err := readCore(ctx, c, b)
	s := state.snapshot
	if s.Destination.Status == "blocked" && s.Destination.Message != "" {
		s.Warnings = []string{s.Destination.Message}
	}
	if err != nil || in == nil {
		return s, err
	}
	d := s.Destination
	if b.Mode == "observe" {
		return s, kube.E(403, "This pod zone is read-only.")
	}
	if !d.CanReview {
		return s, kube.E(409, d.Message)
	}
	bootstrap := in.Action == "bootstrap"
	if bootstrap && (in.Name != "" || in.Type != "" || len(in.Values) > 0 || in.Ttl != 0 || in.Namespace != "" || in.UID != "" || in.Revision != "" || in.SourceName != "") {
		return s, kube.E(422, "Setup accepts only the destination and action.")
	}
	if bootstrap != (d.Policy == "bootstrap") {
		return s, kube.E(409, "Refresh the destination and check whether setup is still required.")
	}
	cm, z := state.custom, state.zone
	review := &s.Review
	review.Mode = d.Mode

	review.Warning = "Allow time for ConfigMap projection, serial polling and resolver caches. Check the answer with Lookup."
	changes := map[string]string{}
	old := cm.Data[z.zoneKey()]
	if bootstrap {
		review.Summary = "Set up " + b.Zone + " in kube-system/coredns-custom"
		review.Before = "Both managed keys are absent."
		review.Warning = "This entire suffix becomes authoritative and shadows upstream names for cluster DNS clients. Confirm exclusive use. " + review.Warning
		changes[z.serverKey()] = z.server()
	} else {
		if err := z.change(cm, in); err != nil {
			return s, err
		}
		review.Summary = fmt.Sprintf("%s %s %s in kube-system/coredns-custom", strings.ToUpper(in.Action[:1])+in.Action[1:], in.Name, in.Type)
		review.Before = z.zoneKey() + "\n" + old
		if in.Action == "delete" {
			review.Confirm = in.Name
		}
	}
	next, err := z.render()
	if err != nil {
		return s, err
	}
	changes[z.zoneKey()] = next
	if !coreFits(cm, changes) {
		return s, kube.E(422, "The combined ConfigMap data would exceed 1 MiB.")
	}
	review.After = z.zoneKey() + "\n" + next
	if bootstrap {
		review.After = z.serverKey() + "\n" + z.server() + "\n" + review.After
	}
	if cm.ResourceVersion != "" {
		review.Before = "Observed ConfigMap revision " + cm.ResourceVersion + "\n" + review.Before
	}
	if review.Mode == "git" {
		review.GitURL = b.GitURL
		if !bootstrap {
			review.Before += "\nExpected unchanged server block\n" + z.serverKey() + "\n" + z.server()
		}
		if coreOwner(cm) == "Flux" {
			if rev := externalFluxRevision(ctx, c, cm); rev != "" {
				review.Before += "\nLast observed Flux revision " + rev
			}
			review.Warning = "Check the Flux Kustomization and its last applied revision. The ConfigMap alone cannot verify the Git revision. " + review.Warning
		}
		fragment := map[string]any{"data": changes}
		if cm.ResourceVersion == "" {
			review.Before = "The custom ConfigMap is absent. " + review.Before
			fragment["apiVersion"] = "v1"
			fragment["kind"] = "ConfigMap"
			fragment["metadata"] = map[string]string{"name": coreCustom, "namespace": coreNS}
		}
		payload, err := json.MarshalIndent(fragment, "", "  ")
		if err != nil {
			return s, err
		}
		review.Fragment = string(payload)
		review.Warning = "Locate the controlling source and compare both managed keys before merging. Preserve unrelated keys. If changes are pending, reconcile the records and advance the newest source or live serial. " + review.Warning
		return s, nil
	}
	api, err := c.CoreV1()
	if err != nil {
		return s, coreAPIError(err)
	}
	allowed, err := c.Review(ctx, auth.ResourceAttributes{Version: "v1", Namespace: coreNS, Resource: "configmaps", Name: coreCustom, Verb: "patch"})
	if err != nil || !allowed {
		return s, kube.E(403, "Kubernetes denied patch access to the enrolled CoreDNS map.")
	}
	path := "/data/" + z.zoneKey()
	patch, err := json.Marshal([]map[string]string{
		{"op": "test", "path": "/metadata/uid", "value": string(cm.UID)},
		{"op": "test", "path": "/metadata/resourceVersion", "value": cm.ResourceVersion},
		{"op": "test", "path": path, "value": old},
		{"op": "replace", "path": path, "value": next},
	})
	if err != nil {
		return s, err
	}
	s.Execute = func(ctx context.Context) error {
		_, err := api.ConfigMaps(coreNS).Patch(ctx, coreCustom, types.JSONPatchType, patch, meta.PatchOptions{})
		return coreAPIError(err)
	}
	return s, nil
}
