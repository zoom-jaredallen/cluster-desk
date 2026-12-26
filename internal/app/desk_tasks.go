package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	virt "kubevirt.io/api/core/v1"
)

type powerRecord struct {
	Task                            client.PowerTask
	Target                          client.PowerTarget
	Owner, Actor, Mode, Batch, Hash string
}

var batchID = regexp.MustCompile("^[a-zA-Z0-9_-]{16,80}$")

func milliseconds(t time.Time) int { return int(t.UnixMilli()) }
func pendingPower(v string) bool   { return v == "Queued" || v == "Sending" || v == "Requested" }
func (p *powerRecord) finish(status, reason string, now time.Time) {
	p.Task.State = status
	p.Task.Reason = reason
	ms := milliseconds(now)
	if status == "Requested" {
		p.Task.Requested = &ms
	} else if !pendingPower(status) {
		p.Task.Finished = &ms
	}
}
func readTasks(t state.Tx) ([]powerRecord, error) {
	var rows []powerRecord
	err := t.Each(state.Tasks, func(id string, b []byte) error {
		var p powerRecord
		if json.Unmarshal(b, &p) != nil || p.Task.Id != id {
			return errors.New("invalid stored power task")
		}
		rows = append(rows, p)
		return nil
	})
	return rows, err
}

