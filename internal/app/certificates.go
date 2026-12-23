package app

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	cm "github.com/cert-manager/cert-manager/pkg/apis/certmanager/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
)

const (
	certGroup        = "cert-manager.io"
	certVersion      = "v1"
	certAPIVersion   = certGroup + "/" + certVersion
	certManagerLabel = "app.kubernetes.io/managed-by"
	certPageSize     = 100
	certMaxPages     = 20
)

var certGV = schema.GroupVersion{Group: certGroup, Version: certVersion}

type certResource struct {
	plural, kind string
	namespaced   bool
}

var (
	certificates   = certResource{"certificates", "Certificate", true}
	issuers        = certResource{"issuers", "Issuer", true}
	clusterIssuers = certResource{"clusterissuers", "ClusterIssuer", false}
)

func (s *Server) registerCertificates(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	const scoped = "/api/v1/namespaces/{ns}/"
	route("GET /api/v1/certificates", false, s.certificateInventory)
	route("GET "+scoped+"certificates/{name}", false, s.certificateDetail)
	route("GET "+scoped+"certificate-issuers", false, s.certificateIssuers)
	route("POST "+scoped+"certificates", true, s.issueCertificate)
	s.registerPKIPlatform(route)
	route("GET /api/v1/pki/requests", false, s.pkiRequests)
	route("GET /api/v1/pki/diagnostics", false, s.pkiDiagnostics)
	route("GET /api/v1/pki/logs", false, s.pkiLogs)
	route("GET "+scoped+"pki/certificates/{name}/trace", false, s.pkiTrace)
	route("POST "+scoped+"pki/change", true, s.pkiChange)
	s.registerPKIExport(route)
	s.registerPKIIssuers(route)
}

func (res certResource) served(ctx context.Context, c *kube.Clients, verbs ...string) error {
	info, err := c.Discover(ctx, certGV)
	if err != nil {
		return err
	}
	for _, entry := range info.APIResources {
		if entry.Name != res.plural {
			continue
		}
		if entry.Kind != res.kind || entry.Namespaced != res.namespaced {
			return kube.E(422, "Unsupported cert-manager resource scope.")
		}
		for _, verb := range verbs {
			if !slices.Contains(entry.Verbs, verb) {
				return kube.E(422, "Unsupported cert-manager operation.")
			}
		}
		return nil
	}
	return kube.E(404, "cert-manager resource is not served.")
}

func (res certResource) open(ctx context.Context, c *kube.Clients, ns string, verbs ...string) (dynamic.ResourceInterface, error) {
	if err := res.served(ctx, c, verbs...); err != nil {
		return nil, err
	}
	dyn, err := c.Dynamic()
	if err != nil {
		return nil, err
	}
	ref := dyn.Resource(certGV.WithResource(res.plural))
	if res.namespaced {
		return ref.Namespace(ns), nil
	}
	return ref, nil

}

func certList(ctx context.Context, api dynamic.ResourceInterface, res certResource, ns string, visit func(*unstructured.Unstructured) error) error {
	cursor := ""
	for range certMaxPages {
		page, err := api.List(ctx, meta.ListOptions{Limit: certPageSize, Continue: cursor})
		if err != nil {
			return kube.SDKError(err)
		}
		if page.GetAPIVersion() != certAPIVersion || page.GetKind() != res.kind+"List" || page.Items == nil || len(page.Items) > certPageSize {
			return kube.E(502, "Incomplete cert-manager inventory.")
		}
		for i := range page.Items {
			item := &page.Items[i]
			if !kube.Name(item.GetName()) ||
				(res.namespaced && !kube.Label(item.GetNamespace())) ||
				(ns != "" && item.GetNamespace() != ns) ||
				(!res.namespaced && item.GetNamespace() != "") {
				return kube.E(502, "Unexpected cert-manager resource identity.")
			}
			if err := visit(item); err != nil {
				return err
			}
		}
		next := page.GetContinue()
		if next == "" {
			return nil
		}
		if next == cursor {
			break
		}
		cursor = next
	}
	return kube.E(503, "The cert-manager inventory exceeded the request limit.")
}

