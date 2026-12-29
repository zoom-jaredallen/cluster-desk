package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	typedapps "k8s.io/client-go/kubernetes/typed/apps/v1"
	typedcore "k8s.io/client-go/kubernetes/typed/core/v1"
	typeddiscovery "k8s.io/client-go/kubernetes/typed/discovery/v1"
)

const stackRoutes = "/api/v1/namespaces/{ns}/stacks"
const stackJournal = "stack-receipt/"
const stackHeads = "stack-head/"

const (
	stackJournalLimit     = 512
	stackNewJournalLimit  = 448
	stackJournalRetention = 30 * 24 * time.Hour
)

type stackEngine struct {
	s       *Server
	db      state.Store
	durable bool
	tickets applicationTickets
}

type stackStep struct {
	ImageTag, TaggedImage string
	client.StackStep
	Marker              string
	Submitted, Deleting bool
}

type stackRun struct {
	ID, Request, Owner, NamespaceUID, Phase, Action, Message, PreviousImage, UpdatedComponent string
	At                                                                                        time.Time
	Draft                                                                                     stackDraft
	Steps                                                                                     []stackStep
	Bindings                                                                                  map[string]string
}

type stackRequest struct {
	*stackEngine
	workloadRequest
	h                         *http.Client
	core                      typedcore.CoreV1Interface
	apps                      typedapps.DeploymentInterface
	replicaSets               typedapps.ReplicaSetInterface
	discovery                 typeddiscovery.EndpointSliceInterface
	clusterKey, prefix, nsUID string
	before, run               stackRun
	objects                   stackObjects
	writable                  bool
	evidence                  []string
	warnings                  []string
	permissions               map[string]bool
	demand                    string
}

func (s *Server) registerApplicationStacks(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	e := &stackEngine{s: s}
	if s.Desk != nil {
		e.db = s.Desk.db
		e.durable = e.db != nil && s.Desk.path != ""
	}
	route("GET "+stackRoutes, false, e.handle("list"))
	route("GET "+stackRoutes+"/operations/{id}", false, e.handle("status"))
	route("POST "+stackRoutes+"/import", false, e.handle("import"))
	route("POST "+stackRoutes+"/review", true, e.handle("review"))
	route("POST "+stackRoutes+"/apply", true, e.handle("apply"))
}