// Keep a small transactional index so observing a request does not decode
// the entire history on every tick.
func storeTask(t state.Tx, p powerRecord) error {
	if e := putRecord(t, state.Tasks, p.Task.Id, p); e != nil {
		return e
	}
	k := "pending/" + p.Task.Id
	if pendingPower(p.Task.State) {
		return t.Put(state.Meta, k, []byte("1"))
	}
	return t.Delete(state.Meta, k)
}
func pendingTasks(t state.Tx) ([]powerRecord, error) {
	var rows []powerRecord
	const prefix = "pending/"
	err := t.EachPrefix(state.Meta, prefix, func(k string, _ []byte) error {
		id := strings.TrimPrefix(k, prefix)
		var p powerRecord
		if json.Unmarshal(t.Get(state.Tasks, id), &p) != nil || p.Task.Id != id {
			return errors.New("invalid pending task")
		}
		rows = append(rows, p)
		return nil
	})
	return rows, err
}
func recoverTasks(t state.Tx, now time.Time) error {
	rows, e := readTasks(t)
	if e != nil {
		return e
	}
	for _, p := range rows {
		if p.Task.State == "Sending" {
			p.finish("Unknown", "Interrupted during submission. Check the guest and Activity before retrying.", now)
		}
		if pendingPower(p.Task.State) || t.Get(state.Meta, "pending/"+p.Task.Id) != nil {
			if e := storeTask(t, p); e != nil {
				return e
			}
		}
	}
	return nil
}
func (s *Server) powerTasks(w http.ResponseWriter, r *http.Request, _ *http.Client) error {
	if !s.canQueue(r) {
		return kube.E(403, "Background power operations require a managed or local operator.")
	}
	w.Header().Set("Cache-Control", "private, no-store")
	owner := s.profileKey(r)
	out := client.PowerTasks{Items: []client.PowerTask{}}
	if r.Method == "GET" {
		e := s.Desk.db.View(func(t state.Tx) error {
			recent := r.URL.Query().Get("recent") == "true"
			visible := func(p powerRecord) bool {
				return p.Owner == owner && (s.Mode != "managed" || s.managesNamespace(r, p.Task.Namespace))
			}
			// Reserve slots for pending operations in the same snapshot as history.
			// Never let a hidden task affect the visible limit.
			const limit = 100
			var included map[string]bool
			if recent {
				pending, err := pendingTasks(t)
				if err != nil {
					return err
				}
				included = make(map[string]bool, len(pending))
				for _, p := range pending {
					if !pendingPower(p.Task.State) {
						return errors.New("invalid pending index")
					}
					if visible(p) {
						if len(out.Items) == limit {
							return errors.New("too many pending tasks")
						}
						included[p.Task.Id] = true
						out.Items = append(out.Items, p.Task)
					}
				}
			}
			var err error
			t.Newest(state.Tasks, func(id string, raw []byte) bool {
				var p powerRecord
				if json.Unmarshal(raw, &p) != nil || id != p.Task.Id {
					err = errors.New("invalid task")
					return false
				}
				if visible(p) && !included[id] && (!recent || len(out.Items) < limit) {
					out.Items = append(out.Items, p.Task)
				}
				return !recent || len(out.Items) < limit
			})
			if len(included) != 0 {
				slices.SortFunc(out.Items, func(a, b client.PowerTask) int { return strings.Compare(b.Id, a.Id) })
			}
			return err
		})
		if e != nil {
			return storeError(e)
		}
		output(w, 200, out)
		return nil
	}
	var b client.PowerBatch
	if e := decode(w, r, &b); e != nil {
		return e
	}
	if !batchID.MatchString(b.Id) || !slices.Contains([]string{"start", "stop", "restart", "pause", "resume"}, b.Action) || len(b.Targets) == 0 || len(b.Targets) > 50 {
		return kube.E(400, "Review 1–50 power targets and supply a unique batch ID.")
	}
	seen := map[string]bool{}
	for _, v := range b.Targets {
		k := v.Namespace + "/" + v.Name
		if !kube.Label(v.Namespace) || !kube.Name(v.Name) || v.UID == "" || len(v.UID) > 128 || len(v.InstanceUID) > 128 || len(v.ResourceVersion) > 128 || len(v.InstanceVersion) > 128 || seen[k] {
			return kube.E(400, "Invalid or duplicate power target.")
		}
		seen[k] = true
		if s.Mode == "managed" && !s.managesNamespace(r, v.Namespace) {
			return kube.E(403, "Target outside your managed namespaces.")
		}
		if b.Action != "start" && b.Action != "stop" && (v.InstanceUID == "" || v.ResourceVersion == "" || v.InstanceVersion == "") {
			return kube.E(400, "Review the current VM and instance revisions.")
		}
	}
	raw, _ := json.Marshal(b)
	hash := deskDigest(raw)
	now := time.Now()
	e := s.Desk.db.Update(func(t state.Tx) error {
		rows, e := readTasks(t)
		if e != nil {
			return e
		}
		pending := 0
		busy := false
		for _, p := range rows {
			if p.Owner == owner && p.Batch == b.Id {
				if p.Hash != hash {
					return kube.E(409, "Batch ID already used for different targets.")
				}
				out.Items = append(out.Items, p.Task)
			}
			if pendingPower(p.Task.State) {
				pending++
				busy = busy || seen[p.Task.Namespace+"/"+p.Task.Name]
			}
		}
		if len(out.Items) > 0 {
			return nil
		}
		if busy {
			return kube.E(409, "A selected guest already has an unfinished power request. Check recent tasks.")
		}
		if pending+len(b.Targets) > powerCapacity || len(rows)+len(b.Targets) > 5000 {
			return kube.E(429, "The task queue is full. Check running tasks and retention.")
		}
		for i, v := range b.Targets {
			id := fmt.Sprintf("%019d-%s-%02d", now.UnixNano(), hash[:20], i)
			row := client.PowerTask{Id: id, At: milliseconds(now), Action: b.Action, State: "Queued", Namespace: v.Namespace, Name: v.Name, UID: v.UID, InstanceUID: v.InstanceUID}
			p := powerRecord{Task: row, Target: v, Owner: owner, Actor: s.principal(r).actor, Mode: s.Mode, Batch: b.Id, Hash: hash}
			if e := storeTask(t, p); e != nil {
				return e
			}
			out.Items = append(out.Items, row)
		}
		return nil
	})
	if e != nil {
		return storeError(e)
	}
	select {
	case s.Desk.wake <- struct{}{}:
	default:
	}
	output(w, 202, out)
	return nil
}

// The transition to Sending commits before any upstream write. A crash in the
// ambiguous window becomes Unknown. No credential is serialized with the job.
func (d *Desk) transition(p powerRecord, from string) error {
	return d.db.Update(func(t state.Tx) error {
		var old powerRecord
		if json.Unmarshal(t.Get(state.Tasks, p.Task.Id), &old) != nil || old.Task.State != from || old.Hash != p.Hash {
			return errors.New("power task changed")
		}
		return storeTask(t, p)
	})
}
func (s *Server) runPower(ctx context.Context) {
	delay := time.Duration(0)
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.Desk.wake:
		case <-time.After(delay):
		}
		var rows []powerRecord
		e := s.Desk.db.View(func(t state.Tx) error { var err error; rows, err = pendingTasks(t); return err })
		delay = time.Minute
		if e != nil {
			continue
		}
		if len(rows) > 0 {
			delay = 5 * time.Second
			dispatchPower(ctx, rows, s.stepPower)
		}
	}
}

