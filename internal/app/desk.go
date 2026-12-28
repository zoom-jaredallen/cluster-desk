package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
	"github.com/robfig/cron/v3"
)

type Desk struct {
	// Stack and image writers can both advance the same active component receipt.
	lifecycleWrites      sync.Mutex
	updates              *consoleUpdates
	appearanceTickets    applicationTickets
	releases             releaseFeed
	remote               *remoteStore
	workers              sync.WaitGroup
	lhObserving          sync.Map // task scope -> completion channel for an in-flight history read
	db                   state.Store
	path, keyFile        string
	restoreMu            sync.Mutex // admit one archive body without blocking maintenance
	backupMu             sync.Mutex
	retryDue, retryAfter time.Time // protected by backupMu
	reviews              map[string]restoreGrant
	wake                 chan struct{}
}

func deskID() string             { var b [16]byte; rand.Read(b[:]); return hex.EncodeToString(b[:]) }
func deskDigest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func putRecord(t state.Tx, b, k string, v any) error {
	raw, e := json.Marshal(v)
	if e != nil {
		return e
	}
	return t.Put(b, k, raw)
}
func storeError(e error) error {
	var problem *kube.Error
	if errors.As(e, &problem) {
		return problem
	}
	return kube.E(503, "Application storage is unavailable. Check Settings and the volume.")
}
func daySetting(key string, def int) (int, error) {
	v := os.Getenv(key)
	if v == "" {
		return def, nil
	}
	return strconv.Atoi(v)
}
func defaultPolicy() (client.DeskPolicy, error) {
	p := client.DeskPolicy{Revision: deskID(), Schedule: os.Getenv("CLUSTERDESK_BACKUP_SCHEDULE"), Scheduled: os.Getenv("CLUSTERDESK_BACKUP_ENABLED") == "true"}
	if p.Schedule == "" {
		p.Schedule = "0 2 * * *"
	}
	var e error
	if p.ActivityDays, e = daySetting("CLUSTERDESK_ACTIVITY_DAYS", 90); e != nil {
		return p, e
	}
	if p.TaskDays, e = daySetting("CLUSTERDESK_TASK_DAYS", 30); e != nil {
		return p, e
	}
	if p.BackupDays, e = daySetting("CLUSTERDESK_BACKUP_DAYS", 7); e != nil {
		return p, e
	}
	return p, validPolicy(p)
}
func validPolicy(p client.DeskPolicy) error {
	if p.ActivityDays < 1 || p.ActivityDays > 365 || p.TaskDays < 1 || p.TaskDays > 365 || p.BackupDays < 1 || p.BackupDays > 90 {
		return kube.E(400, "Keep activity and tasks for 1–365 days and backups for 1–90 days.")
	}
	parts := strings.Fields(p.Schedule)
	// Limit scheduled writes to at most one per hour on small volumes.
	if len(parts) != 5 || strings.Trim(parts[0], "0123456789") != "" || len(p.Schedule) > 80 {
		return kube.E(400, "Use five UTC cron fields and a single minute.")
	}
	if _, e := cron.ParseStandard(p.Schedule); e != nil {
		return kube.E(400, "Invalid UTC backup schedule.")
	}
	return nil
}
func deskPolicy(t state.Tx) (client.DeskPolicy, error) {
	var p client.DeskPolicy
	e := json.Unmarshal(t.Get(state.Settings, "policy"), &p)
	return p, e
}
func OpenDesk(path, legacy, key string) (*Desk, *Activity, error) {
	if path != "" && legacy != "" && filepath.Clean(path) == filepath.Clean(legacy) {
		return nil, nil, errors.New("use distinct database and legacy paths")
	}
	db, e := state.Open(path)
	if e != nil {
		return nil, nil, e
	}
	indexed, err := applicationIndex.Wrap(db)
	if err != nil {
		db.Close()
		return nil, nil, err
	}
	db = indexed
	d := &Desk{db: db, path: path, keyFile: key, reviews: map[string]restoreGrant{}, wake: make(chan struct{}, 1)}
	a := &Activity{path: path, db: db}
	if path == "" && legacy != "" {
		a, e = OpenActivity(legacy)
		if e != nil {
			db.Close()
			return nil, nil, e
		}
	}
	e = db.Update(func(t state.Tx) error {
		if t.Get(state.Settings, "policy") == nil {
			p, e := defaultPolicy()
			if e != nil {
				return e
			}
			if e = putRecord(t, state.Settings, "policy", p); e != nil {
				return e
			}
		}
		if _, e := deskPolicy(t); e != nil {
			return e
		}
		if path != "" && legacy != "" && t.Get(state.Meta, "activity-import") == nil {
			data, e := os.ReadFile(legacy)
			if e != nil && !os.IsNotExist(e) {
				return e
			}
			if e == nil {
				var old []ActivityEntry
				if len(data) > 16<<20 || json.Unmarshal(data, &old) != nil {
					return errors.New("cannot migrate legacy Activity file")
				}
				for i, item := range old {
					if e := putRecord(t, state.Activity, activityKey(item, fmt.Sprintf("legacy-%06d", len(old)-i)), item); e != nil {
						return e
					}
				}
			}
			if e := t.Put(state.Meta, "activity-import", []byte("done")); e != nil {
				return e
			}
		}
		if err := migrateInstallerState(t); err != nil {
			return err
		}
		return recoverTasks(t, time.Now())
	})
	if e != nil {
		db.Close()
		return nil, nil, e
	}
	return d, a, nil
}
func (d *Desk) Close() error { return d.db.Close() }

