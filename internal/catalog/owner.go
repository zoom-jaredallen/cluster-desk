package catalog

import (
	"errors"

	"clusterdesk.local/clusterdesk/internal/kube"
)

// A caller without access to this specific ConfigMap can still inspect an
// existing installation. Unknown ownership always blocks new install exports.
func (p *Plan) standaloneOwner(r reader, entry Entry) (bool, error) {
	var marker struct {
		Data struct{ ChartSHA256, ValuesSHA256, State, Revision string }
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
	p.Revision = marker.Data.Revision
	p.State = marker.Data.State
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
