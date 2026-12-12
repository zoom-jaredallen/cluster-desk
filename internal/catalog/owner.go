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
		Metadata struct{ UID, DeletionTimestamp string }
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
	if "sha256:"+marker.Data.ChartSHA256 != entry.ChartArchiveDigest || "sha256:"+marker.Data.ValuesSHA256 != entry.ValuesHash {
		p.blocked("A standalone release marker exists with different inputs. Inspect its owner before changing the release.")
		return true, nil
	}
	p.Owner = "Standalone Helm release cert-manager/cert-manager"
	p.StandaloneMarkerUID = marker.Metadata.UID
	p.Revision = marker.Data.Revision
	p.State = marker.Data.State
	if marker.Metadata.UID != "" && marker.Metadata.DeletionTimestamp == "" &&
		marker.Data.MarkerUID == marker.Metadata.UID && marker.Data.Version == entry.Version &&
		marker.Data.Release == "cert-manager" && marker.Data.NamespaceUID != "" {
		p.Operation = marker.Data.Operation
		p.NamespaceUID = marker.Data.NamespaceUID
	}
	p.Summary = "Use the standalone report and Helm history to inspect this release. Rerun the same approved install to verify an interrupted operation."
	return true, nil
}

func (p *Plan) retention(r reader) {
	var certs list
	retention := "Certificate inventory unknown · retain data"
	if err := r.get("/apis/cert-manager.io/v1/certificates?limit=1", &certs); err == nil && certs.Items != nil {
		retention = "No live Certificates observed"
		if len(certs.Items) > 0 {
			retention = "Live Certificates present · retain CRDs, Secrets and issuer configuration"
		}
	}
	p.Checks = append(p.Checks, Check{"Removal preflight", retention})
}
