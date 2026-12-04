package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	netv1 "k8s.io/api/networking/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"
	virt "kubevirt.io/api/core/v1"
)

const (
	sgMulti      = "multi-network-policy"
	sgSecondary  = "security.clusterdesk.io/secondary"
	sgFor        = "k8s.v1.cni.cncf.io/policy-for"
	sgAttachment = "security.clusterdesk.io/attachment-uid"
)

var sgMultiResource = schema.GroupVersionResource{Group: "k8s.cni.cncf.io", Version: "v1beta1", Resource: "multi-networkpolicies"}
var sgNAD = schema.GroupVersionResource{Group: "k8s.cni.cncf.io", Version: "v1", Resource: "network-attachment-definitions"}

// Each entry is an explicit operator qualification for one attachment and
// controller revision. Discovery alone cannot establish packet enforcement.
type sgProvider struct {
	UID           string `json:"uid"`
	ConfigSHA256  string `json:"configSHA256"`
	Controller    string `json:"controller"`
	ControllerUID string `json:"controllerUID"`
	Generation    int64  `json:"generation"`
}

func (p sgProvider) ready(nad *unstructured.Unstructured, ds *apps.DaemonSet) bool {
	config, ok, err := unstructured.NestedString(nad.Object, "spec", "config")
	s := ds.Status
	if err != nil || !ok || config == "" || nad.GetDeletionTimestamp() != nil || p.UID == "" || string(nad.GetUID()) != p.UID || fmt.Sprintf("%x", sha256.Sum256([]byte(config))) != p.ConfigSHA256 {
		return false
	}
	if ds.DeletionTimestamp != nil || p.ControllerUID == "" || string(ds.UID) != p.ControllerUID || p.Generation < 1 || ds.Generation != p.Generation || s.ObservedGeneration != ds.Generation {
		return false
	}
	return s.DesiredNumberScheduled > 0 && s.UpdatedNumberScheduled == s.DesiredNumberScheduled &&
		s.NumberReady == s.DesiredNumberScheduled && s.NumberAvailable == s.DesiredNumberScheduled && s.NumberMisscheduled == 0
}
func (inv *sgInventory) loadProviders(ctx context.Context, c *kube.Clients, scopes []string) error {
	raw := os.Getenv("CLUSTERDESK_MULTUS_POLICIES")
	if raw == "" {
		return nil
	}
	invalid := kube.E(503, "Invalid CLUSTERDESK_MULTUS_POLICIES. Check attachment, controller and enrolled namespaces.")
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&inv.providers) != nil || dec.Decode(new(any)) != io.EOF || len(inv.providers) == 0 {
		return invalid
	}
	dyn, err := c.Dynamic()
	if err != nil {
		return err
	}
	inv.dynamic = dyn
	api, err := c.AppsV1()
	if err != nil {
		return err
	}
	namespaces := map[string]bool{}
	inv.secondary = map[string]*netv1.NetworkPolicy{}
	for _, key := range sortedSGKeys(inv.providers) {
		p := inv.providers[key]
		ns, name, _ := strings.Cut(key, "/")
		cn, ds, _ := strings.Cut(p.Controller, "/")
		if !kube.Label(ns) || !kube.Name(name) || !kube.Label(cn) || !kube.Name(ds) || (!slices.Contains(scopes, "") && !slices.Contains(scopes, ns)) {
			return invalid
		}
		namespaces[ns] = true
		nad, err := dyn.Resource(sgNAD).Namespace(ns).Get(ctx, name, meta.GetOptions{})
		if err != nil {
			return kube.SDKError(err)
		}
		daemon, err := api.DaemonSets(cn).Get(ctx, ds, meta.GetOptions{})
		if err != nil {
			return kube.SDKError(err)
		}
		if !p.ready(nad, daemon) {
			inv.blockers = append(inv.blockers, key+" provider identity, configuration or readiness changed. Requalify before rollout.")
		}
	}
	for _, ns := range sortedSGKeys(namespaces) {
		var bad error
		err := sgPages(func(o meta.ListOptions) ([]unstructured.Unstructured, string, error) {
			l, e := dyn.Resource(sgMultiResource).Namespace(ns).List(ctx, o)
			if e != nil {
				return nil, "", e
			}
			return l.Items, l.GetContinue(), nil
		}, func(obj *unstructured.Unstructured) {
			policy, e := readMulti(obj)
			if e != nil {
				bad = e
				return
			}
			inv.secondary[ns+"/"+policy.Name] = policy
		})
		if err != nil {
			return err
		}
		if bad != nil {
			return bad
		}
	}
	return nil
}
func bridgeAttachment(spec *virt.VirtualMachineInstanceSpec, ns, network, attachment string) bool {
	count, match := 0, false
	for _, n := range spec.Networks {
		if n.Multus == nil {
			continue
		}
		name := n.Multus.NetworkName
		if !strings.Contains(name, "/") {
			name = ns + "/" + name
		}
		if name != attachment {
			continue
		}
		count++
		if n.Name != network || n.Multus.Default {
			continue
		}
		for _, nic := range spec.Domain.Devices.Interfaces {
			if nic.Name == network && nic.State != "absent" && nic.Bridge != nil {
				match = true
			}
		}
	}
	return count == 1 && match
}
func multiName(id, uid string) string { return "cd-sg-" + id + "-" + sgDigest(uid)[:16] }
func (inv *sgInventory) multiPlan(plan *sgPlan, groups []client.SGGroup, owner string) map[string]bool {
	active := map[string]bool{}
	desired := map[string]*netv1.NetworkPolicy{}
	for _, key := range sortedSGKeys(inv.providers) {
		pin := inv.providers[key]
		plan.revisions["provider/"+key] = sgDigest(pin)
		_, nad, _ := strings.Cut(key, "/")
		targets := sgTargets{}
		for _, g := range groups {
			targets[g.Id] = map[string][]string{}
			for _, m := range g.Members {
				nic := inv.interfaces[m]
				if nic.Provider == sgMulti && nic.Attachment == key && m.AttachmentUID == pin.UID {
					targets[g.Id][m.Namespace] = append(targets[g.Id][m.Namespace], m.UID)
					active[m.UID] = true
				}
			}
		}
		for _, p := range compileFor(groups, targets, owner, &plan.state, sgSecondary, key) {
			p.TypeMeta = meta.TypeMeta{Kind: "MultiNetworkPolicy", APIVersion: sgMultiResource.GroupVersion().String()}
			p.Name = multiName(p.Labels[sgGroup], pin.UID)
			if p.Spec.PolicyTypes[0] == netv1.PolicyTypeEgress {
				p.Name += "-egress"
			}
			p.Annotations[sgFor] = nad
			p.Annotations[sgAttachment] = pin.UID
			desired[p.Namespace+"/"+p.Name] = p
		}
	}
	names := map[string]bool{}
	for key, p := range inv.secondary {
		plan.revisions["secondary/"+key] = p.ResourceVersion
		if p.Labels[sgOwner] == owner {
			names[key] = true
		}
	}
	for key := range desired {
		names[key] = true
	}
	for _, key := range sortedSGKeys(names) {
		inv.policyStep(plan, owner, inv.secondary[key], desired[key])
	}
	for m, row := range inv.interfaces {
		if row.Provider != sgMulti {
			continue
		}
		g := inv.guests[m.UID]
		row.Policies = matchingPolicies(g, inv.secondary, func(p *netv1.NetworkPolicy) bool {
			for _, target := range strings.Split(p.Annotations[sgFor], ",") {
				target = strings.TrimSpace(target)
				if target == strings.TrimPrefix(row.Attachment, m.Namespace+"/") || target == row.Attachment {
					return true
				}
			}
			return false
		})
		for _, name := range row.Policies {
			if inv.secondary[m.Namespace+"/"+name].Labels[sgOwner] != owner {
				plan.state.Warnings = append(plan.state.Warnings, m.Namespace+"/"+name+" independently selects a secondary launcher. Review its allowances.")
			}
		}
		for key, p := range desired {
			if p.Namespace != m.Namespace || p.Annotations[sgAttachment] != m.AttachmentUID || !slices.Contains(p.Spec.PodSelector.MatchExpressions[0].Values, m.UID) {
				continue
			}
			row.Status = membershipStatus(g, sgSecondary, func(g *sgGuestInfo) bool {
				return bridgeAttachment(&g.instance.Spec, m.Namespace, m.Network, row.Attachment)
			})
			if row.Status == "Launcher matched" && !reportedAttachment(g, row.Attachment) {
				row.Status = "Awaiting launcher attachment"
			}
			current := inv.secondary[key]
			if row.Status == "Launcher matched" && (current == nil || !matchesPolicy(current, p) || !slices.Contains(row.Policies, p.Name)) {
				row.Status = "Secondary policy pending"
				break
			}
		}
		if !active[m.UID] && slices.ContainsFunc(g.launchers, func(p core.Pod) bool { return p.Labels[sgSecondary] == m.UID }) {
			row.Status = "Previous launcher labels present"
		}
		inv.interfaces[m] = row
	}
	return active
}

