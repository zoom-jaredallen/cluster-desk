package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	strict "sigs.k8s.io/json"
)

const installationBase = "/api/v1/namespaces/{ns}/management/app-installs"

// Only an independently qualified controller adapter may supply executable
// bytes. A catalog signature or a planning policy cannot activate one.
type installationEngine struct {
	server   *Server
	resolver applicationResolver
	tickets  applicationTickets
	qualify  func(context.Context, *kube.Clients, preparedApplication, client.ApplicationIntent) (controllerInput, error)
}

func (e *installationEngine) register(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	route("GET /api/v1/management/app-installs", false, e.inventory)
	route("GET "+installationBase+"/operations/{id}/update-plan", false, e.updatePlan)
	route("POST "+installationBase+"/operations/{id}/network-policy", true, e.policyChange)
	route("POST "+installationBase+"/resources", true, e.resources)
	route("POST "+installationBase+"/review", true, e.change(false))
	route("POST "+installationBase+"/confirm", true, e.change(true))
	for _, suffix := range []string{"", "/{name}", "/operations/{id}"} {
		route("GET "+installationBase+suffix, false, e.read)
	}
}

func (e *installationEngine) scope(r *http.Request, k *kube.Clients) (applicationScope, error) {
	s := e.server
	var scope applicationScope
	ns := r.PathValue("ns")
	allowed := s.Mode == "local" || s.Mode == "managed" && s.principal(r).role == "administrator" && s.managesNamespace(r, ns)
	if !allowed || r.Method != http.MethodGet && !s.permitWrite(r, planRoute) || reservedNamespace(ns) || !kube.Label(ns) {
		return scope, kube.E(403, "Choose an authorized application namespace")
	}
	if s.ClusterName == "" || s.Activity == nil || s.Activity.db == nil || s.Activity.path == "" {
		return scope, kube.E(503, "A persistent installation journal and cluster identity are required")
	}
	actor := s.principal(r).actor
	verify := func(ctx context.Context) (applicationScope, error) {
		core, err := k.CoreV1()
		if err != nil {
			return scope, kube.E(503, "Namespace verification unavailable")
		}
		obj, err := core.Namespaces().Get(ctx, ns, meta.GetOptions{})
		if err != nil {
			return scope, kube.SDKError(err)
		}
		if obj.UID == "" || obj.DeletionTimestamp != nil || obj.Status.Phase != "Active" {
			return scope, kube.E(409, "Choose an active namespace")
		}
		return applicationScope{Cluster: s.ClusterName, Namespace: ns, NamespaceUID: string(obj.UID), Mode: s.Mode, Actor: actor}, nil
	}
	if check, ok := r.Context().Value(namespaceCheckKey{}).(namespaceCheck); ok {
		check.key.namespace = ns
		return check.reads.load(r.Context(), check.key, func(ctx context.Context) (applicationScope, error) {
			// Bound the shared GET even if new readers keep joining it.
			ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			return verify(ctx)
		})
	}
	return verify(r.Context())
}

func applicationSubmission(w http.ResponseWriter, r *http.Request, confirm bool) (client.ApplicationConfirmation, error) {
	var in client.ApplicationConfirmation
	invalid := kube.E(422, "Invalid application review settings")
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil {
		return in, invalid
	}
	var review client.ApplicationReviewRequest
	var dst any = &review
	if confirm {
		dst = &in
	}
	problems, err := strict.UnmarshalStrict(b, dst)
	if err != nil || len(problems) > 0 {
		return in, invalid
	}
	if !confirm {
		in.RecoverOperation = review.RecoverOperation
		in.Intent = review.Intent
		in.PlanDigest = review.PlanDigest
	}
	if _, err := validateApplicationIntent(in.Intent); err != nil || len(in.PlanDigest) != 71 {
		return in, invalid
	}
	if confirm && (in.ConfirmationName != in.Intent.Name || len(in.ReviewToken) != 64 || !batchID.MatchString(in.IdempotencyKey)) {
		return in, invalid
	}
	return in, nil
}

