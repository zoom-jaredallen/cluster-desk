package app

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/accounts"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
	"github.com/robfig/cron/v3"
)

var backupName = regexp.MustCompile(`^desk-[0-9]{8}T[0-9]{6}Z-[0-9a-f]{32}\.cdesk$`)

func (d *Desk) dir() string { return filepath.Join(filepath.Dir(d.path), "backups") }
func (d *Desk) key() ([]byte, error) {
	if d.path != "" && d.keyFile != "" {
		raw, e := os.ReadFile(d.keyFile)
		if e == nil {
			k, e := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
			if e == nil && len(k) == 32 {
				return k, nil
			}
		}
	}
	return nil, kube.E(409, "Configure persistent storage and mount a backup key containing 32 random bytes encoded as base64.")
}
func (d *Desk) files() ([]client.DeskBackup, error) {
	out := []client.DeskBackup{}
	if d.path == "" {
		return out, nil
	}
	files, e := os.ReadDir(d.dir())
	if os.IsNotExist(e) {
		return out, nil
	}
	if e != nil {
		return nil, e
	}
	for _, f := range files {
		if !backupName.MatchString(f.Name()) || !f.Type().IsRegular() {
			continue
		}
		info, e := f.Info()
		if e != nil {
			return nil, e
		}
		out = append(out, client.DeskBackup{Name: f.Name(), Created: info.ModTime().UTC().Format(time.RFC3339), Bytes: int(info.Size())})
	}
	slices.Reverse(out)
	return out, nil
}

// The policy revision changes on every settings save. A pending backup must
// keep its original filename even if retention changes after the rename.
// Older versions derive the filename from the policy revision alone. Ignore
// a stale binding if an older writer has replaced the policy since then.
const backupScheduleKey = "backup-schedule/v1"

type backupSchedule struct {
	Policy string
	Origin string
}

func scheduleOrigin(t state.Tx, revision string) (string, error) {
	if raw := t.Get(state.Meta, backupScheduleKey); raw != nil {
		var schedule backupSchedule
		if json.Unmarshal(raw, &schedule) != nil || schedule.Origin == "" || schedule.Policy == "" {
			return "", state.ErrArchive
		}
		if schedule.Policy == revision {
			return schedule.Origin, nil
		}
	}
	return revision, nil
}

// Only the current occurrence can need an older revision. Discard the
// binding atomically when advancing, restoring or replacing the schedule.
func setBackupDue(t state.Tx, at time.Time) error {
	if err := t.Delete(state.Meta, backupScheduleKey); err != nil {
		return err
	}
	if at.IsZero() {
		return t.Delete(state.Meta, "next")
	}
	return t.Put(state.Meta, "next", []byte(at.Format(time.RFC3339)))
}

// net/http can drain a short HTTP/1 request even after the handler rejects it.
// Interrupt that read and retire the connection. HTTP/2 closes just the stream.
func rejectBackupBody(w http.ResponseWriter, r *http.Request) {
	if r.ProtoMajor == 1 && r.Body != nil && r.Body != http.NoBody {
		w.Header().Set("Connection", "close")
		_ = http.NewResponseController(w).SetReadDeadline(time.Now())
	}
}

// A handler context alone does not interrupt a blocked HTTP body read.
// Apply the route deadline to the transport and interrupt reads on early
// cancellation too. Join the callback before the writer can be reused.
func readBackupBody(w http.ResponseWriter, r *http.Request, read func() error) error {
	ctx := r.Context()
	if err := ctx.Err(); err != nil {
		rejectBackupBody(w, r)
		return err
	}
	rc := http.NewResponseController(w)
	deadline, bounded := ctx.Deadline()
	if bounded {
		if err := rc.SetReadDeadline(deadline); err != nil && !errors.Is(err, http.ErrNotSupported) {
			rejectBackupBody(w, r)
			return kube.E(503, "Cannot set a backup request deadline.")
		}
	}
	defer interruptOnCancel(ctx, rc.SetReadDeadline)()
	err := read()
	if bounded && !time.Now().Before(deadline) {
		return context.DeadlineExceeded
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

// Check again after waiting for the single writer and before committing.
func (d *Desk) updateBackup(ctx context.Context, apply func(state.Tx) error) error {
	err := d.db.Update(func(t state.Tx) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := apply(t); err != nil {
			return err
		}
		return ctx.Err()
	})
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return storeError(err)
	}
	return nil
}