// The VMI template alone does not establish that Multus attached the NIC.
func reportedAttachment(g *sgGuestInfo, key string) bool {
	for _, pod := range g.launchers {
		var status []struct {
			Name      string `json:"name"`
			Interface string `json:"interface"`
		}
		if json.Unmarshal([]byte(pod.Annotations["k8s.v1.cni.cncf.io/network-status"]), &status) != nil {
			return false
		}
		matches := 0
		for _, entry := range status {
			if entry.Name == key && entry.Interface != "" {
				matches++
			}
		}
		if matches != 1 {
			return false
		}
	}
	return len(g.launchers) > 0
}

// Keep provider-specific metadata on the wire. Reuse the typed Kubernetes
// policy spec and the same admission, ownership and compare-and-swap checks.
type policyWriter interface {
	Create(context.Context, *netv1.NetworkPolicy, meta.CreateOptions) (*netv1.NetworkPolicy, error)
	Patch(context.Context, string, types.PatchType, []byte, meta.PatchOptions, ...string) (*netv1.NetworkPolicy, error)
	Delete(context.Context, string, meta.DeleteOptions) error
}
type multiWriter struct{ dynamic.ResourceInterface }

func readMulti(obj *unstructured.Unstructured) (*netv1.NetworkPolicy, error) {
	p := new(netv1.NetworkPolicy)
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(obj.Object, p); err != nil {
		return nil, err
	}
	if p.Kind != "MultiNetworkPolicy" || p.APIVersion != sgMultiResource.GroupVersion().String() {
		return nil, kube.E(409, "Unexpected secondary policy API version or kind.")
	}
	// Reject unknown spec fields instead of silently dropping them on update.
	raw, _ := json.Marshal(obj.Object["spec"])
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var spec netv1.NetworkPolicySpec
	if dec.Decode(&spec) != nil {
		return nil, kube.E(409, "Unsupported secondary policy fields. Review the provider schema.")
	}
	return p, nil
}
func (w multiWriter) Create(ctx context.Context, p *netv1.NetworkPolicy, o meta.CreateOptions) (*netv1.NetworkPolicy, error) {
	data, err := runtime.DefaultUnstructuredConverter.ToUnstructured(p)
	if err != nil {
		return nil, err
	}
	obj, err := w.ResourceInterface.Create(ctx, &unstructured.Unstructured{Object: data}, o)
	if err != nil {
		return nil, err
	}
	return readMulti(obj)
}
func (w multiWriter) Patch(ctx context.Context, name string, t types.PatchType, data []byte, o meta.PatchOptions, sub ...string) (*netv1.NetworkPolicy, error) {
	obj, err := w.ResourceInterface.Patch(ctx, name, t, data, o, sub...)
	if err != nil {
		return nil, err
	}
	return readMulti(obj)
}
func (w multiWriter) Delete(ctx context.Context, name string, o meta.DeleteOptions) error {
	return w.ResourceInterface.Delete(ctx, name, o)
}
