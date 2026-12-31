package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
)

// Every name is relative to the installation's fixed prefix. Writes are
// create-only. Reads and deletes must match the observed object version.
type remoteObject struct {
	Tag      string
	Modified time.Time
	Size     int64
}

type remoteInventory map[string]remoteObject

type archiveBucket interface {
	// List transfers a fresh, complete inventory to the caller. The previous
	// ownership count is a sizing hint only. On failure no page is usable.
	List(ctx context.Context, owned int) (remoteInventory, error)
	Put(context.Context, string, []byte) (string, error)
	Get(context.Context, string, string) ([]byte, error)
	Delete(context.Context, string, string) error
}

var (
	errRemoteInventoryLimit = errors.New("Remote inventory exceeds 100 pages. Retention and verification are paused. Reduce the object count in the dedicated prefix.")
	errRemoteExists         = errors.New("remote archive already exists")
)

// Limit changes independently of the five-minute reconciliation deadline.
const remoteBatch = 100

type remoteStore struct {
	bucket          archiveBucket
	destination, id string
	wake            chan struct{}
	mu              sync.Mutex
	active          atomic.Bool
	summary         atomic.Pointer[remoteSummary]
	backfillFrom    string // in-memory scheduling hint, protected by mu
}
type remoteJournal struct {
	Status      client.RemoteStatus
	Owned       map[string]string
	Tags        map[string]string
	VerifiedTag string
	receipts    []string // temporary metadata keys folded into Owned at the end of this pass
}

func validRemotePolicy(p client.RemotePolicy) bool {
	return p.RetentionDays >= 1 && p.RetentionDays <= 3650 && p.VerifyDays >= 1 && p.VerifyDays <= 90
}
func (d *Desk) enableRemote(bucket archiveBucket, destination string, days, verify int) error {
	p := client.RemotePolicy{Revision: deskID(), RetentionDays: days, VerifyDays: verify}
	if d.path == "" || d.keyFile == "" || !validRemotePolicy(p) {
		return errors.New("remote backups require persistent storage, a recovery key and valid retention and verification intervals")
	}
	r := &remoteStore{bucket: bucket, destination: destination, id: "remote-" + deskDigest([]byte(destination)), wake: make(chan struct{}, 1)}
	err := d.db.Update(func(tx state.Tx) error {
		if tx.Get(state.Meta, r.id) != nil {
			return nil
		}
		return putRecord(tx, state.Meta, r.id, remoteJournal{Status: client.RemoteStatus{Policy: p, Backups: []client.DeskBackup{}}, Owned: map[string]string{}, Tags: map[string]string{}})
	})
	if err == nil {
		d.remote = r
	}
	return err
}
func readRemoteJournal(raw []byte) (remoteJournal, error) {
	var j remoteJournal
	if err := json.Unmarshal(raw, &j); err != nil {
		return remoteJournal{}, err
	}
	if j.Owned == nil {
		return remoteJournal{}, state.ErrArchive
	}
	return j, nil
}

// Only the full journal can confer upload, retention or download authority.
func (d *Desk) journal() (j remoteJournal, err error) {
	err = d.db.View(func(tx state.Tx) error {
		var e error
		j, e = readRemoteJournal(tx.Get(state.Meta, d.remote.id))
		if e != nil {
			return e
		}
		return d.uploadReceipts(tx, &j)
	})
	return
}

// Interrupted uploads do not change the last committed verification status.
// Validate receipts on both paths, but fold them only into an ownership read.
func (d *Desk) uploadReceipts(tx state.Tx, j *remoteJournal) error {
	prefix := d.remote.id + "/receipt/"
	return tx.EachPrefix(state.Meta, prefix, func(k string, value []byte) error {
		name := strings.TrimPrefix(k, prefix)
		if !backupName.MatchString(name) || len(value) == 0 {
			return state.ErrArchive
		}
		if j != nil {
			j.Owned[name] = string(value)
			j.receipts = append(j.receipts, k)
		}
		return nil
	})
}

// Persist each acknowledgement immediately without encoding the accumulated
// ownership map for every object. Like the journal, these keys stay out of backups.
func (d *Desk) recordUpload(j *remoteJournal, name, tag string) error {
	key := d.remote.id + "/receipt/" + name
	if err := d.db.Update(func(tx state.Tx) error {
		return tx.Put(state.Meta, key, []byte(tag))
	}); err != nil {
		return err
	}
	j.Owned[name] = tag
	j.receipts = append(j.receipts, key)
	return nil
}