func (s *Server) deskSettings(w http.ResponseWriter, r *http.Request, _ *http.Client) error {
	d := s.Desk
	if r.Method == "PUT" {
		var p client.DeskPolicy
		if e := readBackupBody(w, r, func() error { return decode(w, r, &p) }); e != nil {
			return e
		}
		if e := validPolicy(p); e != nil {
			return e
		}
		if !d.backupMu.TryLock() {
			return kube.E(409, "Maintenance is running. Try saving again.")
		}
		defer d.backupMu.Unlock()
		if p.Scheduled {
			if _, e := d.key(); e != nil {
				return e
			}
		}
		var reset bool
		e := d.updateBackup(r.Context(), func(t state.Tx) error {
			old, e := deskPolicy(t)
			if e != nil {
				return e
			}
			if old.Revision != p.Revision {
				return kube.E(409, "Settings changed. Reload before saving.")
			}
			p.Revision = deskID()
			reset = !old.Scheduled || !p.Scheduled || !slices.Equal(strings.Fields(old.Schedule), strings.Fields(p.Schedule))
			if reset {
				if err := setBackupDue(t, time.Time{}); err != nil {
					return err
				}
			} else if t.Get(state.Meta, "next") != nil {
				origin, err := scheduleOrigin(t, old.Revision)
				if err != nil {
					return err
				}
				if err := putRecord(t, state.Meta, backupScheduleKey, backupSchedule{Policy: p.Revision, Origin: origin}); err != nil {
					return err
				}
			}
			return putRecord(t, state.Settings, "policy", p)
		})
		if e != nil {
			return e
		}
		if reset {
			d.retryDue = time.Time{}
		}
		output(w, 200, p)
		return nil
	}
	status := client.DeskStatus{Driver: "memory", Schema: state.Schema}
	if d.path != "" {
		i, e := os.Stat(d.path)
		if e != nil {
			return storeError(e)
		}
		status.Bytes = int(i.Size())
		status.Driver = "bbolt"
	}
	_, e := d.key()
	status.KeyReady = e == nil
	status.Remote, e = d.remoteStatus()
	if e != nil {
		return storeError(e)
	}
	status.Backups, e = d.files()
	if e != nil {
		return storeError(e)
	}
	e = d.db.View(func(t state.Tx) error {
		for b, n := range map[string]*int{state.Profiles: &status.Profiles, state.Activity: &status.Activity, state.Tasks: &status.Tasks} {
			if e := t.Each(b, func(_ string, _ []byte) error { *n++; return nil }); e != nil {
				return e
			}
		}
		status.LastBackup = string(t.Get(state.Meta, "last"))
		status.BackupError = string(t.Get(state.Meta, "error"))
		p, e := deskPolicy(t)
		status.Policy = p
		return e
	})
	if e != nil {
		return storeError(e)
	}
	output(w, 200, status)
	return nil
}
func (s *Server) checkDesk(w http.ResponseWriter, r *http.Request, _ *http.Client) error {
	if !s.Desk.backupMu.TryLock() {
		return kube.E(409, "Maintenance is already running.")
	}
	defer s.Desk.backupMu.Unlock()
	if e := s.Desk.db.Check(); e != nil {
		return kube.E(503, "Integrity check failed. Preserve the volume and review recovery options.")
	}
	output(w, 200, client.DeskResult{Message: "Storage integrity check passed."})
	return nil
}
func (d *Desk) saveBackup(now time.Time) (client.DeskBackup, error) {
	return d.writeBackup(now, backupFilename(now, deskID()))
}
func backupFilename(at time.Time, id string) string {
	return "desk-" + at.UTC().Format("20060102T150405Z") + "-" + id + ".cdesk"
}
func (d *Desk) writeBackup(now time.Time, name string) (client.DeskBackup, error) {
	var out client.DeskBackup
	key, e := d.key()
	if e != nil {
		return out, e
	}
	data, e := state.Seal(d.db, key, now)
	if e != nil {
		return out, e
	}
	if snap, err := state.Unseal(data, key); err != nil || validateArchive(snap) != nil {
		return out, state.ErrArchive
	}
	if e = os.MkdirAll(d.dir(), 0700); e != nil {
		return out, e
	}
	f, e := os.CreateTemp(d.dir(), ".pending-")
	if e != nil {
		return out, e
	}
	defer os.Remove(f.Name())
	_, e = f.Write(data)
	if e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e == nil {
		e = closeErr
	}
	if e != nil {
		return out, e
	}
	out = client.DeskBackup{Name: name, Created: now.UTC().Format(time.RFC3339), Bytes: len(data)}
	if e = os.Rename(f.Name(), filepath.Join(d.dir(), out.Name)); e != nil {
		return out, e
	}
	return out, d.acknowledgeBackup(out.Created)
}

