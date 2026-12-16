package catalog

import (
	"context"
	"slices"

	"clusterdesk.local/clusterdesk/api/client"
	app "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	"k8s.io/apimachinery/pkg/util/version"
)

// UpdatePlan compares publisher declarations. It never produces a review
// token or executable values. Both artifacts must still exist under one root.
func (d *Discovery) UpdatePlan(ctx context.Context, op client.ApplicationOperation) (client.ApplicationUpdatePlan, error) {
	var empty client.ApplicationUpdatePlan
	pin := op.Package
	key := ApplicationIdentity{Publisher: pin.Publisher, Repository: pin.Repository, ID: pin.Id, Version: pin.Version, Digest: pin.Digest}
	installed, authority, err := d.Resolve(ctx, key)
	if err != nil {
		return empty, err
	}
	state := d.current()
	row, err := key.resolve(state)
	if err != nil {
		return empty, err
	}
	src := state.sources[key.Repository]
	if src.hash != authority.RootDigest || src.signer != authority.Signer {
		return empty, ErrCursor
	}
	versions := src.history[key.ID]
	current := projectApplication(installed, row, versions)
	if !slices.Contains(current.Profiles, op.Profile) {
		return empty, ErrDetail
	}
	plan := client.ApplicationUpdatePlan{Operation: op, Current: current, SourceRevision: authority.RootRevision, SourceDigest: authority.RootDigest, Blockers: []string{}}
	// Listing.valid enforces strictly descending semantic versions. The
	// installed version and digest were both matched by key.resolve.
	latest := versions[0]
	if latest.Version != pin.Version {
		key.Version, key.Digest = latest.Version, latest.Digest
		row, err := key.resolve(state)
		if err != nil {
			return empty, err
		}
		pkg, err := readApplication(state, key, row)
		if err != nil {
			return empty, err
		}
		next := projectApplication(pkg, row, versions)
		plan.Candidate = &next
		if blocker := chartContinuity(installed.Template.Spec.Distribution, pkg.Template.Spec.Distribution); blocker != "" {
			plan.Blockers = append(plan.Blockers, blocker)
		}
		if !slices.Contains(next.Profiles, op.Profile) {
			plan.Blockers = append(plan.Blockers, "The new package does not include the installed profile.")
		}
		if !slices.Contains(next.Reconcilers, op.Delivery) {
			plan.Blockers = append(plan.Blockers, "The new package does not support the current controller.")
		}
		plan.Blockers = append(plan.Blockers, "The rendered changes and live permissions have not been verified.", "A verified backup and an isolated restore test are required before updating.")
	}
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	if d.current().revision != state.revision {
		return empty, ErrCursor
	}
	return plan, nil
}

// A newer template revision may repin an older chart or change suppliers.
func chartContinuity(current, next app.Distribution) string {
	if current.Repository != next.Repository || current.Name != next.Name {
		return "The chart source changed. Review the new publisher and migration before updating."
	}
	old, err := version.ParseSemantic(current.Version)
	target, e := version.ParseSemantic(next.Version)
	if err != nil || e != nil {
		return "Verify both chart versions before updating."
	}
	if target.LessThan(old) {
		return "This package would downgrade the chart. Verify data compatibility and recovery first."
	}
	if target.EqualTo(old) && (current.ArchiveDigest != next.ArchiveDigest || current.ManifestDigest != next.ManifestDigest) {
		return "The same chart version has different content. Verify the upstream release before updating."
	}
	return ""
}