func (e *installationEngine) change(confirm bool) func(http.ResponseWriter, *http.Request, *http.Client) error {
	return func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		w.Header().Set("Cache-Control", "private, no-store")
		in, err := applicationSubmission(w, r, confirm)
		if err != nil {
			return err
		}
		s := e.server
		k := kube.NewClients(s.Cluster.Base, c)
		scope, err := e.scope(r, k)
		if err != nil {
			return err
		}
		rec := newApplicationRecord(scope, in)
		var pending *applicationRecord
		if confirm {
			prior, ok, err := e.retry(rec)
			if err != nil {
				return err
			}
			if ok && prior.Operation.State == "pendingGit" && e.qualify != nil {
				observed, err := observeApplication(r.Context(), k, prior)
				if err != nil {
					output(w, 202, prior.Operation)
					return nil
				}
				if observed.Operation.State != "pendingGit" {
					if err := saveApplicationObservation(s.Activity.db, prior, observed); err != nil {
						return storeError(err)
					}
					output(w, 202, observed.Operation)
					return nil
				}
				pending = &prior
			} else if ok {
				output(w, 202, prior.Operation)
				return nil
			}
		}
		if e.qualify == nil && s.ApplicationQualificationKey == "" {
			return kube.E(503, "No controller has passed application installation qualification")
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		prepared, err := s.prepareApplication(ctx, k, e.resolver, scope.Namespace, in.Intent)
		if err != nil {
			return err
		}
		plan := prepared.assessment
		if plan.State == "unverified" {
			return kube.E(503, "Retry verification before proceeding")
		}
		if plan.State != "eligible" || plan.PlanDigest != in.PlanDigest || prepared.grant.NamespaceUID != scope.NamespaceUID {
			return kube.E(409, "The approved plan changed. Plan again.")
		}
		if pending == nil {
			if err := s.Activity.db.View(func(tx state.Tx) error { _, err := rec.predecessor(tx); return err }); err != nil {
				return storeError(err)
			}
		}
		var input controllerInput
		var proof string
		if e.qualify != nil {
			input, err = e.qualify(ctx, k, prepared, in.Intent)
		} else {
			snapshot, discoveryErr := installationCapabilities(ctx, k)
			if discoveryErr != nil {
				return discoveryErr
			}
			var installer string
			if prepared.grant.Reconciler == "flux" {
				installer, snapshot.FluxControllers, err = fluxControllers(ctx, k)
				if err != nil {
					return err
				}
			}
			input, proof, err = s.qualifiedInput(prepared, in.Intent, snapshot)
			if err == nil && installer != "" && input.image != installer {
				return kube.E(409, "Flux installer changed. Recheck the qualification.")
			}
		}
		if err != nil {
			return err
		}
		spec, err := input.spec(ctx, k, prepared, in.Intent.Name)
		if err != nil {
			return err
		}
		rec.Operation.Delivery = prepared.grant.Reconciler
		if prepared.grant.Reconciler == "flux" {
			rec.Flux = prepared.grant.Flux
			if rec.Flux == nil {
				return kube.E(409, "Missing Flux source identity")
			}
			if e.qualify == nil {
				if err := rec.Flux.checkScope(ctx, k, scope.Namespace); err != nil {
					return err
				}
			}
			if rec.Flux.Git {
				rec.Operation.Delivery = "git"
			}
		}
		rec.SpecDigest = a.Digest(spec)
		rec.Objects = prepared.report.Objects
		rec.HTTPPort = prepared.httpPort
		objects := prepared.installObjects
		rec.Fingerprints, err = runtimeFingerprints(objects)
		if err != nil || len(rec.Fingerprints) != len(rec.Objects) {
			return kube.E(409, "Reviewed inventory changed")
		}
		if e.qualify == nil {
			rec.ArchiveDigest = prepared.archiveDigest
			rec.Attachments = prepared.grant.Attachments
			rec.Delayed = prepared.delayed
			rec.Templates = prepared.templates
			rec.ClaimUIDs = map[string]string{}
			for _, answer := range in.Intent.Answers {
				if answer.Name != "" {
					rec.ClaimUIDs[answer.Name] = answer.UID
				}
			}
			if err := admitApplication(ctx, k, rec, spec, objects); err != nil {
				return err
			}
		}
		binding := a.Digest([]any{scope, in.Intent, in.PlanDigest, rec.Recover, rec.SpecDigest, rec.Objects, proof})
		now := time.Now()
		expiry, err := time.Parse(time.RFC3339, prepared.grant.ValidUntil)
		if err != nil || !expiry.After(now) || ctx.Err() != nil {
			return kube.E(409, "Review expired. Plan again.")
		}
		if !confirm {
			return e.preview(w, in, rec, prepared, input, binding, now, expiry)
		}
		if pending != nil {
			if rec.Operation.Delivery != "git" || rec.SpecDigest != pending.SpecDigest {
				return kube.E(409, "Git proposal changed")
			}
			return outputGitProposal(w, *pending, spec)
		}
		return e.confirm(w, r, k, in, rec, binding, now, spec)
	}
}

