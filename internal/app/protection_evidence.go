package app

import (
	"context"
	"encoding/json"
	"time"

	"clusterdesk.local/clusterdesk/internal/state"
)

// A decision belongs to one Deployment at one safety boundary. A dry run and
// an apply never share it. Resolve claims lazily so a failed first claim still
// stops subsequent PVC reads. Never hold a transaction across Kubernetes I/O.
type protectionDecision struct {
	db               state.Store
	scope            evidenceScope
	loaded, multiple bool
	claims           verifiedClaims
}

type evidenceScope struct {
	cluster, namespaceUID, workloadUID string
	generation                         int64
}

func (s *Server) protectionFor(namespaceUID, workloadUID string, generation int64, volumeCount int) protectionDecision {
	if s.Desk == nil || s.Cluster == nil || namespaceUID == "" || workloadUID == "" || generation <= 0 {
		return protectionDecision{}
	}
	return protectionDecision{db: s.Desk.db, multiple: volumeCount > 1, scope: evidenceScope{s.Cluster.Base, namespaceUID, workloadUID, generation}}
}

func (d *protectionDecision) verified(ctx context.Context, uid string) bool {
	if uid == "" || d.db == nil || ctx.Err() != nil {
		return false
	}
	if !d.loaded {
		d.loaded = true
		d.claims = readVerifiedClaims(ctx, d.db, d.scope, protectionNow(), uid, d.multiple)
	}
	return d.claims.first == uid || d.claims.others[uid]
}

// Single-claim checks need no map. For multi-volume decisions the remaining
// UIDs are private to this scope, bounded by the journal's admission limit.
type verifiedClaims struct {
	first  string
	others map[string]bool
}

type evidenceRead struct {
	ctx      context.Context
	scope    evidenceScope
	now      time.Time
	first    string
	multiple bool
	result   verifiedClaims
}

func readVerifiedClaims(ctx context.Context, db state.Store, scope evidenceScope, now time.Time, first string, multiple bool) verifiedClaims {
	read := evidenceRead{ctx: ctx, scope: scope, now: now, first: first, multiple: multiple}
	err := db.View(func(tx state.Tx) error { return tx.EachPrefix(state.Meta, protectionPrefix, read.visit) })
	if err != nil || ctx.Err() != nil {
		return verifiedClaims{}
	}
	return read.result
}

func (r *evidenceRead) visit(_ string, b []byte) error {
	if err := r.ctx.Err(); err != nil {
		return err
	}
	var rec protectionRecord
	if json.Unmarshal(b, &rec) != nil || rec.Manifest.Claim == nil {
		return nil
	}
	uid := rec.Manifest.Claim.UID
	if uid == "" || (uid != r.first && !r.multiple) || !r.scope.eligible(&rec, r.now) {
		return nil
	}
	if uid == r.first {
		r.result.first = uid
	} else {
		if r.result.others == nil {
			r.result.others = make(map[string]bool)
		}
		r.result.others[uid] = true
	}
	return nil
}

func (s evidenceScope) eligible(rec *protectionRecord, now time.Time) bool {
	if rec.Scope.Cluster != s.cluster || rec.Scope.NamespaceUID != s.namespaceUID || rec.Manifest.Workload.UID != s.workloadUID || rec.SourceGeneration != s.generation {
		return false
	}
	if rec.Manifest.Claim == nil || rec.Request.Action != "restore" || rec.State != "complete" || !rec.Bytes.valid() || rec.RehearsalPodUID == "" {
		return false
	}
	return !rec.PointAt.IsZero() && !rec.PointAt.After(rec.Finished) && now.Sub(rec.PointAt) <= protectionEvidenceAge &&
		!rec.Finished.After(now) && now.Sub(rec.Finished) <= protectionEvidenceAge
}
