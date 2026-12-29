package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/gitvm"
	"clusterdesk.local/clusterdesk/internal/kube"
)

func TestWorkloadProposalRestricted(t *testing.T) {
	for _, s := range []*Server{{Mode: "local"}, {Mode: "managed", Writes: true, Managed: &Managed{}}, {Mode: "proxy-viewer", Writes: true}} {
		for _, route := range []string{"review", "apply", "status"} {
			h := s.reviewWorkloadProposal
			if route == "apply" {
				h = s.applyWorkloadProposal
			}
			if route == "status" {
				h = s.getWorkloadProposal
			}
			r := httptest.NewRequest("POST", "/", nil)
			r.SetPathValue("ns", "lab")
			err := h(httptest.NewRecorder(), r, nil)
			if e, ok := err.(*kube.Error); !ok || e.Code != 403 {
				t.Errorf("restricted %s: %v", route, err)
			}
		}
	}
}

type proposalFixture struct {
	deploymentStatus                                                          object
	reviewDecision                                                            any
	pods                                                                      []object
	commit                                                                    func(branch, file string) string
	podImage                                                                  string
	incompleteHPA, ignore                                                     bool
	replicas                                                                  int
	t                                                                         *testing.T
	q                                                                         proposalSession
	head, base, tip, merge, applied, branch, ref, pr, permission              string
	image, old, next, document, patch, uid, denied                            string
	refs, commits, pulls                                                      int
	transform, collision, hpa, failed, second, loseBranch, losePR, descendant bool
}

func newProposalFixture(t *testing.T) *proposalFixture {
	f := &proposalFixture{t: t, replicas: 1, uid: "dep", base: strings.Repeat("a", 40), tip: strings.Repeat("b", 40), merge: strings.Repeat("c", 40),
		permission: "WRITE", old: "registry.example/lab/notes@sha256:" + strings.Repeat("1", 64), next: "registry.example/lab/notes@sha256:" + strings.Repeat("2", 64)}
	f.head, f.applied, f.image = f.base, f.base, f.old
	f.document = proposalYAML(f.old)
	h := &http.Client{Transport: gitMock(f.kubernetes)}
	f.q = proposalSession{ctx: context.Background(), clients: kube.NewClients("https://test.invalid", h), namespace: "lab", root: "apps", actor: "alice", cluster: "test",
		git: gitvm.Git{Repo: "org/lab", Branch: "main", Token: "github_pat_disposable_test", Transport: gitMock(f.github)}}
	return f
}

func proposalYAML(image string) string {
	return "# keep PRIVATE\napiVersion: apps/v1\nkind: Deployment\nmetadata: {name: notes, namespace: lab}\nspec:\n  replicas: 1\n  template:\n    spec:\n      containers: [{name: web, image: " + image + "}]\n"
}

func proposalResponse(data any) (*http.Response, error) {
	b, _ := json.Marshal(data)
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(b))}, nil
}

