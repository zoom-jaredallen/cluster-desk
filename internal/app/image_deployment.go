package app

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	typedapps "k8s.io/client-go/kubernetes/typed/apps/v1"
	typedcore "k8s.io/client-go/kubernetes/typed/core/v1"
)

const imageDeploymentBase = "/api/v1/namespaces/{ns}/image-deployments/"
const imageReceiptPrefix = "image-deployment/"

type imageEngine struct {
	server   *Server
	tickets  applicationTickets
	db       state.Store
	volatile bool
}

// No user commands, arguments, image credentials, reference names or manifests
// are retained. The operation markers are independent for the two creates.
type imageReceipt struct {
	Name, NamespaceUID, Intent, Workload, References           string
	DeploymentMarker, DeploymentUID, ServiceMarker, ServiceUID string
	ServicePort, TargetPort                                    int
	LastStep, LastReview                                       string
	Expires                                                    time.Time
}

func (s *Server) registerImageDeployments(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	e := &imageEngine{server: s}
	switch {
	case s.Desk != nil && s.Desk.db != nil:
		e.db = s.Desk.db
		e.volatile = s.Desk.path == ""
	case s.Activity != nil && s.Activity.db != nil:
		e.db = s.Activity.db
		e.volatile = s.Activity.path == ""
	default:
		e.db, _ = state.Open("")
		e.volatile = true
	}
	route("GET "+imageDeploymentBase+"{requestId}", false, e.handle)
	route("POST "+imageDeploymentBase+"review", true, e.handle)
	route("POST "+imageDeploymentBase+"apply", true, e.handle)
}

type imageRequest struct {
	*imageEngine
	workloadRequest
	h              *http.Client
	api            typedcore.CoreV1Interface
	deployments    typedapps.DeploymentInterface
	key            string
	in             client.ImageDeploymentInput
	before, record imageReceipt
	out            client.ImageDeploymentResult
	evidence       []string
	dep            *apps.Deployment
	service        *core.Service
	pods           map[types.UID]imagePodEvidence
	clusterScope   bool
	volumes        []*core.NodeSelector
	exclusive      map[string]bool
	claimBusy      bool
}

