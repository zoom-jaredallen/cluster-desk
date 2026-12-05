package app

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

func (s *Server) registerPKIExport(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	state := newExportState()
	for _, op := range []string{"inspect", "review", "enroll", "register", "download"} {
		route("POST /api/v1/namespaces/{ns}/pki/certificates/{name}/export/"+op, true, func(w http.ResponseWriter, r *http.Request, h *http.Client) error {
			return s.pkiExport(state, op, w, r, h)
		})
	}
}
func exportAuditDetail(w http.ResponseWriter, detail string) {
	if recorder, ok := w.(*activityWriter); ok {
		recorder.exportDetail = detail
	}
}
func exportStale() error {
	return kube.E(409, "The export review expired, changed or was already used. Review again.")
}

func (s *Server) pkiExport(state *exportState, op string, w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	var intent client.PKIExportIntent
	var download client.PKIExportDownload
	var t exportTicket
	finish := op == "register" || op == "download"
	switch op {
	case "inspect":
		var target client.PKIExportTarget
		if err := decode(w, r, &target); err != nil {
			return err
		}
		intent.UID = target.UID
	case "review":
		if err := decode(w, r, &intent); err != nil {
			return err
		}
		if intent.Format == "enroll" {
			return exportDenied()
		}
	case "enroll":
		var enroll client.PKIExportEnrollment
		if err := decode(w, r, &enroll); err != nil {
			return err
		}
		intent = client.PKIExportIntent{UID: enroll.UID, Format: "enroll", Exporter: enroll.Exporter}
	case "register", "download":
		if op == "register" {
			var registration client.PKIExportRegistration
			if err := decode(w, r, &registration); err != nil {
				return err
			}
			download.Ticket, download.Response = registration.Ticket, registration.Response
		} else if err := decode(w, r, &download); err != nil {
			return err
		}
		var ok bool
		t, ok = state.take(download.Ticket)
		if !ok || (op == "register") != (t.intent.Format == "enroll") {
			return exportStale()
		}
		intent = t.intent
	default:
		return exportDenied()
	}
	switch intent.Format {
	case "pem", "der", "chain", "ca", "pkcs8", "pfx", "enroll":
		exportAuditDetail(w, "format="+intent.Format)
	default:
		if op != "inspect" {
			return exportDenied()
		}
	}
	if intent.UID == "" {
		return exportStale()
	}
	access, err := s.exportAccess(r)
	if err != nil {
		return err
	}
	if !state.allow(s.principal(r).actor) {
		return kube.E(429, "Too many export attempts. Wait one minute.")
	}
	binding := s.exportBinding(w, r, access, !finish)
	if finish && t.binding != binding {
		return exportStale()
	}
	select {
	case state.slots <- struct{}{}:
		defer func() { <-state.slots }()
	default:
		return kube.E(429, "Two exports are active. Try again shortly.")
	}
	ns, name := r.PathValue("ns"), r.PathValue("name")
	clients := kube.NewClients(s.Cluster.Base, h)
	snapshot, err := resolveExport(r.Context(), clients, ns, name, intent.UID, access)
	if err != nil {
		return err
	}
	if a, ok := w.(*activityWriter); ok {
		a.certificateUID = intent.UID
	}
	if op == "inspect" {
		output(w, 200, snapshot.source)
		return nil
	}
	user, err := access.authorize(intent, snapshot.source)
	if err != nil {
		return err
	}
	detail := "format=" + intent.Format + " " + snapshot.identity
	exportAuditDetail(w, detail)
	origin := strings.TrimSuffix(s.PublicURL, "/")
	if !finish {
		t = exportTicket{intent: intent, identity: snapshot.identity, binding: binding, expires: time.Now().Add(2 * time.Minute)}
		result := client.PKIExportReview{Source: snapshot.source, Expires: int(t.expires.Unix())}
		if user.Exporter != "" {
			wa, err := exportWebAuthn(origin)
			if err != nil {
				return err
			}
			var options any
			if op == "enroll" {
				options, t.session, err = wa.BeginRegistration(user)
			} else {
				options, t.session, err = wa.BeginLogin(user)
			}
			if err != nil {
				return exportVerifyError()
			}
			raw, err := json.Marshal(options)
			if err != nil {
				return exportVerifyError()
			}
			result.Options = string(raw)
		}
		result.Ticket, err = state.issue(t)
		if err != nil {
			return err
		}
		output(w, 200, result)
		return nil
	}
	if snapshot.identity != t.identity {
		return exportStale()
	}
	private := user.Exporter != ""
	if private {
		wa, err := exportWebAuthn(origin)
		if err != nil {
			return err
		}
		if op == "register" {
			approval, err := exportApproval(wa, user, t, download.Response)
			if err != nil {
				return err
			}
			if !time.Now().Before(t.expires) {
				return exportStale()
			}
			exportAuditDetail(w, "pending independent approval exporter="+user.Exporter+" credential="+approval.Fingerprint)
			output(w, 200, approval)
			return nil
		}
		if download.Confirm != ns+"/"+name || !exportPassword(download.Password, download.ConfirmPassword) {
			return kube.E(400, "Confirm the exact namespace/name and enter the same strong file password twice.")
		}
		if err := state.verify(wa, user, t, download.Response); err != nil {
			return err
		}
		detail += " exporter=" + user.Exporter + " credential=" + exportDigest(user.Credential.ID)
		exportAuditDetail(w, detail)
	} else if download.Response != "" || download.Password != "" || download.ConfirmPassword != "" || download.Confirm != "" {
		return exportDenied()
	}
	artifact, err := snapshot.material.encode(intent.Format, download.Password)
	if err != nil {
		return err
	}
	defer clear(artifact.data)
	if private {
		// Verification and password encryption take time. Repeat both authorization
		// layers and compare every live identity before releasing private material.
		access, err = s.exportAccess(r)
		if err != nil {
			return err
		}
		if s.exportBinding(w, r, access, false) != binding {
			return exportStale()
		}
		fresh, err := resolveExport(r.Context(), clients, ns, name, intent.UID, access)
		if err != nil {
			return err
		}
		if fresh.identity != t.identity {
			return exportStale()
		}
		if _, err = access.authorize(intent, fresh.source); err != nil {
			return err
		}
	}
	if !time.Now().Before(t.expires) || r.Context().Err() != nil {
		return exportStale()
	}
	audit := ActivityEntry{Time: time.Now().UTC(), Actor: s.principal(r).actor, Namespace: ns, Resource: name, Action: "Export authorized, transfer unknown " + detail, Status: 202, RequestID: w.Header().Get("X-Request-ID")}
	if err = s.Activity.recordExportStart(audit, private); private && err != nil {
		return kube.E(503, "Activity could not persist the export authorization. No file was released.")
	}
	if !time.Now().Before(t.expires) || r.Context().Err() != nil {
		return exportStale()
	}
	w.Header().Set("Content-Type", artifact.media)
	w.Header().Set("Content-Disposition", `attachment; filename="`+name[:min(len(name), 200)]+artifact.suffix+`"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(artifact.data)))
	exportAuditDetail(w, "transfer unknown "+detail)
	n, writeErr := w.Write(artifact.data)
	flushErr := http.NewResponseController(w).Flush()
	switch {
	case writeErr != nil || n != len(artifact.data) || r.Context().Err() != nil:
		exportAuditDetail(w, "transfer interrupted "+detail)
	case flushErr == nil:
		exportAuditDetail(w, "sent by server, browser save unknown "+detail)
	}
	// Response has started. Never append a JSON error to a binary attachment.
	return nil
}
