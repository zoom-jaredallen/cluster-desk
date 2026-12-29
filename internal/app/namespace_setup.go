package app

import (
	"crypto/hmac"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
)

type setupSession struct {
	*namespaceSetups
	r        *http.Request
	h        *http.Client
	clients  *kube.Clients
	in       client.NamespaceSetupRequest
	profile  client.NamespaceProfile
	rec      setupReceipt
	out      client.NamespaceSetupResult
	versions map[string]storageVersion
	ops      []setupOperation
	expires  int
	rollback bool
}

func (s *namespaceSetups) handle(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	if !s.server.setupAdmin(r) {
		return kube.E(403, "Namespace setups require administrator access.")
	}
	q := &setupSession{namespaceSetups: s, r: r, h: h, clients: kube.NewClients(s.server.Cluster.Base, h), expires: int(time.Now().Add(storageReviewLife).Unix())}
	apply := strings.HasSuffix(r.URL.Path, "/apply")
	if apply {
		if !s.applying.TryLock() {
			return kube.E(409, "Another namespace setup is in progress. Refresh before continuing.")
		}
		defer s.applying.Unlock()
	}
	if r.Method == http.MethodGet {
		q.in.RequestId = r.PathValue("requestId")
	} else if err := decodeLimit(w, r, &q.in, 8<<10); err != nil {
		return err
	}
	confirm := q.in.Confirm
	q.in.Confirm = nil
	if apply {
		if confirm == nil || confirm.Name != q.in.Namespace || confirm.Expires <= int(time.Now().Unix()) || confirm.Expires > q.expires || len(confirm.Token) != 64 {
			return storageStaleReview
		}
		q.expires = confirm.Expires
	} else if confirm != nil {
		return kube.E(400, "Only apply accepts a confirmation.")
	}
	if err := q.prepare(); err != nil {
		return err
	}
	if writer, ok := w.(*activityWriter); ok {
		writer.resource, writer.scope = q.in.Namespace, q.in.Namespace
		writer.action = "review"
		if apply {
			writer.action = "apply"
		}
	}
	if err := q.resolve(); err != nil {
		return err
	}
	// Receipts contain the only copy of previously owned values. Never issue
	// a writable confirmation when restart would destroy the recovery record.
	if (q.out.State == "create" || q.out.State == "review") && (s.server.Desk == nil || s.server.Desk.path == "") {
		q.out.State, q.out.Message = "blocked", "Configure a persistent Cluster Desk database to save setup receipts before applying a profile."
	}
	if apply {
		if q.out.State != "create" && q.out.State != "review" || !hmac.Equal([]byte(confirm.Token), []byte(q.token())) {
			return storageStaleReview
		}
		if err := q.apply(confirm.Token); err != nil {
			return err
		}
		if writer, ok := w.(*activityWriter); ok {
			writer.recordSetup(q.out)
		}
	} else if r.Method == http.MethodGet {
		if err := q.finishReadback(); err != nil {
			return err
		}
	} else if q.out.State == "create" || q.out.State == "review" {
		if err := q.admit(); err != nil {
			q.out.State, q.out.Message = "blocked", "Kubernetes did not approve the dry run. Check admission rules and permissions."
			if q.rec.Created != 0 && storageReadState(err, false) == "denied" {
				q.out.State, q.out.Message = "incomplete", "Namespace created. Request approval for the remaining policy changes."
			}
		} else {
			q.out.Token, q.out.Expires = q.token(), &q.expires
		}
	}
	output(w, 200, q.out)
	return nil
}

