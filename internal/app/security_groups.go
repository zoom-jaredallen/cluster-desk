package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	typed "k8s.io/client-go/kubernetes/typed/core/v1"
)

const (
	sgRegistryName = "clusterdesk-security-groups"
	sgOwner        = "security.clusterdesk.io/registry"
	sgGuest        = "security.clusterdesk.io/guest"
	sgGroup        = "security.clusterdesk.io/group"
	sgRevision     = "security.clusterdesk.io/revision"
	sgHash         = "security.clusterdesk.io/spec-hash"
)

var sgID = regexp.MustCompile("^[a-f0-9]{16,32}$")
var sgWriteLock sync.Mutex

type sgRegistry struct {
	History     []client.SGHistory `json:"history,omitempty"`
	Groups      []client.SGGroup   `json:"groups"`
	Previous    []client.SGGroup   `json:"previous"`
	HasPrevious bool               `json:"hasPrevious"`
}

func sgDigest(v any) string {
	data, _ := json.Marshal(v)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}
func sgNamespace() string {
	if ns := os.Getenv("CLUSTERDESK_SECURITY_NAMESPACE"); ns != "" {
		return ns
	}
	return "cluster-desk"
}
func sgRead(ctx context.Context, api typed.CoreV1Interface) (*core.ConfigMap, sgRegistry, error) {
	reg := sgRegistry{Groups: []client.SGGroup{}, Previous: []client.SGGroup{}}
	cm, err := api.ConfigMaps(sgNamespace()).Get(ctx, sgRegistryName, meta.GetOptions{})
	if resourceMissing(err) {
		return &core.ConfigMap{ObjectMeta: meta.ObjectMeta{Namespace: sgNamespace(), Name: sgRegistryName, Labels: map[string]string{ownerKey: "true", sgOwner: "central"}}}, reg, nil
	}
	if err != nil {
		return nil, reg, kube.SDKError(err)
	}
	owned := cm.UID != "" && cm.ResourceVersion != "" && cm.Labels[sgOwner] == "central" &&
		cm.Labels[ownerKey] == "true" && len(cm.OwnerReferences) == 0 && !externallyManaged(cm.ObjectMeta)
	if !owned || len(cm.Data) != 1 || len(cm.BinaryData) > 0 ||
		json.Unmarshal([]byte(cm.Data["groups.json"]), &reg) != nil ||
		reg.Groups == nil || reg.Previous == nil ||
		validateGroups(reg.Groups) != nil || validateGroups(reg.Previous) != nil {
		return nil, reg, kube.E(409, "The central security group registry is invalid or externally managed. Review its configuration.")
	}
	return cm, reg, nil
}
func sgPersist(ctx context.Context, api typed.CoreV1Interface, cm *core.ConfigMap, reg sgRegistry, dry []string) error {
	data, err := json.Marshal(reg)
	if err != nil {
		return err
	}
	if len(data) > 900*1024 {
		return kube.E(413, "The security group registry exceeds 900 KiB")
	}
	maps := api.ConfigMaps(cm.Namespace)
	values := map[string]string{"groups.json": string(data)}
	if cm.ResourceVersion == "" {
		obj := cm.DeepCopy()
		obj.Data = values
		_, err = maps.Create(ctx, obj, meta.CreateOptions{DryRun: dry})
	} else {
		patch, e := json.Marshal([]map[string]any{
			{"op": "test", "path": "/metadata/uid", "value": cm.UID},
			{"op": "test", "path": "/metadata/resourceVersion", "value": cm.ResourceVersion},
			{"op": "replace", "path": "/data", "value": values},
		})
		if e != nil {
			return e
		}
		_, err = maps.Patch(ctx, cm.Name, types.JSONPatchType, patch, meta.PatchOptions{DryRun: dry})
	}
	return kube.SDKError(err)
}
func sgEdit(reg sgRegistry, in client.SGChange) (sgRegistry, error) {
	next := in.Groups
	switch in.Operation {
	case "rollout":
		return reg, nil
	case "rollback":
		if !reg.HasPrevious {
			return reg, kube.E(409, "No previous definition is available")
		}
		next = reg.Previous
	case "save":
	default:
		return reg, kube.E(400, "Choose save, rollback or rollout")
	}
	if next == nil {
		return reg, kube.E(400, "Supply the complete reviewed group list")
	}
	old := map[string]client.SGGroup{}
	for _, g := range reg.Groups {
		old[g.Id] = g
	}
	next = slices.Clone(next)
	for j := range next {
		g := &next[j]
		prev := old[g.Id]
		delete(old, g.Id)
		g.Revision = prev.Revision
		if !reflect.DeepEqual(*g, prev) {
			g.Revision++
		}
	}
	for _, g := range old {
		if len(g.Members) > 0 && in.Operation != "rollback" {
			return reg, kube.E(409, "Detach all interfaces before deleting "+g.Name)
		}
	}
	if err := validateGroups(next); err != nil {
		return reg, err
	}
	if reflect.DeepEqual(next, reg.Groups) {
		return reg, kube.E(400, "Make a change before saving")
	}
	return sgRegistry{Groups: next, Previous: reg.Groups, HasPrevious: true}, nil
}