func (f *proposalFixture) kubernetes(r *http.Request) (*http.Response, error) {
	t := f.t
	if strings.HasSuffix(r.URL.Path, "/selfsubjectaccessreviews") {
		var review struct {
			Spec struct{ ResourceAttributes struct{ Resource string } }
		}
		if json.NewDecoder(r.Body).Decode(&review) != nil {
			t.Fatal("invalid access review")
		}
		return proposalResponse(object{"status": object{"allowed": review.Spec.ResourceAttributes.Resource != f.denied}})
	}
	if r.Method != "GET" {
		t.Fatalf("unexpected Kubernetes mutation %s", r.Method)
	}
	metadata := func(name, ns, uid string) object {
		return object{"name": name, "namespace": ns, "uid": uid, "generation": 1, "resourceVersion": "1"}
	}
	ready := []object{{"type": "Ready", "status": "True", "observedGeneration": 1}}
	revision := "main@sha1:" + f.applied
	template := object{"metadata": object{"labels": object{"app": "notes"}}, "spec": object{"containers": []object{{"name": "web", "image": f.image}}}}
	owned := func(name, uid, kind, parent, parentUID string) object {
		m := metadata(name, "lab", uid)
		m["labels"] = object{"app": "notes"}
		m["ownerReferences"] = []object{{"apiVersion": "apps/v1", "kind": kind, "name": parent, "uid": parentUID, "controller": true}}
		return m
	}
	switch r.URL.Path {
	case "/apis/apps/v1/namespaces/lab/deployments/notes":
		m := metadata("notes", "lab", f.uid)
		m["labels"] = object{"kustomize.toolkit.fluxcd.io/name": "apps", "kustomize.toolkit.fluxcd.io/namespace": "flux"}
		status := object{"observedGeneration": 1, "replicas": 1, "updatedReplicas": 1, "readyReplicas": 1, "availableReplicas": 1}
		if f.deploymentStatus != nil {
			status = f.deploymentStatus
		}
		if f.failed {
			status["conditions"] = []object{{"type": "Progressing", "status": "False", "reason": "ProgressDeadlineExceeded"}}
			status["readyReplicas"] = 0
		}
		return proposalResponse(object{"metadata": m, "spec": object{"selector": object{"matchLabels": object{"app": "notes"}}, "replicas": f.replicas, "template": template}, "status": status})
	case "/apis/kustomize.toolkit.fluxcd.io/v1/kustomizations":
		spec := object{"path": "./apps", "sourceRef": object{"kind": "GitRepository", "name": "repo"}}
		if f.transform {
			spec["images"] = []object{{"name": "notes"}}
		}
		ks := object{"apiVersion": "kustomize.toolkit.fluxcd.io/v1", "kind": "Kustomization", "metadata": metadata("apps", "flux", "k"),
			"spec": spec, "status": object{"lastAppliedRevision": revision, "conditions": ready, "inventory": object{"entries": []object{{"id": "lab_notes_apps_Deployment", "v": "v1"}}}}}
		items := []object{ks}
		if f.second {
			items = append(items, ks)
		}
		return proposalResponse(object{"apiVersion": "kustomize.toolkit.fluxcd.io/v1", "kind": "KustomizationList", "items": items})
	case "/apis/source.toolkit.fluxcd.io/v1/namespaces/flux/gitrepositories/repo":
		spec := object{"url": "https://github.com/org/lab.git", "ref": object{"branch": "main"}}
		if f.ignore {
			spec["ignore"] = "apps/"
		}
		return proposalResponse(object{"apiVersion": "source.toolkit.fluxcd.io/v1", "kind": "GitRepository", "metadata": metadata("repo", "flux", "src"),
			"spec": spec, "status": object{"conditions": ready, "artifact": object{"revision": revision}}})
	case "/apis/autoscaling/v2":
		return proposalResponse(object{"groupVersion": "autoscaling/v2", "resources": []object{{"kind": "HorizontalPodAutoscaler", "name": "horizontalpodautoscalers", "namespaced": true, "verbs": []string{"list"}}}})
	case "/apis/autoscaling/v2/namespaces/lab/horizontalpodautoscalers":
		items := []object{}
		if f.incompleteHPA {
			items = nil
		}
		if f.hpa {
			items = append(items, object{"metadata": metadata("h", "lab", "h"), "spec": object{"scaleTargetRef": object{"apiVersion": "apps/v1", "kind": "Deployment", "name": "notes"}}})
		}
		return proposalResponse(object{"apiVersion": "autoscaling/v2", "kind": "HorizontalPodAutoscalerList", "items": items})
	case "/apis/apps/v1/namespaces/lab/replicasets":
		sets := []object{{"metadata": owned("rs", "rs", "Deployment", "notes", f.uid), "spec": object{"template": template, "replicas": f.replicas}}}
		if f.replicas == 0 {
			sets = append(sets, object{"metadata": owned("old", "old", "Deployment", "notes", f.uid), "spec": object{"replicas": 0}})
		}
		return proposalResponse(object{"items": sets})
	case "/api/v1/namespaces/lab/pods":
		if f.pods != nil {
			return proposalResponse(object{"items": f.pods})
		}
		if f.podImage != "" {
			template["spec"] = object{"containers": []object{{"name": "web", "image": f.podImage}}}
		}
		return proposalResponse(object{"items": []object{{"metadata": owned("pod", "pod", "ReplicaSet", "rs", "rs"), "spec": template["spec"], "status": object{"phase": "Running", "conditions": ready}}}})
	case "/api/v1/namespaces/lab/services":
		return proposalResponse(object{"items": []object{{"metadata": metadata("svc", "lab", "svc"), "spec": object{"selector": object{"app": "notes"}}}}})
	case "/apis/discovery.k8s.io/v1/namespaces/lab/endpointslices":
		m := metadata("slice", "lab", "slice")
		m["labels"] = object{"kubernetes.io/service-name": "svc"}
		m["ownerReferences"] = []object{{"apiVersion": "v1", "kind": "Service", "name": "svc", "uid": "svc", "controller": true}}
		return proposalResponse(object{"items": []object{{"metadata": m, "endpoints": []object{{"addresses": []string{"192.0.2.1"}, "conditions": object{"ready": true}, "targetRef": object{"name": "pod", "uid": "pod", "namespace": "lab", "kind": "Pod"}}}}}})
	default:
		t.Fatalf("unexpected read %s", r.URL.Path)
	}
	return nil, nil
}

