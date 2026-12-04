package app

import (
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	netv1 "k8s.io/api/networking/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

func validateGroups(groups []client.SGGroup) error {
	names, ids := map[string]bool{}, map[string]bool{}
	templates := map[string]bool{}
	for _, g := range groups {
		if !sgID.MatchString(g.Id) || ids[g.Id] || !kube.Label(g.Name) || names[g.Name] || g.Revision < 1 || len(g.Description) > 240 || strings.IndexFunc(g.Description, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
			return kube.E(400, "Use a unique group ID and lowercase Kubernetes label name, and a printable description up to 240 bytes.")
		}
		if g.Template != nil && *g.Template {
			if len(g.Members) > 0 {
				return kube.E(400, "Create a group from the template before assigning interfaces.")
			}
			templates[g.Id] = true
		}
		names[g.Name] = true
		ids[g.Id] = true
	}
	for _, g := range groups {
		if !g.Ingress && !g.Egress || g.Rules == nil || g.Members == nil {
			return kube.E(400, "Choose at least one isolation direction and include rules and assignments.")
		}
		// Compare range endpoints by value, independent of JSON pointer identity.
		type ruleKey struct {
			rule client.SGRule
			end  int
		}
		seen := map[ruleKey]bool{}
		for _, r := range g.Rules {
			direction := r.Direction == "Ingress" && g.Ingress || r.Direction == "Egress" && g.Egress
			if len([]rune(r.Description)) > 240 || strings.IndexFunc(r.Description, func(c rune) bool { return !unicode.IsPrint(c) }) >= 0 {
				return kube.E(400, "Use a printable rule description of at most 240 characters.")
			}
			key := ruleKey{rule: r}
			key.rule.Description = ""
			if r.EndPort != nil {
				key.end = *r.EndPort
				key.rule.EndPort = nil
				if key.end <= r.Port || key.end > 65535 {
					return kube.E(400, "The last port must exceed the first and cannot exceed 65535. Omit it for a single port.")
				}
			}
			if !direction || !slices.Contains([]string{"TCP", "UDP"}, r.Protocol) || r.Port < 1 || r.Port > 65535 || seen[key] {
				return kube.E(400, "Use distinct TCP or UDP rules on ports 1–65535 in a managed direction.")
			}
			seen[key] = true
			if r.Peer != "" {
				if !ids[r.Peer] || r.Cidr != "" || templates[r.Peer] && r.Peer != g.Id {
					return kube.E(400, "Select one existing peer group. Remove references before deleting a group.")
				}
			} else {
				prefix, err := netip.ParsePrefix(r.Cidr)
				if err != nil || !prefix.Addr().Is4() || prefix.Masked().String() != r.Cidr {
					return kube.E(400, "Enter a canonical IPv4 network such as 192.0.2.0/24.")
				}
			}
		}
		members := map[client.SGMember]bool{}
		for _, m := range g.Members {
			if !kube.Label(m.Namespace) || !kube.Name(m.Vm) || m.UID == "" || m.Network == "" || members[m] {
				return kube.E(400, "Select each identified VM interface once per group.")
			}
			members[m] = true
		}
	}
	return nil
}

type sgTargets map[string]map[string][]string

func (inv *sgInventory) targets(groups []client.SGGroup, state *client.SGState) sgTargets {
	targets := sgTargets{}
	for _, g := range groups {
		targets[g.Id] = map[string][]string{}
		for _, m := range g.Members {
			nic, ok := inv.interfaces[m]
			name := g.Name + " · " + m.Namespace + "/" + m.Vm + " · " + m.Network
			if !ok || nic.Provider == "unknown" {
				state.Blockers = append(state.Blockers, name+" is missing, replaced or unsupported. Review membership.")
				continue
			}
			if nic.Provider == sgMulti {
				continue
			}
			if nic.Provider != "primary" {
				state.Warnings = append(state.Warnings, name+" is intent only. The LAN path remains outside this rollout.")
				continue
			}
			targets[g.Id][m.Namespace] = append(targets[g.Id][m.Namespace], m.UID)
		}
	}
	return targets
}

func sgSelector(ids []string, key string) meta.LabelSelector {
	values := slices.Clone(ids)
	slices.Sort(values)
	return meta.LabelSelector{MatchExpressions: []meta.LabelSelectorRequirement{{Key: key, Operator: meta.LabelSelectorOpIn, Values: slices.Compact(values)}}}
}

// Each peer combines the namespace and guest selectors. Empty membership
// contributes no rule. An empty From or To on a rule would allow every peer.
func sgPeers(r client.SGRule, targets sgTargets, key string) []netv1.NetworkPolicyPeer {
	if r.Cidr != "" {
		return []netv1.NetworkPolicyPeer{{IPBlock: &netv1.IPBlock{CIDR: r.Cidr}}}
	}
	var peers []netv1.NetworkPolicyPeer
	for _, ns := range sortedSGKeys(targets[r.Peer]) {
		ids := targets[r.Peer][ns]
		if len(ids) == 0 {
			continue
		}
		pods := sgSelector(ids, key)
		peers = append(peers, netv1.NetworkPolicyPeer{NamespaceSelector: &meta.LabelSelector{MatchLabels: map[string]string{"kubernetes.io/metadata.name": ns}}, PodSelector: &pods})
	}
	return peers
}
func sortedSGKeys[T any](m map[string]T) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}
func compilePolicies(groups []client.SGGroup, targets sgTargets, registry string, state *client.SGState) map[string]*netv1.NetworkPolicy {
	return compileFor(groups, targets, registry, state, sgGuest, "primary")
}