func (d *Desk) acknowledgeBackup(created string) error {
	dir, e := os.Open(d.dir())
	if e != nil {
		return e
	}
	defer dir.Close()
	if e = dir.Sync(); e != nil {
		return e
	}
	e = d.db.Update(func(t state.Tx) error {
		if e := t.Delete(state.Meta, "error"); e != nil {
			return e
		}
		return t.Put(state.Meta, "last", []byte(created))
	})
	if e == nil {
		d.notifyRemote()
	}
	return e
}
func (s *Server) createBackup(w http.ResponseWriter, r *http.Request, _ *http.Client) error {
	d := s.Desk
	if !d.backupMu.TryLock() {
		return kube.E(409, "Another backup or restore is running.")
	}
	defer d.backupMu.Unlock()
	file, e := d.saveBackup(time.Now())
	if e != nil {
		return storeError(e)
	}
	output(w, 201, file)
	return nil
}
func (s *Server) downloadBackup(w http.ResponseWriter, r *http.Request, _ *http.Client) error {
	d := s.Desk
	name := r.PathValue("file")
	if d.path == "" || !backupName.MatchString(name) {
		return kube.E(404, "Backup not found.")
	}
	path := filepath.Join(d.dir(), name)
	info, e := os.Lstat(path)
	if e != nil || !info.Mode().IsRegular() {
		return kube.E(404, "Backup not found.")
	}
	f, e := os.Open(path)
	if e != nil {
		return storeError(e)
	}
	defer f.Close()
	w.Header().Set("Content-Disposition", "attachment; filename="+name)
	w.Header().Set("Content-Type", "application/octet-stream")
	s.Activity.record(ActivityEntry{Time: time.Now().UTC(), Actor: s.principal(r).actor, Action: "Download encrypted backup", Resource: name, Status: 200, RequestID: w.Header().Get("X-Request-ID")})
	http.ServeContent(w, r, name, info.ModTime(), f)
	return nil
}

type restoreGrant struct {
	actor, digest, revision string
	expires                 time.Time
}