// Bind review to the caller, registry revision, observed targets and exact
// proposed operations. Every confirmation rebuilds the plan from Kubernetes.
func (s *Server) securityGroups(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	if s.Mode == "proxy-viewer" || s.Mode == "managed" && s.principal(r).role != "administrator" {
		return kube.E(403, "Security groups require administrator access")
	}
	if !kube.Label(sgNamespace()) {
		return kube.E(503, "Invalid security group management namespace")
	}
	w.Header().Set("Cache-Control", "no-store")
	var in client.SGChange
	write := r.Method == "POST"
	if write {
		if err := decodeLimit(w, r, &in, 1<<20); err != nil {
			return err
		}
		if in.Confirm {
			sgWriteLock.Lock()
			defer sgWriteLock.Unlock()
		}
	}
	ctx := r.Context()
	clients := kube.NewClients(s.Cluster.Base, c)
	api, err := clients.CoreV1()
	if err != nil {
		return err
	}
	cm, reg, err := sgRead(ctx, api)
	if err != nil {
		return err
	}
	if write && in.Version != cm.ResourceVersion {
		return kube.E(409, "The group registry changed. Refresh and review again.")
	}
	next := reg
	if write {
		next, err = sgEdit(reg, in)
		if err != nil {
			return err
		}
	}
	scopes := []string{""}
	restricted := s.Mode == "managed" && !s.allNamespaceAdmin(r)
	if restricted {
		scopes = slices.Clone(s.Managed.namespaces)
		slices.Sort(scopes)
		scopes = slices.Compact(scopes)
	}
	if in.Namespace != "" && (in.Operation != "rollout" || !kube.Label(in.Namespace) || restricted && !slices.Contains(scopes, in.Namespace)) {
		return kube.E(403, "Choose an enrolled rollout namespace")
	}
	inventory, err := readSGInventory(ctx, s.Cluster.Base, c, clients, scopes)
	if err != nil {
		return err
	}
	plan := inventory.plan(cm, next, in.Namespace)
	if !write {
		s.sgHistory(r, reg, &plan.state)
		sgVerify(ctx, api, &plan.state, time.Now().Unix())
		output(w, 200, plan.state)
		return nil
	}
	rollout := in.Operation == "rollout"
	if rollout && cm.UID == "" {
		return kube.E(409, "Save a group library before rollout")
	}
	// Permit incremental cleanup of stale assignments, but never add one or
	// roll it out. The plan reports all stale assignments as blockers.
	existing := map[string]map[client.SGMember]bool{}
	for _, g := range reg.Groups {
		existing[g.Id] = map[client.SGMember]bool{}
		for _, m := range g.Members {
			existing[g.Id][m] = true
		}
	}
	for _, g := range next.Groups {
		for _, m := range g.Members {
			if existing[g.Id][m] {
				continue
			}
			if restricted && !slices.Contains(scopes, m.Namespace) {
				return kube.E(403, "A binding falls outside the enrolled namespaces")
			}
			if nic, ok := inventory.interfaces[m]; !ok || nic.Provider != "primary" {
				return kube.E(409, "Choose a current primary pod interface with masquerade binding on "+m.Namespace+"/"+m.Vm)
			}
		}
	}
	if rollout && len(plan.state.Blockers) > 0 {
		return kube.E(409, strings.Join(plan.state.Blockers, " "))
	}
	if rollout && len(plan.steps) == 0 {
		return kube.E(409, "No pending network changes in this scope")
	}
	now := int(time.Now().Unix())
	expires := now + 300
	if in.Confirm {
		expires = in.Expires
		if expires < now || expires > now+300 {
			return kube.E(409, "Review expired. Preview again.")
		}
	}
	token := sgDigest([]any{s.principal(r).actor, in.Operation, in.Namespace, expires, cm.UID, plan.state, plan.revisions})
	if in.Confirm && in.Token != token {
		return kube.E(409, "The reviewed plan changed. Refresh and review the current targets.")
	}
	dry := []string{meta.DryRunAll}
	if !rollout {
		next.record(reg, in.Operation, s.principal(r).actor, now)
		if err := sgPersist(ctx, api, cm, next, dry); err != nil {
			return err
		}
	} else {
		for _, step := range plan.steps {
			if err := step.run(ctx, dry); err != nil {
				return sgStepError(step, err, 0, true)
			}
		}
	}
	if !in.Confirm {
		plan.state.Token = token
		plan.state.Expires = expires
		output(w, 200, plan.state)
		return nil
	}
	if recorder, ok := w.(*activityWriter); ok {
		recorder.resource = sgRegistryName
		recorder.action = in.Operation
		recorder.scope = in.Namespace
	}
	if rollout {
		for j, step := range plan.steps {
			current, _, err := sgRead(ctx, api)
			if err != nil {
				return sgStepError(step, err, j, false)
			}
			if current.UID != cm.UID || current.ResourceVersion != cm.ResourceVersion {
				return sgStepError(step, kube.E(409, "Registry changed"), j, false)
			}
			if err := step.run(ctx, nil); err != nil {
				return sgStepError(step, err, j, false)
			}
		}
	} else if err := sgPersist(ctx, api, cm, next, nil); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
