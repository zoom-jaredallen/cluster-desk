package app

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	pool "kubevirt.io/api/pool/v1beta1"
)

func (s *Server) poolPlacement(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	ns, name := r.PathValue("ns"), r.PathValue("name")
	if _, err := s.operationsAccess(r, ns); err != nil {
		return err
	}
	uids := r.URL.Query()["uid"]
	if len(uids) != 1 || uids[0] == "" || len(uids[0]) > 128 {
		return kube.E(400, "Select a pool with a known UID.")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()

	api, err := kube.Pools(s.Cluster.Base, c)
	if err != nil {
		return diagnosticReadError(err, "Could not open the pool API.")
	}
	p, err := api.VirtualMachinePools(ns).Get(ctx, name, meta.GetOptions{})
	if err != nil {
		return diagnosticReadError(err, "Could not read the selected pool. Check pool access and whether the KubeVirt pool API is served.")
	}
	if p.UID != types.UID(uids[0]) || p.DeletionTimestamp != nil {
		return kube.E(409, "The pool changed or is being deleted. Return to the list and select it again.")
	}
	if !diagnosticIdentity(p, ns, name) {
		return kube.E(502, "The cluster did not return the selected pool identity.")
	}

	observedAt := time.Now().UTC()
	desired := 1
	if p.Spec.Replicas != nil {
		desired = int(*p.Spec.Replicas)
	}
	spec, template, requests := poolPlacementTemplate(p)
	out := client.PoolPlacement{
		Namespace: ns, Name: name, UID: string(p.UID), ResourceVersion: p.ResourceVersion,
		ObservedAt: diagnosticStamp(observedAt), Desired: desired, Current: int(p.Status.Replicas),
		Ready: int(p.Status.ReadyReplicas), Template: template, Issues: poolPlacementConditions(p),
	}

	// Membership and node capacity are independent. Read both under one
	// deadline, retain bounded projections, and leave denied sources unknown.
	coreAPI, err := kube.NewClients(s.Cluster.Base, c).CoreV1()
	if err != nil {
		return diagnosticReadError(err, "Could not open the Kubernetes API.")
	}
	members := make(chan poolMemberRead, 1)
	go func() {
		members <- observePoolMembers(ctx, s.Cluster.Base, c, coreAPI, p)
	}()
	nodes := diagnosticNodeList(ctx, coreAPI)
	usage := poolPlacementUsage(ctx, coreAPI, len(nodes.items) > 0, s.Mode != "managed" || s.allNamespaceAdmin(r))
	guests := <-members

	out.Members, out.MemberState, out.InstanceState, out.LauncherState = guests.items, guests.vmState, guests.instanceState, guests.podState
	out.NodeState, out.UsageState = nodes.state, usage.state
	out.Nodes = poolPlacementNodes(nodes.items, usage, spec, template, requests, guests.items)
	if out.MemberState == "available" && len(out.Members) != out.Current {
		out.Issues = append(out.Issues, "Controller counts and owned members differ. Reconciliation may still be in progress.")
	}
	if out.Current < out.Desired && !p.Spec.Paused {
		out.Issues = append(out.Issues, "Some desired VMs have not been created. Check pool reconciliation, quota and admission.")
	}
	return diagnosticOutput(r.Context(), w, out)
}

// Project only controller conditions with a known meaning. Reasons and
// messages supplied by upstream may include admission errors or guest data.
func poolPlacementConditions(p *pool.VirtualMachinePool) []string {
	issues := []string{}
	if p.Spec.Paused {
		issues = append(issues, "Pool reconciliation is paused. Resume reconciliation before expecting new replicas.")
	}
	if slices.ContainsFunc(p.Status.Conditions, func(c pool.VirtualMachinePoolCondition) bool {
		return c.Type == pool.VirtualMachinePoolReplicaFailure && c.Status == core.ConditionTrue
	}) {
		issues = append(issues, "KubeVirt reports a replica creation or deletion failure. Review controller events and namespace quota.")
	}
	return issues
}

func poolControllerMatches(obj meta.Object, group, kind, name string, uid types.UID) bool {
	owner := meta.GetControllerOf(obj)
	return uid != "" && owner != nil && owner.UID == uid && owner.Name == name &&
		owner.Kind == kind && strings.HasPrefix(owner.APIVersion, group+"/")
}
