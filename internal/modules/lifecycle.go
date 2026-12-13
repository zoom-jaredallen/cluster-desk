package modules

import (
	"cmp"
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type packageSet map[string]*viewerPackage

func (r *Registry) externalPackages() packageSet {
	out := make(packageSet)
	for name, m := range r.modules {
		if m.viewer != nil {
			out[name] = m.viewer
		}
	}
	return out
}

// Extensions returns the immutable external viewer snapshot. Hidden packages
// contribute to its revision but their metadata is shown only to administrators.
func (r *Registry) Extensions(admin bool) client.ExtensionInventory {
	packages := r.externalPackages()
	signer := r.identity()
	inv := client.ExtensionInventory{
		Revision:  snapshotRevision(packages, signer, r.disabled),
		Signer:    Fingerprint(r.key),
		CanReview: admin && r.hasSigner(),
		Items:     []client.ExtensionInfo{},
	}
	for _, name := range slices.Sorted(maps.Keys(packages)) {
		enabled := r.Enabled(name)
		if admin || enabled {
			inv.Items = append(inv.Items, packages[name].info(enabled))
		}
	}
	if admin {
		r.publishers(&inv)
	}
	return inv
}

func (p *viewerPackage) info(enabled bool) client.ExtensionInfo {
	permissions := make([]client.ExtensionPermission, 0, len(p.Resources))
	for _, res := range p.Resources {
		columns := maps.Clone(res.Columns)
		if p.APIVersion == manifestV1 {
			// Legacy rows derive a status even when the publisher omits both
			// fields. Parentheses cannot collide with a declared column title.
			paths := slices.Collect(maps.Values(columns))
			if !slices.Contains(paths, "status.phase") {
				columns["Status (legacy phase)"] = "status.phase"
			}
			if !slices.Contains(paths, "condition.Ready") {
				columns["Status (legacy readiness)"] = "condition.Ready"
			}
		}
		permissions = append(permissions, client.ExtensionPermission{
			Group: res.Group, Version: res.Version, Resource: res.Resource,
			Kind: res.Kind, Verb: "list", Columns: columns,
		})
	}
	return client.ExtensionInfo{
		Name: p.Name, Version: p.Version, ApiVersion: p.APIVersion,
		Signer: p.signer, Digest: p.digest, Verified: p.signature != "", Enabled: enabled,
		Permissions: permissions,
	}
}

// Revision includes hidden packages and the entire disabled profile. File
// names are loader details; export uses the manifest identity for each key.
func snapshotRevision(packages packageSet, signer string, disabled map[string]bool) string {
	type identity struct{ Name, Digest, SignatureDigest string }
	snapshot := struct {
		Signer   string
		Disabled []string
		Packages []identity
	}{Signer: signer, Disabled: slices.Sorted(maps.Keys(disabled))}
	for _, name := range slices.Sorted(maps.Keys(packages)) {
		p := packages[name]
		snapshot.Packages = append(snapshot.Packages, identity{name, p.digest, digest([]byte(p.signature))})
	}
	data, _ := json.Marshal(snapshot) // Only strings and slices of strings.
	return digest(data)
}

// Review prepares a Git handoff without changing registry or Kubernetes state.
// It assumes the caller has already passed the server's authorization check.
func (r *Registry) Review(req client.ExtensionRequest) (client.ExtensionPlan, error) {
	signer := r.identity()
	if !r.hasSigner() {
		return client.ExtensionPlan{}, reviewError(http.StatusForbidden, "configure a trusted Ed25519 public key before reviewing viewers")
	}
	packages := r.externalPackages()
	if req.Revision == "" {
		return client.ExtensionPlan{}, reviewError(http.StatusBadRequest, "provide the current viewer inventory revision")
	}
	if req.Revision != snapshotRevision(packages, signer, r.disabled) {
		return client.ExtensionPlan{}, reviewError(http.StatusConflict, "the viewer inventory changed; refresh it before reviewing again")
	}
	action, current, candidate, err := r.reviewChange(req, packages)
	if err != nil {
		return client.ExtensionPlan{}, err
	}

	p := client.ExtensionPlan{
		Action: action, Signer: signer,
		Retained: []string{},
		Warnings: []string{
			"Review in Git before rollout. This plan does not change the cluster or grant Kubernetes permissions.",
			"Retain the previous package files and keep the independent trust reference for rollback.",
		},
	}
	var before, after []client.ExtensionPermission
	var name string
	if current != nil {
		p.Signer = current.signer
		name = current.Name
		info := current.info(r.Enabled(name))
		before, p.Current = info.Permissions, &info
	}
	if candidate != nil {
		p.Signer = candidate.signer
		name = candidate.Name
		info := candidate.info(r.Enabled(name))
		after, p.Candidate = info.Permissions, &info
	}
	for _, sibling := range slices.Sorted(maps.Keys(packages)) {
		if sibling != name {
			p.Retained = append(p.Retained, sibling)
		}
	}
	if candidate != nil {
		packages[name] = candidate
	} else {
		delete(packages, name)
		p.Warnings = append(p.Warnings, "Removing the viewer does not delete its underlying resources or remove RBAC.")
	}
	if action == "rollback" {
		p.Warnings = append(p.Warnings, "This package has an older version than the one currently loaded.")
	}
	p.Added, p.Removed = permissionDelta(after, before), permissionDelta(before, after)
	p.Revision = snapshotRevision(packages, signer, r.disabled)
	p.ConfigMap, p.Values, err = exportPackages(packages)
	if err != nil {
		return client.ExtensionPlan{}, err
	}
	return p, nil
}

func (r *Registry) reviewChange(req client.ExtensionRequest, packages packageSet) (action string, current, candidate *viewerPackage, err error) {
	switch req.Action {
	case "remove":
		if req.Manifest != "" || req.Signature != "" || !label.MatchString(req.Name) {
			return "", nil, nil, reviewError(http.StatusBadRequest, "for removal provide only a valid viewer name and revision")
		}
		current = packages[req.Name]
		if current == nil {
			return "", nil, nil, reviewError(http.StatusNotFound, "the viewer is not loaded; refresh the inventory")
		}
		if !r.Enabled(req.Name) {
			return "", nil, nil, reviewError(http.StatusConflict, "keep the viewer disabled. Remove its files and disabled-profile entry together in one Git rollout")
		}
		return "remove", current, nil, nil

	case "review":
		if req.Name != "" || req.Manifest == "" || req.Signature == "" {
			return "", nil, nil, reviewError(http.StatusBadRequest, "provide the exact manifest text and detached signature, without a separate viewer name")
		}
		if len(req.Manifest) > maxManifest {
			return "", nil, nil, reviewError(http.StatusRequestEntityTooLarge, "the manifest must be no more than 64 KiB")
		}
		if len(req.Signature) > maxSignature {
			return "", nil, nil, reviewError(http.StatusRequestEntityTooLarge, "the detached base64 signature must be no more than 256 bytes")
		}
		candidate, err = r.parse([]byte(req.Manifest), req.Signature)
		if err != nil {
			return "", nil, nil, reviewError(http.StatusUnprocessableEntity, err.Error())
		}
		if r.reservedName(candidate.Name) {
			return "", nil, nil, reviewError(http.StatusUnprocessableEntity, "that viewer name is reserved; choose a different name and sign the manifest again")
		}
		current = packages[candidate.Name]
		if current == nil {
			if len(packages) >= maxPackages {
				return "", nil, nil, reviewError(http.StatusRequestEntityTooLarge, "at most 32 external viewers are supported; remove one before installing another")
			}
			return "install", nil, candidate, nil
		}
		if current.digest == candidate.digest {
			// The same manifest may be supplied with different base64 wrapping.
			// Keep the loaded signature bytes so this remains a true no-op.
			return "unchanged", current, current, nil
		}
		action, err = versionAction(current, candidate)
		return action, current, candidate, err

	default:
		return "", nil, nil, reviewError(http.StatusBadRequest, "choose the review or remove action")
	}
}

func reviewError(status int, message string) *APIError {
	return &APIError{StatusCode: status, Message: message}
}

func versionAction(current, candidate *viewerPackage) (string, error) {
	switch {
	case current.Version == "" && candidate.Version == "":
		return "replace", nil
	case current.Version == "":
		return "upgrade", nil
	case candidate.Version == "":
		return "", reviewError(http.StatusConflict, "a versioned viewer cannot be replaced with legacy v1; use a signed v2 package version")
	}
	switch compareVersions(candidate.Version, current.Version) {
	case 1:
		return "upgrade", nil
	case -1:
		return "rollback", nil
	default:
		return "", reviewError(http.StatusConflict, "this version already identifies different bytes; sign the replacement with a new package version")
	}
}

func compareVersions(a, b string) int {
	// Canonical decimal components compare by length, then lexicographically.
	// This works even for valid versions larger than a machine integer.
	left, right := strings.Split(a, "."), strings.Split(b, ".")
	for i, component := range left {
		if order := cmp.Or(cmp.Compare(len(component), len(right[i])), cmp.Compare(component, right[i])); order != 0 {
			return order
		}
	}
	return 0
}

func permissionDelta(proposed, baseline []client.ExtensionPermission) []client.ExtensionPermission {
	out := []client.ExtensionPermission{}
	for _, perm := range proposed {
		i := slices.IndexFunc(baseline, func(prev client.ExtensionPermission) bool {
			return perm.Group == prev.Group && perm.Version == prev.Version &&
				perm.Resource == prev.Resource && perm.Kind == prev.Kind && perm.Verb == prev.Verb
		})
		if i >= 0 {
			perm.Columns = maps.Clone(perm.Columns)
			maps.DeleteFunc(perm.Columns, func(title, path string) bool { return baseline[i].Columns[title] == path })
			if len(perm.Columns) == 0 {
				continue
			}
		}
		out = append(out, perm)
	}
	return out
}

func exportPackages(packages packageSet) (configMap, values string, err error) {
	const maxBundle = 1 << 20
	name := ""
	if len(packages) > 0 {
		data := make(map[string]string, 2*len(packages))
		entriesSize := 0
		for moduleName, pkg := range packages {
			data[moduleName+".json"] = pkg.data
			data[moduleName+".json.sig"] = pkg.signature
			entriesSize += len(pkg.data) + len(pkg.signature)
		}
		if entriesSize > maxBundle {
			return "", "", reviewError(http.StatusRequestEntityTooLarge, "the complete ConfigMap exceeds 1 MiB; use smaller packages or remove a viewer first")
		}
		dataJSON, _ := json.Marshal(data) // Map of strings, with sorted keys.
		name = "clusterdesk-modules-" + digest(dataJSON)[:32]
		immutable := true
		cm := corev1.ConfigMap{
			TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "ConfigMap"},
			ObjectMeta: metav1.ObjectMeta{Name: name},
			Immutable:  &immutable,
			Data:       data,
		}
		encoded, err := json.Marshal(cm)
		if err != nil {
			return "", "", reviewError(http.StatusInternalServerError, "could not encode the reviewed ConfigMap")
		}
		if len(encoded) > maxBundle {
			return "", "", reviewError(http.StatusRequestEntityTooLarge, "the complete ConfigMap export exceeds 1 MiB; use smaller packages or remove a viewer first")
		}
		configMap = string(encoded)
	}
	encoded, _ := json.Marshal(map[string]string{"modulesConfigMap": name})
	return configMap, string(encoded), nil
}
