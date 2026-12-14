package catalog

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"clusterdesk.local/clusterdesk/internal/kube"
)

// StandaloneMarker reads just the named marker while an interrupted install
// may still be running. A terminal observation also needs full owner review.
func StandaloneMarker(ctx context.Context, c *http.Client, base string) (Plan, error) {
	idx, err := currentIndex()
	if err != nil {
		return Plan{}, err
	}
	entry := idx.Entries[0]
	p := Plan{Version: entry.Version, Digest: entry.ChartDigest, ValuesHash: entry.ValuesHash}
	_, err = p.standaloneOwner(reader{ctx, c, strings.TrimRight(base, "/")}, entry)
	return p, err
}

// A caller without access to this specific ConfigMap can still inspect an
// existing installation. Unknown ownership always blocks new install exports.
func (p *Plan) standaloneOwner(r reader, entry Entry) (bool, error) {
	var marker struct {
		Metadata struct{ UID, ResourceVersion, DeletionTimestamp string }
		Data     struct{ ChartSHA256, ValuesSHA256, State, Revision, Operation, NamespaceUID, MarkerUID, Release, Version string }
	}
	err := r.get("/api/v1/namespaces/cert-manager/configmaps/clusterdesk-cert-manager-release", &marker)
	if notFound(err) {
		return false, nil
	}
	if err != nil {
		var api *kube.Error
		if errors.As(err, &api) && api.Code == 403 && entry.State == "detected" {
			return false, nil
		}
		return false, err
	}
	prior := entry.Version == "v1.21.3" && marker.Data.Version == "v1.21.2" && marker.Data.ChartSHA256 == previousArchive && marker.Data.ValuesSHA256 == previousHash
	if !prior && ("sha256:"+marker.Data.ChartSHA256 != entry.ChartArchiveDigest || "sha256:"+marker.Data.ValuesSHA256 != entry.ValuesHash) {
		p.blocked("A standalone release marker exists with different inputs. Inspect its owner before changing the release.")
		return true, nil
	}
	p.Owner = "Standalone Helm release cert-manager/cert-manager"
	p.StandaloneMarkerUID = marker.Metadata.UID
	p.Revision = marker.Data.Revision
	p.State = marker.Data.State
	if marker.Metadata.UID != "" && marker.Metadata.DeletionTimestamp == "" &&
		marker.Data.MarkerUID == marker.Metadata.UID && (marker.Data.Version == entry.Version || prior) &&
		marker.Data.Release == "cert-manager" && marker.Data.NamespaceUID != "" {
		p.Operation = marker.Data.Operation
		p.MarkerRevision = marker.Metadata.ResourceVersion
		p.StandaloneVersion = marker.Data.Version
		if p.State == "installed" {
			p.InstalledVersion = marker.Data.Version
		}
		if marker.Data.State == "installed" && p.canChange() && entry.Version == "v1.21.3" {
			p.Change = "rollback"
			if prior {
				p.Change = "upgrade"
			}
		}
		p.NamespaceUID = marker.Data.NamespaceUID
	}
	p.Summary = "Use the standalone report and Helm history to inspect this release. Rerun the same approved install to verify an interrupted operation."
	if p.State == "changing" {
		p.Summary = "A version change started. Check Helm history, release values and rollout health before recovering the marker. Do not replay the change."
	} else if p.State == "installed" {
		p.Summary = "Check the standalone release and Helm history before maintenance. The administrator tool verifies live ownership again."
	}
	return true, nil
}

// Check presence only, without exporting resource names or credential data.
// The installer repeats the full inventory immediately before removal.
func (p *Plan) retention(r reader) {
	summary := emptyRetention
	for _, name := range []string{"Certificates", "CertificateRequests", "Issuers", "ClusterIssuers", "Orders", "Challenges"} {
		group := "cert-manager.io"
		if name == "Orders" || name == "Challenges" {
			group = "acme.cert-manager.io"
		}
		var result list
		err := r.get("/apis/"+group+"/v1/"+strings.ToLower(name)+"?limit=1", &result)
		state := "Unknown"
		if err == nil && len(result.Items) > 0 {
			state = "Present"
		} else if err == nil && result.Items != nil && result.Metadata.Continue == "" {
			state = "None observed"
		}
		if state != "None observed" {
			summary = "Blocked · resolve live dependencies and incomplete checks before removal"
		}
		p.Checks = append(p.Checks, Check{name, state})
	}
	p.Checks = append(p.Checks, Check{"Removal preflight", summary})
}