func configDigest(t state.Tx, snap state.Snapshot) (string, error) {
	h := sha256.New()
	write := func(data []byte) {
		h.Write(binary.BigEndian.AppendUint64(nil, uint64(len(data))))
		h.Write(data)
	}
	buckets := append([]string{state.Settings, state.Profiles}, accounts.RestoredBuckets(snap.Rows)...)
	for _, b := range buckets {
		if e := t.Each(b, func(k string, v []byte) error {
			write([]byte(b))
			write([]byte(k))
			write(v)
			return nil
		}); e != nil {
			return "", e
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
func validateArchive(s state.Snapshot) error {
	var p client.DeskPolicy
	for key, raw := range s.Rows[state.Settings] {
		if key != "policy" && (key != "appearance" || !validAppearanceArchive(raw)) {
			return state.ErrArchive
		}
	}
	if json.Unmarshal(s.Rows[state.Settings]["policy"], &p) != nil || validPolicy(p) != nil {
		return state.ErrArchive
	}
	for k, b := range s.Rows[state.Profiles] {
		var v storedProfile
		if _, e := hex.DecodeString(k); e != nil || len(k) != 64 || json.Unmarshal(b, &v) != nil || !validProfile(v.DeskProfile) || v.ThemeRetired != nil || !validThemeGeneration(v.Generation) {
			return state.ErrArchive
		}
	}
	for k, b := range s.Rows[state.Tasks] {
		var v powerRecord
		if k == "" || json.Unmarshal(b, &v) != nil || v.Task.Id != k {
			return state.ErrArchive
		}
	}
	if accounts.ValidateArchive(s.Rows) != nil {
		return state.ErrArchive
	}
	for k, b := range s.Rows[state.Activity] {
		var v ActivityEntry
		if k == "" || json.Unmarshal(b, &v) != nil || v.Time.IsZero() {
			return state.ErrArchive
		}
		if installerTransition(v) {
			if _, err := installerFields(b); err != nil {
				return err
			}
		}
	}
	return nil
}

// Recovery never rolls back audit records or schedules work from an archive.
func mergeArchive(t state.Tx, s state.Snapshot, revision string) error {
	current, e := configDigest(t, s)
	if e != nil {
		return e
	}
	if current != revision {
		return kube.E(409, "Configuration changed. Review the backup again.")
	}
	var p client.DeskPolicy
	if e = json.Unmarshal(s.Rows[state.Settings]["policy"], &p); e != nil {
		return e
	}
	p.Revision = deskID()
	if e = putRecord(t, state.Settings, "policy", p); e != nil {
		return e
	}
	if e = setBackupDue(t, time.Time{}); e != nil {
		return e
	}
	// Policy-only archives restore the factory identity. If the live
	// installation was branded, also invalidate its pending review tickets.
	raw := s.Rows[state.Settings]["appearance"]
	if raw != nil || t.Get(state.Settings, "appearance") != nil {
		a, err := readAppearance(raw)
		if err != nil {
			return err
		}
		a.Revision = deskID()
		if err := putRecord(t, state.Settings, "appearance", a); err != nil {
			return err
		}
	}
	for k, b := range s.Rows[state.Profiles] {
		var v storedProfile
		if e = json.Unmarshal(b, &v); e != nil {
			return e
		}
		v.Revision = deskID()
		if e = putRecord(t, state.Profiles, k, v); e != nil {
			return e
		}
	}
	for k, b := range s.Rows[state.Activity] {
		if e = restoreActivity(t, k, b); e != nil {
			return e
		}
	}
	for k, b := range s.Rows[state.Tasks] {
		if t.Get(state.Tasks, k) != nil {
			continue
		}
		var v powerRecord
		if e = json.Unmarshal(b, &v); e != nil {
			return e
		}
		if pendingPower(v.Task.State) {
			v.finish("Unknown", "Recovered from backup. Verify the guest before retrying.", time.Now())
		}
		if e = putRecord(t, state.Tasks, k, v); e != nil {
			return e
		}
	}
	// Accounts follow the archive when it has any. Every session ends.
	return accounts.Restore(t, s.Rows)
}
func (s *Server) restoreDesk(w http.ResponseWriter, r *http.Request, _ *http.Client) error {
	d := s.Desk
	if !d.restoreMu.TryLock() {
		rejectBackupBody(w, r)
		return kube.E(409, "Another backup or restore is running.")
	}
	defer d.restoreMu.Unlock()
	key, e := d.key()
	if e != nil {
		rejectBackupBody(w, r)
		return e
	}
	var raw []byte
	if e = readBackupBody(w, r, func() error {
		var err error
		raw, err = io.ReadAll(http.MaxBytesReader(w, r.Body, state.MaxArchive))
		if err != nil {
			return kube.E(400, "Cannot read backup. Maximum size is 12 MiB.")
		}
		return nil
	}); e != nil {
		return e
	}
	if !d.backupMu.TryLock() {
		return kube.E(409, "Another backup or restore is running.")
	}
	defer d.backupMu.Unlock()
	digest := deskDigest(raw)
	snap, e := state.Consume(raw, key)
	if e != nil || validateArchive(snap) != nil {
		return kube.E(400, "Backup authentication or validation failed. Check the file and mounted key.")
	}
	if err := r.Context().Err(); err != nil {
		return err
	}
	actor := s.profileKey(r)
	now := time.Now()
	if strings.HasSuffix(r.URL.Path, "/review") {
		var rev string
		e = d.db.View(func(t state.Tx) error { var err error; rev, err = configDigest(t, snap); return err })
		if e != nil {
			return storeError(e)
		}
		if err := r.Context().Err(); err != nil {
			return err
		}
		ticket := deskID()
		for k, g := range d.reviews {
			if now.After(g.expires) {
				delete(d.reviews, k)
			}
		}
		if len(d.reviews) >= 32 {
			return kube.E(429, "Too many outstanding reviews. Wait five minutes.")
		}
		d.reviews[ticket] = restoreGrant{actor, digest, rev, now.Add(5 * time.Minute)}
		accountCount := len(snap.Rows[state.Accounts])
		var restored client.DeskPolicy
		if e := json.Unmarshal(snap.Rows[state.Settings]["policy"], &restored); e != nil {
			return storeError(e)
		}
		appearance, err := readAppearance(snap.Rows[state.Settings]["appearance"])
		if err != nil {
			return storeError(err)
		}
		output(w, 200, client.RestoreReview{AppearanceName: appearance.Name, AppearanceDefault: appearance.defaultTheme().Name, Policy: restored, Ticket: ticket, Created: snap.Created.Format(time.RFC3339), Profiles: len(snap.Rows[state.Profiles]), Activity: len(snap.Rows[state.Activity]), Tasks: len(snap.Rows[state.Tasks]), Accounts: &accountCount})
		return nil
	}
	ticket := r.Header.Get("X-Desk-Review")
	g, ok := d.reviews[ticket]
	delete(d.reviews, ticket)
	if !ok || g.actor != actor || g.digest != digest || !now.Before(g.expires) || r.Header.Get("X-Desk-Confirm") != "RESTORE" {
		return kube.E(409, "Review the same archive and confirm RESTORE within five minutes.")
	}
	if _, e = d.saveBackup(now); e != nil {
		return kube.E(503, "Could not create a safety backup. Nothing was restored.")
	}
	if e = d.updateBackup(r.Context(), func(t state.Tx) error { return mergeArchive(t, snap, g.revision) }); e != nil {
		return e
	}
	d.retryDue = time.Time{}
	output(w, 200, client.DeskResult{Message: "Configuration restored. Reload other open sessions. No VM requests were replayed."})
	return nil
}

func prune(t state.Tx, p client.DeskPolicy, now time.Time) error {
	var remove, keep []string
	cutoff := now.AddDate(0, 0, -p.ActivityDays)
	if e := t.Each(state.Activity, func(k string, b []byte) error {
		var v ActivityEntry
		if e := json.Unmarshal(b, &v); e != nil {
			return e
		}
		if v.Time.Before(cutoff) {
			remove = append(remove, k)
		} else {
			keep = append(keep, k)
		}
		return nil
	}); e != nil {
		return e
	}
	if len(keep) > 10000 {
		remove = append(remove, keep[:len(keep)-10000]...)
	}
	for _, k := range remove {
		if e := t.Delete(state.Activity, k); e != nil {
			return e
		}
	}
	rows, e := readTasks(t)
	if e != nil {
		return e
	}
	terminal := 0
	for _, v := range slices.Backward(rows) {
		if pendingPower(v.Task.State) {
			continue
		}
		terminal++
		if terminal > 4000 || time.UnixMilli(int64(v.Task.At)).Before(now.AddDate(0, 0, -p.TaskDays)) {
			if e = t.Delete(state.Tasks, v.Task.Id); e != nil {
				return e
			}
		}
	}
	return nil
}

var errMaintenanceBusy = errors.New("backup maintenance busy")

// Keep the schedule and cleanup on independent retry clocks. A failed
// backup must not prevent pruning history while its key is unavailable.
func (d *Desk) maintenanceCycle(now time.Time, clean bool) (scheduledErr, cleanupErr error) {
	now = now.UTC()
	if !d.backupMu.TryLock() {
		return errMaintenanceBusy, nil
	}
	defer d.backupMu.Unlock()
	var p client.DeskPolicy
	var due time.Time
	var origin string
	if err := d.db.View(func(t state.Tx) error {
		var err error
		p, err = deskPolicy(t)
		if err != nil || !p.Scheduled {
			return err
		}
		due, _ = time.Parse(time.RFC3339, string(t.Get(state.Meta, "next")))
		origin = p.Revision
		if !due.IsZero() && !now.Before(due) {
			origin, scheduledErr = scheduleOrigin(t, p.Revision)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if p.Scheduled && scheduledErr == nil {
		scheduledErr = d.runScheduledBackup(now, due, origin, p.Schedule)
	}
	if clean {
		cleanupErr = d.cleanupDesk(now, p)
	}
	return scheduledErr, cleanupErr
}

func (d *Desk) runScheduledBackup(now, due time.Time, origin, expression string) error {
	schedule, e := cron.ParseStandard(expression)
	if e != nil {
		return e
	}
	setDue := func(at time.Time) error {
		if at.IsZero() {
			return kube.E(400, "Backup schedule has no future occurrence.")
		}
		return d.db.Update(func(t state.Tx) error { return setBackupDue(t, at) })
	}
	if due.IsZero() {
		due = schedule.Next(now.Truncate(time.Minute).Add(-time.Second))
		if e = setDue(due); e != nil {
			return e
		}
	}
	if !now.Before(due) && (!d.retryDue.Equal(due) || !now.Before(d.retryAfter)) {
		// Persist the occurrence before writing, and advance only after a verified
		// archive. The name is stable if the process exits between those two writes.
		d.retryDue, d.retryAfter = due, now.Add(5*time.Minute)
		name := backupFilename(due, deskDigest([]byte(origin))[:32])
		if info, err := os.Lstat(filepath.Join(d.dir(), name)); os.IsNotExist(err) {
			if _, e = d.writeBackup(now, name); e != nil {
				return e
			}
		} else if err != nil {
			return err
		} else if !d.validUpgradeBackup(name) {
			return state.ErrArchive
		} else if e = d.acknowledgeBackup(info.ModTime().UTC().Format(time.RFC3339)); e != nil {
			return e
		}
		if e = setDue(schedule.Next(now)); e != nil {
			return e
		}
		d.retryDue = time.Time{}
	}
	return nil
}

func (d *Desk) cleanupDesk(now time.Time, p client.DeskPolicy) error {
	if e := d.db.Update(func(t state.Tx) error { return prune(t, p, now) }); e != nil {
		return e
	}
	files, e := d.files()
	if e != nil {
		return e
	}
	// A failed schedule must not age out the last usable local copy. Avoid
	// decrypting retained archives on every cleanup when nothing is expiring.
	protected := ""
	for _, f := range files {
		created, e := time.Parse(time.RFC3339, f.Created)
		if e != nil {
			return e
		}
		if created.Before(now.AddDate(0, 0, -p.BackupDays)) {
			if p.Scheduled && protected == "" {
				for _, candidate := range files {
					if d.validUpgradeBackup(candidate.Name) {
						protected = candidate.Name
						break
					}
				}
				if protected == "" {
					return state.ErrArchive
				}
			}
			if f.Name == protected {
				continue
			}
			if e = os.Remove(filepath.Join(d.dir(), f.Name)); e != nil {
				return e
			}
		}
	}
	return nil
}
func (d *Desk) maintain(ctx context.Context) {
	tick := time.NewTicker(20 * time.Second)
	defer tick.Stop()
	var nextCleanup time.Time
	for ctx.Err() == nil {
		now := time.Now()
		clean := !now.Before(nextCleanup)
		scheduledErr, cleanupErr := d.maintenanceCycle(now, clean)
		if !errors.Is(scheduledErr, errMaintenanceBusy) {
			if clean {
				nextCleanup = now.Add(time.Hour)
				if cleanupErr != nil {
					nextCleanup = now.Add(5 * time.Minute)
				}
			}
			if scheduledErr != nil || cleanupErr != nil {
				d.db.Update(func(t state.Tx) error {
					return t.Put(state.Meta, "error", []byte("Maintenance failed. Check the backup key, free space and volume permissions."))
				})
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
