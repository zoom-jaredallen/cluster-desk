package app

import (
	"bytes"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net/http"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/yaml"
)

// This creates a Git draft only. It has no apply token or privileged execution
// path. The repository owner must check live inputs again before merging.
func (s *Server) pkiPlatformReview(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	if !s.sharedObservability(r) {
		return kube.E(403, "Platform reviews require cluster-wide administration.")
	}
	var in client.PKIPlatformIntent
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if !kube.Label(in.Namespace) || !kube.Label(in.Name) {
		return kube.E(400, "Choose a namespace and a short DNS label for the new resource.")
	}
	a := platformBundle
	switch in.Kind {
	case "Bundle":
		if !kube.Label(in.TrustNamespace) || !kube.Name(in.ConfigMap) || in.Days != nil {
			return kube.E(400, "Specify the trust namespace and public ConfigMap.")
		}
	case "PrometheusRule":
		if in.Days == nil || *in.Days < 1 || *in.Days > 90 || in.ConfigMap != "" || in.TrustNamespace != "" {
			return kube.E(400, "Choose a threshold from 1 to 90 days.")
		}
		a = platformRule
	default:
		return kube.E(400, "Choose a supported review.")
	}
	created(w, in.Name)
	ctx := r.Context()
	c := kube.NewClients(s.Cluster.Base, h)
	if err := a.check(ctx, c, "get"); err != nil {
		return certError(err, "Check the extension API and discovery permission.")
	}
	core, err := c.CoreV1()
	if err != nil {
		return err
	}
	ns, err := core.Namespaces().Get(ctx, in.Namespace, meta.GetOptions{})
	if err != nil {
		return certError(err, "Check the destination namespace and read permission.")
	}
	if ns.Name != in.Namespace || ns.UID == "" || ns.DeletionTimestamp != nil || ns.Status.Phase != "Active" || ns.Labels["kubernetes.io/metadata.name"] != in.Namespace {
		return kube.E(409, "Choose an active namespace with its standard identity label.")
	}
	dyn, err := c.Dynamic()
	if err != nil {
		return err
	}
	api := dyn.Resource(a.resource())
	metadata := object{"name": in.Name}
	if a.namespaced {
		metadata["namespace"] = in.Namespace
		_, err = api.Namespace(in.Namespace).Get(ctx, in.Name, meta.GetOptions{})
	} else {
		_, err = api.Get(ctx, in.Name, meta.GetOptions{})
	}
	if err = platformUnused(err); err != nil {
		return err
	}
	out := client.PKIPlatformDraft{Checks: []string{fmt.Sprintf("Target namespace %s · UID %s. Recheck identity and name availability before merging.", ns.Name, ns.UID)}}
	var spec object
	if a.namespaced {
		// Select the certificate namespace explicitly and remove replica labels.
		// A zero timestamp means expiry is unknown, so exclude it from expiry alarms.
		expr := fmt.Sprintf(`min by (namespace, name) (certmanager_certificate_expiration_timestamp_seconds{namespace="%s"} > 0) - time() < %d`, ns.Name, *in.Days*86400)
		rule := object{"alert": "CertificateExpiry", "expr": expr, "for": "15m", "labels": object{"severity": "warning"}, "annotations": object{"summary": "Certificate {{ $labels.namespace }}/{{ $labels.name }} expires within the warning window or has expired."}}
		spec = object{"groups": []any{object{"name": "certificate-expiry", "rules": []any{rule}}}}
		out.Checks = append(out.Checks, "Verify the scraped metric uses namespace and name for certificate identity. Add the labels your Prometheus rule selector requires.", "One alert per certificate after 15 minutes. Missing series and zero timestamps are excluded. Check scrape health separately.", "Test firing and recovery in Alertmanager. Configure routing, resolved notifications and time-limited silences there.")
	} else {
		_, err = core.ConfigMaps(in.Namespace).Get(ctx, in.Name, meta.GetOptions{})
		if err = platformUnused(err); err != nil {
			return err
		}
		cm, err := core.ConfigMaps(in.TrustNamespace).Get(ctx, in.ConfigMap, meta.GetOptions{})
		if err != nil {
			return certError(err, "Check the source ConfigMap and read permission.")
		}
		if cm.Namespace != in.TrustNamespace || cm.Name != in.ConfigMap || cm.UID == "" || cm.ResourceVersion == "" || cm.DeletionTimestamp != nil {
			return kube.E(409, "Cannot verify the public source identity.")
		}
		prints, err := platformRoots([]byte(cm.Data["ca.crt"]), time.Now())
		if err != nil {
			return err
		}
		out.Checks = append(out.Checks, fmt.Sprintf("Confirm trust-manager reads %s. The Bundle cannot pin that namespace. Verify %s/ca.crt, UID %s, revision %s and every fingerprint independently.", cm.Namespace, cm.Name, cm.UID, cm.ResourceVersion))
		out.Checks = append(out.Checks, prints...)
		out.Checks = append(out.Checks, "Future source updates change trust automatically. Restrict source writers. Overlap old and new roots until all consumers reload and validate the new chain.", "Verify the Bundle sync condition and destination ConfigMap. Namespace recreation with the same name also matches this selector.")
		spec = object{"sources": []any{object{"configMap": object{"name": in.ConfigMap, "key": "ca.crt"}}}, "target": object{"configMap": object{"key": "ca.crt"}, "namespaceSelector": object{"matchLabels": object{"kubernetes.io/metadata.name": ns.Name}}}}
	}
	data, err := yaml.Marshal(object{"apiVersion": a.resource().GroupVersion().String(), "kind": a.kind, "metadata": metadata, "spec": spec})
	if err != nil {
		return kube.E(500, "Could not render the review.")
	}
	out.Manifest = string(data)
	output(w, 200, out)
	return nil
}

func platformUnused(err error) error {
	if err == nil {
		return kube.E(409, "A resource already uses this name. Choose another name.")
	}
	if platformState(err) != "missing" {
		return certError(err, "Check read permission before using this name.")
	}
	return nil
}

func platformRoots(raw []byte, now time.Time) ([]string, error) {
	invalid := kube.E(422, "Use ca.crt containing only 1–16 currently valid public CA certificates.")
	var checks []string
	raw = bytes.TrimSpace(raw)
	count := bytes.Count(raw, []byte("-----BEGIN "))
	if count < 1 || count > 16 || len(raw) > 128<<10 {
		return nil, invalid
	}
	for len(raw) > 0 {
		if !bytes.HasPrefix(raw, []byte("-----BEGIN CERTIFICATE-----")) {
			return nil, invalid
		}
		block, rest := pem.Decode(raw)
		if block == nil || block.Type != "CERTIFICATE" || len(block.Headers) != 0 {
			return nil, invalid
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil || !cert.BasicConstraintsValid || !cert.IsCA || cert.KeyUsage != 0 && cert.KeyUsage&x509.KeyUsageCertSign == 0 || now.Before(cert.NotBefore) || !now.Before(cert.NotAfter) {
			return nil, invalid
		}
		checks = append(checks, fmt.Sprintf("SHA-256 %X · expires %s", sha256.Sum256(cert.Raw), cert.NotAfter.UTC().Format(time.RFC3339)))
		raw = bytes.TrimSpace(rest)
	}
	if len(checks) != count {
		return nil, invalid
	}
	return checks, nil
}