func (f *proposalFixture) github(r *http.Request) (*http.Response, error) {
	t := f.t
	if r.URL.String() != "https://api.github.com/graphql" || r.Header.Get("Authorization") != "Bearer "+f.q.git.Token {
		t.Fatal("GitHub destination")
	}
	var request struct {
		Query     string
		Variables struct {
			File, Branch, Base, Head string
			Input                    struct {
				RepositoryID, Name, Oid, ExpectedHeadOid, HeadRefName, BaseRefName string
				Draft                                                              bool
				Branch                                                             struct{ BranchName string }
				FileChanges                                                        struct {
					Additions []struct{ Path, Contents string }
				}
			}
		}
	}
	if json.NewDecoder(r.Body).Decode(&request) != nil {
		t.Fatal("invalid GraphQL")
	}
	q, v := request.Query, request.Variables
	if strings.Count(q, "{") != strings.Count(q, "}") {
		t.Fatalf("unbalanced query %s", q)
	}
	i := v.Input
	repo := object{"id": "repo", "viewerPermission": f.permission, "defaultBranchRef": object{"name": "main"}, "base": object{"target": object{"oid": f.head}}}
	data := object{"repository": repo}
	switch {
	case strings.Contains(q, "WorkloadAccess"):
		if v.Base != "refs/heads/main" {
			t.Fatal("unverified base")
		}
	case strings.Contains(q, "WorkloadPull"):
		if f.reviewDecision != nil && !strings.Contains(q, "reviewDecision") {
			t.Error("pull request query omitted the observable review decision")
		}
		commit := object{"oid": f.ref, "changedFilesIfAvailable": 1, "parents": object{"nodes": []object{{"oid": f.base}}}}
		if f.collision {
			commit["changedFilesIfAvailable"] = 2
		}
		if f.ref != "" {
			repo["draft"] = object{"target": commit}
		}
		pulls := []object{}
		if f.pr != "" && v.Branch == f.branch {
			pulls = append(pulls, object{"number": 9, "baseRefName": "main", "headRefName": f.branch, "headRefOid": f.tip, "headRepository": object{"id": "repo"}, "state": f.pr, "reviewDecision": f.reviewDecision, "mergeCommit": object{"oid": f.merge}, "commits": object{"nodes": []object{{"commit": commit}}}})
		}
		repo["pullRequests"] = object{"nodes": pulls}
	case strings.Contains(q, "WorkloadChecks"):
		repo["object"] = object{"statusCheckRollup": object{"state": "SUCCESS"}}
	case strings.Contains(q, "WorkloadHistory"):
		nodes := []object{{"oid": v.Head}}
		if f.descendant {
			nodes = append(nodes, object{"oid": f.merge})
		}
		repo["object"] = object{"history": object{"nodes": nodes}}
	case v.File != "":
		sha, file, _ := strings.Cut(v.File, ":")
		if sha != f.head && sha != f.applied && sha != f.tip {
			t.Fatal("not pinned")
		}
		body := f.document
		if file == "apps/kustomization.yaml" {
			body = "resources: [notes.yaml]"
		} else if file != "apps/notes.yaml" {
			t.Fatal("arbitrary file")
		} else if sha == f.tip {
			body = f.patch
		}
		repo["object"] = object{"text": body}
	case strings.Contains(q, "createRef("):
		f.refs++
		if i.RepositoryID != "repo" || i.Oid != f.base || !strings.HasPrefix(i.Name, "refs/heads/clusterdesk/workload-") || f.ref != "" {
			t.Fatal("unsafe ref")
		}
		f.branch, f.ref = strings.TrimPrefix(i.Name, "refs/heads/"), f.base
		if f.loseBranch {
			f.loseBranch = false
			return nil, context.DeadlineExceeded
		}
		data = object{"createRef": object{"ref": object{"name": f.branch}}}
	case strings.Contains(q, "createCommitOnBranch("):
		f.commits++
		if i.ExpectedHeadOid != f.base || i.Branch.BranchName != f.branch || f.ref != f.base || len(i.FileChanges.Additions) != 1 || i.FileChanges.Additions[0].Path != "apps/notes.yaml" {
			t.Fatal("unexpected commit")
		}
		body, err := base64.StdEncoding.DecodeString(i.FileChanges.Additions[0].Contents)
		if err != nil {
			t.Fatal(err)
		}
		if f.commit != nil {
			f.tip = f.commit(f.branch, string(body))
		}
		f.patch, f.ref = string(body), f.tip
		data = object{"createCommitOnBranch": object{"commit": object{"oid": f.tip}}}
	case strings.Contains(q, "createPullRequest("):
		f.pulls++
		if !i.Draft || i.HeadRefName != f.branch || i.BaseRefName != "main" || f.pr != "" {
			t.Fatal("unsafe PR")
		}
		f.pr = "OPEN"
		if f.losePR {
			f.losePR = false
			return nil, context.DeadlineExceeded
		}
		data = object{"createPullRequest": object{"pullRequest": object{"number": 9}}}
	default:
		t.Fatalf("unexpected GitHub request %s", q)
	}
	return proposalResponse(object{"data": data})
}

