package app

import (
	"encoding/json"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/state"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const configEditPrefix = "config-edit/"

type configEditObservation struct {
	Version string
	At      time.Time
}

func (s *Server) configEditKey(ns, kind, name, uid string) string {
	return configEditPrefix + setupDigest([]string{s.Cluster.Base, ns, kind, name, uid})
}

// Store only the observed identity and revision of a completed console edit.
// Keep Secret contents and arbitrary metadata out of this journal.
func (s *Server) rememberConfigEdit(ns, kind, name, uid string, before, after *u.Unstructured) {
	if s.Desk == nil || s.Desk.db == nil || s.Desk.path == "" || configKindResource(kind) == "" ||
		before == nil || after == nil || !rolloutIdentity(after, ns, name) || string(after.GetUID()) != uid ||
		after.GetKind() != kind || after.GetAPIVersion() != "v1" || before.GetResourceVersion() == after.GetResourceVersion() {
		return
	}
	key := s.configEditKey(ns, kind, name, uid)
	row := configEditObservation{Version: after.GetResourceVersion(), At: time.Now().UTC()}
	_ = s.Desk.db.Update(func(tx state.Tx) error {
		if tx.Get(state.Meta, key) == nil {
			count, remove, oldest := 0, "", time.Time{}
			if err := tx.EachPrefix(state.Meta, configEditPrefix, func(k string, b []byte) error {
				count++
				var old configEditObservation
				if json.Unmarshal(b, &old) == nil && (remove == "" || old.At.Before(oldest)) {
					remove, oldest = k, old.At
				}
				return nil
			}); err != nil {
				return err
			}
			if count >= 256 {
				if remove == "" {
					return nil
				}
				if err := tx.Delete(state.Meta, remove); err != nil {
					return err
				}
			}
		}
		return putRecord(tx, state.Meta, key, row)
	})
}

func (s *Server) configEditTime(ns string, ref client.ConfigReference) string {
	if ref.State != "present" || s.Desk == nil || s.Desk.db == nil || s.Desk.path == "" {
		return ""
	}
	var row configEditObservation
	err := s.Desk.db.View(func(tx state.Tx) error {
		return json.Unmarshal(tx.Get(state.Meta, s.configEditKey(ns, ref.Kind, ref.Name, ref.UID)), &row)
	})
	if err != nil || row.Version != ref.ResourceVersion {
		return ""
	}
	return row.At.Format(time.RFC3339Nano)
}