func (d *Desk) writeJournal(j remoteJournal) error {
	return d.db.Update(func(tx state.Tx) error {
		if err := putRecord(tx, state.Meta, d.remote.id, j); err != nil {
			return err
		}
		for _, key := range j.receipts {
			if err := tx.Delete(state.Meta, key); err != nil {
				return err
			}
		}
		return nil
	})
}

// Status and ownership are already committed in the same record. Match its
// exact bytes inside the read transaction, including after rollback or reopen.
// Keep one immutable display projection per destination, never the ownership
// maps or a slice of bbolt memory. A concurrent older read can only cause a miss.
type remoteSummary struct {
	revision [sha256.Size]byte
	status   client.RemoteStatus
}

func (d *Desk) remoteStatus() (*client.RemoteStatus, error) {
	r := d.remote
	if r == nil {
		return nil, nil
	}
	var status client.RemoteStatus
	err := d.db.View(func(tx state.Tx) error {
		raw := tx.Get(state.Meta, r.id)
		rev := sha256.Sum256(raw)
		summary := r.summary.Load()
		if summary == nil || summary.revision != rev {
			view, err := readRemoteDisplay(raw)
			if err != nil {
				return err
			}
			summary = &remoteSummary{revision: rev, status: view}
			r.summary.Store(summary)
		}
		status = summary.status
		return d.uploadReceipts(tx, nil)
	})
	if err != nil {
		return nil, err
	}
	status.Backups = slices.Clone(status.Backups)
	status.Destination = r.destination
	status.Busy = r.active.Load() || status.Busy
	return &status, nil
}

func (d *Desk) notifyRemote() {
	if d.remote != nil {
		select {
		case d.remote.wake <- struct{}{}:
		default:
		}
	}
}
func (s *Server) deskRemote(w http.ResponseWriter, r *http.Request, _ *http.Client) error {
	d := s.Desk
	remote := d.remote
	if remote == nil {
		rejectBackupBody(w, r)
		return kube.E(409, "Configure an S3 destination in the deployment first.")
	}
	var p client.RemotePolicy
	if r.Method == http.MethodPut {
		if e := readBackupBody(w, r, func() error { return decode(w, r, &p) }); e != nil {
			return e
		}
		if !validRemotePolicy(p) {
			return kube.E(400, "Keep remote backups for 1–3650 days and verify every 1–90 days.")
		}
	}
	if !remote.mu.TryLock() {
		return kube.E(409, "A remote backup check is running. Try again when it finishes.")
	}
	defer remote.mu.Unlock()
	j, e := d.journal()
	if e != nil {
		return storeError(e)
	}
	if r.Method == http.MethodPut {
		if p.Revision != j.Status.Policy.Revision {
			return kube.E(409, "The remote policy changed. Reload and review it again.")
		}
		p.Revision = deskID()
		j.Status.Policy = p
	} else {
		// A queued explicit check survives a restart.
		j.Status.Busy = true
	}
	j.Status.NextVerification = ""
	if e = d.updateBackup(r.Context(), func(tx state.Tx) error {
		return putRecord(tx, state.Meta, remote.id, j)
	}); e != nil {
		return e
	}
	d.notifyRemote()
	if r.Method == http.MethodPut {
		output(w, 200, p)
	} else {
		output(w, 202, client.DeskResult{Message: "Remote sync and restore verification queued."})
	}
	return nil
}
func (s *Server) downloadRemote(w http.ResponseWriter, r *http.Request, _ *http.Client) error {
	d := s.Desk
	name := r.PathValue("file")
	if d.remote == nil || !backupName.MatchString(name) {
		return kube.E(404, "Remote archive not found.")
	}
	j, e := d.journal()
	if e != nil {
		return storeError(e)
	}
	tag := j.Tags[name]
	if tag == "" {
		return kube.E(404, "Refresh the remote archive list and try again.")
	}
	data, e := d.remote.bucket.Get(r.Context(), name, tag)
	if e != nil || len(data) > state.MaxArchive {
		return kube.E(502, "Remote download failed. Refresh the archive list and check storage access.")
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment; filename="+name)
	s.Activity.record(ActivityEntry{Time: time.Now().UTC(), Actor: s.principal(r).actor, Action: "Download encrypted remote backup", Resource: name, Status: 200, RequestID: w.Header().Get("X-Request-ID")})
	bodyFailures.writeBody(w, data)
	return nil
}
func (d *Desk) runRemote(ctx context.Context) {
	delay := time.Duration(0)
	for {
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-d.remote.wake:
			timer.Stop()
		case <-timer.C:
		}
		if ctx.Err() != nil {
			return
		}
		delay = time.Hour
		if err := d.syncRemote(ctx, time.Now().UTC(), false); err != nil {
			log.Print("Remote backup maintenance failed. See Settings for recovery steps.")
			delay = 5 * time.Minute
		}
	}
}
func (d *Desk) syncRemote(ctx context.Context, now time.Time, force bool) error {
	r := d.remote
	r.mu.Lock()
	defer r.mu.Unlock()
	r.active.Store(true)
	defer r.active.Store(false)
	j, e := d.journal()
	if e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	e = d.reconcileRemote(ctx, &j, now.UTC(), force || j.Status.Busy)
	j.Status.Busy = false
	j.Status.Error = ""
	if e != nil {
		j.Status.Error = e.Error()
	}
	if err := d.writeJournal(j); err != nil {
		return err
	}
	return e
}
func archiveTime(name string) time.Time {
	if !backupName.MatchString(name) {
		return time.Time{}
	}
	t, _ := time.Parse("20060102T150405Z", name[5:21])
	return t
}
func indexRemote(j *remoteJournal, objects remoteInventory) {
	// Keep only the newest entries displayed in Settings. The common case
	// for a large prefix is one comparison with the oldest retained name.
	const limit = 100
	names := make([]string, 0, min(len(objects), limit))
	for name := range objects {
		if len(names) == limit {
			if name <= names[limit-1] {
				continue
			}
			names = names[:limit-1]
		}
		i := sort.Search(len(names), func(i int) bool { return names[i] < name })
		names = slices.Insert(names, i, name)
	}
	j.Status.Count = len(objects)
	j.Status.Backups = make([]client.DeskBackup, 0, len(names))
	j.Tags = make(map[string]string, len(names))
	for _, name := range names {
		obj := objects[name]
		j.Tags[name] = obj.Tag
		j.Status.Backups = append(j.Status.Backups, client.DeskBackup{Name: name, Created: archiveTime(name).Format(time.RFC3339), Bytes: int(obj.Size)})
	}
}