func (e *installationEngine) preview(w http.ResponseWriter, in client.ApplicationConfirmation, rec applicationRecord, prepared preparedApplication, input controllerInput, binding string, now, expiry time.Time) error {
	token, err := e.tickets.issue(binding, now)
	if err != nil {
		return err
	}
	until := now.Add(applicationLifetime)
	if until.After(expiry) {
		until = expiry
	}
	claims := []string{}
	for _, answer := range in.Intent.Answers {
		if answer.Name != "" {
			claims = append(claims, answer.Name)
		}
	}
	for name := range prepared.templates {
		claims = append(claims, name)
	}
	slices.Sort(claims)
	output(w, 200, client.ApplicationReview{Delivery: rec.Operation.Delivery, RecoverOperation: rec.Recover, Assessment: prepared.assessment, Objects: rec.Objects, RetainClaims: claims, ChartDigest: prepared.archiveDigest, ValuesDigest: "sha256:" + deskDigest(prepared.values), RenderDigest: prepared.grant.RenderDigest, InstallerImage: input.image, ReviewToken: token, ExpiresAt: until.UTC().Format(time.RFC3339)})
	return nil
}

func (e *installationEngine) confirm(w http.ResponseWriter, r *http.Request, k *kube.Clients, in client.ApplicationConfirmation, rec applicationRecord, binding string, now time.Time, spec map[string]any) error {
	s := e.server
	if !e.tickets.consume(in.ReviewToken, binding, now) {
		if prior, ok, err := e.retry(rec); err == nil && ok {
			output(w, 202, prior.Operation)
			return nil
		}
		return kube.E(409, "Review changed or expired. Review again.")
	}
	if rec.Operation.Delivery == "git" {
		rec.Operation.State = "pendingGit"
		rec.Operation.NextCheck = "Review the proposed HelmRelease in Git. Wait for reconciliation of the matching operation."
	}
	accepted, won, err := acceptApplication(s.Activity.db, rec)
	if err != nil {
		return storeError(err)
	}
	if accepted.Operation.State == "pendingGit" {
		return outputGitProposal(w, accepted, spec)
	}
	if won {
		armed := accepted
		armed.Operation.State = "unknown"
		armed.Operation.NextCheck = "Verify the controller object and operation marker before retrying."
		if err := saveApplicationObservation(s.Activity.db, accepted, armed); err != nil {
			output(w, 202, accepted.Operation)
			return nil
		}
		accepted = armed
		// The transaction is committed before the first remote write. A closing
		// browser must not cancel a submission that already owns the release name.
		dispatch, stop := context.WithTimeout(context.WithoutCancel(r.Context()), 15*time.Second)
		defer stop()
		observed := submitApplication(dispatch, k, accepted, spec)
		if saveApplicationObservation(s.Activity.db, accepted, observed) == nil {
			accepted = observed
		}
	}
	output(w, 202, accepted.Operation)
	return nil
}

func (e *installationEngine) retry(rec applicationRecord) (prior applicationRecord, ok bool, err error) {
	err = e.server.Activity.db.View(func(tx state.Tx) error {
		var problem error
		prior, ok, problem = applicationRetry(tx, rec)
		return problem
	})
	if err != nil {
		err = storeError(err)
	}
	return
}

// Recreate a proposal only for the original, revalidated confirmation.
// Neither browser answers nor the manifest belong in the durable journal.
func outputGitProposal(w http.ResponseWriter, rec applicationRecord, spec map[string]any) error {
	if rec.Flux == nil || !rec.Flux.Git || rec.Operation.State != "pendingGit" || rec.SpecDigest != a.Digest(spec) {
		return kube.E(409, "Git proposal unavailable")
	}
	data, err := json.MarshalIndent(controllerObject(rec, spec).Object, "", "  ")
	if err != nil {
		return kube.E(409, "Cannot generate the reviewed proposal")
	}
	rec.Operation.Proposal = string(data)
	output(w, 202, rec.Operation)
	return nil
}
