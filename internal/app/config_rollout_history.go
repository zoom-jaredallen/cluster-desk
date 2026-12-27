package app

import (
	"encoding/json"
	"maps"
	"net/http"
	"os"
	"slices"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const (
	configHistoryOptIn  = "clusterdesk.local/retain-config-history"
	configHistoryPrefix = "config-map-revision/"
)

func configHistoryAllowed(value *u.Unstructured) bool {
	return value != nil && value.GetKind() == "ConfigMap" && value.GetAPIVersion() == "v1" &&
		value.GetAnnotations()[configHistoryOptIn] == "true" && value.GetLabels()[ownerKey] == "true" &&
		protectedWorkload(value) == "" && len(value.GetOwnerReferences()) == 0
}

func configHistoryKey(s *Server, value *u.Unstructured) string {
	return configHistoryPrefix + setupDigest([]string{s.Cluster.Base, value.GetNamespace(), value.GetName(), string(value.GetUID())}) + "/"
}

func configHistoryChanges(before, after *u.Unstructured) []client.ConfigMapRevisionValue {
	original, _, oldErr := u.NestedStringMap(before.Object, "data")
	current, _, newErr := u.NestedStringMap(after.Object, "data")
	if oldErr != nil || newErr != nil {
		return nil
	}
	keys := map[string]bool{}
	for k := range original {
		keys[k] = true
	}
	for k := range current {
		keys[k] = true
	}
	changes := []client.ConfigMapRevisionValue{}
	for _, k := range slices.Sorted(maps.Keys(keys)) {
		oldValue, had := original[k]
		newValue, has := current[k]
		if had == has && oldValue == newValue {
			continue
		}
		row := client.ConfigMapRevisionValue{Key: k}
		if had {
			row.Before = &oldValue
		}
		if has {
			row.After = &newValue
		}
		changes = append(changes, row)
	}
	return changes
}

func (s *Server) rememberConfigMapRevision(before, after *u.Unstructured) {
	if os.Getenv("CLUSTERDESK_CONFIGMAP_HISTORY") != "true" || s.Desk == nil || s.Desk.db == nil || s.Desk.path == "" ||
		!configHistoryAllowed(before) || !configHistoryAllowed(after) || before.GetUID() != after.GetUID() ||
		!rolloutIdentity(after, before.GetNamespace(), before.GetName()) || before.GetResourceVersion() == after.GetResourceVersion() {
		return
	}
	changes := configHistoryChanges(before, after)
	if len(changes) == 0 {
		return
	}
	now := time.Now().UTC()
	rec := client.ConfigMapRevision{Before: before.GetResourceVersion(), After: after.GetResourceVersion(), At: now.Format(time.RFC3339Nano), Changes: changes}
	raw, err := json.Marshal(rec)
	if err != nil || len(raw) > 8<<10 {
		return
	}
	prefix := configHistoryKey(s, after)
	key := prefix + setupDigest(rec.After)
	// Record only confirmed edits. The Kubernetes patch has succeeded even if
	// the optional history store cannot be updated.
	_ = s.Desk.db.Update(func(tx state.Tx) error {
		var oldest, localOldest string
		var oldestAt, localAt time.Time
		var total, local int
		if err := tx.EachPrefix(state.Meta, configHistoryPrefix, func(k string, b []byte) error {
			total++
			var row client.ConfigMapRevision
			if json.Unmarshal(b, &row) != nil {
				return nil
			}
			at, _ := time.Parse(time.RFC3339Nano, row.At)
			if oldest == "" || at.Before(oldestAt) {
				oldest, oldestAt = k, at
			}
			if len(k) >= len(prefix) && k[:len(prefix)] == prefix {
				local++
				if localOldest == "" || at.Before(localAt) {
					localOldest, localAt = k, at
				}
			}
			return nil
		}); err != nil {
			return err
		}
		switch {
		case local >= 8 && localOldest != "":
			if err := tx.Delete(state.Meta, localOldest); err != nil {
				return err
			}
		case total >= 128 && oldest != "":
			if err := tx.Delete(state.Meta, oldest); err != nil {
				return err
			}
		}
		return tx.Put(state.Meta, key, raw)
	})
}

func (s *Server) configMapRevisions(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	ns := r.PathValue("ns")
	if _, err := s.operationsAccess(r, ns); err != nil {
		return err
	}
	if os.Getenv("CLUSTERDESK_CONFIGMAP_HISTORY") != "true" || s.Desk == nil || s.Desk.db == nil || s.Desk.path == "" ||
		s.Mode == "managed" && s.principal(r).role != "administrator" {
		return kube.E(403, "ConfigMap revision comparisons are unavailable for this scope.")
	}
	name, uid := r.URL.Query().Get("name"), r.URL.Query().Get("uid")
	if !kube.Name(name) || uid == "" || len(uid) > 128 {
		return kube.E(400, "Choose a ConfigMap by name and UID.")
	}
	k := kube.NewClients(s.Cluster.Base, h)
	ref := readConfigReference(r.Context(), k, ns, "ConfigMap", name)
	if ref.State != "present" || ref.UID != uid {
		return kube.E(404, "No revision comparisons are available for this ConfigMap.")
	}
	d, err := k.Dynamic()
	if err != nil {
		return kube.E(503, "ConfigMap verification is unavailable.")
	}
	// Authorization to read the live ConfigMap is required again before
	// historical values can be shown.
	live, err := d.Resource(core.SchemeGroupVersion.WithResource("configmaps")).Namespace(ns).Get(r.Context(), name, meta.GetOptions{})
	if err != nil {
		return rolloutReadError(err, "Could not verify ConfigMap access.")
	}
	if !configHistoryAllowed(live) || !rolloutIdentity(live, ns, name) || string(live.GetUID()) != uid || live.GetResourceVersion() != ref.ResourceVersion {
		return kube.E(404, "No revision comparisons are available for this ConfigMap.")
	}
	out := client.ConfigMapRevisionReport{Name: name, UID: uid, Revisions: []client.ConfigMapRevision{}}
	err = s.Desk.db.View(func(tx state.Tx) error {
		return tx.EachPrefix(state.Meta, configHistoryKey(s, live), func(_ string, b []byte) error {
			var row client.ConfigMapRevision
			if json.Unmarshal(b, &row) == nil && len(out.Revisions) < 8 {
				out.Revisions = append(out.Revisions, row)
			}
			return nil
		})
	})
	if err != nil {
		return storeError(err)
	}
	slices.SortFunc(out.Revisions, func(a, b client.ConfigMapRevision) int {
		aa, _ := time.Parse(time.RFC3339Nano, a.At)
		bb, _ := time.Parse(time.RFC3339Nano, b.At)
		return bb.Compare(aa)
	})
	output(w, 200, out)
	return nil
}