// Store exposes the application database to the account service.
func (d *Desk) Store() state.Store { return d.db }
func activityKey(e ActivityEntry, id string) string {
	return e.Time.UTC().Format("20060102T150405.000000000") + "-" + id
}
func (s *Server) deskAdmin(r *http.Request) bool {
	return s.Desk != nil && s.writable(r) && (s.Mode == "local" || s.allNamespaceAdmin(r))
}
func (s *Server) canQueue(r *http.Request) bool {
	return s.Desk != nil && s.writable(r) && (s.Mode == "local" || s.Mode == "managed") && s.Modules.Enabled("vms")
}

// The profile and operation owners are local to this installation's database.
// Enrolling or removing peers must never reassign existing tasks or receipts.
// Browser preferences and cross-installation reads use the separate site ID.
func (s *Server) profileKey(r *http.Request) string {
	return deskDigest([]byte(s.Mode + "\x00" + s.principal(r).actor))
}
func blankProfile() client.DeskProfile {
	return client.DeskProfile{Revision: "0", Columns: []string{}, Views: []client.SavedInventoryView{}, Favourites: []client.Favourite{}}
}

type storedProfile struct {
	client.DeskProfile
	Generation string `json:"themeGeneration,omitempty"`
}

func profile(t state.Tx, k string) (storedProfile, error) {
	p := storedProfile{DeskProfile: blankProfile()}
	if b := t.Get(state.Profiles, k); b != nil {
		if e := json.Unmarshal(b, &p); e != nil {
			return p, e
		}
	}
	return p, nil
}
func (p storedProfile) resolveTheme(a appearanceRecord) client.DeskProfile {
	if id := p.ThemeId; id != "" && id != "default" {
		if generation, ok := a.Generations[id]; !ok || p.Generation != generation {
			p.ThemeId = "default"
			p.ThemeRetired = new(true)
		}
	}
	return p.DeskProfile
}

func validBookmark(name, link string, vm bool) bool {
	if strings.TrimSpace(name) == "" || len(name) > 160 || len(link) > 2048 || !strings.HasPrefix(link, "#/") || strings.ContainsAny(link, "\\\r\n") || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return false
	}
	u, e := url.Parse(link[1:])
	if e != nil || u.Host != "" || u.Fragment != "" || strings.HasPrefix(u.Path, "//") || vm && u.Path != "/vms" {
		return false
	}
	if !vm && !slices.Contains([]string{"/vms", "/virtual-networks", "/nodes", "/namespaces", "/workloads", "/disks", "/certificates", "/dashboard", "/clusters", "/storage", "/helmreleases", "/logs", "/monitoring", "/gitops", "/activity", "/security-groups", "/load-balancers", "/ingresses", "/dns", "/configmaps", "/secrets", "/longhorn", "/marketplace", "/volumes", "/ssh-keys", "/drift", "/limits", "/rollouts", "/diagnostics", "/snapshots"}, u.Path) {
		return false
	}
	for k := range u.Query() {
		l := strings.ToLower(k)
		if strings.Contains(l, "token") || strings.Contains(l, "password") || strings.Contains(l, "credential") || strings.Contains(l, "ticket") {
			return false
		}
	}
	return true
}
func validProfile(p client.DeskProfile) bool {
	if id := p.ThemeId; id != "" && id != "default" && !isPreset(id) && !customThemeID.MatchString(id) {
		return false
	}
	switch p.Theme {
	case "", "light", "dark", "system":
	default:
		return false
	}
	if p.Views == nil || p.Favourites == nil || p.Columns == nil || len(p.Views) > 50 || len(p.Favourites) > 100 || len(p.Columns) > 32 {
		return false
	}
	for _, v := range p.Views {
		if !validBookmark(v.Name, v.Url, true) || len(v.Cols) > 32 {
			return false
		}
	}
	for _, v := range p.Favourites {
		if !validBookmark(v.Name, v.Url, false) {
			return false
		}
	}
	c := p.Console
	return c == nil || c.Quality >= 0 && c.Quality <= 9 && c.Compression >= 0 && c.Compression <= 9
}

type deskHandler = func(http.ResponseWriter, *http.Request, *http.Client) error