// Separate directions so the same guest pair can have an inbound allowance
// and independent outbound isolation on Kubelab's policy engine.
func compileFor(groups []client.SGGroup, targets sgTargets, registry string, state *client.SGState, key, path string) map[string]*netv1.NetworkPolicy {
	policies := map[string]*netv1.NetworkPolicy{}
	for _, g := range groups {
		if len(targets[g.Id]) == 0 {
			continue
		}
		spec := netv1.NetworkPolicySpec{}
		expanded := 0
		hasRange := false
		if g.Ingress {
			spec.PolicyTypes = append(spec.PolicyTypes, netv1.PolicyTypeIngress)
		}
		if g.Egress {
			spec.PolicyTypes = append(spec.PolicyTypes, netv1.PolicyTypeEgress)
		}
		for _, r := range g.Rules {
			peers := sgPeers(r, targets, key)
			if len(peers) == 0 {
				state.Warnings = append(state.Warnings, g.Name+" has a peer with no eligible "+path+" members. The rule grants no access.")
				continue
			}
			if r.Cidr == "0.0.0.0/0" {
				state.Warnings = append(state.Warnings, g.Name+" includes all IPv4 addresses.")
			}
			protocol, port := core.Protocol(r.Protocol), intstr.FromInt(r.Port)
			ports := []netv1.NetworkPolicyPort{{Protocol: &protocol, Port: &port}}
			if r.EndPort != nil {
				if key == sgSecondary {
					// Secondary CRDs may prune endPort. Emit explicit ports within a
					// bounded budget, and block the entire rollout if expansion is unsafe.
					expanded += *r.EndPort - r.Port + 1
					if expanded > 256 {
						state.Blockers = append(state.Blockers, g.Name+" exceeds 256 expanded range ports on "+path+". Narrow the ranges before rolling out.")
						break
					}
					for n := r.Port + 1; n <= *r.EndPort; n++ {
						v := intstr.FromInt(n)
						ports = append(ports, netv1.NetworkPolicyPort{Protocol: &protocol, Port: &v})
					}
				} else {
					hasRange = true
					end := int32(*r.EndPort)
					ports[0].EndPort = &end
				}
			}
			if r.Direction == "Ingress" {
				spec.Ingress = append(spec.Ingress, netv1.NetworkPolicyIngressRule{From: peers, Ports: ports})
			} else {
				spec.Egress = append(spec.Egress, netv1.NetworkPolicyEgressRule{To: peers, Ports: ports})
			}
		}
		if hasRange {
			state.Warnings = append(state.Warnings, g.Name+" uses NetworkPolicy endPort. Verify range enforcement with the cluster network plugin.")
		}
		for ns, ids := range targets[g.Id] {
			if len(ids) == 0 {
				continue
			}
			for _, direction := range spec.PolicyTypes {
				single := netv1.NetworkPolicySpec{PodSelector: sgSelector(ids, key), PolicyTypes: []netv1.PolicyType{direction}}
				name := "cd-sg-" + g.Id
				if direction == netv1.PolicyTypeIngress {
					single.Ingress = spec.Ingress
				} else {
					single.Egress = spec.Egress
					name += "-egress"
				}
				policies[ns+"/"+name] = &netv1.NetworkPolicy{
					TypeMeta:   meta.TypeMeta{APIVersion: "networking.k8s.io/v1", Kind: "NetworkPolicy"},
					ObjectMeta: meta.ObjectMeta{Name: name, Namespace: ns, Labels: map[string]string{sgOwner: registry, sgGroup: g.Id}, Annotations: map[string]string{sgHash: sgDigest(single), sgRevision: strconv.Itoa(g.Revision)}},
					Spec:       single,
				}
			}
		}
	}
	return policies
}