func (e *stackEngine) handle(endpoint string) func(http.ResponseWriter, *http.Request, *http.Client) error {
	return func(w http.ResponseWriter, r *http.Request, h *http.Client) error {
		w.Header().Set("Cache-Control", "no-store")
		ns := r.PathValue("ns")
		if _, err := e.s.operationsAccess(r, ns); err != nil {
			return err
		}
		if !kube.Label(ns) || r.URL.RawQuery != "" {
			return kube.E(400, "Choose a destination namespace without query options.")
		}
		p := e.s.principal(r)
		writable := e.durable && os.Getenv("CLUSTERDESK_APPLICATION_STACKS") == "true" && e.s.writable(r) &&
			(e.s.Mode != "managed" || p.role == "administrator")
		var in client.StackRequest
		if r.Method == http.MethodPost {
			if err := decodeBoundedStack(w, r, &in); err != nil {
				return err
			}
		}
		if endpoint == "import" {
			report, err := importStackRequest(ns, in, writable)
			if err != nil {
				return err
			}
			output(w, 200, report)
			return nil
		}
		apply := endpoint == "apply"
		if (apply || endpoint == "review") && !writable {
			return kube.E(403, "Stack changes require enabled writes, persistent state and an administrator session.")
		}
		if apply {
			if r.Header.Get("X-ClusterDesk-Request") != "1" || !kube.Label(in.RequestId) || in.ReviewId == "" || in.Confirmation == "" {
				return kube.E(400, "Review and confirm the exact destination using a unique request ID.")
			}
			if !e.s.Desk.lifecycleWrites.TryLock() {
				return kube.E(409, "A stack or image change is active. Reopen the receipt before retrying.")
			}
			defer e.s.Desk.lifecycleWrites.Unlock()
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		q := stackRequest{stackEngine: e, h: h, workloadRequest: workloadRequest{ctx: ctx, ns: ns, clients: kube.NewClients(e.s.Cluster.Base, h)},
			writable: writable, permissions: map[string]bool{}}
		if err := q.connect(); err != nil {
			return err
		}
		q.clusterKey = sgDigest([]string{e.s.Cluster.Base, e.s.ClusterName, e.s.Mode, ns, q.nsUID})
		q.prefix = stackJournal + q.clusterKey + "/" + sgDigest([]string{p.actor, p.role}) + "/"
		if endpoint == "list" {
			list, err := q.list()
			if err != nil {
				return err
			}
			output(w, 200, list)
			return nil
		}
		if endpoint == "status" {
			run, err := q.load(r.PathValue("id"))
			if err != nil {
				return err
			}
			if run.ID == "" {
				return kube.E(404, "No stack operation was found for this actor and namespace.")
			}
			output(w, 200, q.observe(run))
			return nil
		}
		if in.Action == "" {
			in.Action = "create"
		}
		if in.Compose != "" || in.Yaml != "" || !slices.Contains([]string{"create", "resume", "update", "retire"}, in.Action) ||
			!apply && (in.ReviewId != "" || in.Confirmation != "" || in.RequestId != "") {
			return kube.E(400, "Choose a supported stack action and review the typed draft first.")
		}
		request := sgDigest([]any{in.Action, in.OperationId, in.Draft, in.Confirmation})
		if apply {
			old, err := q.load(in.RequestId)
			if err != nil {
				return err
			}
			if old.ID != "" {
				if old.Request != request {
					return stackConflict()
				}
				output(w, 200, q.observe(old))
				return nil
			}
		}
		if err := q.prepare(in); err != nil {
			return err
		}
		if recorder, ok := w.(*activityWriter); ok {
			recorder.action = in.Action
		}
		created(w, q.run.Draft.Name)
		if err := q.preview(); err != nil {
			return err
		}
		binding := sgDigest([]any{q.prefix, in.Action, in.OperationId, q.before, q.run.Draft, q.evidence})
		out := q.report()
		out.Confirmation = ns + "/" + q.run.Draft.Name
		now := time.Now().UTC()
		if !apply {
			id, err := e.tickets.issue(binding, now)
			if err != nil {
				return err
			}
			out.Phase, out.ReviewId, out.ExpiresAt = "reviewed", id, now.Add(applicationLifetime).Format(time.RFC3339)
			out.Message = "Admission dry run passed for the pending changes." + q.demand
			if q.run.Action == "retire" {
				out.Message = q.retirementSummary()
				out.Recovery = ""
			}
			output(w, 200, out)
			return nil
		}
		if in.Confirmation != out.Confirmation || !e.tickets.consume(in.ReviewId, binding, now) {
			return stackConflict()
		}
		q.run.Request, q.run.ID, q.run.Phase, q.run.At = request, in.RequestId, "pending", now
		if q.run.Owner == "" {
			q.run.Owner = deskID() + deskID()
		}
		if err := q.reserve(); err != nil {
			return err
		}
		q.dispatch()
		output(w, 200, q.report())
		return nil
	}
}

func decodeBoundedStack(w http.ResponseWriter, r *http.Request, in *client.StackRequest) error {
	// JSON escaping can expand a 256 KiB YAML document several-fold.
	reader := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20))
	reader.DisallowUnknownFields()
	if err := reader.Decode(in); err != nil {
		return kube.E(400, "Enter a valid stack request within the input limit.")
	}
	var extra json.RawMessage
	if err := reader.Decode(&extra); !errors.Is(err, io.EOF) {
		return kube.E(400, "Enter just one stack request.")
	}
	return nil
}

func importStackRequest(ns string, in client.StackRequest, writable bool) (client.StackReport, error) {
	out := client.StackReport{Namespace: ns, Phase: "draft", Writable: writable}
	if in.OperationId != "" || in.RequestId != "" || in.ReviewId != "" || in.Confirmation != "" || in.Action != "" && in.Action != "template" {
		return out, kube.E(400, "Choose Compose, stack YAML or a draft to convert.")
	}
	var d stackDraft
	var err error
	switch {
	case in.Draft != nil && in.Compose == "" && in.Yaml == "":
		d = *in.Draft
		if in.Action == "template" {
			for _, c := range d.Components {
				if c.Deployment == nil {
					return out, kube.E(400, "Each component needs a Deployment draft.")
				}
			}
			d = stackTemplate(d, ns)
		}
	case in.Draft == nil && in.Compose != "" && in.Yaml == "" && in.Action == "":
		d, out.Findings, err = parseStack([]byte(in.Compose))
	case in.Draft == nil && in.Compose == "" && in.Yaml != "" && in.Action == "":
		d, err = parseStackYAML(in.Yaml, ns)
	default:
		return out, kube.E(400, "Supply one Compose document, stack YAML or typed draft.")
	}
	if err != nil {
		return out, err
	}
	d, err = normalizeStack(d, ns)
	if err != nil {
		if in.Compose != "" && len(d.Components) == 0 && len(out.Findings) > 0 {
			out.Blockers = []string{"Fix the source findings and import again."}
			return out, nil
		}
		return out, err
	}
	out.Draft = &d
	out.Order, err = stackOrder(d)
	if err == nil {
		out.Yaml, err = stackYAML(d, in.Action == "template")
	}
	if err != nil {
		if in.Compose == "" {
			return out, err
		}
		out.Blockers = []string{stackErrorText(err)}
	}
	return out, nil
}