func (e *imageEngine) handle(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	s, ns := e.server, r.PathValue("ns")
	access, err := s.operationsAccess(r, ns)
	if err != nil {
		return err
	}
	if !kube.Label(ns) || !s.Modules.Enabled("workloads") || s.Mode == "managed" && s.principal(r).role != "administrator" || r.Method != "GET" && !s.writable(r) {
		return kube.E(403, "Choose a writable namespace and an administrator session.")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	q := &imageRequest{imageEngine: e, h: h, clusterScope: access.coverage == "cluster", workloadRequest: workloadRequest{ctx: ctx, ns: ns, clients: kube.NewClients(s.Cluster.Base, h)}}
	status := r.Method == "GET"
	apply := r.URL.Path == "/api/v1/namespaces/"+ns+"/image-deployments/apply"
	if r.URL.RawQuery != "" {
		return kube.E(400, "Unexpected query options.")
	}
	if status {
		q.in.RequestId = r.PathValue("requestId")
	} else {
		if err := decode(w, r, &q.in); err != nil {
			return err
		}
		d := q.in.Draft
		if !slices.Contains([]string{"create", "resume", "withdraw", "delete"}, q.in.Action) || d.Namespace != ns || !kube.Label(d.Name) || len(d.Name) > 52 {
			return kube.E(400, "Check the action, namespace and application name.")
		}
		if apply && (q.in.Confirm != ns+"/"+d.Name || q.in.ReviewId == "") || !apply && (q.in.Confirm != "" || q.in.ReviewId != "") {
			return kube.E(400, "Review first and confirm the exact namespace/name.")
		}
		created(w, d.Name)
		if recorder, ok := w.(*activityWriter); ok {
			recorder.action = q.in.Action
		}
	}
	if !kube.Label(q.in.RequestId) {
		return kube.E(400, "Choose a valid request ID.")
	}
	p := s.principal(r)
	q.key = imageReceiptPrefix + sgDigest([]string{s.Cluster.Base, s.ClusterName, s.Mode, p.actor, p.role, ns, q.in.RequestId})
	if err := q.load(); err != nil {
		return err
	}
	if q.before.Name == "" && (status || q.in.Action != "create") {
		return kube.E(404, "No current deployment receipt for this request. Check Workloads before starting again.")
	}
	if !status && q.before.Name != "" {
		d := q.in.Draft
		// A reopened receipt can use only the target name and namespace.
		// Any submitted settings must match the original intent in full.
		if len(d.Environment) == 0 {
			d.Environment = nil
		}
		if len(d.Mounts) == 0 {
			d.Mounts = nil
		}
		if len(d.Ports) == 0 {
			d.Ports = nil
		}
		minimal := reflect.DeepEqual(d, client.ImageDeploymentDraftV1{Name: q.before.Name, Namespace: ns})
		if sgDigest(q.in.Draft) != q.before.Intent && (!minimal || q.in.Action == "create") {
			return imageConflict()
		}
		if apply && q.before.LastReview == sgDigest([]string{q.in.Action, q.in.ReviewId}) {
			status = true
		}
		if !status && q.in.Action == "create" {
			return kube.E(409, "This request already has a receipt. Refresh it before resuming.")
		}
	}
	q.api, err = q.clients.CoreV1()
	if err != nil {
		return err
	}
	a, err := q.clients.AppsV1()
	if err != nil {
		return err
	}
	q.deployments = a.Deployments(ns)
	namespace, err := activePolicyNamespace(ctx, q.api, ns)
	if err != nil {
		return err
	}
	q.record = q.before
	if q.record.Name == "" {
		d := q.in.Draft
		q.record = imageReceipt{Name: d.Name, NamespaceUID: string(namespace.UID), Intent: sgDigest(d)}
		if d.ServicePort != nil && d.TargetPort != nil {
			q.record.ServicePort = *d.ServicePort
			q.record.TargetPort = *d.TargetPort
		}
	}
	if q.record.NamespaceUID != string(namespace.UID) {
		return imageConflict()
	}
	q.name = q.record.Name
	q.out = client.ImageDeploymentResult{Name: q.name, Namespace: ns, RequestId: q.in.RequestId}
	if e.volatile {
		q.out.Warnings = append(q.out.Warnings, "This server keeps receipts in memory. After a restart check Workloads and Services directly.")
	}
	q.observe(namespace)
	if err = q.inspect(); err != nil {
		return err
	}
	if status {
		if err = q.progress(); err != nil {
			return err
		}
	} else {
		if err = q.plan(); err != nil {
			return err
		}
		binding := sgDigest([]any{q.key, q.before, q.in.Action, q.in.Draft, q.evidence, q.out.Effects, q.out.Warnings})
		now := time.Now()
		if apply {
			if !e.tickets.consume(q.in.ReviewId, binding, now) {
				return imageConflict()
			}
			if err = q.dispatch(); err != nil {
				return err
			}
		} else {
			q.out.ReviewId, err = e.tickets.issue(binding, now)
			if err != nil {
				return err
			}
			q.out.ExpiresAt = now.Add(applicationLifetime).UTC().Format(time.RFC3339)
			q.out.State = "reviewed"
			q.out.Message = "Admission dry run passed. Confirm " + ns + "/" + q.name + " to apply this step."
		}
	}
	output(w, 200, q.out)
	return nil
}

func imageConflict() error {
	return kube.E(409, "The review expired, the operation changed or ownership could not be verified. Refresh and review again.")
}
func (q *imageRequest) observe(obj meta.Object) {
	q.evidence = append(q.evidence, string(obj.GetUID())+"/"+obj.GetResourceVersion())
}

func (q *imageRequest) load() error {
	return q.db.View(func(tx state.Tx) error {
		raw := tx.Get(state.Meta, q.key)
		if raw == nil {
			return nil
		}
		if json.Unmarshal(raw, &q.before) != nil {
			return imageConflict()
		}
		if !time.Now().Before(q.before.Expires) {
			q.before = imageReceipt{}
		}
		return nil
	})
}

// Commit a compare-and-swap reservation before contacting Kubernetes. Keep
// receipts in the same non-exported journal as application installations.
func (q *imageRequest) save() error {
	now := time.Now().UTC()
	q.record.Expires = now.Add(7 * 24 * time.Hour)
	err := q.db.Update(func(tx state.Tx) error {
		var current imageReceipt
		if previous := tx.Get(state.Meta, q.key); previous != nil {
			if json.Unmarshal(previous, &current) != nil {
				return imageConflict()
			}
			if !now.Before(current.Expires) {
				current = imageReceipt{}
			}
		}
		if current != q.before {
			return imageConflict()
		}
		if q.before.Name == "" {
			var expired []string
			active := 0
			err := tx.EachPrefix(state.Meta, imageReceiptPrefix, func(k string, v []byte) error {
				var rec imageReceipt
				if json.Unmarshal(v, &rec) != nil {
					return imageConflict()
				}
				if now.Before(rec.Expires) {
					active++
				} else {
					expired = append(expired, k)
				}
				return nil
			})
			if err != nil {
				return err
			}
			if active >= 512 {
				return kube.E(429, "Too many active deployment operations.")
			}
			for _, k := range expired {
				if err := tx.Delete(state.Meta, k); err != nil {
					return err
				}
			}
		}
		return putRecord(tx, state.Meta, q.key, q.record)
	})
	if err == nil {
		q.before = q.record
	}
	return err
}
