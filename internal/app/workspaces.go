package app

import (
	"crypto/ed25519"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
	"k8s.io/apimachinery/pkg/util/version"
)

var workspaceIDs = []string{"cert-manager", "longhorn", "kubevirt", "cdi"}

// Local installation metadata stays outside portable application backups.
// Restoring someone else's backup must never install executable code.
type workspaceRecord struct {
	Revision string
	Status   string
	Bundle   string
	Previous string
}
type workspaceCode struct {
	Source  string `json:"source"`
	ID      string `json:"id"`
	Version string `json:"version"`
	Host    int    `json:"host"`
	JS      []byte `json:"js"`
	CSS     []byte `json:"css"`
}

func workspaceKey() ed25519.PublicKey {
	b, e := base64.StdEncoding.Strict().DecodeString(os.Getenv("CLUSTERDESK_WORKSPACE_KEY"))
	if e != nil || len(b) != ed25519.PublicKeySize {
		return nil
	}
	return b
}
func workspaceHash(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	h := sha512.Sum384(b)
	return hex.EncodeToString(h[:])
}
func verifyWorkspace(id, bundle string) (workspaceCode, error) {
	var c workspaceCode
	payload, sig, ok := strings.Cut(bundle, ".")
	key := workspaceKey()
	b, e := base64.StdEncoding.Strict().DecodeString(payload)
	signature, se := base64.StdEncoding.Strict().DecodeString(sig)
	if !ok || len(key) == 0 || e != nil || se != nil || !ed25519.Verify(key, append([]byte("clusterdesk-workspace-v1\n"), b...), signature) {
		return c, kube.E(400, "Package signature does not match the trusted workspace publisher.")
	}
	if json.Unmarshal(b, &c) != nil || c.ID != id || c.Host != 2 || len(c.JS) == 0 || len(c.JS)+len(c.CSS) > 1<<20 || len(c.Version) > 64 {
		return c, kube.E(400, "Check the workspace name, host ABI and package size.")
	}
	if _, err := version.ParseSemantic(c.Version); err != nil {
		return c, kube.E(400, "Invalid workspace version.")
	}
	return c, nil
}
func (s *Server) bundledVersion(id string) string {
	if s.Files == nil {
		return ""
	}
	b, _ := fs.ReadFile(s.Files, "workspaces/"+id+"/manifest.json")
	var meta struct{ Version string }
	if json.Unmarshal(b, &meta) != nil {
		return ""
	}
	return meta.Version
}
func workspaceRead(tx state.Tx, id string) (workspaceRecord, error) {
	var rec workspaceRecord
	if tx != nil {
		if raw := tx.Get(state.Meta, "workspace/"+id); raw != nil {
			return rec, json.Unmarshal(raw, &rec)
		}
	}
	return workspaceRecord{Revision: "initial", Status: "bundled"}, nil
}
func describeWorkspace(id, base string, rec workspaceRecord) (client.WorkspaceEntry, workspaceCode) {
	entry := client.WorkspaceEntry{Id: id, State: rec.Status, Version: base, Revision: deskDigest([]byte(rec.Revision + "|" + base + "|" + string(workspaceKey())))}
	var code workspaceCode
	if rec.Status == "removed" {
		entry.Version = ""
		return entry, code
	}
	if rec.Bundle != "" {
		var err error
		code, err = verifyWorkspace(id, rec.Bundle)
		if err != nil {
			entry.State = "blocked"
			entry.Version = ""
			return entry, workspaceCode{}
		}
		if rec.Status == "installed" && rec.Previous != "" {
			if old, e := verifyWorkspace(id, rec.Previous); e == nil && newerBuild(old.Version, base, base) {
				entry.Previous = old.Version
			}
		}
		entry.Version = code.Version
		entry.Bytes = len(code.JS) + len(code.CSS)
		entry.Script = workspaceHash(code.JS)
		entry.Style = workspaceHash(code.CSS)
	}
	return entry, code
}
func (s *Server) listWorkspaces(w http.ResponseWriter, r *http.Request, _ *http.Client) error {
	list := client.WorkspaceList{CanManage: s.deskAdmin(r)}
	if key := workspaceKey(); key != nil {
		list.Publisher = deskDigest(key)
	}
	read := func(tx state.Tx) error {
		for _, id := range workspaceIDs {
			rec, err := workspaceRead(tx, id)
			if err != nil {
				return err
			}
			entry, _ := describeWorkspace(id, s.bundledVersion(id), rec)
			list.Items = append(list.Items, entry)
		}
		return nil
	}
	if s.Desk == nil {
		_ = read(nil)
	} else if err := s.Desk.db.View(read); err != nil {
		return storeError(err)
	}
	output(w, 200, list)
	return nil
}
func (s *Server) changeWorkspace(w http.ResponseWriter, r *http.Request, _ *http.Client) error {
	var in client.WorkspaceChange
	if err := decodeLimit(w, r, &in, 2<<20); err != nil {
		return err
	}
	if !slices.Contains(workspaceIDs, in.Id) || !slices.Contains([]string{"review", "install", "upgrade", "enable", "disable", "remove", "restore", "rollback"}, in.Action) {
		return kube.E(400, "Unknown workspace or action.")
	}
	if audit, ok := w.(*activityWriter); ok {
		audit.action = in.Action
		audit.resource = in.Id
	}
	base := s.bundledVersion(in.Id)
	if in.Release != "" || in.Digest != "" || in.Source != "" {
		var e error
		in.Bundle, e = s.downloadUpdate(r.Context(), in, base)
		if e != nil {
			return e
		}
	}
	var out client.WorkspaceEntry
	change := func(tx state.Tx) error {
		rec, err := workspaceRead(tx, in.Id)
		if err != nil {
			return err
		}
		current, _ := describeWorkspace(in.Id, base, rec)
		if current.Revision != in.Revision {
			return kube.E(409, "Workspace changed. Refresh and review again.")
		}
		conflict := kube.E(409, "This action is unavailable for the current workspace state.")
		switch in.Action {
		case "review", "install", "upgrade":
			if in.Action == "install" && current.State != "removed" || in.Action == "upgrade" && current.State != "bundled" && current.State != "installed" {
				return conflict
			}
			c, err := verifyWorkspace(in.Id, in.Bundle)
			if err != nil {
				return err
			}
			if in.Release != "" && (c.Version != in.Release || c.Source != in.Source) {
				return kube.E(409, "Signed source or version differs from the reviewed release.")
			}
			v, _ := version.ParseSemantic(c.Version)
			floor, err := version.ParseSemantic(base)
			if err != nil || !floor.LessThan(v) {
				return kube.E(400, "Select a newer version than the bundled workspace.")
			}
			if prev, err := version.ParseSemantic(current.Version); err == nil && !prev.LessThan(v) {
				return kube.E(400, "Select a newer version than the installed workspace.")
			}
			rec.Previous = rec.Bundle
			rec.Bundle = in.Bundle
			rec.Status = "installed"
		case "rollback":
			if current.State != "installed" || current.Previous == "" {
				return conflict
			}
			rec.Bundle = rec.Previous
			rec.Previous = ""
		case "disable":
			if current.State != "bundled" && current.State != "installed" {
				return conflict
			}
			rec.Status = "disabled"
		case "enable":
			if current.State != "disabled" {
				return conflict
			}
			rec.Status = "bundled"
			if rec.Bundle != "" {
				rec.Status = "installed"
			}
		case "remove":
			if current.State == "removed" {
				return conflict
			}
			rec = workspaceRecord{Status: "removed"}
		case "restore":
			if base == "" || current.State == "bundled" {
				return conflict
			}
			rec = workspaceRecord{Status: "bundled"}
		}
		if in.Action != "review" {
			rec.Revision = deskID()
			if err := putRecord(tx, state.Meta, "workspace/"+in.Id, rec); err != nil {
				return err
			}
		}
		out, _ = describeWorkspace(in.Id, base, rec)
		return nil
	}
	run := s.Desk.db.Update
	if in.Action == "review" {
		run = s.Desk.db.View
	}
	if err := run(change); err != nil {
		return storeError(err)
	}
	output(w, 200, out)
	return nil
}
func (s *Server) workspaceAsset(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id := r.PathValue("package")
	if s.Desk == nil || !s.authenticated(s.Sessions.Token(r)) || !slices.Contains(workspaceIDs, id) {
		http.NotFound(w, r)
		return
	}
	var rec workspaceRecord
	err := s.Desk.db.View(func(tx state.Tx) error { var e error; rec, e = workspaceRead(tx, id); return e })
	if err != nil || rec.Status != "installed" {
		http.NotFound(w, r)
		return
	}
	entry, c := describeWorkspace(id, "", rec)
	if entry.State != "installed" || entry.Script == "" {
		http.NotFound(w, r)
		return
	}
	switch r.PathValue("asset") {
	case entry.Script + ".js":
		w.Header().Set("Content-Type", "text/javascript")
		bodyFailures.writeBody(w, c.JS)
	case entry.Style + ".css":
		if entry.Style == "" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/css")
		bodyFailures.writeBody(w, c.CSS)
	default:
		http.NotFound(w, r)
	}
}