func certError(err error, fallback string) error {
	var upstream *kube.Error
	if errors.As(kube.SDKError(err), &upstream) {
		return kube.E(upstream.Code, fallback)
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return kube.E(502, fallback)
}

func certReadState(err error, partial bool) (string, string) {
	var upstream *kube.Error
	if errors.As(kube.SDKError(err), &upstream) {
		switch upstream.Code {
		case http.StatusForbidden, http.StatusUnauthorized:
			if !partial {
				return "denied", "Kubernetes denied access to this inventory."
			}
		case http.StatusNotFound:
			if !partial {
				return "missing", "This cert-manager API or resource is not available."
			}
		case http.StatusUnprocessableEntity:
			if !partial {
				return "unsupported", "This cert-manager API does not support the requested operation."
			}
		}
	}
	if partial {
		return "partial", "Showing the inventory read before the request stopped. Refresh or narrow the namespace."
	}
	return "unavailable", "The cert-manager inventory could not be read. Refresh to retry."
}

func (s *Server) certificateInventory(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	ctx := r.Context()
	ns := r.URL.Query().Get("namespace")
	if ns != "" && !kube.Label(ns) {
		return kube.E(400, "Invalid namespace.")
	}
	c := kube.NewClients(s.Cluster.Base, h)
	report := client.CertificateList{State: "available", Items: []client.Certificate{}}
	err := pkiInventory(ctx, c, ns, &report)
	if err != nil {
		report.State, report.Message = certReadState(err, len(report.Items) > 0)
	}
	output(w, http.StatusOK, report)
	return nil
}

func certGet(ctx context.Context, api dynamic.ResourceInterface, res certResource, ns, name string) (*unstructured.Unstructured, error) {
	v, err := api.Get(ctx, name, meta.GetOptions{})
	if err != nil {
		return nil, kube.SDKError(err)
	}
	if v.GetAPIVersion() != certAPIVersion || v.GetKind() != res.kind || v.GetNamespace() != ns || v.GetName() != name {
		return nil, kube.E(502, "Unexpected cert-manager resource identity.")
	}
	return v, nil
}

func (s *Server) certificateDetail(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	ctx := r.Context()
	ns, name := r.PathValue("ns"), r.PathValue("name")
	c := kube.NewClients(s.Cluster.Base, h)
	if err := certificates.served(ctx, c, "get"); err != nil {
		return certError(err, "The cert-manager Certificate API is unavailable in this scope.")
	}
	api, err := c.CertManagerV1()
	if err != nil {
		return err
	}
	v, err := api.Certificates(ns).Get(ctx, name, meta.GetOptions{})
	if err != nil {
		return certError(kube.SDKError(err), "The Certificate could not be read. Check namespace access and refresh.")
	}
	if v.Namespace != ns || v.Name != name {
		return kube.E(502, "Unexpected cert-manager resource identity.")
	}
	report, err := pkiSummary(v, time.Now())
	if err != nil {
		return err
	}
	if _, err := s.operationsAccess(r, ns); err == nil {
		report.Policy = pkiPolicy(v.Spec)
	}
	report.IssuerStatus, _, _ = readCertIssuer(ctx, c, report.Issuer)
	output(w, http.StatusOK, report)
	return nil
}

func (s *Server) certificateIssuers(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	ctx := r.Context()
	c := kube.NewClients(s.Cluster.Base, h)
	ns := r.PathValue("ns")
	nsDone := make(chan client.CertificateIssuerList, 1)
	go func() { nsDone <- listCertIssuers(ctx, c, issuers, ns) }()
	cluster := listCertIssuers(ctx, c, clusterIssuers, "")
	output(w, http.StatusOK, client.CertificateIssuers{Issuers: <-nsDone, ClusterIssuers: cluster})
	return nil
}

func listCertIssuers(ctx context.Context, c *kube.Clients, res certResource, ns string) client.CertificateIssuerList {
	group := client.CertificateIssuerList{State: "available", Items: []client.CertificateIssuerStatus{}}
	api, err := res.open(ctx, c, ns, "list")
	if err == nil {
		err = certList(ctx, api, res, ns, func(v *unstructured.Unstructured) error {
			ref := client.CertificateIssuer{Name: v.GetName(), Namespace: ns, Kind: res.kind, Group: certGroup}
			group.Items = append(group.Items, certIssuerStatus(v, ref))
			return nil
		})
	}
	if err != nil {
		group.State, group.Message = certReadState(err, len(group.Items) > 0)
	}
	slices.SortFunc(group.Items, func(a, b client.CertificateIssuerStatus) int {
		return strings.Compare(a.Reference.Name, b.Reference.Name)
	})
	return group
}

func readCertIssuer(ctx context.Context, c *kube.Clients, ref client.CertificateIssuer) (*client.CertificateIssuerStatus, *unstructured.Unstructured, error) {
	var res certResource
	switch {
	case ref.Group == certGroup && ref.Kind == issuers.kind && kube.Label(ref.Namespace) && kube.Name(ref.Name):
		res = issuers
	case ref.Group == certGroup && ref.Kind == clusterIssuers.kind && ref.Namespace == "" && kube.Name(ref.Name):
		res = clusterIssuers
	default:
		return &client.CertificateIssuerStatus{Reference: ref, State: "unsupported", Message: "This issuer type is managed through its provider."}, nil, kube.E(422, "Unsupported issuer reference.")
	}
	api, err := res.open(ctx, c, ref.Namespace, "get")
	if err == nil {
		var v *unstructured.Unstructured
		v, err = certGet(ctx, api, res, ref.Namespace, ref.Name)
		if err == nil {
			status := certIssuerStatus(v, ref)
			return &status, v, nil
		}
	}
	state, message := certReadState(err, false)
	switch state {
	case "missing":
		message = "The referenced issuer or its API is missing."
	case "denied":
		message = "Kubernetes denied access to the referenced issuer."
	case "unavailable":
		message = "The referenced issuer could not be read. Refresh to retry."
	}
	return &client.CertificateIssuerStatus{Reference: ref, State: state, Message: message}, nil, certError(err, message)
}

func certIssuerStatus(v *unstructured.Unstructured, ref client.CertificateIssuer) client.CertificateIssuerStatus {
	report := client.CertificateIssuerStatus{Reference: ref, State: "unknown", Message: "Waiting for current issuer readiness."}
	if v.GetDeletionTimestamp() != nil {
		report.State, report.Message = "notReady", "The issuer is being deleted."
		return report
	}
	for _, cond := range certConditions(v, true) {
		report.Condition = &cond
		switch {
		case cond.Current && cond.Status == "True":
			report.State, report.Message = "ready", ""
		case cond.Current && cond.Status == "False":
			report.State, report.Message = "notReady", "The issuer reports it cannot sign certificates."
		}
	}
	return report
}

func certSummary(v *unstructured.Unstructured, now time.Time) client.Certificate {
	ns := v.GetNamespace()
	ref := client.CertificateIssuer{
		Name:  certString(v.Object, "spec", "issuerRef", "name"),
		Kind:  certString(v.Object, "spec", "issuerRef", "kind"),
		Group: certString(v.Object, "spec", "issuerRef", "group"),
	}
	if ref.Kind == "" {
		ref.Kind = issuers.kind
	}
	if ref.Group == "" {
		ref.Group = certGroup
	}
	if ref.Kind == issuers.kind {
		ref.Namespace = ns
	}
	report := client.Certificate{
		Name: v.GetName(), Namespace: ns, UID: string(v.GetUID()), Owner: pkiOwner(v), ResourceVersion: v.GetResourceVersion(),
		DnsNames: []string{}, SecretName: certString(v.Object, "spec", "secretName"),
		Issuer: ref, Status: "unknown", Renewal: "unknown", Source: "external",
		Conditions:             certConditions(v, false),
		Revision:               certStatusInt(v, "revision"),
		FailedIssuanceAttempts: certStatusInt(v, "failedIssuanceAttempts"),
	}
	if dns, _, err := unstructured.NestedStringSlice(v.Object, "spec", "dnsNames"); err == nil {
		report.DnsNames = append(report.DnsNames, dns...)
	}
	var metadata meta.ObjectMeta
	if raw, ok, _ := unstructured.NestedMap(v.Object, "metadata"); ok &&
		runtime.DefaultUnstructuredConverter.FromUnstructured(raw, &metadata) == nil &&
		metadata.Labels[certManagerLabel] == "clusterdesk" && certSecretName.MatchString(report.SecretName) &&
		len(metadata.OwnerReferences) == 0 && !externallyManaged(metadata) {
		report.Source = "clusterDesk"
	}
	report.NotBefore, _ = certTime(v.Object, "status", "notBefore")
	var expiry, renewal time.Time
	report.NotAfter, expiry = certTime(v.Object, "status", "notAfter")
	report.RenewalTime, renewal = certTime(v.Object, "status", "renewalTime")
	report.LastFailureTime, _ = certTime(v.Object, "status", "lastFailureTime")
	return certificateState(report, v.GetDeletionTimestamp() != nil, expiry, renewal, now)
}

func certificateState(report client.Certificate, deleting bool, expiry, renewal, now time.Time) client.Certificate {
	ready, notReady, issuing := false, false, false
	failed := report.FailedIssuanceAttempts != nil && *report.FailedIssuanceAttempts > 0
	for _, c := range report.Conditions {
		if !c.Current {
			continue
		}
		switch c.Type {
		case "Ready":
			ready, notReady = c.Status == "True", c.Status == "False"
		case "Issuing":
			issuing = c.Status == "True"
			failed = failed || c.Status == "False" && slices.Contains([]string{"Failed", "RequestFailed", "Denied", "InvalidRequest"}, c.Reason)
		}
	}
	switch {
	case deleting:
		report.Status = "deleting"
	case !expiry.IsZero() && !expiry.After(now):
		report.Status = "expired"
	case ready:
		report.Status = "ready"
	case issuing:
		report.Status = "pending"
	case failed:
		report.Status = "failed"
	case notReady:
		report.Status = "notReady"
	case report.Source == "clusterDesk" && report.UID != "" && len(report.Conditions) == 0:
		report.Status = "pending"
	}
	if !expiry.IsZero() {
		switch {
		case issuing:
			report.Renewal = "renewing"
		case failed:
			report.Renewal = "retrying"
		case !renewal.IsZero() && renewal.After(now):
			report.Renewal = "scheduled"
		case !renewal.IsZero():
			report.Renewal = "due"
		}
	}
	return report
}

func certConditions(v *unstructured.Unstructured, issuer bool) []client.CertificateCondition {
	out := []client.CertificateCondition{}
	raw, _, _ := unstructured.NestedSlice(v.Object, "status", "conditions")
	for _, row := range raw {
		c, ok := row.(map[string]any)
		if !ok {
			continue
		}
		kind, status := certString(c, "type"), certString(c, "status")
		if kind != "Ready" && (issuer || kind != "Issuing") {
			continue
		}
		if status != "True" && status != "False" {
			status = "Unknown"
		}
		observed, _, _ := unstructured.NestedInt64(c, "observedGeneration")
		transition, _ := certTime(c, "lastTransitionTime")
		out = append(out, client.CertificateCondition{
			Type: kind, Status: status, Current: observed > 0 && observed == v.GetGeneration(),
			Reason: certReason(certString(c, "reason")), LastTransitionTime: transition,
		})
	}
	return out
}

// Upstream condition messages and issuer configuration can contain private
// data. Project only known reason codes and fixed descriptions.
func certReason(reason string) string {
	switch reason {
	case "Ready", "IsReady", "DoesNotExist", "MissingData", "Issuing", "Pending",
		"Expired", "Renewing", "SecretMismatch", "IncorrectIssuer", "RequestChanged",
		"Failed", "RequestFailed", "Denied", "InvalidRequest", "ErrGetKeyPair",
		"ErrInitIssuer", "ErrGetACMEAccount", "InvalidConfig", "KeyPairVerified",
		"ACMEAccountRegistered", "ACMEAccountRegistrationFailed":
		return reason
	}
	return ""
}

func certString(obj map[string]any, keys ...string) string {
	v, _, _ := unstructured.NestedString(obj, keys...)
	return v
}

func certTime(obj map[string]any, keys ...string) (string, time.Time) {
	v, err := time.Parse(time.RFC3339, certString(obj, keys...))
	if err != nil || v.IsZero() {
		return "", time.Time{}
	}
	return v.UTC().Format(time.RFC3339), v
}

func certStatusInt(v *unstructured.Unstructured, key string) *int {
	value, exists, _ := unstructured.NestedInt64(v.Object, "status", key)
	if !exists || value < 0 || value > 1<<31-1 {
		return nil
	}
	n := int(value)
	return &n
}

func certificateDate(t *meta.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func certificateCount(n *int) *int {
	if n == nil || *n < 0 || *n > 1<<31-1 {
		return nil
	}
	return n
}

// Project directly from the SDK. Avoid materializing metadata and spec maps
// for every row, especially managedFields and unrelated issuance policy.
func pkiSummary(v *cm.Certificate, now time.Time) (client.Certificate, error) {
	r := v.Spec.IssuerRef
	ref := client.CertificateIssuer{Name: r.Name, Kind: r.Kind, Group: r.Group}
	if ref.Kind == "" {
		ref.Kind = issuers.kind
	}
	if ref.Group == "" {
		ref.Group = certGroup
	}
	if ref.Kind == issuers.kind {
		ref.Namespace = v.Namespace
	}
	s := &v.Status
	row := client.Certificate{
		Name: v.Name, Namespace: v.Namespace, UID: string(v.UID), Owner: pkiOwner(v), ResourceVersion: v.ResourceVersion,
		DnsNames: append([]string{}, v.Spec.DNSNames...), SecretName: v.Spec.SecretName, Issuer: ref,
		Status: "unknown", Renewal: "unknown", Source: "external", Conditions: []client.CertificateCondition{},
		Revision: certificateCount(s.Revision), FailedIssuanceAttempts: certificateCount(s.FailedIssuanceAttempts),
		NotBefore: certificateDate(s.NotBefore), NotAfter: certificateDate(s.NotAfter),
		RenewalTime: certificateDate(s.RenewalTime), LastFailureTime: certificateDate(s.LastFailureTime),
	}
	if v.Labels[certManagerLabel] == "clusterdesk" && certSecretName.MatchString(row.SecretName) && len(v.OwnerReferences) == 0 && !externallyManaged(v.ObjectMeta) {
		row.Source = "clusterDesk"
	}
	for _, c := range s.Conditions {
		if c.Type != "Ready" && c.Type != "Issuing" {
			continue
		}
		status := string(c.Status)
		if status != "True" && status != "False" {
			status = "Unknown"
		}
		row.Conditions = append(row.Conditions, client.CertificateCondition{Type: string(c.Type), Status: status,
			Current: c.ObservedGeneration > 0 && c.ObservedGeneration == v.Generation, Reason: certReason(c.Reason), LastTransitionTime: certificateDate(c.LastTransitionTime)})
	}
	if key := v.Spec.PrivateKey; key != nil && key.Algorithm != "" {
		row.Policy = &client.PKIPolicy{Algorithm: string(key.Algorithm)}
	}
	var expiry, renewal time.Time
	if s.NotAfter != nil {
		expiry = s.NotAfter.Time.Truncate(time.Second)
	}
	if s.RenewalTime != nil {
		renewal = s.RenewalTime.Time.Truncate(time.Second)
	}
	return certificateState(row, v.DeletionTimestamp != nil, expiry, renewal, now), nil
}

func pkiInventory(ctx context.Context, c *kube.Clients, ns string, report *client.CertificateList) error {
	if err := certificates.served(ctx, c, "list"); err != nil {
		return err
	}
	api, err := c.CertManagerV1()
	if err != nil {
		return err
	}
	now := time.Now()
	cursor := ""
	for range certMaxPages {
		page, err := api.Certificates(ns).List(ctx, meta.ListOptions{Limit: certPageSize, Continue: cursor})
		if err != nil {
			return kube.SDKError(err)
		}
		if page.Items == nil || len(page.Items) > certPageSize {
			return kube.E(502, "Incomplete cert-manager inventory.")
		}
		// Reserve one complete batch before copying these wide summaries.
		// A continuation hints at further pages, but never size a slice
		// directly from an upstream remaining-item count.
		if need := len(report.Items) + len(page.Items); need > cap(report.Items) {
			size := need
			if page.Continue != "" {
				size = min(certPageSize*certMaxPages, max(need, 2*cap(report.Items), 5*len(page.Items)))
			}
			items := make([]client.Certificate, len(report.Items), size)
			copy(items, report.Items)
			report.Items = items
		}
		for i := range page.Items {
			v := &page.Items[i]
			if !kube.Name(v.Name) || !kube.Label(v.Namespace) || ns != "" && v.Namespace != ns {
				return kube.E(502, "Unexpected cert-manager resource identity.")
			}
			row, err := pkiSummary(v, now)
			if err != nil {
				return err
			}
			report.Items = append(report.Items, row)
		}
		if page.Continue == "" {
			return nil
		}
		if page.Continue == cursor {
			break
		}
		cursor = page.Continue
	}
	return kube.E(503, "The cert-manager inventory exceeded the request limit.")
}
