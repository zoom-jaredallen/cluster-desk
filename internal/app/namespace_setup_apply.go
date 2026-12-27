package app

import (
	"crypto/hmac"
	"maps"
	"time"
)

func (q *setupSession) expected(op setupOperation) bool {
	if q.rec.Before == nil {
		return true
	}
	if done, ok := q.rec.Verified[op.kind]; ok {
		// ResourceQuota.status updates advance the resourceVersion. Keep the
		// confirmed UID and full spec immutable, even across controller updates.
		return op.before.UID == done.UID && op.before.Spec == done.Spec && op.before.Marker == done.Marker
	}
	before, ok := q.rec.Before[op.kind]
	if !ok {
		return false
	}
	if before == op.before {
		return true
	}
	// A write may have committed before the API connection or process died.
	// A matching spec alone does not prove that this request wrote it.
	return op.before.Marker == setupDigest(q.marker()) && !op.pending && op.before.Spec == q.rec.Target[op.kind] &&
		(before.UID == "" || before.UID == op.before.UID)
}

func (q *setupSession) admit() error {
	for _, op := range q.ops {
		if !op.pending {
			continue
		}
		if _, err := op.run(true); err != nil {
			q.step(op.kind, "blocked", "Request permission to create or patch this policy and check its admission rules.")
			if op.kind == "Namespace" {
				q.step(op.kind, "blocked", "Check namespace creation access and admission rules.")
			}
			return err
		}
	}
	return nil
}

func (q *setupSession) start() error {
	rec := &q.rec
	if rec.Created == 0 {
		if prior, _ := q.load(q.in.RequestId, rec.Scope); prior.Created != 0 {
			return storageStaleReview
		}
		rec.Created = time.Now().Unix()
	}
	if q.in.UID != "" && (rec.Before == nil || q.rollback && !rec.Restoring) {
		rec.Intent = q.in
		rec.Before = map[string]setupSnapshot{}
		rec.Target = map[string]string{}
		rec.Verified = map[string]setupSnapshot{}
		rec.Restoring = q.rollback
		if !q.rollback {
			// Only offer restoration when every changed field has a prior owned
			// value. A fresh policy never implies permission to remove it.
			rec.Previous = map[string]string{}
			for _, row := range q.out.Rows {
				if row.Proposed == row.Configured {
					continue
				}
				if row.Configured == "" {
					rec.Previous = nil
					break
				}
				rec.Previous[row.Key] = row.Configured
			}
		}
		for _, op := range q.ops {
			rec.Before[op.kind] = op.before
			rec.Target[op.kind] = op.desired
		}
	}
	for _, op := range q.ops {
		if !op.pending {
			rec.Verified[op.kind] = op.before
		}
	}
	rec.Complete = false
	return q.save(rec)
}

func (q *setupSession) apply(token string) error {
	if err := q.admit(); err != nil {
		return err
	}
	if err := q.resolve(); err != nil {
		return err
	}
	if !hmac.Equal([]byte(token), []byte(q.token())) || q.out.State != "create" && q.out.State != "review" {
		return storageStaleReview
	}
	if err := q.start(); err != nil {
		return err
	}
	baseline := maps.Clone(q.versions)
	for _, op := range q.ops {
		if !op.pending {
			continue
		}
		p, err := q.currentProfile()
		if err != nil || setupDigest(p) != q.rec.Profile || time.Now().Unix() >= int64(q.expires) {
			return storageStaleReview
		}
		got, err := op.run(false)
		if err != nil {
			if storageReadState(err, false) == "denied" {
				q.stop(op.kind, "incomplete", "Kubernetes denied this step. Request approval before reviewing the remaining steps.")
			} else {
				q.stop(op.kind, "unconfirmed", "Kubernetes did not confirm this write. Check the setup record before retrying.")
			}
			return nil
		}
		if op.kind == "Namespace" {
			q.out.UID = string(got.GetUID())
			q.rec.Intent.UID = q.out.UID
			if err := q.save(&q.rec); err != nil {
				return err
			}
			q.out.State, q.out.Message = "created", "Namespace created. Review policies in the new namespace before applying them."
			q.step("Namespace", "verified", "Namespace created without granting workload access.")
			if !q.server.policyWritable(q.r, q.in.Namespace) {
				q.stop(policyQuota, "incomplete", "Namespace created. Request workload enrolment and policy permissions before continuing.")
			}
			return nil
		}
		q.rec.Verified[op.kind] = setupSnapshot{UID: string(got.GetUID()), Revision: got.GetResourceVersion(), Spec: op.desired, Marker: setupDigest(q.marker())}
		if err := q.save(&q.rec); err != nil {
			return err
		}
		if err := q.resolve(); err != nil {
			return err
		}
		if q.out.State != "review" && q.out.State != "verified" && q.out.State != "restored" {
			return nil
		}
		// Only a quota status update is expected between these two writes.
		// Every other reviewed sibling, class and namespace must still match.
		if op.kind == policyQuota && q.out.State == "review" {
			delete(baseline, "quota/"+setupName)
			next := maps.Clone(q.versions)
			delete(next, "quota/"+setupName)
			if !maps.Equal(baseline, next) {
				q.stop(policyRange, "drift", "A reviewed dependency changed after quota creation. Compare the namespace again.")
				return nil
			}
		}
	}
	if q.out.State != "verified" && q.out.State != "restored" {
		return storageStaleReview
	}
	q.rec.Complete = true
	q.out.CanRollback = q.rec.canRollback()
	return q.save(&q.rec)
}