// Even with all five slots timing out ten times, allow 50 seconds of a five-minute review for wakeup and
// bookkeeping. Admission includes observations. Drain older larger queues
// without dropping records. Pending keys are already in submission order.
const (
	powerCapacity    = 50
	powerWorkers     = 5
	powerStepTimeout = 25 * time.Second
)

func dispatchPower(ctx context.Context, rows []powerRecord, step func(context.Context, powerRecord)) {
	slices.SortStableFunc(rows, func(a, b powerRecord) int {
		x, y := a.Task.State == "Requested", b.Task.State == "Requested"
		if x == y {
			return 0
		}
		if x {
			return 1
		}
		return -1
	})
	seen := make(map[string]bool, len(rows))
	var workers sync.WaitGroup
	slots := make(chan struct{}, powerWorkers)
	defer workers.Wait()
	for _, p := range rows {
		if ctx.Err() != nil {
			break
		}
		key := p.Task.Namespace + "/" + p.Task.Name
		if !pendingPower(p.Task.State) || seen[key] {
			continue
		}
		seen[key] = true
		select {
		case <-ctx.Done():
			return
		case slots <- struct{}{}:
		}
		workers.Go(func() {
			defer func() { <-slots }()
			if ctx.Err() != nil {
				return
			}
			c, cancel := context.WithTimeout(ctx, powerStepTimeout)
			defer cancel()
			step(c, p)
		})
	}
}
func (s *Server) powerAccess(ctx context.Context, p powerRecord) (*adminReview, error) {
	who := principal{actor: p.Actor}
	if p.Mode != s.Mode || s.Mode != "managed" && s.Mode != "local" {
		return nil, kube.E(403, "Session mode changed")
	}
	if s.Mode == "managed" {
		if s.Managed == nil {
			return nil, kube.E(403, "No managed role")
		}
		who.role = s.Managed.roles[p.Actor]
		if s.Accounts != nil {
			who.role = s.Accounts.Role(p.Actor)
		}
	}
	r := (&http.Request{Method: "POST"}).WithContext(context.WithValue(ctx, principalKey{}, who))
	v := p.Target
	r.SetPathValue("ns", v.Namespace)
	if !s.canQueue(r) || p.Owner != s.profileKey(r) || !s.permitWrite(r, "POST /api/v1/namespaces/{ns}/vms/{name}/"+p.Task.Action) {
		return nil, kube.E(403, "Role or namespace no longer allows this request")
	}
	h := s.Cluster.Client("")
	base := s.Cluster.Base
	if p.Task.State == "Queued" {
		clients := kube.NewClients(base, h)
		for _, a := range reviewAttributes(p.Task.Action, actions[p.Task.Action], v.Namespace, v.Name) {
			ok, e := clients.Review(ctx, a)
			if e != nil || !ok {
				return nil, kube.E(403, "Kubernetes permission could not be confirmed")
			}
		}
	}
	core, e := kube.Core(base, h)
	if e != nil {
		return nil, e
	}
	a := &adminReview{}
	q := &a.q
	q.base, q.ns, q.name, q.uid, q.http, q.core = base, v.Namespace, v.Name, v.UID, h, core
	if e = a.read(ctx); e != nil {
		return nil, e
	}
	if i := q.instance; i != nil {
		owner := meta.GetControllerOf(i)
		if owner == nil || string(owner.UID) != v.UID || owner.Kind != "VirtualMachine" || owner.Name != v.Name {
			return nil, kube.E(409, "Instance ownership changed")
		}
	}
	return a, nil
}
func observedPower(p powerRecord, a *adminReview) bool {
	i := a.q.instance
	vm := a.q.vm
	status := string(vm.Status.PrintableStatus)
	if p.Task.Action == "stop" {
		return a.stopped()
	}
	if i == nil || i.UID == "" || i.DeletionTimestamp != nil {
		return false
	}
	same := string(i.UID) == p.Target.InstanceUID
	if p.Task.Action == "pause" {
		return same && status == "Paused"
	}
	ready := status == "Running" && vm.Status.Ready && i.Status.Phase == virt.Running
	return ready && (p.Task.Action == "start" || p.Task.Action == "restart" && !same || p.Task.Action == "resume" && same)
}
func (s *Server) stepPower(ctx context.Context, p powerRecord) {
	from := p.Task.State
	finish := func(status, reason string, code int) {
		p.finish(status, reason, time.Now())
		if s.Desk.transition(p, from) != nil {
			return
		}
		s.Activity.record(ActivityEntry{Actor: p.Actor, Namespace: p.Target.Namespace, Resource: p.Target.Name, Action: "VM " + p.Task.Action + " · " + status, RequestID: p.Task.Id, Time: time.Now().UTC(), Status: code})
	}
	if from == "Sending" {
		finish("Unknown", "Submission was interrupted. Check Activity before retrying.", 503)
		return
	}
	deadline := time.UnixMilli(int64(p.Task.At)).Add(5 * time.Minute)
	expired := func() bool {
		if time.Now().Before(deadline) {
			return false
		}
		finish("Skipped", "Review expired before submission.", 409)
		return true
	}
	if from == "Queued" {
		if expired() {
			return
		}
		// Apply the review deadline to preflight, final reads and the write.
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, deadline)
		defer cancel()
	}
	a, e := s.powerAccess(ctx, p)
	if from == "Requested" {
		if e == nil && observedPower(p, a) {
			finish("Observed", "", 200)
			return
		}
		if p.Task.Requested == nil || time.Since(time.UnixMilli(int64(*p.Task.Requested))) > 5*time.Minute {
			finish("Unknown", "Could not confirm the target state. Check Events before retrying.", 504)
		}
		return
	}
	if expired() {
		return
	}
	if e != nil {
		finish("Skipped", "Permission, identity or current state could not be verified. Review the guest again.", 409)
		return
	}
	v := p.Target
	instance := ""
	if i := a.q.instance; i != nil {
		instance = string(i.UID)
	}
	vm := a.q.vm
	status := string(vm.Status.PrintableStatus)
	if (p.Task.Action == "start" || p.Task.Action == "stop") && fluxOwner(vm.Labels) != "" {
		finish("Skipped", "Flux manages this VM. Review its run strategy in Git.", 409)
		return
	}
	stopOK := slices.Contains([]string{"Running", "Paused", "Starting", "CrashLoopBackOff"}, status)
	if status == "Provisioning" || status == "ErrorUnschedulable" || p.Task.Action == "stop" && v.ResourceVersion != "" {
		stopOK = provisioningStop(a, v.ResourceVersion, v.InstanceUID, v.InstanceVersion)
	}
	if instance != v.InstanceUID || vm.DeletionTimestamp != nil || p.Task.Action == "start" && !a.stopped() || p.Task.Action == "stop" && !stopOK {
		finish("Skipped", "Guest state changed after review.", 409)
		return
	}
	if ctx.Err() != nil {
		return
	}
	p.Task.State = "Sending"
	if s.Desk.transition(p, from) != nil {
		return
	}
	from = "Sending"
	if expired() {
		return
	}
	vms := a.q.core.VirtualMachines(v.Namespace)
	switch p.Task.Action {
	case "start":
		e = kube.SDKError(vms.Start(ctx, v.Name, &virt.StartOptions{}))
	case "stop":
		e = kube.SDKError(vms.Stop(ctx, v.Name, &virt.StopOptions{}))
	default:
		e = a.power(ctx, p.Task.Action, client.VMActionRequest{ResourceVersion: v.ResourceVersion, InstanceUID: v.InstanceUID, InstanceVersion: v.InstanceVersion})
	}
	if e == nil {
		finish("Requested", "", 202)
		return
	}
	var problem *kube.Error
	if errors.As(e, &problem) && problem.Code >= 400 && problem.Code < 500 && problem.Code != 408 {
		finish("Rejected", "The request was declined or the guest changed. Check permissions and review again.", problem.Code)
		return
	}
	finish("Unknown", "Submission could not be confirmed. Check Activity before retrying.", 502)
}
