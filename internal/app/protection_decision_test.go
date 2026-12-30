package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/internal/state"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	typedcore "k8s.io/client-go/kubernetes/typed/core/v1"
)

type countedJournal struct {
	state.Store
	reads, scans, visits int
	fail                 bool
}
type countedReceipts struct {
	state.Tx
	counts *countedJournal
}

func (d *countedJournal) View(f func(state.Tx) error) error {
	d.reads++
	err := d.Store.View(func(tx state.Tx) error { return f(countedReceipts{tx, d}) })
	if d.fail {
		return errors.New("discard incomplete result")
	}
	return err
}
func (t countedReceipts) EachPrefix(bucket, prefix string, visit func(string, []byte) error) error {
	t.counts.scans++
	return t.Tx.EachPrefix(bucket, prefix, func(k string, row []byte) error { t.counts.visits++; return visit(k, row) })
}

type evidenceCore struct {
	typedcore.CoreV1Interface
	claims *evidencePVCs
}
type evidencePVCs struct {
	typedcore.PersistentVolumeClaimInterface
	reads int
}

func (c evidenceCore) PersistentVolumeClaims(string) typedcore.PersistentVolumeClaimInterface {
	return c.claims
}
func (c *evidencePVCs) Get(_ context.Context, name string, _ meta.GetOptions) (*core.PersistentVolumeClaim, error) {
	c.reads++
	return &core.PersistentVolumeClaim{ObjectMeta: meta.ObjectMeta{Namespace: "lab", Name: name, ResourceVersion: "1", UID: types.UID(name)}}, nil
}

func TestImageDecisionReadsOnce(t *testing.T) {
	s, ids := receiptFixture(t)
	db := &countedJournal{Store: s.Desk.db}
	s.Desk.db = db
	pvcs := &evidencePVCs{}
	q := imageUpdateSession{workloadRequest: workloadRequest{ctx: t.Context(), ns: "lab"}, imageUpdateEngine: &imageUpdateEngine{server: s}, core: evidenceCore{claims: pvcs}, namespaceID: "ns"}
	dep := &apps.Deployment{ObjectMeta: meta.ObjectMeta{UID: "work"}}
	for _, n := range []int{0, 1, 8, 32} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			db.reads, db.scans, db.visits, pvcs.reads = 0, 0, 0, 0
			dep.Spec.Template.Spec.Volumes = nil
			for _, id := range ids[:n] {
				dep.Spec.Template.Spec.Volumes = append(dep.Spec.Template.Spec.Volumes, core.Volume{VolumeSource: core.VolumeSource{PersistentVolumeClaim: &core.PersistentVolumeClaimVolumeSource{ClaimName: id}}})
			}
			if err := q.updateDataRecovery(dep, 8); err != nil {
				t.Fatal(err)
			}
			want := min(n, 1)
			if db.reads != want || db.scans != want || db.visits != 256*want || pvcs.reads != n {
				t.Fatalf("claims=%d views=%d scans=%d visits=%d PVC reads=%d", n, db.reads, db.scans, db.visits, pvcs.reads)
			}
		})
	}
	// Applying after a successful review must see expired evidence, even when
	// another claim on that workload is still eligible.
	rec := evidenceRecord(time.Now().Add(-8*24*time.Hour), ids[0])
	raw, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Update(func(tx state.Tx) error { return tx.Put(state.Meta, protectionPrefix+fmt.Sprintf("%032x", 0), raw) }); err != nil {
		t.Fatal(err)
	}
	pvcs.reads = 0
	if q.updateDataRecovery(dep, 8) == nil || pvcs.reads != 1 {
		t.Fatalf("stale evidence or extra requests, reads=%d", pvcs.reads)
	}
}
