package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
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
	Name, Tag string
	Modified  time.Time
	Size      int64
}
type archiveBucket interface {
	List(context.Context) ([]remoteObject, error)
	Put(context.Context, string, []byte) (string, error)
	Get(context.Context, string, string) ([]byte, error)
	Delete(context.Context, string, string) error
}
type remoteStore struct {
	bucket          archiveBucket
	destination, id string
	wake            chan struct{}
	mu              sync.Mutex
	active          atomic.Bool
}
type remoteJournal struct {
	Status      client.RemoteStatus
	Owned       map[string]string
	Tags        map[string]string
	VerifiedTag string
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
func (d *Desk) journal() (j remoteJournal, err error) {
	err = d.db.View(func(tx state.Tx) error { return json.Unmarshal(tx.Get(state.Meta, d.remote.id), &j) })
	return
}
func (d *Desk) writeJournal(j remoteJournal) error {
	return d.db.Update(func(tx state.Tx) error { return putRecord(tx, state.Meta, d.remote.id, j) })
}
func (d *Desk) remoteStatus() (*client.RemoteStatus, error) {
	if d.remote == nil {
		return nil, nil
	}
	j, e := d.journal()
	if e != nil {
		return nil, e
	}
	j.Status.Destination = d.remote.destination
	j.Status.Busy = d.remote.active.Load() || j.Status.Busy
	return &j.Status, nil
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
	w.Write(data)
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
func indexRemote(j *remoteJournal, objects map[string]remoteObject) {
	names := make([]string, 0, len(objects))
	for name := range objects {
		names = append(names, name)
	}
	slices.Sort(names)
	slices.Reverse(names)
	j.Status.Count = len(names)
	j.Status.Backups = []client.DeskBackup{}
	j.Tags = map[string]string{}
	for _, name := range names[:min(len(names), 100)] {
		obj := objects[name]
		j.Tags[name] = obj.Tag
		j.Status.Backups = append(j.Status.Backups, client.DeskBackup{Name: name, Created: archiveTime(name).Format(time.RFC3339), Bytes: int(obj.Size)})
	}
}

// Authenticate every file before it leaves the volume, including files
// discovered during backfill. A matching filename alone proves nothing.
func encryptedFile(path string, key []byte) ([]byte, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	data, e := io.ReadAll(io.LimitReader(f, state.MaxArchive+1))
	if e != nil {
		return nil, e
	}
	if _, e = state.Unseal(data, key); e != nil {
		return nil, e
	}
	return data, nil
}

func (d *Desk) reconcileRemote(ctx context.Context, j *remoteJournal, now time.Time, force bool) error {
	bucket := d.remote.bucket
	listed, e := bucket.List(ctx)
	if e != nil {
		return errors.New("Cannot list remote archives. Check the endpoint, TLS trust, credentials and prefix permissions.")
	}
	objects := map[string]remoteObject{}
	for _, o := range listed {
		if archiveTime(o.Name).IsZero() {
			continue
		}
		if o.Tag == "" || o.Size < 0 {
			return errors.New("Storage returned incomplete archive metadata. Retention is paused.")
		}
		objects[o.Name] = o
	}
	defer indexRemote(j, objects)
	j.Status.CheckedAt = now.Format(time.RFC3339)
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
	for _, f := range files {
		if ctx.Err() != nil {
			return errors.New("Remote sync timed out or was interrupted. It will retry.")
		}
		if _, ok := objects[f.Name]; ok || archiveTime(f.Name).Before(cutoff) {
			continue
		}
		data, e := encryptedFile(filepath.Join(d.dir(), f.Name), key)
		if e != nil {
			localErr = errors.New("A local archive could not be authenticated and was skipped. Check the file and recovery key. Retention is paused.")
			continue
		}
		tag, e := bucket.Put(ctx, f.Name, data)
		if e != nil || tag == "" {
			return errors.New("Upload failed. Check storage access and available capacity. Local backup creation continues.")
		}
		objects[f.Name] = remoteObject{Name: f.Name, Tag: tag, Size: int64(len(data)), Modified: now}
		j.Owned[f.Name] = tag
		if e = d.writeJournal(*j); e != nil {
			return errors.New("Could not save the upload receipt.")
		}
	}
	for name, tag := range j.Owned {
		if objects[name].Tag != tag {
			delete(j.Owned, name)
		}
	}
	indexRemote(j, objects)
	if len(j.Status.Backups) == 0 {
		if localErr != nil {
			return localErr
		}
		if force || j.Status.VerifiedAt != "" {
			return errors.New("No remote archives found. Create a local backup and sync again.")
		}
		return nil
	}
	latest := objects[j.Status.Backups[0].Name]
	verified, _ := time.Parse(time.RFC3339, j.Status.VerifiedAt)
	due := verified.AddDate(0, 0, j.Status.Policy.VerifyDays)
	// Before retiring older copies, prove the newest one can actually restore.
	pruning := false
	for name := range j.Owned {
		if name != latest.Name && !objects[name].Modified.IsZero() && objects[name].Modified.Before(cutoff) && archiveTime(name).Before(cutoff) {
			pruning = true
			break
		}
	}
	if force || (pruning && latest.Name != j.Status.VerifiedFile) || j.Status.NextVerification == "" || !now.Before(due) || objects[j.Status.VerifiedFile].Tag != j.VerifiedTag || j.VerifiedTag == "" {
		j.Status.NextVerification = ""
		raw, e := bucket.Get(ctx, latest.Name, latest.Tag)
		if e != nil {
			return errors.New("Could not download the latest archive for verification. Retention is paused.")
		}
		if e = verifyRestore(d.path, raw, key); e != nil {
			return errors.New("Test restore failed. Check the recovery key, archive integrity and free space. Retention is paused.")
		}
		j.Status.VerifiedAt = now.Format(time.RFC3339)
		j.Status.VerifiedFile = latest.Name
		j.VerifiedTag = latest.Tag
		due = now.AddDate(0, 0, j.Status.Policy.VerifyDays)
	}
	j.Status.NextVerification = due.Format(time.RFC3339)
	if localErr != nil {
		return localErr
	}
	for name, tag := range j.Owned {
		o := objects[name]
		if name == latest.Name || name == j.Status.VerifiedFile || o.Modified.IsZero() || !o.Modified.Before(cutoff) || !archiveTime(name).Before(cutoff) {
			continue
		}
		if e = bucket.Delete(ctx, name, tag); e != nil {
			return errors.New("Remote cleanup stopped. Check conditional delete support, object locks and delete permissions.")
		}
		delete(j.Owned, name)
		delete(objects, name)
	}
	return nil
}
