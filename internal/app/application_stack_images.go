package app

import (
	"encoding/json"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/state"
	apps "k8s.io/api/apps/v1"
)

// Keep the currently active stack draft aligned with an admitted image patch.
// Stack history, previous digests and rollout health are separate evidence.
// Never discover an owning stack by Deployment name alone.
type stackImageBinding struct {
	Head, Key, Owner, Component, Marker string
}

func (q *imageUpdateSession) bindStackImage(d *apps.Deployment, step *imageUpdateStep) error {
	name := d.Labels[stackNameKey]
	if name == "" && d.Annotations[stackOwnerKey] == "" {
		return nil
	}
	s := q.server
	p := s.principal(q.r)
	cluster := sgDigest([]string{s.Cluster.Base, s.ClusterName, s.Mode, q.ns, q.namespaceID})
	prefix := stackJournal + cluster + "/" + sgDigest([]string{p.actor, p.role}) + "/"
	link := stackImageBinding{Head: stackHeads + cluster + "/" + name, Owner: d.Annotations[stackOwnerKey], Marker: d.Annotations[stackOperationKey], Component: d.Labels[stackComponentKey]}
	if link.Owner == "" || link.Marker == "" || link.Component == "" || name == "" {
		return imageUpdateConflict()
	}
	return q.db.View(func(tx state.Tx) error {
		link.Key = string(tx.Get(state.Meta, link.Head))
		if !strings.HasPrefix(link.Key, prefix) {
			return imageUpdateConflict()
		}
		if step.Stack != nil && *step.Stack != link {
			return imageUpdateConflict()
		}
		step.Stack = &link
		return step.syncStackImage(tx, false)
	})
}

func (step imageUpdateStep) syncStackImage(tx state.Tx, apply bool) error {
	b := step.Stack
	if b == nil {
		return nil
	}
	var run stackRun
	if string(tx.Get(state.Meta, b.Head)) != b.Key || json.Unmarshal(tx.Get(state.Meta, b.Key), &run) != nil ||
		run.Owner != b.Owner || run.Action == "retire" || run.Phase == "retired" {
		return imageUpdateConflict()
	}
	found := false
	for _, part := range run.Steps {
		if part.Kind == "Deployment" && part.ComponentId == b.Component && part.UID == step.Item.Target.UID && part.Marker == b.Marker && part.Submitted && !part.Deleting {
			found = true
			break
		}
	}
	if !found {
		return imageUpdateConflict()
	}
	for i := range run.Draft.Components {
		c := &run.Draft.Components[i]
		if c.Id != b.Component {
			continue
		}
		if c.Name != step.Item.Target.Name || c.Container != step.Item.Target.Container || c.Deployment == nil || c.Deployment.Image != step.Item.Component.Image {
			return imageUpdateConflict()
		}
		if !apply {
			return nil
		}
		for n := range run.Steps {
			part := &run.Steps[n]
			if part.Kind == "Deployment" && part.ComponentId == c.Id {
				part.ImageTag, part.TaggedImage = step.Item.CandidateTag, step.Item.CandidateImage
			}
		}
		c.Image = step.Item.CandidateImage
		c.Deployment.Image = c.Image
		c.Deployment.Selection = nil
		return putRecord(tx, state.Meta, b.Key, run)
	}
	return imageUpdateConflict()
}

// A digest is immutable, but it has no semantic ordering. Only the verified
// selection for this exact stack component can give it a comparable version.
func (q *imageUpdateSession) stackVersion(dep *apps.Deployment, item client.ImageCandidate) string {
	step := imageUpdateStep{Item: item}
	if q.db == nil || q.bindStackImage(dep, &step) != nil || step.Stack == nil {
		return ""
	}
	link := step.Stack
	tag := ""
	err := q.db.View(func(tx state.Tx) error {
		var run stackRun
		if string(tx.Get(state.Meta, link.Head)) != link.Key || json.Unmarshal(tx.Get(state.Meta, link.Key), &run) != nil {
			return imageUpdateConflict()
		}
		for _, part := range run.Steps {
			if part.ComponentId == link.Component && part.Kind == "Deployment" && part.UID == item.Target.UID && part.TaggedImage == item.Component.Image {
				tag = part.ImageTag
			}
		}
		for _, component := range run.Draft.Components {
			if component.Id != link.Component || component.Deployment == nil || component.Deployment.Image != item.Component.Image {
				continue
			}
			sel := component.Deployment.Selection
			if sel != nil && sel.Repository == item.Component.Repository && sel.Profile == item.Target.Profile && (sel.ExpectedDigest == "" || sel.ExpectedDigest == item.Component.Digest) && imageTagPattern.MatchString(sel.Reference) {
				tag = sel.Reference
			}
		}
		return nil
	})
	if err != nil {
		return ""
	}
	return tag
}