func (q *stackRequest) connect() error {
	var err error
	q.core, err = q.clients.CoreV1()
	if err != nil {
		return err
	}
	ns, err := activePolicyNamespace(q.ctx, q.core, q.ns)
	if err != nil {
		return err
	}
	q.nsUID = string(ns.UID)
	a, err := q.clients.AppsV1()
	if err != nil {
		return err
	}
	q.apps = a.Deployments(q.ns)
	q.replicaSets = a.ReplicaSets(q.ns)
	d, err := q.clients.DiscoveryV1()
	if err != nil {
		return err
	}
	q.discovery = d.EndpointSlices(q.ns)
	return nil
}

func (q *stackRequest) list() (client.StackList, error) {
	out := client.StackList{Items: []client.StackReport{}, Writable: q.writable}
	if q.db == nil {
		return out, nil
	}
	size := 0
	err := q.db.View(func(tx state.Tx) error {
		return tx.EachPrefix(state.Meta, q.prefix, func(_ string, v []byte) error {
			var run stackRun
			if json.Unmarshal(v, &run) != nil {
				return stackStoreError()
			}
			if string(tx.Get(state.Meta, q.head(run))) != q.prefix+run.ID {
				return nil
			}
			q.run = run
			if len(out.Items) < 100 && size+len(v) < 512<<10 {
				row := q.report()
				row.Yaml = ""
				out.Items = append(out.Items, row)
				size += len(v)
			}
			return nil
		})
	})
	slices.SortFunc(out.Items, func(a, b client.StackReport) int { return strings.Compare(a.Draft.Name, b.Draft.Name) })
	return out, err
}

func (q *stackRequest) load(id string) (stackRun, error) {
	var run stackRun
	if !kube.Label(id) {
		return run, kube.E(400, "Choose a valid operation ID.")
	}
	if q.db == nil {
		return run, nil
	}
	err := q.db.View(func(tx state.Tx) error {
		if value := tx.Get(state.Meta, q.prefix+id); value != nil && (json.Unmarshal(value, &run) != nil || run.ID != id || run.NamespaceUID != q.nsUID) {
			return stackStoreError()
		}
		return nil
	})
	return run, err
}

func (q *stackRequest) head(run stackRun) string {
	return stackHeads + q.clusterKey + "/" + run.Draft.Name
}

func (q *stackRequest) reserve() error {
	return q.db.Update(func(tx state.Tx) error {
		key := q.prefix + q.run.ID
		head := q.head(q.run)
		current := string(tx.Get(state.Meta, head))
		if tx.Get(state.Meta, key) != nil || q.before.ID == "" && current != "" && !stackWasRetired(tx, current) ||
			q.before.ID != "" && (current != q.prefix+q.before.ID || !sameStackRun(tx.Get(state.Meta, current), q.before)) {
			return stackConflict()
		}
		n := 0
		type receiptKey struct{ entry, head string }
		var expired []receiptKey
		var oldestKey string
		var oldestTime time.Time
		err := tx.EachPrefix(state.Meta, stackJournal, func(k string, v []byte) error {
			var old stackRun
			if json.Unmarshal(v, &old) != nil {
				return stackStoreError()
			}
			parts := strings.Split(k, "/")
			if len(parts) != 4 {
				return stackStoreError()
			}
			oldHead := stackHeads + parts[1] + "/" + old.Draft.Name
			isHead := string(tx.Get(state.Meta, oldHead)) == k
			if q.run.At.Sub(old.At) > stackJournalRetention && (!isHead || old.Phase == "retired") {
				row := receiptKey{entry: k}
				if isHead {
					row.head = oldHead
				}
				expired = append(expired, row)
				return nil
			}
			n++
			if !isHead && (oldestKey == "" || old.At.Before(oldestTime)) {
				oldestKey, oldestTime = k, old.At
			}
			return nil
		})
		if err != nil {
			return err
		}
		if q.before.ID == "" && n >= stackNewJournalLimit {
			return kube.E(507, "New stacks are paused to preserve journal space for existing stack recovery and retirement.")
		}
		if n >= stackJournalLimit {
			if oldestKey == "" {
				return kube.E(507, "The stack journal is full. Current stack receipts were retained.")
			}
			// A superseded receipt can be compacted under pressure. Its
			// current head retains the pending step identities and recovery.
			expired = append(expired, receiptKey{entry: oldestKey})
		}
		for _, old := range expired {
			if err := tx.Delete(state.Meta, old.entry); err != nil {
				return err
			}
			if old.head != "" {
				if err := tx.Delete(state.Meta, old.head); err != nil {
					return err
				}
			}
		}
		if err := putRecord(tx, state.Meta, key, q.run); err != nil {
			return err
		}
		return tx.Put(state.Meta, head, []byte(key))
	})
}

