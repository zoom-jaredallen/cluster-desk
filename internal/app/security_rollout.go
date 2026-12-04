package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	netv1 "k8s.io/api/networking/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	virt "kubevirt.io/api/core/v1"
	"sigs.k8s.io/yaml"
)

type sgStep struct {
	resource client.SGResource
	run      func(context.Context, []string) error
}
type sgPlan struct {
	state     client.SGState
	revisions map[string]string
	steps     []sgStep
	scope     string
}

func sgStepError(step sgStep, err error, count int, preview bool) error {
	code := 502
	var status *kube.Error
	if errors.As(kube.SDKError(err), &status) {
		code = status.Code
	}
	phase := fmt.Sprintf("Rollout stopped after %d successful changes. Refresh to review remaining work.", count)
	if preview {
		phase = "Server dry run failed."
	}
	r := step.resource
	return kube.E(code, fmt.Sprintf("%s %s %s/%s. %s", phase, r.Kind, r.Namespace, r.Name, kube.SDKError(err)))
}
func sgYAML(v any) string { data, _ := yaml.Marshal(v); return string(data) }
func (p *sgPlan) add(row client.SGResource, run func(context.Context, []string) error) {
	p.state.Resources = append(p.state.Resources, row)
	if run != nil {
		p.steps = append(p.steps, sgStep{row, run})
	}
}
func (p *sgPlan) block(row client.SGResource, reason string) {
	row.Action = "Blocked"
	row.Status = reason
	p.state.Blockers = append(p.state.Blockers, row.Namespace+"/"+row.Name+" · "+reason)
	p.add(row, nil)
}
func (inv *sgInventory) plan(cm *core.ConfigMap, reg sgRegistry, scope string) sgPlan {
	plan := sgPlan{scope: scope, revisions: map[string]string{}, state: client.SGState{
		Namespace: cm.Namespace, Version: cm.ResourceVersion, Groups: reg.Groups, Previous: reg.Previous, HasPrevious: reg.HasPrevious,
		Interfaces: []client.SGInterface{}, Resources: []client.SGResource{}, Warnings: append([]string{}, inv.warnings...), Blockers: append([]string{}, inv.blockers...),
	}}
	state := &plan.state
	owner := string(cm.UID)
	if owner == "" {
		owner = "pending-registry"
	}
	targets := inv.targets(reg.Groups, state)
	active := map[string]bool{}
	for _, byNamespace := range targets {
		for _, ids := range byNamespace {
			for _, id := range ids {
				active[id] = true
			}
		}
	}
	desired := compilePolicies(reg.Groups, targets, owner, state)
	names := map[string]bool{}
	for name, policy := range inv.policies {
		plan.revisions["policy/"+name] = policy.ResourceVersion
		if policy.Labels[sgOwner] == owner {
			names[name] = true
		}
	}
	for name := range desired {
		names[name] = true
	}
	for _, name := range sortedSGKeys(names) {
		inv.policyStep(&plan, owner, inv.policies[name], desired[name])
	}
	secondary := inv.multiPlan(&plan, reg.Groups, owner)
	for _, uid := range sortedSGKeys(inv.guests) {
		g := inv.guests[uid]
		if active[uid] || secondary[uid] || g.vm.Spec.Template.ObjectMeta.Labels[sgOwner] == owner {
			inv.labelStep(&plan, owner, g, active[uid], secondary[uid])
		}
	}
	for _, row := range inv.interfaces {
		g := inv.guests[row.Member.UID]
		if row.Provider == "primary" && active[row.Member.UID] {
			row.Status = launcherStatus(g)
			if row.Status == "Launcher matched" {
				for name, want := range desired {
					if want.Namespace != row.Member.Namespace || !slices.Contains(targets[want.Labels[sgGroup]][want.Namespace], row.Member.UID) {
						continue
					}
					current := inv.policies[name]
					if current == nil || !matchesPolicy(current, want) || !slices.Contains(row.Policies, want.Name) {
						row.Status = "Primary policy pending"
						break
					}
				}
			}
			if row.Status != "Launcher matched" {
				state.Warnings = append(state.Warnings, row.Member.Namespace+"/"+row.Member.Vm+" · "+row.Status+". Verify the active instance after rollout.")
			}
			for _, name := range row.Policies {
				if inv.policies[row.Member.Namespace+"/"+name].Labels[sgOwner] != owner {
					state.Warnings = append(state.Warnings, row.Member.Namespace+"/"+name+" independently selects a launcher. Its allowances also apply.")
				}
			}
		}
		if row.Provider == "primary" && !active[row.Member.UID] && slices.ContainsFunc(g.launchers, func(p core.Pod) bool { return p.Labels[sgGuest] == row.Member.UID }) {
			row.Status = "Previous launcher labels present"
			state.Warnings = append(state.Warnings, row.Member.Namespace+"/"+row.Member.Vm+" still has a labelled launcher after detachment. Review active policies and schedule a restart if needed.")
		}
		state.Interfaces = append(state.Interfaces, row)
	}
	inv.describeEnforcement(&plan)
	slices.SortFunc(state.Interfaces, func(a, b client.SGInterface) int {
		key := func(m client.SGMember) string { return m.Namespace + "/" + m.Vm + "/" + m.Network }
		return strings.Compare(key(a.Member), key(b.Member))
	})
	slices.Sort(state.Warnings)
	state.Warnings = slices.Compact(state.Warnings)
	slices.Sort(state.Blockers)
	// Stage new policies before changing selectors or templates. Retire obsolete
	// objects last. The review describes intermediate exposure across API writes.
	rank := map[string]int{"Create": 0, "Update": 1, "Label": 2, "Unlabel": 3, "Delete": 4}
	rank["Current"] = 5
	rank["Blocked"] = 6
	slices.SortStableFunc(state.Resources, func(a, b client.SGResource) int { return rank[a.Action] - rank[b.Action] })
	slices.SortStableFunc(plan.steps, func(a, b sgStep) int { return rank[a.resource.Action] - rank[b.resource.Action] })
	return plan
}
func samePrimaryNetwork(g *sgGuestInfo) bool {
	for _, nic := range g.instance.Spec.Domain.Devices.Interfaces {
		if nic.Masquerade == nil || nic.State == "absent" {
			continue
		}
		pod := func(n virt.Network) bool { return n.Pod != nil && n.Name == nic.Name }
		if slices.ContainsFunc(g.vm.Spec.Template.Spec.Networks, pod) && slices.ContainsFunc(g.instance.Spec.Networks, pod) {
			return true
		}
	}
	return false
}
func launcherStatus(g *sgGuestInfo) string {
	return membershipStatus(g, sgGuest, samePrimaryNetwork)
}
func membershipStatus(g *sgGuestInfo, key string, same func(*sgGuestInfo) bool) string {
	uid := string(g.vm.UID)
	if g.vm.Spec.Template.ObjectMeta.Labels[key] != uid {
		return "Template update pending"
	}
	if g.instance == nil {
		return "Awaiting instance"
	}
	if !same(g) {
		if key == sgSecondary {
			return "Active secondary interface differs"
		}
		return "Active pod interface differs"
	}
	if g.instance.Labels[key] != uid || g.instance.Labels[sgOwner] != g.vm.Spec.Template.ObjectMeta.Labels[sgOwner] {
		return "Restart may be required"
	}
	if len(g.launchers) == 0 {
		return "Awaiting launcher"
	}
	for _, pod := range g.launchers {
		if pod.Labels[key] != uid || pod.Labels[sgOwner] != g.instance.Labels[sgOwner] || pod.DeletionTimestamp != nil || pod.Status.Phase != core.PodRunning {
			return "Launcher transition"
		}
	}
	return "Launcher matched"
}
func matchesPolicy(got, want *netv1.NetworkPolicy) bool {
	return got.Annotations[sgFor] == want.Annotations[sgFor] && got.Annotations[sgAttachment] == want.Annotations[sgAttachment] && got.Labels[sgOwner] == want.Labels[sgOwner] &&
		got.Labels[sgGroup] == want.Labels[sgGroup] &&
		got.Annotations[sgHash] == want.Annotations[sgHash] &&
		got.Annotations[sgRevision] == want.Annotations[sgRevision] &&
		sgDigest(got.Spec) == want.Annotations[sgHash]
}
func (inv *sgInventory) policyStep(plan *sgPlan, owner string, current, want *netv1.NetworkPolicy) {
	ref := want
	if ref == nil {
		ref = current
	}
	if plan.scope != "" && plan.scope != ref.Namespace {
		return
	}
	row := client.SGResource{Kind: "NetworkPolicy", Namespace: ref.Namespace, Name: ref.Name, Group: ref.Labels[sgGroup]}
	var api policyWriter
	expected := "cd-sg-" + ref.Labels[sgGroup]
	if ref.Kind == "MultiNetworkPolicy" {
		row.Kind = ref.Kind
		uid := ref.Annotations[sgAttachment]
		pin, ok := inv.providers[ref.Namespace+"/"+ref.Annotations[sgFor]]
		if !ok || uid == "" || pin.UID != uid || current != nil && (current.Annotations[sgFor] != ref.Annotations[sgFor] || current.Annotations[sgAttachment] != uid) {
			plan.block(row, "Secondary attachment changed or is no longer configured. Review ownership before cleanup.")
			return
		}
		expected = multiName(ref.Labels[sgGroup], uid)
		api = multiWriter{inv.dynamic.Resource(sgMultiResource).Namespace(ref.Namespace)}
	} else {
		api = inv.network.NetworkPolicies(ref.Namespace)
	}
	if current != nil && slices.Equal(current.Spec.PolicyTypes, []netv1.PolicyType{netv1.PolicyTypeEgress}) && (row.Kind == "MultiNetworkPolicy" || strings.HasSuffix(current.Name, "-egress")) {
		expected += "-egress"
	}
	if want != nil {
		row.After = sgYAML(want)
	}
	if current == nil {
		row.Action = "Create"
		row.Status = "Stage " + row.Kind
		plan.add(row, func(ctx context.Context, dry []string) error {
			created, err := api.Create(ctx, want, meta.CreateOptions{DryRun: dry})
			if err == nil && (!matchesPolicy(created, want)) {
				return kube.E(409, "Admission changed the proposed policy. Review the resulting object.")
			}
			return err
		})
		return
	}
	before := netv1.NetworkPolicy{TypeMeta: meta.TypeMeta{APIVersion: "networking.k8s.io/v1", Kind: row.Kind}, ObjectMeta: meta.ObjectMeta{Name: current.Name, Namespace: current.Namespace, Labels: map[string]string{sgOwner: current.Labels[sgOwner], sgGroup: current.Labels[sgGroup]}, Annotations: map[string]string{sgHash: current.Annotations[sgHash], sgRevision: current.Annotations[sgRevision]}}, Spec: current.Spec}
	if row.Kind == "MultiNetworkPolicy" {
		before.APIVersion = sgMultiResource.GroupVersion().String()
		for _, k := range []string{sgFor, sgAttachment} {
			before.Annotations[k] = current.Annotations[k]
		}
	}
	row.Before = sgYAML(before)
	if current.Labels[sgOwner] != owner || !sgID.MatchString(current.Labels[sgGroup]) ||
		current.Name != expected || current.UID == "" || current.ResourceVersion == "" ||
		len(current.OwnerReferences) > 0 || externallyManaged(current.ObjectMeta) {
		plan.block(row, "Foreign or externally managed policy. Resolve ownership at its source.")
		return
	}
	if current.DeletionTimestamp != nil {
		plan.block(row, "Policy deletion is in progress. Refresh before continuing.")
		return
	}
	if current.Annotations[sgHash] != sgDigest(current.Spec) {
		plan.block(row, "Policy drift detected. Review the external changes before reconciling.")
		return
	}
	if want == nil {
		row.Action = "Delete"
		row.Status = "Retire managed policy"
		plan.state.Warnings = append(plan.state.Warnings, "Removing "+row.Namespace+"/"+row.Name+" can reopen a previously isolated direction.")
		plan.add(row, func(ctx context.Context, dry []string) error {
			return api.Delete(ctx, current.Name, meta.DeleteOptions{DryRun: dry, Preconditions: &meta.Preconditions{UID: &current.UID, ResourceVersion: &current.ResourceVersion}})
		})
		return
	}
	if sgDigest(current.Spec) == sgDigest(want.Spec) && current.Annotations[sgRevision] == want.Annotations[sgRevision] {
		row.Action = "Current"
		row.Status = "Revision " + current.Annotations[sgRevision] + " matches · enforcement unverified"
		plan.add(row, nil)
		return
	}
	row.Action = "Update"
	row.Status = "Replace the reviewed policy spec"
	patch, _ := json.Marshal([]map[string]any{
		{"op": "test", "path": "/metadata/uid", "value": current.UID},
		{"op": "test", "path": "/metadata/resourceVersion", "value": current.ResourceVersion},
		{"op": "replace", "path": "/spec", "value": want.Spec},
		{"op": "add", "path": "/metadata/annotations/security.clusterdesk.io~1revision", "value": want.Annotations[sgRevision]},
		{"op": "replace", "path": "/metadata/annotations/security.clusterdesk.io~1spec-hash", "value": want.Annotations[sgHash]},
	})
	plan.add(row, func(ctx context.Context, dry []string) error {
		result, err := api.Patch(ctx, current.Name, types.JSONPatchType, patch, meta.PatchOptions{DryRun: dry})
		if err == nil && !matchesPolicy(result, want) {
			return kube.E(409, "Admission changed the policy spec. Review it before continuing.")
		}
		return err
	})
}
func (inv *sgInventory) labelStep(plan *sgPlan, owner string, g *sgGuestInfo, primary, secondary bool) {
	vm := g.vm
	if plan.scope != "" && plan.scope != vm.Namespace {
		return
	}
	uid := string(vm.UID)
	plan.revisions["vm/"+uid] = vm.ResourceVersion
	if g.instance != nil {
		plan.revisions["instance/"+uid] = string(g.instance.UID)
	}
	for _, p := range g.launchers {
		plan.revisions["launcher/"+string(p.UID)] = sgDigest([]string{p.Labels[sgGuest], p.Labels[sgSecondary], p.Labels[sgOwner], p.Annotations["k8s.v1.cni.cncf.io/network-status"]})
	}
	labels := vm.Spec.Template.ObjectMeta.Labels
	row := client.SGResource{Kind: "VirtualMachine", Name: vm.Name, Namespace: vm.Namespace, Status: launcherStatus(g)}
	add := primary || secondary
	if !primary {
		row.Status = "Secondary template membership"
	}
	if labels[sgSecondary] != "" {
		configured := false
		for key := range inv.providers {
			if strings.HasPrefix(key, vm.Namespace+"/") {
				configured = true
			}
		}
		if !configured {
			plan.block(row, "Restore the secondary provider and detach its assignments before disabling it.")
			return
		}
	}
	before := map[string]string{}
	changes := map[string]any{}
	current := true
	for key, enabled := range map[string]bool{sgGuest: primary, sgSecondary: secondary, sgOwner: add} {
		expected := uid
		if key == sgOwner {
			expected = owner
		}
		if labels[key] != "" && (labels[key] != expected || labels[sgOwner] != owner) {
			plan.block(row, "Template membership labels have another owner or identity.")
			return
		}
		if enabled || labels[key] != "" {
			before[key] = labels[key]
			changes[key] = nil
			if enabled {
				changes[key] = expected
			}
		}
		if enabled != (labels[key] != "") {
			current = false
		}
	}
	row.Before = sgYAML(before)
	row.After = sgYAML(changes)
	if current {
		row.Action = "Current"
		plan.add(row, nil)
		return
	}
	if vm.ResourceVersion == "" || len(vm.OwnerReferences) > 0 || externallyManaged(vm.ObjectMeta) || externallyManaged(vm.Spec.Template.ObjectMeta) {
		plan.block(row, "Update the template labels in the owning manifest and refresh.")
		return
	}
	row.Action = "Label"
	row.Status = "Update VM template · verify next launcher"
	if !add {
		row.Action = "Unlabel"
		row.Status = "Remove obsolete template identity"
	}
	patch, _ := json.Marshal(map[string]any{"metadata": map[string]any{"uid": uid, "resourceVersion": vm.ResourceVersion}, "spec": map[string]any{"template": map[string]any{"metadata": map[string]any{"labels": changes}}}})
	plan.add(row, func(ctx context.Context, dry []string) error {
		kv, err := kube.Core(inv.base, inv.caller)
		if err != nil {
			return err
		}
		result, err := kv.VirtualMachines(vm.Namespace).Patch(ctx, vm.Name, types.MergePatchType, patch, meta.PatchOptions{DryRun: dry})
		if err != nil {
			return err
		}
		if result.Spec.Template == nil {
			return kube.E(409, "Missing VM template after patch.")
		}
		got := result.Spec.Template.ObjectMeta.Labels
		for key, enabled := range map[string]bool{sgGuest: primary, sgSecondary: secondary, sgOwner: add} {
			expected := ""
			if enabled {
				expected = uid
				if key == sgOwner {
					expected = owner
				}
			}
			if got[key] != expected {
				return kube.E(409, "Admission changed the membership labels. Refresh before continuing.")
			}
		}
		return nil
	})
}