// Authenticate every file before it leaves the volume, including files
// discovered during backfill. Only the sealed creation time can establish
// eligibility. Return no data for an expired snapshot.
func encryptedFile(path string, key []byte, cutoff time.Time) ([]byte, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	data, e := io.ReadAll(io.LimitReader(f, state.MaxArchive+1))
	if e != nil {
		return nil, e
	}
	snap, e := state.Unseal(data, key)
	if e != nil {
		return nil, e
	}
	if snap.Created.Before(cutoff) {
		return nil, nil
	}
	return data, nil
}

// Validate the complete listing before touching ownership or publishing
// status. Keep malformed dates in the SDK duplicate check, then discard them
// here as they cannot identify an eligible backup.
func readRemoteInventory(ctx context.Context, bucket archiveBucket, owned int) (remoteInventory, string, error) {
	objects, err := bucket.List(ctx, owned)
	if errors.Is(err, errRemoteInventoryLimit) {
		return nil, "", errRemoteInventoryLimit
	}
	if err != nil || objects == nil {
		return nil, "", errors.New("Cannot list remote archives. Check the endpoint, TLS trust, credentials and prefix permissions.")
	}
	var newest string
	for name, o := range objects {
		if archiveTime(name).IsZero() {
			delete(objects, name)
			continue
		}
		if o.Tag == "" || o.Size < 0 {
			return nil, "", errors.New("Storage returned incomplete archive metadata. Retention is paused.")
		}
		newest = max(newest, name)
	}
	if ctx.Err() != nil {
		return nil, "", errors.New("Remote sync timed out or was interrupted. It will retry.")
	}
	return objects, newest, nil
}

