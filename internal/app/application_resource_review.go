package app

import (
	"context"
	"io"
	"maps"
	"net/http"
	"slices"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/catalog"
	"clusterdesk.local/clusterdesk/internal/kube"
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	strict "sigs.k8s.io/json"
)

// Review never creates anything. Confirmation consumes a separate, actor-
// and namespace-bound ticket. Helm still needs its own fresh plan and review.
func (e *installationEngine) resources(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	w.Header().Set("Cache-Control", "private, no-store")
	s := e.server
	k := kube.NewClients(s.Cluster.Base, c)
	scope, err := e.scope(r, k)
	if err != nil {
		return err
	}
	var req client.ApplicationResourceRequest
	bad := kube.E(422, "Check the application resource choices.")
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil {
		return bad
	}
	if problems, err := strict.UnmarshalStrict(raw, &req); err != nil || len(problems) > 0 || req.Volumes == nil || len(req.Volumes) > 16 {
		return bad
	}
	in, err := validateApplicationIntent(req.Intent)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	key := catalog.ApplicationIdentity{Publisher: in.Package.Publisher, Repository: in.Package.Repository, ID: in.Package.Id, Version: in.Package.Version, Digest: in.Package.Digest}
	pkg, source, err := e.resolver.Resolve(ctx, key)
	if err != nil {
		return kube.E(404, "Verified package unavailable.")
	}
	profile, ok := pkg.Template.Profile(in.Profile)
	if !ok {
		return bad
	}
	g, render, approved := s.approvedRender(scope.Namespace, in, source.Signer, profile)
	out := client.ApplicationResourceReview{Resources: []client.ApplicationResourceItem{}, Volumes: []client.ApplicationVolumeOption{}}
	if req.ReviewToken == "" && len(req.Volumes) == 0 && (!approved || len(g.Provision) == 0) {
		output(w, 200, out)
		return nil
	}
	denied := kube.E(409, "The resource policy changed. Review the application again.")
	if !approved || scope.NamespaceUID != g.NamespaceUID || !g.validProvision(profile) || !g.permitsAttachments(in, profile) {
		return denied
	}
	// Claim UIDs are established by the create response. Their approved
	// names, other answers, endpoint choices and release must already match.
	expected := plannerIntent(in, g, profile)
	for id, rule := range g.Provision {
		if rule.Kind == "PersistentVolumeClaim" {
			if supplied, ok := in.Answers[id]; ok && supplied.Name != rule.Name {
				return denied
			}
			expected.Answers[id] = rule.Name
		}
	}
	if a.Digest(expected) != g.IntentDigest {
		return denied
	}
	q, data, _, err := s.readSignedQualification(g, in)
	if err != nil || a.Digest(q.Grant) != a.Digest(g) || source.RootRevision < 1 || source.RootDigest == "" || q.RootDigest != source.RootDigest || q.RootRevision != source.RootRevision || q.Archive != pkg.Lock.ArchiveDigest || len(render) == 0 || g.RenderDigest != "sha256:"+deskDigest(render) {
		return denied
	}
	snapshot, err := installationCapabilities(ctx, k)
	if err != nil || q.Snapshot != snapshot {
		return denied
	}
	choices := map[string]client.ApplicationVolumeOption{}
	for _, v := range req.Volumes {
		if _, ok := choices[v.Id]; ok || g.Provision[v.Id].Kind != "PersistentVolumeClaim" {
			return bad
		}
		choices[v.Id] = v
	}
	api, err := k.CoreV1()
	if err != nil {
		return denied
	}
	versions := map[string]string{}
	for _, id := range slices.Sorted(maps.Keys(g.Provision)) {
		rule := g.Provision[id]
		prior, err := s.resourceRecord(g, id)
		if err != nil {
			return denied
		}
		item := client.ApplicationResourceItem{Id: id, Kind: rule.Kind, Name: rule.Name, UID: prior.UID, Options: []client.ApplicationVolumeOption{}}
		if rule.Kind == "PersistentVolumeClaim" {
			for _, v := range rule.Volumes {
				item.Options = append(item.Options, v.option(id))
			}
			selected, ok := choices[id]
			if !ok {
				selected = item.Options[0]
				if prior.UID != "" {
					selected = prior.Option
				}
			}
			idx := slices.Index(item.Options, selected)
			if idx < 0 || prior.UID != "" && prior.Option != selected {
				return bad
			}
			v := rule.Volumes[idx]
			class, err := v.Class.class(ctx, k)
			if err != nil || !v.Class.templateClass(class) || v.Class.matches(class) != v.Delayed {
				return kube.E(409, "Check the selected storage class and binding mode.")
			}
			versions[id] = class.ResourceVersion
			choices[id] = selected
			out.Volumes = append(out.Volumes, selected)
		}
		if prior.UID == "" {
			var err error
			if rule.Kind == "Secret" {
				_, err = api.Secrets(scope.Namespace).Get(ctx, rule.Name, meta.GetOptions{})
			} else {
				_, err = api.PersistentVolumeClaims(scope.Namespace).Get(ctx, rule.Name, meta.GetOptions{})
			}
			if err == nil || applicationDiscoveryFailure(err).State != a.Missing {
				return kube.E(409, "A resource name is occupied or cannot be checked. No existing object will be adopted.")
			}
		} else if rule.Kind == "Secret" {
			b := g.Attachments[id]
			b.UID, b.Revision = prior.UID, prior.Revision
			if b.check(ctx, api, scope.Namespace).State != a.Satisfied {
				return denied
			}
		} else {
			claim, err := api.PersistentVolumeClaims(scope.Namespace).Get(ctx, rule.Name, meta.GetOptions{})
			expectedSize := resource.NewQuantity(int64(prior.Option.SizeGi)<<30, resource.BinarySI)
			if err != nil || claim.Name != rule.Name || claim.Namespace != scope.Namespace || string(claim.UID) != prior.UID || claim.DeletionTimestamp != nil || len(claim.OwnerReferences) > 0 || claim.Spec.StorageClassName == nil || *claim.Spec.StorageClassName != prior.Option.StorageClass || claim.Spec.Resources.Requests.Storage().Cmp(*expectedSize) != 0 {
				return denied
			}
		}
		out.Resources = append(out.Resources, item)
	}
	binding := a.Digest([]any{"create-retained-resources", scope, in, deskDigest(data), out, versions})
	now := time.Now()
	until, _ := time.Parse(time.RFC3339, g.ValidUntil)
	if !until.After(now) || ctx.Err() != nil {
		return denied
	}
	if req.ReviewToken == "" {
		out.ReviewToken, err = e.tickets.issue(binding, now)
		if err != nil {
			return err
		}
		output(w, 200, out)
		return nil
	}
	if !e.tickets.consume(req.ReviewToken, binding, now) {
		return denied
	}
	for i, item := range out.Resources {
		if item.UID != "" {
			continue
		}
		current, err := api.Namespaces().Get(ctx, scope.Namespace, meta.GetOptions{})
		if err != nil || string(current.UID) != scope.NamespaceUID || current.DeletionTimestamp != nil || current.Status.Phase != "Active" || !until.After(time.Now()) {
			return denied
		}
		if item.Kind == "PersistentVolumeClaim" {
			v := g.Provision[item.Id].Volumes[slices.Index(item.Options, choices[item.Id])]
			sc, err := v.Class.class(ctx, k)
			if err != nil || !v.Class.templateClass(sc) || sc.ResourceVersion != versions[item.Id] {
				return denied
			}
		}
		if err := s.createResource(ctx, api, scope, g, item.Id, choices[item.Id]); err != nil {
			return err
		}
		record, err := s.resourceRecord(g, item.Id)
		if err != nil || record.UID == "" {
			return denied
		}
		out.Resources[i].UID = record.UID
	}
	output(w, 200, out)
	return nil
}