// An API match establishes configuration only. Bind any separate operator
// traffic observation to this library, the policy versions and running guests.
// Include peers so a peer restart also invalidates previous results.
func (inv *sgInventory) describeEnforcement(plan *sgPlan) {
	state := &plan.state
	identities := map[string]string{}
	assigned := map[client.SGMember]map[string]bool{}
	for _, group := range state.Groups {
		for _, m := range group.Members {
			if assigned[m] == nil {
				assigned[m] = map[string]bool{}
			}
			assigned[m][group.Id] = true
			if guest := inv.guests[m.UID]; guest != nil {
				if guest.instance != nil {
					identities["instance/"+m.UID] = string(guest.instance.UID)
				}
				for _, pod := range guest.launchers {
					identities["launcher/"+string(pod.UID)] = m.UID
				}
			}
		}
	}
	for k, v := range plan.revisions {
		if strings.HasPrefix(k, "policy/") || strings.HasPrefix(k, "secondary/") || strings.HasPrefix(k, "provider/") || strings.HasPrefix(k, "launcher/") {
			identities[k] = v
		}
	}
	snapshot := sgDigest([]any{state.Namespace, state.Version, identities})
	for i := range state.Interfaces {
		row := &state.Interfaces[i]
		m := row.Member
		row.Observation = ""
		if row.Provider != "primary" && row.Provider != sgMulti {
			row.Enforcement = "Unsupported network"
			continue
		}
		if len(assigned[m]) == 0 && row.Status != "Previous launcher labels present" {
			row.Enforcement = "Unassigned"
			continue
		}
		row.Enforcement = "Pending rollout"
		if row.Status == "Launcher matched" {
			row.Enforcement = "Policy applied"
		}
		for _, resource := range state.Resources {
			if resource.Namespace != m.Namespace || resource.Action == "Current" {
				continue
			}
			applies := resource.Kind == "VirtualMachine" && resource.Name == m.Vm ||
				(resource.Kind == "NetworkPolicy" && row.Provider == "primary" || resource.Kind == "MultiNetworkPolicy" && row.Provider == sgMulti) && (assigned[m][resource.Group] || slices.Contains(row.Policies, resource.Name))
			if !applies {
				continue
			}
			row.Enforcement = "Pending rollout"
			if resource.Action == "Blocked" {
				row.Enforcement = "Blocked"
				break
			}
		}
		if row.Enforcement == "Policy applied" && len(state.Blockers) == 0 {
			row.Observation = sgDigest([]any{snapshot, m, row.Provider, row.Policies})
		}
	}
}