func (f *proposalFixture) run(action string, in client.WorkloadProposalRequest, code int) client.WorkloadProposal {
	f.t.Helper()
	body, _ := json.Marshal(in)
	r := httptest.NewRequest("POST", "/", bytes.NewReader(body))
	r.SetPathValue("requestId", in.RequestId)
	if action == "recover" {
		r.URL.RawQuery = "recover=true"
		action = "status"
	}
	w := httptest.NewRecorder()
	if err := f.q.serve(w, r, action); err != nil {
		fail(w, err)
	}
	var out client.WorkloadProposal
	if strings.Contains(w.Body.String(), "PRIVATE") || strings.Contains(w.Body.String(), f.q.git.Token) {
		f.t.Fatal("source leaked")
	}
	if w.Code != code || json.Unmarshal(w.Body.Bytes(), &out) != nil {
		f.t.Fatalf("%s expected %d got %d", action, code, w.Code)
	}
	return out
}
func (f *proposalFixture) review(replicas bool) client.WorkloadProposalRequest {
	f.t.Helper()
	in := client.WorkloadProposalRequest{Name: "notes", Container: "web", Image: f.next}
	if replicas {
		in.Image = ""
		in.Replicas = new(3)
	}
	out := f.run("review", in, 200)
	if out.State != "reviewed" || out.RequestId == "" || out.ReviewId == "" || out.File != "apps/notes.yaml" || out.ReplicasAllowed == nil || !*out.ReplicasAllowed {
		f.t.Fatalf("review failed %s %s", out.State, out.Reason)
	}
	in.ReviewId, in.RequestId = out.ReviewId, out.RequestId
	return in
}

