package app

import (
	"encoding/json"

	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
)

// Cache only the primary keys. The journal, including idempotency keys and
// dispatch fences, stays compatible with older binaries. Beyond this bound
// use a validating scan, never an incomplete index.
const maxIndexedApplications = 16384

type applicationRelease struct {
	scope applicationScope
	name  string
}
type applicationKeys struct {
	byID     map[string]string
	releases map[applicationRelease]string
	current  map[applicationScope][]string
}

var applicationIndex = state.PrefixIndex[*applicationKeys]{
	Bucket: state.Meta, Prefix: applicationPrefix, Build: indexApplications,
}

func (s applicationScope) viewer() applicationScope {
	return applicationScope{Cluster: s.Cluster, Actor: s.Actor, Mode: s.Mode}
}

func decodeApplication(key string, raw []byte) (applicationRecord, error) {
	var rec applicationRecord
	if json.Unmarshal(raw, &rec) != nil || applicationPrefix+rec.Key != key ||
		!qualificationDigest.MatchString(rec.Key) || !qualificationDigest.MatchString(rec.Request) ||
		len(rec.Operation.Id) != 32 || !batchID.MatchString(rec.Operation.Id) ||
		rec.Operation.Namespace != rec.Scope.Namespace || rec.Operation.Name == "" ||
		rec.Scope.Namespace == "" || rec.Scope.NamespaceUID == "" || rec.Scope.Cluster == "" || rec.Scope.Actor == "" || rec.Scope.Mode == "" {
		return applicationRecord{}, kube.E(503, "Installation records unavailable")
	}
	return rec, nil
}

func indexApplications(tx state.Tx) (*applicationKeys, error) {
	idx := &applicationKeys{map[string]string{}, map[applicationRelease]string{}, map[applicationScope][]string{}}
	err := tx.EachPrefix(state.Meta, applicationPrefix, func(key string, raw []byte) error {
		if idx == nil {
			return nil
		}
		if len(idx.byID) == maxIndexedApplications {
			idx = nil
			return nil
		}
		rec, err := decodeApplication(key, raw)
		if err != nil {
			return err
		}
		if idx.byID[rec.Operation.Id] != "" {
			return kube.E(503, "Ambiguous installation operation")
		}
		idx.byID[rec.Operation.Id] = key
		if rec.Operation.State != "superseded" {
			release := applicationRelease{rec.Scope, rec.Operation.Name}
			// Keep all candidates for inventory. The launcher must see conflicts
			// so it can suppress only the ambiguous route.
			if _, exists := idx.releases[release]; exists {
				idx.releases[release] = ""
			} else {
				idx.releases[release] = key
			}
			for _, scope := range []applicationScope{rec.Scope, rec.Scope.viewer()} {
				idx.current[scope] = append(idx.current[scope], key)
			}
		}
		return nil
	})
	return idx, err
}

func readApplications(db state.Store, scope applicationScope, name, id string) ([]applicationRecord, error) {
	return lookupApplications(db, scope, name, id, false, nil)
}

func currentApplications(db state.Store, scope applicationScope, include func(applicationRecord) bool) ([]applicationRecord, error) {
	return lookupApplications(db, scope.viewer(), "", "", true, include)
}

func lookupApplications(db state.Store, scope applicationScope, name, id string, allNamespaces bool, include func(applicationRecord) bool) ([]applicationRecord, error) {
	var rows []applicationRecord
	err := applicationIndex.View(db, func(tx state.Tx, idx *applicationKeys) error {
		visit := func(key string, raw []byte) error {
			rec, err := decodeApplication(key, raw)
			if err != nil {
				return err
			}
			actual := rec.Scope
			if allNamespaces {
				actual = actual.viewer()
			}
			if actual != scope || name != "" && rec.Operation.Name != name ||
				id != "" && rec.Operation.Id != id || id == "" && rec.Operation.State == "superseded" {
				return nil
			}
			if idx != nil && !allNamespaces && rec.Operation.State != "superseded" &&
				idx.releases[applicationRelease{rec.Scope, rec.Operation.Name}] != key {
				return kube.E(503, "Ambiguous installation release")
			}
			if include == nil || include(rec) {
				rows = append(rows, rec)
			}
			return nil
		}
		if idx == nil {
			// Oversize journals still validate matching records and reject
			// ambiguous results. Retain no keys between these scans.
			if err := tx.EachPrefix(state.Meta, applicationPrefix, visit); err != nil {
				return err
			}
			return validateScannedApplications(tx, rows, allNamespaces)
		}
		keys := idx.current[scope]
		if id != "" {
			keys = []string{idx.byID[id]}
		} else if name != "" {
			key, found := idx.releases[applicationRelease{scope, name}]
			if found && key == "" {
				return kube.E(503, "Ambiguous installation release")
			}
			keys = []string{key}
		}
		rows = make([]applicationRecord, 0, min(len(keys), 32))
		for _, key := range keys {
			if key != "" {
				if err := visit(key, tx.Get(state.Meta, key)); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// A filter can hide the second occurrence of an operation ID or release.
// For oversized journals check the selected identities against all records
// without building a map of the entire history.
func validateScannedApplications(tx state.Tx, rows []applicationRecord, allNamespaces bool) error {
	if len(rows) == 0 {
		return nil
	}
	ids := make(map[string]string, len(rows))
	releases := map[applicationRelease]string{}
	for _, rec := range rows {
		ids[rec.Operation.Id] = rec.Key
		if !allNamespaces && rec.Operation.State != "superseded" {
			releases[applicationRelease{rec.Scope, rec.Operation.Name}] = rec.Key
		}
	}
	return tx.EachPrefix(state.Meta, applicationPrefix, func(key string, raw []byte) error {
		rec, err := decodeApplication(key, raw)
		if err != nil {
			return err
		}
		if expected, ok := ids[rec.Operation.Id]; ok && expected != rec.Key {
			return kube.E(503, "Ambiguous installation operation")
		}
		expected, ok := releases[applicationRelease{rec.Scope, rec.Operation.Name}]
		if ok && rec.Operation.State != "superseded" && expected != rec.Key {
			return kube.E(503, "Ambiguous installation release")
		}
		return nil
	})
}