func stackWasRetired(tx state.Tx, key string) bool {
	var run stackRun
	return json.Unmarshal(tx.Get(state.Meta, key), &run) == nil && run.Phase == "retired"
}

func sameStackRun(raw []byte, run stackRun) bool {
	var current stackRun
	return json.Unmarshal(raw, &current) == nil && sgDigest(current) == sgDigest(run)
}

func (q *stackRequest) save() error {
	return q.db.Update(func(tx state.Tx) error {
		key := q.prefix + q.run.ID
		if string(tx.Get(state.Meta, q.head(q.run))) != key {
			return stackConflict()
		}
		return putRecord(tx, state.Meta, key, q.run)
	})
}

func stackConflict() error {
	return kube.E(409, "The review, destination identity or stack ownership changed. Reopen the latest operation and review again.")
}

func stackStoreError() error {
	return kube.E(503, "The durable stack journal is unavailable. Reopen the operation before retrying a write.")
}

func stackErrorText(err error) string {
	var api *kube.Error
	if errors.As(err, &api) {
		return api.Message
	}
	return "Kubernetes could not verify this step. Reopen the operation and check the affected resource."
}

func (q *stackRequest) retirementSummary() string {
	var pending []string
	waiting := false
	for _, step := range slices.Backward(q.run.Steps) {
		switch step.State {
		case "awaiting-removal":
			pending = append(pending, step.Kind+" "+step.Name)
		case "removing":
			waiting = true
		}
	}
	if len(pending) > 0 {
		return "Stack retirement will delete these resources in order as their dependents are removed: " + strings.Join(pending, ", ") + "."
	}
	if waiting {
		return "Stack retirement is waiting for deletion to finish. No additional deletion is planned."
	}
	return "No resources remain to delete. Confirm to finalize the retirement receipt."
}

func (q *stackRequest) report() client.StackReport {
	out := client.StackReport{Namespace: q.ns, Phase: q.run.Phase, Writable: q.writable, Draft: &q.run.Draft, RequestId: q.run.ID,
		Message: q.run.Message, Warnings: q.warnings, Order: q.objects.order}
	if len(out.Order) == 0 {
		out.Order, _ = stackOrder(q.run.Draft)
	}
	for _, step := range q.run.Steps {
		out.Steps = append(out.Steps, step.StackStep)
	}
	switch out.Phase {
	case "pending", "failed":
		out.Recovery = "Check the affected component, then review and resume this operation. Previously recorded resources keep their identities."
	case "complete":
		out.Recovery = "Review an image-only update or retirement from this receipt. Save or restore application data separately."
	}
	if q.run.Action == "update" && q.run.PreviousImage != "" {
		out.Warnings = append(out.Warnings, "Previous image: "+q.run.PreviousImage+". Reversing an image does not restore application data.")
	}
	return out
}

func (q *stackRequest) verifyNamespace() error {
	v, err := q.core.Namespaces().Get(q.ctx, q.ns, meta.GetOptions{})
	if err != nil {
		return diagnosticReadError(err, "Cannot verify the destination namespace.")
	}
	if !diagnosticIdentity(v, "", q.ns) || string(v.UID) != q.nsUID || policyNamespaceProtected(v) || v.DeletionTimestamp != nil || v.Status.Phase != "Active" {
		return stackConflict()
	}
	return nil
}