func TestWorkloadProposalRetryAndDelivery(t *testing.T) {
	f := newProposalFixture(t)
	in := f.review(false)
	f.loseBranch, f.losePR = true, true
	f.run("apply", in, 502)
	f.run("status", in, 404)
	f.run("apply", in, 502)
	out := f.run("apply", in, 202)
	if out.State != "draft" || out.Checks != "success" || out.Merge != "open" || f.patch != proposalYAML(f.next) || f.refs != 1 || f.commits != 1 || f.pulls != 1 {
		t.Fatalf("unsafe retry %s", out.Reason)
	}
	f.pr = "CLOSED"
	if f.run("status", in, 200).State != "closed" {
		t.Fatal("closed pull lost")
	}
	f.pr = "MERGED"
	if out = f.run("status", in, 200); out.State != "merged" || out.Reconciliation != "pending" || out.Rollout != "ready" {
		t.Fatal("mistook merge for deployment")
	}
	f.head, f.applied, f.document, f.image, f.failed = f.merge, f.merge, f.patch, f.next, true
	out = f.run("status", in, 200)
	if out.Reconciliation != "applied" || out.Rollout != "failed" || out.State == "ready" || !*out.CanReverse {
		t.Fatal("failed rollout marked ready")
	}
	reverse := f.run("review", client.WorkloadProposalRequest{Name: "notes", ReverseOf: in.RequestId}, 200)
	if reverse.State != "reviewed" || reverse.Before != f.next || reverse.After != f.old || reverse.Base != f.merge || reverse.RequestId == in.RequestId || f.pulls != 1 {
		t.Fatalf("unsafe reversal %s", reverse.Reason)
	}
	f.failed = false
	f.denied = "endpointslices"
	if out = f.run("status", in, 200); out.Endpoints != "unknown" || out.State == "ready" {
		t.Fatal("missing endpoint evidence")
	}
	f.denied = ""
	f.head, f.applied = strings.Repeat("d", 40), strings.Repeat("d", 40)
	if f.run("status", in, 200).State == "ready" {
		t.Fatal("unverified descendant")
	}
	f.descendant = true
	if out = f.run("status", in, 200); out.State != "ready" || out.Endpoints != "ready" {
		t.Fatal("delivery not verified")
	}
	f.image, f.document = f.old, proposalYAML(f.old)
	if f.run("status", in, 200).State != "superseded" {
		t.Fatal("superseded rollout accepted")
	}
}

func TestWorkloadProposalRejectStale(t *testing.T) {
	for _, what := range []string{"uid", "head", "permission", "hpa", "transform", "owner", "actor", "scope", "intent", "review", "collision", "expiry", "denied"} {
		t.Run(what, func(t *testing.T) {
			f := newProposalFixture(t)
			in := f.review(what == "hpa")
			code := 409
			switch what {
			case "uid":
				f.uid = "replacement"
			case "head":
				f.head = strings.Repeat("d", 40)
			case "permission":
				f.permission = "READ"
				code = 403
			case "hpa":
				f.hpa = true
			case "transform":
				f.transform = true
			case "owner":
				f.second = true
			case "actor":
				f.q.actor = "bob"
			case "scope":
				f.q.namespace = "other"
			case "intent":
				in.Image = f.old
			case "review":
				in.ReviewId = ""
			case "collision":
				f.ref, f.collision = f.tip, true
			case "denied":
				f.denied = "pods"
				code = 403
			case "expiry":
				p, _ := f.q.open(in.RequestId)
				p.Issued -= 301
				in.RequestId = f.q.seal(p)
			}
			f.run("apply", in, code)
			if f.refs+f.commits+f.pulls != 0 {
				t.Fatal("stale request wrote to Git")
			}
		})
	}
}

func TestWorkloadProposalReplicaDraft(t *testing.T) {
	f := newProposalFixture(t)
	in := f.review(true)
	out := f.run("apply", in, 202)
	if out.Field != "replicas" || out.After != "3" || f.patch != strings.Replace(f.document, "replicas: 1", "replicas: 3", 1) {
		t.Fatal("replica draft changed unrelated content")
	}
}

