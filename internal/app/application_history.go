package app

import (
	"encoding/json"
	"errors"
	"strings"

	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
)

const applicationLookup = "index/installations"

type applicationRelease struct {
	scope applicationScope
	name  string
}

var applicationIndex = state.PrefixIndex{
	Bucket: state.Meta, Prefix: applicationPrefix, Derived: applicationLookup, Change: changeApplicationIndex,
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

// A viewer prefix covers all namespaces. Narrowing it to a full scope
// includes the namespace UID, so a replacement cannot inherit old releases.
// Length-independent digests keep variable actor and release names out of keys.
func currentPrefix(scope applicationScope, name string) string {
	raw, _ := json.Marshal(scope.viewer())
	prefix := "current/" + deskDigest(raw) + "/"
	if scope.Namespace != "" {
		raw, _ = json.Marshal(scope)
		prefix += deskDigest(raw) + "/"
	}
	if name != "" {
		prefix += deskDigest([]byte(name)) + "/"
	}
	return prefix
}

type applicationKeys struct {
	id, current, fault string
}

func journalKeys(key string, raw []byte) applicationKeys {
	if raw == nil {
		return applicationKeys{}
	}
	rec, err := decodeApplication(key, raw)
	if err != nil {
		return applicationKeys{fault: "invalid/record/" + deskDigest([]byte(key))}
	}
	keys := applicationKeys{id: "id/" + rec.Operation.Id + "/" + key}
	if rec.Operation.State != "superseded" {
		keys.current = currentPrefix(rec.Scope, rec.Operation.Name) + key
	}
	return keys
}

// Include the primary key in every membership. Never overwrite a conflicting
// record. The launcher must see every candidate for an ambiguous release.
func changeApplicationIndex(tx state.Tx, key string, before, after []byte) error {
	old, next := journalKeys(key, before), journalKeys(key, after)
	if old == next {
		return nil // An observation changed no indexed identity.
	}
	change := func(from, to string) error {
		if from == to {
			return nil
		}
		if from != "" {
			if err := tx.Delete(applicationLookup, from); err != nil {
				return err
			}
		}
		if to != "" {
			return tx.Put(applicationLookup, to, []byte{})
		}
		return nil
	}
	if err := change(old.fault, next.fault); err != nil {
		return err
	}
	if err := change(old.current, next.current); err != nil {
		return err
	}
	if old.id == next.id {
		return nil
	}
	if err := change(old.id, next.id); err != nil {
		return err
	}
	for _, member := range []string{old.id, next.id} {
		if member != "" {
			if err := updateDuplicateID(tx, strings.TrimSuffix(member, key)); err != nil {
				return err
			}
		}
	}
	return nil
}

// Duplicate operation IDs invalidate the journal even across actor scopes.
// Stop after two candidates, including when repairing a corrupt store.
func updateDuplicateID(tx state.Tx, prefix string) error {
	seen := false
	duplicate := errors.New("duplicate operation")
	err := tx.EachPrefix(applicationLookup, prefix, func(string, []byte) error {
		if seen {
			return duplicate
		}
		seen = true
		return nil
	})
	if err == duplicate {
		return tx.Put(applicationLookup, "invalid/"+prefix, []byte{})
	}
	if err != nil {
		return err
	}
	return tx.Delete(applicationLookup, "invalid/"+prefix)
}

func readApplications(db state.Store, scope applicationScope, name, id string) ([]applicationRecord, error) {
	return lookupApplications(db, scope, name, id, false, nil)
}

func currentApplications(db state.Store, scope applicationScope, include func(applicationRecord) bool) ([]applicationRecord, error) {
	return lookupApplications(db, scope.viewer(), "", "", true, include)
}

func lookupApplications(db state.Store, scope applicationScope, name, id string, allNamespaces bool, include func(applicationRecord) bool) ([]applicationRecord, error) {
	var rows []applicationRecord
	indexed := applicationIndex.Active(db)
	err := db.View(func(tx state.Tx) error {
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
			if indexed && !allNamespaces && rec.Operation.State != "superseded" {
				release := currentPrefix(rec.Scope, rec.Operation.Name)
				if err := tx.EachPrefix(applicationLookup, release, func(candidate string, _ []byte) error {
					if candidate != release+key {
						return kube.E(503, "Ambiguous installation release")
					}
					return nil
				}); err != nil {
					return err
				}
			}
			if include == nil || include(rec) {
				rows = append(rows, rec)
			}
			return nil
		}
		if !indexed {
			// An old writer may have changed primary rows without their index.
			if err := tx.EachPrefix(state.Meta, applicationPrefix, visit); err != nil {
				return err
			}
			return validateScannedApplications(tx, rows, allNamespaces)
		}
		if err := tx.EachPrefix(applicationLookup, "invalid/", func(string, []byte) error {
			return kube.E(503, "Installation records unavailable")
		}); err != nil {
			return err
		}
		prefix := "id/" + id + "/"
		if id == "" {
			prefix = currentPrefix(scope, name)
		}
		return tx.EachPrefix(applicationLookup, prefix, func(indexKey string, _ []byte) error {
			start := strings.LastIndex(indexKey, applicationPrefix)
			if start < 0 {
				return kube.E(503, "Invalid installation index")
			}
			key := indexKey[start:]
			return visit(key, tx.Get(state.Meta, key))
		})
	})
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// A filter can hide the second occurrence of an operation ID or release.
// For unwrapped stores check the selected identities against all records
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