func (d *Desk) reconcileRemote(ctx context.Context, j *remoteJournal, now time.Time, force bool) error {
	bucket := d.remote.bucket
	objects, newest, e := readRemoteInventory(ctx, bucket, len(j.Owned))
	overflow := errors.Is(e, errRemoteInventoryLimit)
	switch {
	case overflow:
		// Never use a partial listing for status, ownership or retention.
		// Only new conditional creates are safe.
		objects = make(remoteInventory)
		j.Status.NextVerification = ""
	case e != nil:
		return e
	default:
		defer indexRemote(j, objects)
		j.Status.CheckedAt = now.Format(time.RFC3339)
	}
	key, e := d.key()
	if e != nil {
		return errors.New("The recovery key is unavailable. Check the mounted Secret.")
	}
	files, e := d.files()
	if e != nil {
		return errors.New("Cannot read local backup files.")
	}
	cutoff := now.AddDate(0, 0, -j.Status.Policy.RetentionDays)
	var localErr error
	// Files are newest first. Rotate a full batch so repeated create
	// conflicts or damaged local files cannot starve the rest.
	start := 0
	if name := d.remote.backfillFrom; name != "" {
		start = sort.Search(len(files), func(i int) bool { return files[i].Name <= name })
		d.remote.backfillFrom = ""
	}
	attempts := 0
	for i := range files {
		f := files[(start+i)%len(files)]
		if ctx.Err() != nil {
			return errors.New("Remote sync timed out or was interrupted. It will retry.")
		}
		if _, ok := objects[f.Name]; ok || overflow && j.Owned[f.Name] != "" {
			continue
		}
		occurrence := archiveTime(f.Name)
		if occurrence.IsZero() {
			continue
		}
		// Retries keep the original due time in their names. Check a recent
		// write even if the occurrence expired. File times have second precision.
		if occurrence.Before(cutoff) {
			modified, err := time.Parse(time.RFC3339, f.Created)
			if err == nil && modified.Before(cutoff.Truncate(time.Second)) {
				continue
			}
		}
		if attempts >= remoteBatch {
			d.remote.backfillFrom = f.Name
			if localErr == nil {
				localErr = errors.New("Remote backfill has more files to check. Retention is paused until the next pass.")
			}
			break
		}
		attempts++
		data, e := encryptedFile(filepath.Join(d.dir(), f.Name), key, cutoff)
		if e != nil {
			localErr = errors.New("A local archive could not be authenticated and was skipped. Check the file and recovery key. Retention is paused.")
			continue
		}
		if data == nil {
			continue
		}
		tag, e := bucket.Put(ctx, f.Name, data)
		if overflow && errors.Is(e, errRemoteExists) {
			continue // conditional create lost, never adopt the existing object
		}
		if e != nil || tag == "" {
			return errors.New("Upload failed. Check storage access and available capacity. Local backup creation continues.")
		}
		objects[f.Name] = remoteObject{Tag: tag, Size: int64(len(data)), Modified: now}
		newest = max(newest, f.Name)
		if e = d.recordUpload(j, f.Name, tag); e != nil {
			return errors.New("Could not save the upload receipt.")
		}
	}
	if overflow {
		return errors.Join(errRemoteInventoryLimit, localErr)
	}
	for name, tag := range j.Owned {
		if objects[name].Tag != tag {
			delete(j.Owned, name)
		}
	}
	if len(objects) == 0 {
		if localErr != nil {
			return localErr
		}
		if force || j.Status.VerifiedAt != "" {
			return errors.New("No remote archives found. Create a local backup and sync again.")
		}
		return nil
	}
	latest := objects[newest]
	verified, _ := time.Parse(time.RFC3339, j.Status.VerifiedAt)
	due := verified.AddDate(0, 0, j.Status.Policy.VerifyDays)
	// Before retiring older copies, prove the newest one can actually restore.
	pruning := false
	for name := range j.Owned {
		if name != newest && !objects[name].Modified.IsZero() && objects[name].Modified.Before(cutoff) && archiveTime(name).Before(cutoff) {
			pruning = true
			break
		}
	}
	if force || (pruning && newest != j.Status.VerifiedFile) || j.Status.NextVerification == "" || !now.Before(due) || objects[j.Status.VerifiedFile].Tag != j.VerifiedTag || j.VerifiedTag == "" {
		j.Status.NextVerification = ""
		raw, e := bucket.Get(ctx, newest, latest.Tag)
		if e != nil {
			return errors.New("Could not download the latest archive for verification. Retention is paused.")
		}
		if e = verifyRestore(d.path, raw, key); e != nil {
			return errors.New("Test restore failed. Check the recovery key, archive integrity and free space. Retention is paused.")
		}
		j.Status.VerifiedAt = now.Format(time.RFC3339)
		j.Status.VerifiedFile = newest
		j.VerifiedTag = latest.Tag
		due = now.AddDate(0, 0, j.Status.Policy.VerifyDays)
	}
	j.Status.NextVerification = due.Format(time.RFC3339)
	if localErr != nil {
		return localErr
	}
	deleted := 0
	for name, tag := range j.Owned {
		o := objects[name]
		if name == newest || name == j.Status.VerifiedFile || o.Modified.IsZero() || !o.Modified.Before(cutoff) || !archiveTime(name).Before(cutoff) {
			continue
		}
		if deleted >= remoteBatch {
			return errors.New("Remote retention has more eligible archives. Cleanup will resume on the next pass.")
		}
		if e = bucket.Delete(ctx, name, tag); e != nil {
			return errors.New("Remote cleanup stopped. Check conditional delete support, object locks and delete permissions.")
		}
		deleted++
		delete(j.Owned, name)
		delete(objects, name)
	}
	return nil
}