func TestWorkloadProposalAdmittedImageAndUnknowns(t *testing.T) {
	t.Run("rewritten image", func(t *testing.T) {
		f := newProposalFixture(t)
		in := f.review(false)
		f.run("apply", in, 202)
		f.head, f.applied, f.document, f.image, f.pr = f.merge, f.merge, f.patch, f.next, "MERGED"
		f.podImage = f.old
		if out := f.run("status", in, 200); out.State == "ready" || out.Rollout == "ready" {
			t.Fatal("admitted image mismatch passed")
		}
	})
	t.Run("unknown replicas", func(t *testing.T) {
		f := newProposalFixture(t)
		in := f.review(true)
		f.run("apply", in, 202)
		f.head, f.applied, f.document, f.replicas, f.pr = f.merge, f.merge, f.patch, 3, "MERGED"
		f.incompleteHPA = true
		if out := f.run("status", in, 200); out.Reconciliation != "unknown" || out.State == "superseded" {
			t.Fatal("incomplete HPA evidence interpreted as a competing owner")
		}
		f.incompleteHPA, f.hpa = false, true
		if out := f.run("status", in, 200); out.State != "superseded" {
			t.Fatal("conflicting HPA ignored")
		}
	})
	t.Run("ignored source", func(t *testing.T) {
		f := newProposalFixture(t)
		in := f.review(false)
		f.ignore = true
		f.run("apply", in, 409)
	})
}

func TestWorkloadProposalScaleToZero(t *testing.T) {
	f := newProposalFixture(t)
	in := client.WorkloadProposalRequest{Name: "notes", Replicas: new(0)}
	review := f.run("review", in, 200)
	in.RequestId, in.ReviewId = review.RequestId, review.ReviewId
	f.run("apply", in, 202)
	f.head, f.applied, f.document, f.replicas, f.pr = f.merge, f.merge, f.patch, 0, "MERGED"
	pending := func() {
		t.Helper()
		out := f.run("status", in, 200)
		if out.State != "merged" || out.Reconciliation != "applied" || out.Endpoints != "unknown" {
			t.Fatalf("premature scale-down: %s, %s, %s", out.State, out.Rollout, out.Endpoints)
		}
	}
	pending() // The old replica is still available.
	f.deploymentStatus = object{"observedGeneration": 1}
	pending() // The controller reports zero, but a Pod still exists.
	f.pods = []object{{"metadata": object{"deletionTimestamp": "2026-12-27T01:00:00Z", "ownerReferences": []object{{"uid": "old", "name": "old", "kind": "ReplicaSet", "apiVersion": "apps/v1", "controller": true}}}}}
	pending() // A terminating Pod from the previous revision still exists.
	f.pods = []object{}
	for _, field := range []string{"observedGeneration", "updatedReplicas", "readyReplicas", "availableReplicas", "unavailableReplicas", "terminatingReplicas"} {
		f.deploymentStatus = object{"observedGeneration": 1}
		f.deploymentStatus[field] = 2
		pending()
	}
	f.deploymentStatus = object{"observedGeneration": 1}
	f.denied = "services"
	out := f.run("status", in, 200)
	if out.State != "ready" || out.Rollout != "scaled down" || out.Endpoints != "not-applicable" || out.CanReverse == nil || !*out.CanReverse {
		t.Fatalf("verified scale-down: %s, %s, %s", out.State, out.Rollout, out.Endpoints)
	}
	reverse := f.run("review", client.WorkloadProposalRequest{Name: "notes", ReverseOf: in.RequestId}, 200)
	if reverse.State != "reviewed" || reverse.Before != "0" || reverse.After != "1" {
		t.Fatal("could not review restoration of the original replica count")
	}
}

func TestWorkloadProposalScaledDownImage(t *testing.T) {
	f := newProposalFixture(t)
	in := f.review(false)
	f.run("apply", in, 202)
	f.head, f.applied, f.document, f.image, f.pr = f.merge, f.merge, f.patch, f.next, "MERGED"
	f.replicas, f.deploymentStatus, f.pods = 0, object{"observedGeneration": 1}, []object{}
	if out := f.run("status", in, 200); out.State == "ready" || out.Rollout == "ready" {
		t.Fatal("scaled-down Deployment cannot verify the admitted image")
	}
}

