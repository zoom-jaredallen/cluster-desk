package application

import "errors"

// Preferences contains a small, explicitly selected set of non-binding
// preferences. PackageDigest comes from the caller's independently verified
// package. This file cannot grant trust, select a source or approve an action.
type Preferences struct {
	APIVersion    string         `json:"apiVersion"`
	Kind          string         `json:"kind"`
	PackageDigest string         `json:"packageDigest"`
	Profile       string         `json:"profile"`
	Settings      map[string]any `json:"settings"`
}

var errPreferences = errors.New("select a matching package, profile and reusable boolean or integer settings")

// SavePreferences requires explicit choices. Free text, names, credentials,
// conditional fields, routes and implicit defaults have no representation.
func SavePreferences(t Template, pin string, in Intent, fields []string) (Preferences, error) {
	p, ok := t.Profile(in.Profile)
	if !ok || !sha.MatchString(pin) || t.Validate() != nil || len(fields) == 0 || len(fields) > 64 || !unique(fields) {
		return Preferences{}, errPreferences
	}
	out := Preferences{APIVersion: Version, Kind: "ApplicationPreferences", PackageDigest: pin, Profile: p.ID, Settings: map[string]any{}}
	for _, key := range fields {
		for _, f := range p.Configuration.Inputs {
			if f.ID != key || !one(f.Type, "boolean", "integer") || f.When != nil || len(f.EditablePath()) == 0 {
				continue
			}
			if v, ok := in.Answers[key]; ok && validValue(f, v) {
				out.Settings[key] = v
			}
		}
	}
	if len(out.Settings) != len(fields) {
		return Preferences{}, errPreferences
	}
	return out, nil
}

// RestorePreferences creates an incomplete draft for a new destination.
// The caller must collect new bindings and run the normal planner and review.
func RestorePreferences(t Template, pin string, raw []byte, cluster, namespace, release string) (Intent, error) {
	var saved Preferences
	if len(raw) > 16384 || Decode(raw, &saved) != nil || saved.APIVersion != Version || saved.Kind != "ApplicationPreferences" || saved.PackageDigest != pin || cluster == "" || !id(namespace) || !id(release) || len(release) > 53 {
		return Intent{}, errPreferences
	}
	fields := make([]string, 0, len(saved.Settings))
	for key := range saved.Settings {
		fields = append(fields, key)
	}
	draft := Intent{Cluster: cluster, Namespace: namespace, Release: release, Profile: saved.Profile, Answers: saved.Settings}
	if _, err := SavePreferences(t, pin, draft, fields); err != nil {
		return Intent{}, err
	}
	return draft, nil
}
