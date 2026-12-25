package app

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	cmutil "github.com/cert-manager/cert-manager/pkg/api/util"
	cm "github.com/cert-manager/cert-manager/pkg/apis/certmanager/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

func newPKIReport() client.PKIReport {
	return client.PKIReport{Items: []client.PKIRecord{}, Warnings: []string{}}
}

func pkiRow(kind string, obj meta.Object, state string) client.PKIRecord {
	row := client.PKIRecord{Kind: kind, Name: obj.GetName(), Namespace: obj.GetNamespace(), UID: string(obj.GetUID()), ResourceVersion: obj.GetResourceVersion(), State: state}
	if t := obj.GetCreationTimestamp(); !t.IsZero() {
		row.Time = t.UTC().Format(time.RFC3339)
	}
	if parent := meta.GetControllerOfNoCopy(obj); parent != nil {
		row.Parent = parent.Name
	}
	return row
}

func pkiCollect(ctx context.Context, report *client.PKIReport, label string, scopes []string, read diagnosticPage[client.PKIRecord]) bool {
	result := diagnosticRead(ctx, scopes, meta.ListOptions{}, read)
	report.Items = append(report.Items, result.items...)
	if result.state != "available" {
		report.Warnings = append(report.Warnings, label+" coverage is "+result.state+". Check permissions and inventory size.")
	}
	return result.state == "available"
}

func pkiRequestRow(v *cm.CertificateRequest, decide bool) client.PKIRecord {
	row := pkiRow("CertificateRequest", v, "Pending")
	row.Issuer = v.Spec.IssuerRef.Name
	row.IssuerKind = v.Spec.IssuerRef.Kind
	if row.IssuerKind == "" {
		row.IssuerKind = "Issuer"
	}
	if ref := meta.GetControllerOfNoCopy(v); ref != nil && ref.Kind == "Certificate" && ref.APIVersion == certAPIVersion {
		row.Certificate = ref.Name
	}
	if n, err := strconv.Atoi(v.Annotations["cert-manager.io/certificate-revision"]); err == nil {
		row.Revision = &n
	}
	if cmutil.CertificateRequestIsApproved(v) {
		row.State = "Approved"
		decide = false
	}
	if ready := cmutil.GetCertificateRequestCondition(v, cm.CertificateRequestConditionReady); ready != nil {
		row.Reason = pkiReason(ready.Reason)
		if ready.Status == "True" {
			row.State = "Issued"
			decide = false
		} else if ready.Reason == "Failed" {
			row.State = "Failed"
			decide = false
		}
	}
	if denied := cmutil.GetCertificateRequestCondition(v, cm.CertificateRequestConditionDenied); denied != nil {
		row.State = "Denied"
		decide = false
	}
	row.CanDecide = &decide
	row.Detail = "Requester " + v.Spec.Username
	summary, err := pkiCSR(&v.Spec)
	if err != nil {
		row.Detail += " · Invalid CSR signature or encoding"
	} else {
		row.Detail += " · " + summary
	}
	return row
}

func pkiCanApprove() bool { return os.Getenv("CLUSTERDESK_PKI_APPROVALS") == "true" }

func (s *Server) pkiRequests(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	access, err := s.operationsAccess(r, r.URL.Query().Get("namespace"))
	if err != nil {
		return err
	}
	api, err := kube.NewClients(s.Cluster.Base, h).CertManagerV1()
	if err != nil {
		return certError(err, "Cannot open the certificate client.")
	}
	report := newPKIReport()
	ctx := r.Context()
	pkiCollect(ctx, &report, "CertificateRequest", access.scopes, func(ns string, o meta.ListOptions) ([]client.PKIRecord, string, error) {
		list, err := api.CertificateRequests(ns).List(ctx, o)
		if err != nil {
			return nil, "", err
		}
		rows := []client.PKIRecord{}
		for i := range list.Items {
			v := &list.Items[i]
			if !kube.Label(v.Namespace) || ns != "" && v.Namespace != ns || !kube.Name(v.Name) || v.UID == "" {
				return nil, "", kube.E(502, "Unexpected request identity.")
			}
			rows = append(rows, pkiRequestRow(v, pkiCanApprove() && s.writable(r) && (s.Mode != "managed" || s.allNamespaceAdmin(r))))
		}
		return rows, list.Continue, nil
	})
	output(w, 200, report)
	return nil
}