func TestWorkloadProposalTaggedImageRecovery(t *testing.T) {
	for _, pinned := range []bool{true, false} {
		f := newProposalFixture(t)
		f.old = "registry.example/garden/fieldnotes:1.7"
		if pinned {
			f.old += "@sha256:" + strings.Repeat("1", 64)
		}
		f.image, f.document = f.old, proposalYAML(f.old)
		f.next = "registry.example/garden/fieldnotes:1.8@sha256:" + strings.Repeat("2", 64)
		in := f.review(false)
		f.run("apply", in, 202)
		if f.patch != proposalYAML(f.next) {
			t.Fatal("tagged reference changed")
		}
		f.head, f.applied, f.document, f.image, f.pr = f.merge, f.merge, f.patch, f.next, "MERGED"
		out := f.run("status", in, 200)
		if out.CanReverse == nil || *out.CanReverse != pinned {
			t.Fatalf("unexpected recovery for pinned=%v", pinned)
		}
		reverse := f.run("review", client.WorkloadProposalRequest{Name: "notes", ReverseOf: in.RequestId}, 200)
		if pinned && (reverse.State != "reviewed" || reverse.After != f.old || reverse.Before != f.next) ||
			!pinned && (reverse.State != "excluded" || reverse.RequestId != "") {
			t.Fatalf("unsafe recovery review for pinned=%v", pinned)
		}
	}
}

func TestWorkloadProposalInterruptedBranch(t *testing.T) {
	for _, scenario := range []string{"image", "replicas", "committed", "expired", "changed", "collision", "moved", "replaced", "actor", "permission", "intent"} {
		t.Run(scenario, func(t *testing.T) {
			f := newProposalFixture(t)
			in := client.WorkloadProposalRequest{Name: "notes", UID: f.uid, Container: "web", Image: f.next}
			if scenario == "replicas" {
				in.Container, in.Image, in.Replicas = "", "", new(3)
			}
			review := f.run("review", in, 200)
			in.ReviewId, in.RequestId = review.ReviewId, review.RequestId
			f.loseBranch = true
			f.run("apply", in, 502)
			code := 200
			p, _ := f.q.open(in.RequestId)
			switch scenario {
			case "expired":
				p.Issued -= 301
				in.RequestId = f.q.seal(p)
			case "committed":
				f.ref, f.patch = f.tip, proposalYAML(f.next)
			case "changed":
				p.Revision = "other"
				in.RequestId = f.q.seal(p)
			case "intent":
				p.Intent = "different"
				in.RequestId = f.q.seal(p)
			case "collision":
				f.ref, f.collision = f.tip, true
			case "moved":
				f.head = strings.Repeat("d", 40)
			case "replaced":
				f.uid = "replacement"
				code = 409
			case "actor":
				f.q.actor = "bob"
				code = 409
			case "permission":
				f.denied = "pods"
				code = 403
			}
			if scenario == "image" {
				f.run("status", in, 404) // Existing observers only ask for pull requests.
			}
			got := f.run("recover", in, code)
			if f.refs != 1 || f.commits+f.pulls != 0 {
				t.Fatal("status wrote to Git")
			}
			if code != 200 {
				return
			}
			if got.State != "reviewed" || got.DraftBranch != f.branch || got.RequestId != in.RequestId || got.UID != f.uid {
				t.Fatal("missing partial proposal")
			}
			if scenario != "image" && scenario != "replicas" && scenario != "committed" {
				if got.ReviewId != "" {
					t.Fatal("unsafe recovery offered")
				}
				return
			}
			if got.ReviewId != in.ReviewId || got.After != review.After || got.Before != review.Before {
				t.Fatal("review changed")
			}
			f.run("apply", in, 202)
			delivered := f.run("recover", in, 200)
			if delivered.State != "draft" || delivered.ReviewId != "" {
				t.Fatal("existing PR must only be observed")
			}
			commits := 1
			if scenario == "committed" {
				commits = 0
			}
			if f.refs != 1 || f.commits != commits || f.pulls != 1 {
				t.Fatal("recovery duplicated the branch")
			}
		})
	}
}