func (q *setupSession) prepare() error {
	s := q.server
	scope := setupDigest([]string{s.Cluster.Base, s.principal(q.r).actor})
	if q.in.RequestId != "" {
		rec, err := q.load(q.in.RequestId, scope)
		if err != nil {
			return err
		}
		q.rec = rec
		if q.r.Method == http.MethodGet {
			q.in = rec.Intent
		} else {
			if !rec.matches(q.in) || q.in.UID == "" {
				return storageStaleReview
			}
			q.in.Overrides = rec.Intent.Overrides
			if rec.Restoring && q.in.Rollback == nil {
				q.in.Rollback = policyBool(true)
			}
		}
	} else if q.r.Method == http.MethodGet {
		return kube.E(404, "Setup record unavailable.")
	}
	q.rollback = q.in.Rollback != nil && *q.in.Rollback
	if q.rollback && !q.rec.canRollback() && !q.rec.Restoring || !q.rollback && q.rec.Restoring {
		return storageStaleReview
	}
	if !kube.Label(q.in.Namespace) || len(q.in.UID) > 128 || !kube.Label(q.in.ProfileId) || !kube.Label(q.in.Version) {
		return kube.E(400, "Choose a valid namespace and profile revision.")
	}
	if reservedNamespace(q.in.Namespace) {
		return kube.E(403, "This platform namespace is protected.")
	}
	if q.in.UID == "" {
		if !s.permitWrite(q.r, "POST /api/v1/managed-namespaces") {
			return kube.E(403, "Namespace creation requires separate namespace administration access.")
		}
		if s.Mode == "managed" && slices.Contains(s.Managed.namespaces, q.in.Namespace) {
			return kube.E(409, "Remove existing workload grants before reusing this namespace name.")
		}
	} else if !s.policyWritable(q.r, q.in.Namespace) && !(q.rec.Created != 0 && q.rec.Before == nil && s.permitWrite(q.r, "POST /api/v1/managed-namespaces")) {
		return kube.E(403, "This namespace is outside your workload scope.")
	}
	profile, err := q.currentProfile()
	if err != nil {
		return err
	}
	q.profile = profile
	if q.rec.Created == 0 {
		q.in.RequestId = signReview([]any{"setup-id/v1", scope, q.in, q.expires})[:32]
		q.rec = setupReceipt{Scope: scope, Profile: setupDigest(profile), Intent: q.in, Verified: map[string]setupSnapshot{}}
	} else if setupDigest(profile) != q.rec.Profile {
		return storageStaleReview
	}
	return nil
}

func (q *setupSession) currentProfile() (client.NamespaceProfile, error) {
	items, err := q.server.namespaceProfiles()
	if err != nil {
		return client.NamespaceProfile{}, err
	}
	for _, p := range items {
		if p.Id == q.in.ProfileId && p.Version == q.in.Version {
			return p, nil
		}
	}
	return client.NamespaceProfile{}, kube.E(409, "The approved profile revision changed. Compare the current profile again.")
}

func (q *setupSession) token() string {
	return signReview([]any{"namespace-setup/v1", q.rec.Scope, q.rec.Profile, q.in, q.out.Rows, q.out.Steps, q.versions, q.expires})
}

func (q *setupSession) marker() string {
	if q.rollback {
		return q.in.RequestId + "-restore"
	}
	return q.in.RequestId
}

func (q *setupSession) step(kind, state, message string) {
	for i := range q.out.Steps {
		if q.out.Steps[i].Kind == kind {
			q.out.Steps[i].State, q.out.Steps[i].Message = state, message
			return
		}
	}
	q.out.Steps = append(q.out.Steps, client.NamespaceSetupStep{Kind: kind, State: state, Message: message})
}

func (q *setupSession) stop(kind, state, message string) {
	q.out.State, q.out.Message = state, message
	q.out.CanRollback = false
	if state == "incomplete" {
		state = "blocked"
	}
	q.step(kind, state, message)
}