func pkiOwned(obj meta.Object, kind, version string, parents map[types.UID]string) bool {
	ref := meta.GetControllerOfNoCopy(obj)
	return ref != nil && ref.Kind == kind && ref.APIVersion == version && ref.UID != "" && ref.Name != "" && parents[ref.UID] == ref.Name
}

func (s *Server) pkiTrace(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	ctx, ns, name := r.Context(), r.PathValue("ns"), r.PathValue("name")
	if _, err := s.operationsAccess(r, ns); err != nil {
		return err
	}
	c := kube.NewClients(s.Cluster.Base, h)
	api, err := c.CertManagerV1()
	if err != nil {
		return certError(err, "Cannot open certificate client.")
	}
	cert, err := api.Certificates(ns).Get(ctx, name, meta.GetOptions{})
	if err != nil {
		return certError(err, "Cannot read the Certificate.")
	}
	if !diagnosticIdentity(cert, ns, name) || string(cert.UID) != r.URL.Query().Get("uid") {
		return kube.E(409, "Certificate identity changed. Refresh the directory.")
	}
	report := newPKIReport()
	report.CertificateVersion = cert.ResourceVersion
	_, report.Source, report.Url, report.Revision = pkiSource(ctx, c, cert, s.pkiSourceAccess(r))
	if s.Activity != nil {
		entries, warning := s.Activity.history(ctx, activityQuery{actor: s.principal(r).actor, all: s.allNamespaceAdmin(r), namespace: &ns, resource: &name, category: "certificates", certificateUID: string(cert.UID)})
		if warning != "" {
			report.Warnings = append(report.Warnings, warning)
		}
		for _, e := range entries {
			action := strings.TrimPrefix(e.Action, "POST /api/v1/namespaces/{ns}/pki/")
			action = strings.Replace(action, "certificates/{name}/", "", 1)
			action, _, _ = strings.Cut(action, " ")
			report.Items = append(report.Items, client.PKIRecord{Kind: "Activity", Name: action, UID: e.RequestID, Namespace: ns, State: fmt.Sprintf("HTTP %d", e.Status), Detail: e.Actor, Time: e.Time.UTC().Format(time.RFC3339Nano)})
		}
	}
	parents := map[types.UID]string{cert.UID: name}
	var issued [32]byte
	issuedCount := 0
	requests := map[types.UID]string{}
	orders := map[types.UID]string{}
	related := map[types.UID]string{cert.UID: name}
	requestsComplete := pkiCollect(ctx, &report, "Requests", []string{ns}, func(_ string, o meta.ListOptions) ([]client.PKIRecord, string, error) {
		list, err := api.CertificateRequests(ns).List(ctx, o)
		if err != nil {
			return nil, "", err
		}
		rows := []client.PKIRecord{}
		for i := range list.Items {
			v := &list.Items[i]
			if v.Namespace != ns || v.UID == "" || !pkiOwned(v, "Certificate", certAPIVersion, parents) {
				continue
			}
			requests[v.UID] = v.Name
			related[v.UID] = v.Name
			row := pkiRequestRow(v, pkiCanApprove() && s.writable(r) && (s.Mode != "managed" || s.allNamespaceAdmin(r)))
			rows = append(rows, row)
			if r.URL.Query().Get("material") == "1" && cert.Status.Revision != nil && row.Revision != nil && *row.Revision == *cert.Status.Revision {
				issuedCount++
				if block, _ := pem.Decode(v.Status.Certificate); block != nil && block.Type == "CERTIFICATE" {
					issued = sha256.Sum256(block.Bytes)
				}
			}
		}
		return rows, list.Continue, nil
	})
	acme, err := c.ACMEV1()
	if err != nil {
		return certError(err, "Cannot open the ACME client.")
	}
	if len(requests) > 0 {
		pkiCollect(ctx, &report, "Orders", []string{ns}, func(_ string, o meta.ListOptions) ([]client.PKIRecord, string, error) {
			list, err := acme.Orders(ns).List(ctx, o)
			if err != nil {
				return nil, "", err
			}
			rows := []client.PKIRecord{}
			for i := range list.Items {
				v := &list.Items[i]
				if v.Namespace != ns || v.UID == "" || !pkiOwned(v, "CertificateRequest", certAPIVersion, requests) {
					continue
				}
				orders[v.UID] = v.Name
				related[v.UID] = v.Name
				row := pkiRow("Order", v, string(v.Status.State))
				row.Detail = pkiGuidance(v.Status.Reason)
				rows = append(rows, row)
			}
			return rows, list.Continue, nil
		})
	}
	if len(orders) > 0 {
		pkiCollect(ctx, &report, "Challenges", []string{ns}, func(_ string, o meta.ListOptions) ([]client.PKIRecord, string, error) {
			list, err := acme.Challenges(ns).List(ctx, o)
			if err != nil {
				return nil, "", err
			}
			rows := []client.PKIRecord{}
			for i := range list.Items {
				v := &list.Items[i]
				if v.Namespace != ns || v.UID == "" || !pkiOwned(v, "Order", "acme.cert-manager.io/v1", orders) {
					continue
				}
				related[v.UID] = v.Name
				row := pkiRow("Challenge", v, string(v.Status.State))
				row.DnsName = v.Spec.DNSName
				row.Solver = string(v.Spec.Type)
				row.Detail = fmt.Sprintf("Presented %t · Processing %t. %s", v.Status.Presented, v.Status.Processing, pkiGuidance(v.Status.Reason))
				rows = append(rows, row)
			}
			return rows, list.Continue, nil
		})
	}
	k, err := c.CoreV1()
	if err != nil {
		return err
	}
	pkiCollect(ctx, &report, "Events", []string{ns}, func(_ string, o meta.ListOptions) ([]client.PKIRecord, string, error) {
		list, err := k.Events(ns).List(ctx, o)
		if err != nil {
			return nil, "", err
		}
		rows := []client.PKIRecord{}
		for i := range list.Items {
			v := &list.Items[i]
			if v.Namespace != ns || v.InvolvedObject.Name == "" || related[v.InvolvedObject.UID] != v.InvolvedObject.Name {
				continue
			}
			row := pkiRow("Event", v, v.Type)
			row.Parent = v.InvolvedObject.Name
			row.Reason = pkiReason(v.Reason)
			row.Detail = pkiGuidance(v.Message)
			if !v.LastTimestamp.IsZero() {
				row.Time = v.LastTimestamp.UTC().Format(time.RFC3339)
			}
			rows = append(rows, row)
		}
		return rows, list.Continue, nil
	})
	if cert.Spec.SecretName != "" {
		// Only explicit progress reads omit discovery. Delivery inspection and
		// the independent retirement checks still require current references.
		if r.URL.Query().Get("view") != "issuance" || r.URL.Query().Get("material") == "1" {
			pkiConsumers(ctx, c, cert, &report)
		}
		if r.URL.Query().Get("material") == "1" {
			if !s.writable(r) || s.Mode == "managed" && s.principal(r).role != "administrator" {
				return kube.E(403, "Certificate inspection requires administrator access.")
			}
			secret, err := k.Secrets(ns).Get(ctx, cert.Spec.SecretName, meta.GetOptions{})
			if err != nil || secret.Type != core.SecretTypeTLS || secret.Annotations["cert-manager.io/certificate-name"] != name || !diagnosticIdentity(secret, ns, cert.Spec.SecretName) {
				report.Warnings = append(report.Warnings, "The issued TLS Secret could not be verified.")
			} else {
				if issuedCount != 1 || !requestsComplete {
					issued = [32]byte{}
				}
				pkiLeaf(ctx, &report, secret, issued)
			}
		}
	}
	output(w, 200, report)
	return nil
}

