package catalog

import (
	"context"
	"slices"

	"clusterdesk.local/clusterdesk/api/client"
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