func (q *setupSession) resolve() error {
	ctx := q.r.Context()
	ns := q.in.Namespace
	rows, err := profileRows(q.profile, q.in.Overrides)
	if err != nil {
		return err
	}
	if q.rollback {
		for i := range rows {
			if old := q.rec.Previous[rows[i].Key]; old != "" {
				rows[i].Proposed = old
			}
		}
	}
	q.out = client.NamespaceSetupResult{Namespace: ns, UID: q.in.UID, RequestId: q.in.RequestId, ProfileId: q.in.ProfileId, Version: q.in.Version, Rows: rows}
	q.step("Namespace", "pending", "Create this namespace without granting access.")
	q.step(policyQuota, "pending", "Review the quota before applying.")
	if len(q.profile.DefaultRequest) > 0 {
		q.step(policyRange, "pending", "Set defaults after the quota is verified.")
	}
	if len(q.profile.RegistryProfileIds) > 0 {
		q.step("Registry", "pending", "Verify existing console registry access separately.")
	}
	q.versions = map[string]storageVersion{}
	q.ops = nil
	api, err := q.clients.CoreV1()
	if err != nil {
		return err
	}
	current, err := api.Namespaces().Get(ctx, ns, meta.GetOptions{})
	if q.in.UID == "" && q.rec.Created == 0 {
		if err := storageAbsent(err, "Could not verify that the namespace is available."); err != nil {
			return err
		}
		if !q.classes() {
			return nil
		}
		q.ops = []setupOperation{q.creation(api)}
		q.out.State, q.out.Message = "create", "Create only the namespace. Review quota and defaults separately after creation. No access is granted."
		return nil
	}
	if err != nil {
		return storageError(err, "Could not verify the namespace. Inspect its current identity before continuing.")
	}
	if !storageIdentity(current, "", ns) || current.DeletionTimestamp != nil || current.Status.Phase != core.NamespaceActive ||
		(q.in.UID != "" && string(current.UID) != q.in.UID) ||
		(q.rec.Created != 0 && q.rec.Intent.UID == "" && current.Annotations[setupAnnotation] != q.in.RequestId) {
		return storageStaleReview
	}
	if policyNamespaceProtected(current) {
		return kube.E(403, "This namespace is protected from policy changes.")
	}
	q.out.UID = string(current.UID)
	q.versions["namespace"] = storageRevision(current)
	q.step("Namespace", "verified", "Active namespace identity verified.")
	if !q.server.policyWritable(q.r, ns) {
		q.stop(policyQuota, "incomplete", "The namespace exists. Request workload enrolment and policy permissions from an administrator before continuing.")
		return nil
	}
	raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(current)
	if err != nil {
		return err
	}
	fluxNS, fluxPolicy, verified := q.fluxOwners(api)
	if !verified {
		q.stop(policyQuota, "blocked", "Flux inventory is unavailable. Verify ownership before continuing.")
		return nil
	}
	owner := namespaceSummary(&u.Unstructured{Object: raw}, false, false, fluxNS).Owner
	external := owner == "External"
	if !external && owner != "Cluster Desk" {
		status := "blocked"
		if q.rec.Created != 0 {
			status = "drift"
		}
		q.stop(policyQuota, status, "Cluster Desk ownership is unverified. Review the namespace owner separately before applying policies.")
		return nil
	}
	if !q.classes() {
		return nil
	}
	inv, err := q.inventory(api)
	if err != nil {
		message := "Verify get and list permissions for the namespace policies and refresh the inventory."
		if err == storageStaleReview {
			message = "Namespace policies changed during inspection. Refresh the inventory and review again."
		}
		q.stop(policyQuota, "incomplete", message)
		return nil
	}
	maps.Copy(q.versions, inv.versions)
	q.populate(inv)

	if fluxPolicy {
		inv.conflicts[policyQuota] = "Flux manages a target policy. Review the existing policy at its source."
	}
	// Export creates complete manifests. Never suggest replacing an existing
	// policy, even if owned here, because it can contain unrelated controls.
	if external && inv.quota != nil {
		inv.conflicts[policyQuota] = "A quota already has the proposed name. Review its rules and scopes at the external source."
	}
	if external && inv.limits != nil {
		inv.conflicts[policyRange] = "A LimitRange already has the proposed name. Review its existing controls at the external source."
	}
	if len(inv.conflicts) > 0 {
		state := "blocked"
		if q.rec.Created != 0 {
			state = "drift"
		}
		for _, kind := range []string{policyQuota, policyRange} {
			if message := inv.conflicts[kind]; message != "" {
				q.stop(kind, state, message)
			}
		}
		return nil
	}
	if external {
		if q.rec.Created != 0 {
			q.stop(policyQuota, "drift", "Namespace ownership changed. Inspect the external source before continuing.")
			return nil
		}
		if err := q.export(); err != nil {
			return err
		}
		q.registry(true)
		return nil
	}
	q.ops, err = q.operations(api, inv)
	if err != nil {
		return err
	}
	pending := false
	for _, op := range q.ops {
		if !q.expected(op) {
			q.stop(op.kind, "drift", "This policy changed outside the reviewed setup. Compare the current values before starting a new review.")
			return nil
		}
		if op.pending {
			pending = true
		} else {
			q.step(op.kind, "verified", "The configured policy matches the reviewed values.")
		}
	}
	if !q.registry(false) {
		return nil
	}
	switch {
	case !pending:
		q.out.State, q.out.Message = "verified", "Configured policies verified. Check enforced quota status as Kubernetes reconciles. Existing workloads are unchanged."
		q.out.CanRollback = q.rec.canRollback() && !q.rollback
		if q.rollback {
			q.out.State, q.out.Message = "restored", "Previous policy values verified. The namespace, workloads and claims are unchanged."
		}
	case q.r.Method == http.MethodGet:
		q.out.State, q.out.Message = "incomplete", "Review the remaining policy steps before applying."
		if q.rec.Before == nil {
			q.out.State, q.out.Message = "created", "Namespace creation verified. Review the policies in this namespace."
		}
	default:
		q.out.State, q.out.Message = "review", "Review changes to future admissions. Existing workloads, claims and permissions are unchanged."
		if q.rollback {
			q.out.Message = "Restore the reviewed prior policy values. Existing workloads and claims will remain in place."
		}
	}
	return nil
}