func (s *Server) registerDesk(route func(string, bool, deskHandler)) {
	if s.Desk == nil {
		return
	}
	route("GET /api/v1/desk/appearance", false, s.deskAppearance)
	route("GET /api/v1/desk/profile", false, s.deskProfile)
	route("PUT /api/v1/desk/profile", true, s.deskProfile)
	route("GET /api/v1/desk/tasks", false, s.powerTasks)
	route("POST /api/v1/desk/tasks", true, s.powerTasks)
	for pattern, h := range map[string]deskHandler{
		"GET /api/v1/desk/appearance/admin": s.adminAppearance, "POST /api/v1/desk/appearance/review": s.adminAppearance, "PUT /api/v1/desk/appearance": s.adminAppearance,
		"GET /api/v1/desk/updates": s.consoleUpdate, "POST /api/v1/desk/updates/check": s.consoleUpdate,
		"POST /api/v1/desk/updates/review": s.consoleUpdate, "POST /api/v1/desk/updates/apply": s.consoleUpdate,
		"GET /api/v1/desk/updates/operations/{id}": s.consoleUpdate,
		"GET /api/v1/desk/settings":                s.deskSettings, "PUT /api/v1/desk/settings": s.deskSettings,
		"PUT /api/v1/desk/remote": s.deskRemote, "POST /api/v1/desk/remote/verify": s.deskRemote, "GET /api/v1/desk/remote/{file}": s.downloadRemote,
		"POST /api/v1/desk/check": s.checkDesk, "POST /api/v1/desk/backups": s.createBackup,
		"GET /api/v1/desk/backups/{file}": s.downloadBackup, "POST /api/v1/desk/restore/review": s.restoreDesk, "POST /api/v1/desk/restore/apply": s.restoreDesk,
	} {
		route(pattern, !strings.HasPrefix(pattern, "GET "), func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
			if !s.deskAdmin(r) {
				return kube.E(403, "Application administration requires cluster-wide administrator access.")
			}
			w.Header().Set("Cache-Control", "private, no-store")
			return h(w, r, c)
		})
	}
}
func (s *Server) deskProfile(w http.ResponseWriter, r *http.Request, _ *http.Client) error {
	if s.Mode != "local" && s.Mode != "managed" {
		return kube.E(403, "Personal storage unavailable for this identity.")
	}
	w.Header().Set("Cache-Control", "private, no-store")
	k := s.profileKey(r)
	var p client.DeskProfile
	var e error
	if r.Method == "GET" {
		e = s.Desk.db.View(func(t state.Tx) error {
			row, err := profile(t, k)
			if err != nil {
				return err
			}
			a, err := readAppearance(t.Get(state.Settings, "appearance"))
			if err != nil {
				return err
			}
			p = row.resolveTheme(a)
			return nil
		})
	} else {
		if err := decodeLimit(w, r, &p, 256<<10); err != nil {
			return err
		}
		if !validProfile(p) {
			return kube.E(400, "Invalid preferences or saved view limit reached.")
		}
		e = s.Desk.db.Update(func(t state.Tx) error {
			current, err := profile(t, k)
			if err != nil {
				return err
			}
			if p.Revision != current.Revision {
				return kube.E(409, "Preferences changed in another session. Reload before editing.")
			}
			a, err := readAppearance(t.Get(state.Settings, "appearance"))
			if err != nil {
				return err
			}
			// An older caller omits themeId. An open tab can also echo a
			// just-withdrawn choice while saving an unrelated preference.
			resolved := current.resolveTheme(a)
			if p.ThemeId == "" || (p.ThemeId == current.ThemeId && !slices.Contains(a.Approved, p.ThemeId)) {
				p.ThemeId = resolved.ThemeId
			}
			if id := p.ThemeId; id != "" && id != "default" && !slices.Contains(a.Approved, id) {
				return kube.E(400, "Choose an approved theme or follow the default.")
			}
			p.ThemeRetired = nil
			p.Revision = deskID()
			return putRecord(t, state.Profiles, k, storedProfile{DeskProfile: p, Generation: a.Generations[p.ThemeId]})
		})
	}
	if e != nil {
		return storeError(e)
	}
	output(w, 200, p)
	return nil
}
func (s *Server) RunDesk(ctx context.Context) {
	if s.Desk == nil {
		return
	}
	if u := s.Desk.updates; u != nil {
		s.Desk.workers.Go(func() { u.cache.Run(ctx) })
		if u.store.Client != nil {
			s.Desk.workers.Go(func() { s.followUpdate(ctx, u) })
		}
	}
	s.resumeInstallations(ctx)
	s.Desk.workers.Go(func() { s.runPower(ctx) })
	s.Desk.workers.Go(func() { s.runLonghorn(ctx) })
	s.Desk.workers.Go(func() { s.Desk.maintain(ctx) })
	if s.Desk.remote != nil {
		s.Desk.workers.Go(func() { s.Desk.runRemote(ctx) })
	}
}
func (d *Desk) Wait() { d.workers.Wait() }