func pkiLeaf(ctx context.Context, report *client.PKIReport, secret *core.Secret, issued [32]byte) {
	block, _ := pem.Decode(secret.Data[core.TLSCertKey])
	if block == nil || block.Type != "CERTIFICATE" {
		report.Warnings = append(report.Warnings, "The TLS Secret has no readable certificate.")
		return
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		report.Warnings = append(report.Warnings, "The public certificate is malformed.")
		return
	}
	stored := pkiRow("Secret", secret, "Present")
	stored.Detail = "No unique readable request for the current revision. Issued leaf comparison unavailable."
	if issued != ([32]byte{}) {
		stored.State = "Matches"
		stored.Detail = "The stored leaf matches the owned CertificateRequest for the current revision."
		if sha256.Sum256(leaf.Raw) != issued {
			stored.State = "Mismatch"
			stored.Detail = "The stored leaf differs from the current revision's CertificateRequest."
		}
	}
	report.Items = append(report.Items, stored)
	state := "Within validity window"
	if time.Now().Before(leaf.NotBefore) {
		state = "Not yet valid"
	} else if time.Now().After(leaf.NotAfter) {
		state = "Expired"
	}
	row := pkiRow("Certificate", secret, state)
	row.Detail = fmt.Sprintf("Serial %X · %s · Expires %s · SHA-256 %X · Public key SHA-256 %X", leaf.SerialNumber, leaf.PublicKeyAlgorithm, leaf.NotAfter.UTC().Format(time.RFC3339), sha256.Sum256(leaf.Raw), sha256.Sum256(leaf.RawSubjectPublicKeyInfo))
	row.DnsName = strings.Join(leaf.DNSNames, ", ")
	report.Items = append(report.Items, row)
	pkiEndpoints(ctx, leaf, report)
}