func (q *setupSession) creation(api coreclient.CoreV1Interface) setupOperation {
	ns := q.in.Namespace
	actor := q.server.principal(q.r).actor
	want := &core.Namespace{ObjectMeta: meta.ObjectMeta{Name: ns, Labels: map[string]string{ownerKey: "true"}, Annotations: map[string]string{namespaceCreator: actor, setupAnnotation: q.in.RequestId}}}
	return setupOperation{kind: "Namespace", pending: true, run: func(dry bool) (meta.Object, error) {
		got, err := api.Namespaces().Create(q.r.Context(), want, meta.CreateOptions{DryRun: storageDryRun(dry), FieldManager: "cluster-desk", FieldValidation: meta.FieldValidationStrict})
		if err != nil {
			return nil, storageError(err, "Kubernetes did not confirm namespace creation. Check namespace permissions.")
		}
		return got, storageAdmissionResult(dry, got.Name == ns && got.Namespace == "" && got.Labels[ownerKey] == "true" && got.Annotations[namespaceCreator] == actor && got.Annotations[setupAnnotation] == q.in.RequestId &&
			!externallyManaged(got.ObjectMeta) && len(got.OwnerReferences) == 0 && (dry || storageIdentity(got, "", ns)))
	}}
}

func (q *setupSession) classes() bool {
	for _, key := range slices.Sorted(maps.Keys(q.profile.Quota)) {
		if class, ok := strings.CutSuffix(key, setupClassSuffix); ok {
			api, err := openStorage(q.server.Cluster.Base, q.h)
			if err == nil {
				v, err := api.class(q.r.Context(), class)
				if err == nil && v.DeletionTimestamp == nil {
					q.versions["storage/"+class] = storageRevision(v)
					continue
				}
			}
			q.stop(policyQuota, "blocked", "The required StorageClass "+class+" is missing or unavailable. Verify storage access.")
			return false
		}
	}
	return true
}

// F6 is a mounted allowlist. Setup can select already-authorized IDs only.
// It cannot expand that allowlist, write credentials or enforce image admission.
func (q *setupSession) registry(export bool) bool {
	ids := q.profile.RegistryProfileIds
	if len(ids) == 0 {
		return true
	}
	profiles, err := q.server.imageProfiles(q.in.Namespace)
	authorized := err == nil
	for _, id := range ids {
		if !slices.ContainsFunc(profiles, func(p imageProfileConfig) bool { return p.ID == id }) {
			authorized = false
		}
	}
	if authorized {
		allowed, err := (workloadRequest{ctx: q.r.Context(), ns: q.in.Namespace, clients: q.clients}).allowed("apps", "deployments", "list", "")
		authorized = allowed && err == nil
	}
	if !authorized {
		msg := "Request separate registry approval and deployment inventory permission for this namespace."
		if export {
			q.step("Registry", "blocked", msg)
		} else {
			q.stop("Registry", "blocked", msg)
		}
		return false
	}
	q.step("Registry", "verified", "Console registry selection includes "+strings.Join(ids, ", ")+". Registry selection does not enforce image admission.")
	return true
}
