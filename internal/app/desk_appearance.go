package app

import (
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
	strict "sigs.k8s.io/json"
)

//go:embed appearance-presets.json
var presetJSON []byte

var appearancePresets = func() []client.DeskTheme {
	var p []client.DeskTheme
	if err := json.Unmarshal(presetJSON, &p); err != nil {
		panic(err)
	}
	return p
}()

func isPreset(id string) bool {
	return slices.ContainsFunc(appearancePresets, func(p client.DeskTheme) bool { return p.Id == id })
}

// Approval generations invalidate old selections even if an administrator
// reapproves a theme before the user signs in again. Retired custom IDs
// cannot be reused to substitute an unrelated theme.
type appearanceRecord struct {
	client.AppearanceConfig
	Version     int               `json:"version"`
	Generations map[string]string `json:"generations"`
	Retired     []string          `json:"retired,omitempty"`
}

func factoryAppearance() appearanceRecord {
	a := appearanceRecord{AppearanceConfig: client.AppearanceConfig{Revision: "0", DefaultId: "classic", Name: "Cluster Desk", Themes: []client.DeskTheme{}}, Version: 1, Generations: map[string]string{}}
	for _, p := range appearancePresets {
		a.Approved = append(a.Approved, p.Id)
		a.Generations[p.Id] = "0"
	}
	return a
}

func readAppearance(raw []byte) (appearanceRecord, error) {
	if raw == nil {
		return factoryAppearance(), nil
	}
	var a appearanceRecord
	if json.Unmarshal(raw, &a) != nil || a.Version != 1 || a.Revision == "" {
		return a, errors.New("invalid appearance record")
	}
	return a, nil
}

func (d *Desk) appearance() (a appearanceRecord, err error) {
	err = d.db.View(func(t state.Tx) error {
		a, err = readAppearance(t.Get(state.Settings, "appearance"))
		return err
	})
	return
}

func (a appearanceRecord) defaultTheme() client.DeskTheme {
	for _, themes := range [][]client.DeskTheme{appearancePresets, a.Themes} {
		for _, p := range themes {
			if p.Id == a.DefaultId {
				return p
			}
		}
	}
	return appearancePresets[0]
}

func brandURL(data string) string {
	if data == "" {
		return ""
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return ""
	}
	return "/branding/" + deskDigest(raw)
}

func (a appearanceRecord) public(initial bool) client.AppearancePublic {
	v := client.AppearancePublic{Revision: a.Revision, Name: a.Name, DefaultId: a.DefaultId, Logo: brandURL(a.Logo), Icon: brandURL(a.Icon), Approved: a.Approved, Themes: []client.DeskTheme{}}
	if initial {
		v.Approved = []string{a.DefaultId}
		v.Themes = []client.DeskTheme{a.defaultTheme()}
	} else {
		for _, theme := range a.Themes {
			if slices.Contains(a.Approved, theme.Id) {
				v.Themes = append(v.Themes, theme)
			}
		}
	}
	return v
}

func (s *Server) deskAppearance(w http.ResponseWriter, r *http.Request, _ *http.Client) error {
	w.Header().Set("Cache-Control", "private, no-store")
	a, err := s.Desk.appearance()
	if err != nil {
		return storeError(err)
	}
	output(w, 200, a.public(false))
	return nil
}

func changedAppearance(old, next client.AppearanceConfig) []string {
	var changed []string
	for _, field := range []struct {
		name    string
		changed bool
	}{
		{"name", old.Name != next.Name}, {"defaultId", old.DefaultId != next.DefaultId},
		{"approved", !slices.Equal(old.Approved, next.Approved)}, {"themes", !slices.Equal(old.Themes, next.Themes)},
		{"logo", old.Logo != next.Logo}, {"icon", old.Icon != next.Icon},
	} {
		if field.changed {
			changed = append(changed, field.name)
		}
	}
	return changed
}

func (a appearanceRecord) publish(c client.AppearanceConfig) appearanceRecord {
	c.Revision = deskID()
	next := appearanceRecord{AppearanceConfig: c, Version: 1, Generations: map[string]string{}, Retired: a.Retired}
	for _, id := range c.Approved {
		generation, ok := a.Generations[id]
		if !ok {
			generation = c.Revision
		}
		next.Generations[id] = generation
	}
	for _, old := range a.Themes {
		if !slices.ContainsFunc(c.Themes, func(p client.DeskTheme) bool { return p.Id == old.Id }) {
			next.Retired = append(next.Retired, old.Id)
		}
	}
	return next
}

func (s *Server) adminAppearance(w http.ResponseWriter, r *http.Request, _ *http.Client) error {
	current, err := s.Desk.appearance()
	if err != nil {
		return storeError(err)
	}
	if r.Method == "GET" {
		output(w, 200, current.AppearanceConfig)
		return nil
	}
	created(w, current.Revision)
	var review client.AppearanceReview
	var dst any = &review.Config
	if r.Method == "PUT" {
		dst = &review
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 512<<10))
	if err != nil {
		return kube.E(400, "Appearance requests must be at most 512 KiB.")
	}
	if problems, err := strict.UnmarshalStrict(raw, dst); err != nil || len(problems) > 0 {
		return kube.E(400, "Invalid appearance request.")
	}
	c := &review.Config
	if c.Revision == "" {
		return kube.E(400, "Include the current appearance revision.")
	}
	stale := kube.E(409, "Appearance changed. Reload and review your draft again.")
	if current.Revision != c.Revision {
		return stale
	}
	if err := normalizeAppearance(c); err != nil {
		return err
	}
	for _, theme := range c.Themes {
		if slices.Contains(current.Retired, theme.Id) {
			return kube.E(400, "A deleted theme ID cannot be reused. Create a new theme.")
		}
	}
	review.Changed = changedAppearance(current.AppearanceConfig, *c)
	audit := func(revision string) {
		created(w, revision)
		if recorder, ok := w.(*activityWriter); ok {
			recorder.action = strings.Join(review.Changed, ",")
		}
	}
	audit(current.Revision)
	normalized, err := json.Marshal(c)
	if err != nil {
		return err
	}
	binding := s.profileKey(r) + ":" + deskDigest(normalized)
	if r.Method == "POST" {
		review.Ticket, err = s.Desk.appearanceTickets.issue(binding, time.Now())
		if err != nil {
			return err
		}
		output(w, 200, review)
		return nil
	}
	if !s.Desk.appearanceTickets.consume(review.Ticket, binding, time.Now()) {
		return kube.E(409, "Review the same appearance settings and publish within five minutes.")
	}
	next := current.publish(*c)
	err = s.Desk.db.Update(func(t state.Tx) error {
		live, err := readAppearance(t.Get(state.Settings, "appearance"))
		if err != nil {
			return err
		}
		if live.Revision != c.Revision {
			return stale
		}
		return putRecord(t, state.Settings, "appearance", next)
	})
	if err != nil {
		return storeError(err)
	}
	audit(next.Revision)
	output(w, 200, next.AppearanceConfig)
	return nil
}
