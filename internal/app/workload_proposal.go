package app

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strconv"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/gitvm"
	"clusterdesk.local/clusterdesk/internal/kube"
)

type proposalSession struct {
	ctx                             context.Context
	clients                         *kube.Clients
	git                             gitvm.Git
	namespace, root, actor, cluster string
}

func (s *Server) reviewWorkloadProposal(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	return s.workloadProposal(w, r, h, "review")
}
func (s *Server) applyWorkloadProposal(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	return s.workloadProposal(w, r, h, "apply")
}
func (s *Server) getWorkloadProposal(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	return s.workloadProposal(w, r, h, "status")
}

func (s *Server) workloadProposal(w http.ResponseWriter, r *http.Request, h *http.Client, action string) error {
	w.Header().Set("Cache-Control", "no-store")
	if !s.gitAdmin(r) {
		return kube.E(403, "Git proposals require cluster administrator access.")
	}
	ns := r.PathValue("ns")
	if !kube.Label(ns) {
		return kube.E(400, "Select a workload namespace.")
	}
	cfg, g := gitConfig()
	root := os.Getenv("CLUSTERDESK_GIT_WORKLOAD_DIRECTORY")
	if !cfg.Configured || !gitvm.SafePath(root) && root != "." {
		return kube.E(409, "Configure a GitHub repository, branch, workload directory and mounted credential for draft proposals.")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	q := proposalSession{ctx: ctx, clients: kube.NewClients(s.Cluster.Base, h), git: g, namespace: ns, root: root, actor: s.profileKey(r), cluster: s.Cluster.Base}
	return q.serve(w, r, action)
}

func (q proposalSession) serve(w http.ResponseWriter, r *http.Request, action string) error {
	if action == "status" {
		out, _, err := q.readStatus(r.PathValue("requestId"), r.URL.Query().Get("recover") == "true")
		if errors.Is(err, gitvm.ErrWorkloadMissing) {
			return proposalGitError(err)
		}
		if err != nil {
			return err
		}
		output(w, 200, out)
		return nil
	}
	var in client.WorkloadProposalRequest
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if !storageValidName(in.Name) || in.Image != "" && (in.Container == "" || in.Replicas != nil) ||
		in.Replicas != nil && !validReplicas(in.Replicas) || in.ReverseOf != "" && (in.Image != "" || in.Replicas != nil || in.Container != "") ||
		action == "review" && (in.RequestId != "" || in.ReviewId != "") {
		return kube.E(400, "Choose one Deployment and one image or replica change.")
	}
	created(w, in.Name)
	out := client.WorkloadProposal{Name: in.Name, Namespace: q.namespace}
	err := q.propose(in, &out, action == "apply")
	if err != nil {
		var failure *kube.Error
		if action != "review" || !errors.As(err, &failure) || failure.Code != 409 {
			return err
		}
		out.State, out.Reason = "excluded", failure.Message
		out.RequestId, out.ReviewId = "", ""
	}
	if action == "apply" {
		output(w, 202, out)
	} else {
		output(w, 200, out)
	}
	return nil
}

// An authenticated, encrypted receipt keeps retry and observation independent
// of process memory. It contains a patch fingerprint and the two field values,
// never YAML or credentials. Rotating the mounted credential retires receipts.
type proposalReceipt struct {
	Name, UID, Revision, Owner, Source, Identity       string
	Base, Path, Patch, Field, Container, Before, After string
	Intent, Review                                     string
	Issued                                             int64
}

func (q proposalSession) receiptCipher() (cipher.AEAD, []byte) {
	key := sha256.Sum256([]byte("clusterdesk/workload-receipt/v1\x00" + q.git.Token))
	block, _ := aes.NewCipher(key[:])
	aead, _ := cipher.NewGCMWithRandomNonce(block)
	scope, _ := json.Marshal([]string{q.cluster, q.namespace, q.actor, q.git.Repo, q.git.Branch, q.root})
	return aead, scope
}

func (q proposalSession) seal(receipt proposalReceipt) string {
	aead, scope := q.receiptCipher()
	body, _ := json.Marshal(receipt)
	return base64.RawURLEncoding.EncodeToString(aead.Seal(nil, nil, body, scope))
}
func (q proposalSession) open(id string) (proposalReceipt, error) {
	var receipt proposalReceipt
	invalid := kube.E(409, "This proposal cannot be verified for your account and repository. Inspect GitHub and review again.")
	if id == "" || len(id) > 5000 {
		return receipt, invalid
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(id)
	if err != nil || base64.RawURLEncoding.EncodeToString(raw) != id {
		return receipt, invalid
	}
	aead, scope := q.receiptCipher()
	body, err := aead.Open(nil, nil, raw, scope)
	if err != nil || json.Unmarshal(body, &receipt) != nil {
		return receipt, invalid
	}
	return receipt, nil
}

func (p proposalReceipt) draft() gitvm.WorkloadDraft {
	return gitvm.WorkloadDraft{Branch: "clusterdesk/workload-" + p.Review, Base: p.Base, Path: p.Path, Patch: p.Patch}
}
func (q proposalSession) source(out *client.WorkloadProposal, base, file string) {
	out.Repository, out.Branch, out.Base, out.File = q.git.Repo, q.git.Branch, base, file
	out.SourceUrl = "https://github.com/" + q.git.Repo + "/blob/" + base + "/" + file
}

func proposalGitError(err error) error {
	switch {
	case errors.Is(err, gitvm.ErrWorkloadMissing):
		return kube.E(404, err.Error())
	case errors.Is(err, gitvm.ErrWorkloadConflict):
		return kube.E(409, err.Error())
	case errors.Is(err, gitvm.ErrWorkloadAccess):
		return kube.E(403, err.Error())
	default:
		return kube.E(502, "GitHub could not confirm the operation. Check the draft branch and pull request before retrying this request.")
	}
}

func (q proposalSession) propose(in client.WorkloadProposalRequest, out *client.WorkloadProposal, apply bool) error {
	conflict := kube.E(409, "The review expired or the source, workload or intent changed. Refresh and review again.")
	var old proposalReceipt
	var err error
	if apply {
		old, err = q.open(in.RequestId)
		if err != nil || old.Name != in.Name || old.Review != in.ReviewId || !old.fresh(time.Now()) {
			return conflict
		}
	}
	intent := in
	intent.ReviewId, intent.RequestId = "", ""
	raw, _ := json.Marshal(intent)
	digest := deskDigest(raw)
	if apply && digest != old.Intent {
		return conflict
	}
	var prior client.WorkloadProposal
	if in.ReverseOf != "" {
		prior, err = q.status(in.ReverseOf)
		if err != nil {
			return err
		}
		if prior.Name != in.Name || prior.CanReverse == nil || !*prior.CanReverse {
			return conflict
		}
		in.Container = prior.Container
		if prior.Field == "image" {
			in.Image = prior.Before
		} else {
			n, e := strconv.Atoi(prior.Before)
			if e != nil {
				return conflict
			}
			in.Replicas = &n
		}
	}
	live, err := q.live(in.Name)
	if err != nil {
		return err
	}
	dep := live.dep
	if in.UID != "" && in.UID != string(dep.UID) || prior.UID != "" && prior.UID != string(dep.UID) {
		return conflict
	}
	live.describe(out)
	head, err := q.git.WorkloadHead(q.ctx)
	if err != nil {
		return proposalGitError(err)
	}
	if head != live.applied || !live.current {
		return kube.E(409, "Wait for Flux to apply the current Git branch before reviewing.")
	}
	if in.Container == "" {
		in.Container = dep.Spec.Template.Spec.Containers[0].Name
	}
	out.Container = in.Container
	image := live.image(in.Container)
	src, err := q.locate(live, head, in.Container, in.Image)
	if err != nil {
		return err
	}
	q.source(out, head, src.Path)
	n := int(*dep.Spec.Replicas)
	guard := checkHorizontalReplicaChange(q.ctx, q.clients, dep)
	out.ReplicasAllowed = new(guard == nil && src.ExplicitReplicas(n))
	out.Field, out.Before = "image", image
	var edit gitvm.Change
	switch {
	case in.Replicas != nil:
		if guard != nil {
			return guard
		}
		out.Field, out.Before, out.After = "replicas", strconv.Itoa(n), strconv.Itoa(*in.Replicas)
		edit, err = src.Replicas(n, *in.Replicas)
	case in.Image != "":
		out.After = in.Image
		edit, err = src.Image()
	default:
		if apply {
			return conflict
		}
		out.State, out.Reason = "inspect", "Choose a digest-pinned image or review the explicit replica count."
		return nil
	}
	if err != nil {
		out.After = ""
		return kube.E(409, err.Error())
	}
	if prior.After != "" && (out.Before != prior.After || out.File != prior.File) {
		return conflict
	}
	p := proposalReceipt{Name: in.Name, UID: out.UID, Revision: dep.ResourceVersion, Owner: live.owner, Source: live.source, Identity: live.identity,
		Base: head, Path: src.Path, Patch: gitvm.WorkloadPatch(edit.Content), Field: out.Field, Container: out.Container, Before: out.Before, After: out.After, Intent: digest}
	if !apply {
		var nonce [16]byte
		rand.Read(nonce[:])
		p.Review, p.Issued = hex.EncodeToString(nonce[:]), time.Now().Unix()
		out.ReviewId, out.RequestId, out.DraftBranch = p.Review, q.seal(p), p.draft().Branch
		out.State, out.Reason = "reviewed", "Review the field change. Creating a draft leaves approval and merge in GitHub."
		return nil
	}
	p.Review, p.Issued = old.Review, old.Issued
	if p != old {
		return conflict
	}
	// Repository I/O can be slow. Refresh live identity, ownership and the
	// complete HPA list before contacting the Git writer.
	again, err := q.live(in.Name)
	if err != nil {
		return err
	}
	if again.dep.UID != dep.UID || again.dep.ResourceVersion != dep.ResourceVersion || again.identity != live.identity ||
		again.owner != live.owner || again.source != live.source || again.applied != head || !again.current {
		return conflict
	}
	if in.Replicas != nil {
		if err = checkHorizontalReplicaChange(q.ctx, q.clients, again.dep); err != nil {
			return err
		}
	}
	if !p.fresh(time.Now()) {
		return conflict
	}
	pull, err := q.git.DraftWorkload(q.ctx, p.draft(), "Update "+p.Field+" for "+q.namespace+"/"+in.Name, edit)
	if err != nil {
		return proposalGitError(err)
	}
	out.RequestId, out.DraftBranch = in.RequestId, p.draft().Branch
	describeWorkloadPull(out, pull)
	return nil
}
func (p proposalReceipt) fresh(now time.Time) bool {
	age := now.Sub(time.Unix(p.Issued, 0))
	return age >= 0 && age < 5*time.Minute
}

func (q proposalSession) locate(live proposalLive, head, container, next string) (gitvm.WorkloadSource, error) {
	edit := gitvm.WorkloadImageEdit{Namespace: q.namespace, Name: live.dep.Name, Container: container, ExpectedImage: live.image(container), NextImage: next}
	src, err := edit.Locate(func(file string) (string, error) { return q.git.File(q.ctx, head, file) }, q.root)
	if err != nil {
		return src, kube.E(409, err.Error())
	}
	return src, nil
}

func describeWorkloadPull(out *client.WorkloadProposal, p gitvm.WorkloadPull) {
	out.PullUrl, out.Merge, out.MergeCommit, out.Checks = p.URL, p.State, p.MergeCommit, p.Checks
	out.Reconciliation, out.Rollout, out.Endpoints = "pending", "unknown", "unknown"
	switch p.State {
	case "merged":
		out.State, out.Reason = "merged", "Merged in GitHub. Verify Flux and the Deployment separately."
	case "closed":
		out.State, out.Reason = "closed", "Closed without merging. Start a new review to propose another change."
	default:
		out.State, out.Reason = "draft", "Review and merge in GitHub. Flux will reconcile the approved change."
		if p.Checks == "failure" || p.Checks == "error" {
			out.Reason = "GitHub checks failed. Inspect the pull request before merging."
		}
	}
}