// Consumers describe observed references. A partial inventory must never authorize retirement.
func pkiConsumers(ctx context.Context, c *kube.Clients, cert *cm.Certificate, report *client.PKIReport) {
	ns, secret := cert.Namespace, cert.Spec.SecretName
	if !kube.Name(secret) {
		report.Warnings = append(report.Warnings, "Missing TLS destination.")
		return
	}
	pkiOtherConsumers(ctx, c, ns, secret, report)
	network, err := c.NetworkingV1()
	if err != nil {
		report.Warnings = append(report.Warnings, "Ingress references unavailable.")
		return
	}
	pkiCollect(ctx, report, "Ingress", []string{ns}, func(_ string, o meta.ListOptions) ([]client.PKIRecord, string, error) {
		list, err := network.Ingresses(ns).List(ctx, o)
		if err != nil {
			return nil, "", err
		}
		rows := []client.PKIRecord{}
		for i := range list.Items {
			v := &list.Items[i]
			for _, tls := range v.Spec.TLS {
				if tls.SecretName == secret {
					row := pkiRow("Ingress", v, "References Secret")
					row.DnsName = strings.Join(tls.Hosts, ", ")
					rows = append(rows, row)
					break
				}
			}
		}
		return rows, list.Continue, nil
	})
	k, err := c.CoreV1()
	if err != nil {
		report.Warnings = append(report.Warnings, "Pod references unavailable.")
		return
	}
	pkiCollect(ctx, report, "Pod mounts", []string{ns}, func(_ string, o meta.ListOptions) ([]client.PKIRecord, string, error) {
		list, err := k.Pods(ns).List(ctx, o)
		if err != nil {
			return nil, "", err
		}
		rows := []client.PKIRecord{}
		for i := range list.Items {
			v := &list.Items[i]
			if pkiMounts(v, secret) {
				rows = append(rows, pkiRow("Pod", v, "References Secret"))
			}
		}
		return rows, list.Continue, nil
	})
}

func pkiMounts(p *core.Pod, name string) bool {
	for _, v := range p.Spec.Volumes {
		if v.Secret != nil && v.Secret.SecretName == name {
			return true
		}
		if v.Projected != nil {
			for _, s := range v.Projected.Sources {
				if s.Secret != nil && s.Secret.Name == name {
					return true
				}
			}
		}
	}
	for _, c := range append(append([]core.Container{}, p.Spec.Containers...), p.Spec.InitContainers...) {
		for _, e := range c.Env {
			if e.ValueFrom != nil && e.ValueFrom.SecretKeyRef != nil && e.ValueFrom.SecretKeyRef.Name == name {
				return true
			}
		}
		for _, e := range c.EnvFrom {
			if e.SecretRef != nil && e.SecretRef.Name == name {
				return true
			}
		}
	}
	return false
}
