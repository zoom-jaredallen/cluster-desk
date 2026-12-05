package app

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	cm "github.com/cert-manager/cert-manager/pkg/apis/certmanager/v1"
	cmmeta "github.com/cert-manager/cert-manager/pkg/apis/meta/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"
)

const pkiIssuerNameSpaceEnv = "CLUSTERDESK_PKI_CLUSTER_RESOURCE_NAMESPACE"

func (s *Server) registerPKIIssuers(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	const cluster = "/api/v1/pki/"
	const scoped = "/api/v1/namespaces/{ns}/pki/"
	route("GET "+cluster+"issuers", false, s.pkiIssuerInventory)
	for _, base := range []string{cluster, scoped} {
		route("GET "+base+"issuers/{name}", false, s.pkiIssuerDetail)
		route("POST "+base+"issuers", true, s.pkiIssuerChange)
		route("POST "+base+"issuer-credentials", true, s.pkiIssuerCredentialChange)
	}
}

func pkiIssuerScope(ns string) certResource {
	if ns == "" {
		return clusterIssuers
	}
	return issuers
}

func pkiCredentialNamespace(ns string) string {
	if ns != "" {
		return ns
	}
	value := os.Getenv(pkiIssuerNameSpaceEnv)
	if kube.Label(value) {
		return value
	}
	return ""
}

func (s *Server) pkiIssuerCanManage(r *http.Request, ns string) bool {
	if !s.writable(r) {
		return false
	}
	if s.Mode != "managed" {
		return true
	}
	if ns == "" {
		return s.allNamespaceAdmin(r)
	}
	return s.Managed != nil && s.principal(r).role == "administrator" && s.managesNamespace(r, ns)
}

func (s *Server) pkiIssuerOptions(r *http.Request, ns string) client.PKIIssuerOptions {
	namespaced := s.pkiIssuerCanManage(r, ns)
	if ns == "" && s.Mode == "managed" {
		namespaced = namespaced || s.writable(r) && s.Managed != nil &&
			s.principal(r).role == "administrator" && len(s.Managed.namespaces) > 0
	}
	return client.PKIIssuerOptions{
		Namespaced:                 namespaced,
		Cluster:                    s.pkiIssuerCanManage(r, ""),
		Credentials:                os.Getenv("CLUSTERDESK_PKI_ISSUER_CREDENTIALS") == "true" && (namespaced || s.pkiIssuerCanManage(r, "")),
		CredentialNamespace:        pkiCredentialNamespace(ns),
		ClusterCredentialNamespace: pkiCredentialNamespace(""),
	}
}

// Explicit deployment restrictions mirror known admission rules. Other
// admission checks still run during review and on the actual write.
func reservedSigner(name string) bool {
	for _, n := range strings.Split(os.Getenv("CLUSTERDESK_PKI_RESERVED_ISSUERS"), ",") {
		if name != "" && strings.TrimSpace(n) == name {
			return true
		}
	}
	return false
}
func signerProtection(v *u.Unstructured) string {
	if reservedSigner(v.GetName()) {
		return "This issuer name is reserved by deployment policy."
	}
	for _, m := range []map[string]string{v.GetLabels(), v.GetAnnotations()} {
		if _, ok := m["clusterdesk.local/protected"]; ok {
			return "This issuer is marked as protected."
		}
	}
	if os.Getenv("CLUSTERDESK_PKI_MANAGED_ISSUERS_ONLY") == "true" && (v.GetLabels()[certManagerLabel] != "clusterdesk" || len(v.GetOwnerReferences()) > 0 || pkiOwner(v) != "Direct") {
		return "Deployment policy limits direct changes to issuers managed by Cluster Desk."
	}
	return ""
}
func registrationEvidence(c *client.CertificateCondition, uri bool) (string, string) {
	if c == nil {
		return "unknown", "No Ready condition has been reported."
	}
	if !c.Current {
		return "stale", "The Ready condition does not confirm the current issuer generation."
	}
	switch {
	case c.Status == "True" && c.Reason == "ACMEAccountRegistered":
		return "registered", "Current Ready condition reports ACMEAccountRegistered."
	case c.Status != "True" && c.Reason == "ACMEAccountRegistrationFailed":
		return "failed", "The current condition reports an account registration failure."
	case c.Status != "True" && c.Reason == "Pending":
		return "pending", "The current issuer condition is pending."
	case c.Status == "True" && uri:
		return "registered", "The issuer is ready and reports an ACME account URI."
	default:
		return "unknown", "The current condition does not confirm registration."
	}
}

func pkiIssuerSummary(v *u.Unstructured) client.PKIIssuerSummary {
	ns, kind := v.GetNamespace(), v.GetKind()
	provider := pkiProvider(v)
	ref := client.CertificateIssuer{Name: v.GetName(), Namespace: ns, Kind: kind, Group: certGroup}
	issuer := certIssuerStatus(v, ref)
	row := client.PKIIssuerSummary{Name: ref.Name, Namespace: ns, Kind: kind, Provider: provider, State: issuer.State, Owner: pkiOwner(v)}
	if issuer.Condition != nil {
		row.Reason, row.Transition = issuer.Condition.Reason, issuer.Condition.LastTransitionTime
	}
	row.ObservedAt = time.Now().UTC().Format(time.RFC3339)
	row.Protection = signerProtection(v)
	if provider == "acme" {
		row.Registration, row.RegistrationEvidence = registrationEvidence(issuer.Condition, certString(v.Object, "status", "acme", "uri") != "")
		account := row.Registration == "registered"
		row.AccountRegistered = &account
	}
	return row
}

func (s *Server) pkiIssuerInventory(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	ns := r.URL.Query().Get("namespace")
	if ns != "" && !kube.Label(ns) {
		return kube.E(400, "Invalid namespace.")
	}
	c := kube.NewClients(s.Cluster.Base, h)
	ctx := r.Context()
	type scopeResult struct {
		items          []client.PKIIssuerSummary
		state, message string
	}
	list := func(res certResource, scope string) scopeResult {
		out := scopeResult{state: "available", items: []client.PKIIssuerSummary{}}
		api, err := res.open(ctx, c, scope, "list")
		if err == nil {
			err = certList(ctx, api, res, scope, func(item *u.Unstructured) error {
				out.items = append(out.items, pkiIssuerSummary(item))
				return nil
			})
		}
		if err != nil {
			out.state, out.message = certReadState(err, len(out.items) > 0)
		}
		return out
	}

	type countsResult struct {
		counts map[pkiIssuerRef]int
		state  string
	}
	byNamespace := make(chan scopeResult, 1)
	byCluster := make(chan scopeResult, 1)
	dependencies := make(chan countsResult, 1)
	go func() { byNamespace <- list(issuers, ns) }()
	go func() { byCluster <- list(clusterIssuers, "") }()
	go func() {
		counts := make(map[pkiIssuerRef]int)
		err := pkiIssuerListCertificates(ctx, c, ns, func(v cm.Certificate) {
			if ref, ok := pkiIssuerReference(v.Namespace, v.Spec.IssuerRef); ok {
				counts[ref]++
			}
		})
		state := "available"
		if err != nil {
			state, _ = certReadState(err, len(counts) > 0)
		}
		dependencies <- countsResult{counts, state}
	}()
	issuerList, clusterList, counts := <-byNamespace, <-byCluster, <-dependencies
	out := client.PKIIssuerInventory{
		Items: append(issuerList.items, clusterList.items...), IssuerState: issuerList.state,
		IssuerMessage: issuerList.message, ClusterState: clusterList.state, ClusterMessage: clusterList.message,
		Options: s.pkiIssuerOptions(r, ns), DependencyState: counts.state,
	}
	if counts.state == "available" {
		for i, row := range out.Items {
			count := counts.counts[pkiIssuerRef{row.Kind, row.Namespace, row.Name}]
			out.Items[i].Dependants = &count
		}
	}
	slices.SortFunc(out.Items, func(a, b client.PKIIssuerSummary) int {
		return strings.Compare(a.Name+"\x00"+a.Namespace, b.Name+"\x00"+b.Namespace)
	})
	output(w, http.StatusOK, out)
	return nil
}

func (s *Server) pkiIssuerDetail(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	ns, name := r.PathValue("ns"), r.PathValue("name")
	ctx := r.Context()
	c := kube.NewClients(s.Cluster.Base, h)
	res := pkiIssuerScope(ns)
	live, _, err := pkiIssuerGet(ctx, c, res, ns, name)
	if err != nil {
		return certError(err, "The issuer or its API could not be read in this scope.")
	}
	issuer := pkiIssuerSummary(live)
	cfg, compatible := pkiConfig(live)
	var state string
	refs := []client.CertificateIssuer{}
	deps := make(chan struct{}, 1)
	go func() {
		refs, state = pkiIssuerDependants(ctx, c, pkiIssuerRef{issuer.Kind, ns, name})
		deps <- struct{}{}
	}()
	_, owner, link, revision := pkiSource(ctx, c, live, s.pkiSourceAccess(r))
	credentialNamespace := pkiCredentialNamespace(ns)
	refsToCheck := pkiIssuerCredentials(cfg, false)
	creds := pkiCredentialStates(ctx, c, credentialNamespace, refsToCheck, s.pkiIssuerCredentialAllowed(r, ns, credentialNamespace))
	<-deps
	if state == "available" {
		count := len(refs)
		issuer.Dependants = &count
	}
	output(w, http.StatusOK, client.PKIIssuerDetail{
		Issuer: issuer, Identity: pkiIssuerIdentity(live), Config: cfg, DependentCertificates: refs, DependencyState: state,
		Options: s.pkiIssuerOptions(r, ns), Credentials: creds,
		Editable: compatible && s.pkiIssuerCanManage(r, ns),
		Source:   owner, SourceUrl: link, SourceRevision: revision,
	})
	return nil
}

type pkiIssuerRef struct{ kind, ns, name string }

func pkiIssuerReference(ns string, ref cmmeta.IssuerReference) (pkiIssuerRef, bool) {
	if ref.Group != "" && ref.Group != certGroup {
		return pkiIssuerRef{}, false
	}
	switch ref.Kind {
	case "ClusterIssuer":
		return pkiIssuerRef{"ClusterIssuer", "", ref.Name}, true
	case "Issuer", "":
		return pkiIssuerRef{"Issuer", ns, ref.Name}, true
	}
	return pkiIssuerRef{}, false
}

func pkiIssuerListCertificates(ctx context.Context, c *kube.Clients, ns string, visit func(cm.Certificate)) error {
	typed, err := c.CertManagerV1()
	if err != nil {
		return kube.SDKError(err)
	}
	cursor := ""
	for range certMaxPages {
		page, err := typed.Certificates(ns).List(ctx, meta.ListOptions{Limit: certPageSize, Continue: cursor})
		if err != nil {
			return kube.SDKError(err)
		}
		if page == nil || page.Items == nil || len(page.Items) > certPageSize {
			return kube.E(502, "Incomplete Certificate inventory.")
		}
		for _, item := range page.Items {
			if !kube.Name(item.Name) || !kube.Label(item.Namespace) || ns != "" && item.Namespace != ns {
				return kube.E(502, "Unexpected Certificate identity.")
			}
			visit(item)
		}
		next := page.Continue
		if next == "" {
			return nil
		}
		if next == cursor {
			break
		}
		cursor = next
	}
	return kube.E(503, "Certificate inventory exceeded the request limit.")
}

func pkiIssuerDependants(ctx context.Context, c *kube.Clients, issuer pkiIssuerRef) ([]client.CertificateIssuer, string) {
	items := []client.CertificateIssuer{}
	err := pkiIssuerListCertificates(ctx, c, issuer.ns, func(item cm.Certificate) {
		if ref, ok := pkiIssuerReference(item.Namespace, item.Spec.IssuerRef); ok && ref == issuer {
			items = append(items, client.CertificateIssuer{Kind: "Certificate", Name: item.Name, Namespace: item.Namespace, Group: certGroup})
		}
	})
	if err != nil {
		state, _ := certReadState(err, len(items) > 0)
		return items, state
	}
	return items, "available"
}

func pkiIssuerCheckRequests(ctx context.Context, c *kube.Clients, issuer pkiIssuerRef) error {
	typed, err := c.CertManagerV1()
	if err != nil {
		return kube.SDKError(err)
	}
	cursor := ""
	for range certMaxPages {
		page, err := typed.CertificateRequests(issuer.ns).List(ctx, meta.ListOptions{Limit: certPageSize, Continue: cursor})
		if err != nil {
			return kube.SDKError(err)
		}
		if page == nil || page.Items == nil || len(page.Items) > certPageSize {
			break
		}
		for _, item := range page.Items {
			if !kube.Name(item.Name) || !kube.Label(item.Namespace) || issuer.ns != "" && item.Namespace != issuer.ns {
				return kube.E(502, "Unexpected CertificateRequest identity.")
			}
			if ref, ok := pkiIssuerReference(item.Namespace, item.Spec.IssuerRef); !ok || ref != issuer {
				continue
			}
			completed := slices.ContainsFunc(item.Status.Conditions, func(cond cm.CertificateRequestCondition) bool {
				return (cond.Type == cm.CertificateRequestConditionDenied || cond.Type == cm.CertificateRequestConditionInvalidRequest || cond.Type == cm.CertificateRequestConditionReady) && cond.Status == cmmeta.ConditionTrue
			}) || !item.Status.FailureTime.IsZero()
			if !completed {
				return kube.E(409, "An active CertificateRequest still depends on this issuer.")
			}
		}
		next := page.Continue
		if next == "" {
			return nil
		}
		if next == cursor {
			break
		}
		cursor = next
	}
	return kube.E(503, "CertificateRequest coverage is incomplete. Retirement is blocked.")
}

func pkiIssuerGet(ctx context.Context, c *kube.Clients, res certResource, ns, name string, verbs ...string) (*u.Unstructured, dynamic.ResourceInterface, error) {
	api, err := res.open(ctx, c, ns, append([]string{"get"}, verbs...)...)
	if err != nil {
		return nil, nil, err
	}
	v, err := certGet(ctx, api, res, ns, name)
	return v, api, err
}

type pkiIssuerBinding struct {
	Actor, Cluster, Kind, Namespace, NamespaceUID, Name string
	TargetUID, TargetVersion, SourceUID, SourceVersion  string
	Dependencies                                        []pkiCredentialBinding
	Intent                                              any
	Expires                                             int
}

func (b pkiIssuerBinding) token() string {
	raw, _ := json.Marshal(b)
	mac := hmac.New(sha256.New, certReviewKey[:])
	_, _ = mac.Write([]byte("pki-issuer\x00"))
	_, _ = mac.Write(raw)
	return hex.EncodeToString(mac.Sum(nil))
}

func pkiIssuerConfirmation(b *pkiIssuerBinding, confirm *client.PKIIssuerConfirmation) error {
	now := time.Now()
	b.Expires = int(now.Add(certReviewLifetime).Unix())
	if confirm == nil {
		return nil
	}
	if confirm.Name != b.Name || confirm.Expires <= int(now.Unix()) || confirm.Expires > b.Expires || len(confirm.Token) != sha256.Size*2 {
		return kube.E(409, "Review again and enter the exact resource name.")
	}
	b.Expires = confirm.Expires
	return nil
}

func pkiIssuerVerifyReview(b pkiIssuerBinding, confirm *client.PKIIssuerConfirmation) error {
	if confirm != nil && (b.Expires <= int(time.Now().Unix()) || !hmac.Equal([]byte(confirm.Token), []byte(b.token()))) {
		return kube.E(409, "The reviewed resource, dependencies, or request changed. Review again.")
	}
	return nil
}

func pkiIssuerNamespace(ctx context.Context, c *kube.Clients, ns string) (string, error) {
	if ns == "" {
		return "", nil
	}
	api, err := c.CoreV1()
	if err != nil {
		return "", certError(err, "Namespace access is unavailable.")
	}
	res, err := api.Namespaces().Get(ctx, ns, meta.GetOptions{})
	if err != nil {
		return "", certError(err, "The target namespace could not be verified.")
	}
	if res.Name != ns || res.UID == "" || res.DeletionTimestamp != nil || res.Status.Phase != core.NamespaceActive {
		return "", kube.E(409, "Select an active namespace with a known identity.")
	}
	return string(res.UID), nil
}

func pkiIssuerIdentity(live *u.Unstructured) client.PKIIssuerIdentity {
	return client.PKIIssuerIdentity{UID: string(live.GetUID()), ResourceVersion: live.GetResourceVersion()}
}

func pkiIssuerMatchesObservation(live *u.Unstructured, observed *client.PKIIssuerIdentity) bool {
	return observed != nil && observed.UID != "" && observed.ResourceVersion != "" &&
		live.GetDeletionTimestamp() == nil && pkiIssuerIdentity(live) == *observed
}

func pkiIssuerCloneSource(ctx context.Context, c *kube.Clients, in client.PKIIssuerChange) (*u.Unstructured, error) {
	source, _, err := pkiIssuerGet(ctx, c, pkiIssuerScope(in.SourceNamespace), in.SourceNamespace, in.SourceName)
	if err != nil {
		return nil, certError(err, "The source issuer could not be verified. Reopen the source issuer before reviewing the change.")
	}
	if !pkiIssuerMatchesObservation(source, in.SourceIdentity) {
		return nil, kube.E(409, "The source issuer changed. Close this editor and reopen the source issuer before reviewing.")
	}
	return source, nil
}

func (s *Server) pkiIssuerChange(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	var in client.PKIIssuerChange
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if !kube.Name(in.Name) || !slices.Contains([]string{"create", "edit", "clone", "retire"}, in.Action) ||
		(in.Action != "retire") != (in.Config != nil) {
		return kube.E(400, "Supply a valid issuer name, action and provider configuration.")
	}
	if in.Action == "clone" {
		if !kube.Name(in.SourceName) || in.SourceKind != pkiIssuerScope(in.SourceNamespace).kind ||
			in.SourceNamespace != "" && !kube.Label(in.SourceNamespace) {
			return kube.E(400, "Select a valid source Issuer or ClusterIssuer.")
		}
		if s.Mode == "managed" && !s.pkiIssuerCanManage(r, in.SourceNamespace) {
			return kube.E(403, "The source issuer is outside the current administrative scope.")
		}
	} else if in.SourceName != "" || in.SourceNamespace != "" || in.SourceKind != "" || in.SourceIdentity != nil {
		return kube.E(400, "A source issuer is only used for duplication.")
	}
	if (in.Action == "create" || in.Action == "clone") && in.Identity != nil {
		return kube.E(400, "Use an issuer identity only when editing or retiring an existing issuer.")
	}
	created(w, in.Name)
	confirm := in.Confirm
	in.Confirm = nil
	if a, ok := w.(*activityWriter); ok {
		a.action = "review"
		a.operation = in.Action
		if confirm != nil {
			a.action = "apply"
		}
	}
	ns, ctx := r.PathValue("ns"), r.Context()
	c := kube.NewClients(s.Cluster.Base, h)
	res := pkiIssuerScope(ns)
	binding := pkiIssuerBinding{Actor: s.principal(r).actor, Cluster: s.Cluster.Base, Kind: res.kind, Namespace: ns, Name: in.Name, Intent: in}
	if err := pkiIssuerConfirmation(&binding, confirm); err != nil {
		return err
	}
	var err error
	binding.NamespaceUID, err = pkiIssuerNamespace(ctx, c, ns)
	if err != nil {
		return err
	}
	if in.Action == "clone" {
		source, err := pkiIssuerCloneSource(ctx, c, in)
		if err != nil {
			return err
		}
		binding.SourceUID, binding.SourceVersion = string(source.GetUID()), source.GetResourceVersion()
	}
	creating := in.Action == "create" || in.Action == "clone"
	if creating && reservedSigner(in.Name) {
		return kube.E(403, "Choose a name outside the reserved issuer list.")
	}
	live, api, err := pkiIssuerGet(ctx, c, res, ns, in.Name)
	if creating {
		if err == nil {
			return kube.E(409, "An issuer of this kind already has that name.")
		}
		if api == nil || !resourceMissing(err) {
			return certError(err, "Issuer name availability could not be verified.")
		}
	} else {
		if err != nil {
			return certError(err, "The issuer could not be verified.")
		}
		if !pkiIssuerMatchesObservation(live, in.Identity) {
			return kube.E(409, "The issuer changed. Close this editor and reopen the issuer before reviewing.")
		}
		if reason := signerProtection(live); reason != "" && pkiOwner(live) == "Direct" {
			return kube.E(403, reason)
		}
		binding.TargetUID, binding.TargetVersion = string(live.GetUID()), live.GetResourceVersion()
	}

	result := client.PKIIssuerChangeResult{State: "review", Warnings: []string{}}
	var draft *u.Unstructured
	if in.Action != "retire" {
		draft, err = pkiIssuerDraft(ns, in.Name, res, in.Config, live)
		if err != nil {
			return err
		}
		result.Issuer = pkiIssuerSummary(draft)
		result.Warnings = pkiIssuerWarnings(*in.Config)
		projected, _ := pkiConfig(draft)
		result.Config = &projected
	} else {
		result.Issuer = pkiIssuerSummary(live)
		result.Warnings = []string{"Credential Secrets are retained. Existing certificates remain usable until expiry and require a different issuer to renew."}
	}

	if !creating && pkiOwner(live) != "Direct" {
		if confirm != nil {
			return kube.E(409, "The issuer is source-managed. Review the owning configuration.")
		}
		_, result.Source, result.SourceUrl, result.SourceRevision = pkiSource(ctx, c, live, s.pkiSourceAccess(r))
		result.State = "handoff"
		if draft != nil {
			result.SourcePatch = pkiIssuerSourcePatch(live, draft)
		}
		result.Warnings = append(result.Warnings, "Match this exact issuer to its source file and review the change there. Check the applied revision and issuer readiness after reconciliation.")
		// Dependencies still matter when removing an issuer through Git.
		if in.Action == "retire" {
			if err := pkiIssuerRetirement(ctx, c, pkiIssuerRef{res.kind, ns, in.Name}); err != nil {
				return err
			}
		}
		output(w, http.StatusOK, result)
		return nil
	}

	var credentials []pkiIssuerCredential
	if in.Config != nil {
		credentials = pkiIssuerCredentials(*in.Config, creating)
		nsForCredentials := pkiCredentialNamespace(ns)
		if len(credentials) > 0 && s.Mode == "managed" && nsForCredentials != "" && !s.pkiIssuerCredentialAllowed(r, ns, nsForCredentials) {
			return kube.E(403, "The issuer credential namespace is outside the current administrative scope.")
		}
		binding.Dependencies, err = pkiCheckCredentialBindings(ctx, c, pkiCredentialNamespace(ns), credentials)
		if err != nil {
			return err
		}
	}
	if err := pkiIssuerVerifyReview(binding, confirm); err != nil {
		return err
	}
	if in.Action == "retire" {
		if err := pkiIssuerRetirement(ctx, c, pkiIssuerRef{res.kind, ns, in.Name}); err != nil {
			return err
		}
	}
	if _, err := pkiIssuerApply(ctx, api, in, live, draft, true); err != nil {
		return err
	}
	if confirm == nil {
		result.Token, result.Expires = binding.token(), &binding.Expires
		output(w, http.StatusOK, result)
		return nil
	}

	binding.NamespaceUID, err = pkiIssuerNamespace(ctx, c, ns)
	if err != nil {
		return err
	}
	if in.Config != nil {
		binding.Dependencies, err = pkiCheckCredentialBindings(ctx, c, pkiCredentialNamespace(ns), credentials)
		if err != nil {
			return err
		}
	}
	if err := pkiIssuerVerifyReview(binding, confirm); err != nil {
		return err
	}
	if in.Action == "clone" {
		if _, err := pkiIssuerCloneSource(ctx, c, in); err != nil {
			return err
		}
	}
	if live != nil {
		current, err := certGet(ctx, api, res, ns, in.Name)
		if err != nil {
			return certError(err, "The reviewed issuer could not be rechecked before applying the change.")
		}
		if current.GetUID() != live.GetUID() || current.GetResourceVersion() != live.GetResourceVersion() || pkiOwner(current) != "Direct" || signerProtection(current) != "" {
			return kube.E(409, "The issuer changed after review. Review the new state before continuing.")
		}
	}
	if in.Action == "retire" {
		if err := pkiIssuerRetirement(ctx, c, pkiIssuerRef{res.kind, ns, in.Name}); err != nil {
			return err
		}
	}
	accepted, err := pkiIssuerApply(ctx, api, in, live, draft, false)
	if err != nil {
		return err
	}
	result.State = "accepted"
	if accepted != nil {
		result.Issuer = pkiIssuerSummary(accepted)
		if creating && result.Issuer.State == "unknown" {
			result.Issuer.State = "pending"
		}
	} else {
		result.Issuer.State = "retiring"
	}
	output(w, http.StatusAccepted, result)
	return nil
}

func pkiIssuerRetirement(ctx context.Context, c *kube.Clients, ref pkiIssuerRef) error {
	refs, state := pkiIssuerDependants(ctx, c, ref)
	if state != "available" {
		return kube.E(409, "Certificate dependency coverage is incomplete. Retirement is blocked.")
	}
	if len(refs) != 0 {
		return kube.E(409, "Migrate the Certificates that reference this issuer before retirement.")
	}
	return certRetirementError(pkiIssuerCheckRequests(ctx, c, ref))
}

func certRetirementError(err error) error {
	if err == nil {
		return nil
	}
	if e, ok := err.(*kube.Error); ok && e.Code == 409 {
		return err
	}
	return certError(err, "CertificateRequest dependency coverage is incomplete. Retirement is blocked.")
}

func pkiIssuerDraft(ns, name string, res certResource, config *client.PKIIssuerConfig, live *u.Unstructured) (*u.Unstructured, error) {
	obj := &u.Unstructured{Object: map[string]any{"apiVersion": certAPIVersion, "kind": res.kind}}
	obj.SetName(name)
	if ns != "" {
		obj.SetNamespace(ns)
	}
	obj.SetLabels(map[string]string{certManagerLabel: "clusterdesk"})
	var old map[string]any
	if live != nil {
		before, compatible := pkiConfig(live)
		if !compatible {
			return nil, kube.E(409, "This issuer has provider or solver settings outside the supported editor. Use the owner’s configuration workflow.")
		}
		if !pkiIssuerSameAuthority(before, *config) {
			return nil, kube.E(409, "Create a parallel issuer for signing authority changes. Establish overlapping trust, test issuance, then migrate leaf Certificates.")
		}
		obj = live.DeepCopy()
		old, _, _ = u.NestedMap(live.Object, "spec")
	}
	spec, err := pkiIssuerSpec(*config, old)
	if err != nil {
		return nil, err
	}
	if live != nil && reflect.DeepEqual(old, spec) {
		return nil, kube.E(409, "Change at least one issuer setting before requesting review.")
	}
	obj.Object["spec"] = spec
	return obj, nil
}

func pkiIssuerApply(ctx context.Context, api dynamic.ResourceInterface, in client.PKIIssuerChange, live, draft *u.Unstructured, review bool) (*u.Unstructured, error) {
	var mode []string
	if review {
		mode = []string{meta.DryRunAll}
	}
	if in.Action == "retire" {
		uid, version := live.GetUID(), live.GetResourceVersion()
		policy := meta.DeletePropagationOrphan
		err := api.Delete(ctx, in.Name, meta.DeleteOptions{DryRun: mode, Preconditions: &meta.Preconditions{UID: &uid, ResourceVersion: &version}, PropagationPolicy: &policy})
		if err != nil {
			return nil, certError(err, "Retirement was not confirmed. Check authorization, dependants and the current issuer.")
		}
		return nil, nil
	}
	var got *u.Unstructured
	var err error
	if live == nil {
		got, err = api.Create(ctx, draft, meta.CreateOptions{DryRun: mode, FieldValidation: meta.FieldValidationStrict})
	} else {
		// Include the UID and version as JSON Patch tests. Only the spec is
		// replaced, using the preserved unknown fields from the reviewed live spec.
		patch, _ := json.Marshal([]map[string]any{
			{"op": "test", "path": "/metadata/uid", "value": live.GetUID()},
			{"op": "test", "path": "/metadata/resourceVersion", "value": live.GetResourceVersion()},
			{"op": "replace", "path": "/spec", "value": draft.Object["spec"]},
		})
		got, err = api.Patch(ctx, in.Name, types.JSONPatchType, patch, meta.PatchOptions{DryRun: mode, FieldValidation: meta.FieldValidationStrict})
	}
	if err != nil {
		return nil, certError(err, "Kubernetes did not admit the issuer change. Check role, provider settings and cert-manager webhook health.")
	}
	if !pkiIssuerAdmitted(draft, got) || !review && (got.GetUID() == "" || got.GetResourceVersion() == "") {
		return nil, kube.E(409, "Admission changed the reviewed issuer. Inspect admission policy and issuer state before retrying.")
	}
	return got, nil
}

func pkiIssuerAdmitted(want, got *u.Unstructured) bool {
	if got == nil || got.GetName() != want.GetName() || got.GetNamespace() != want.GetNamespace() ||
		got.GetKind() != want.GetKind() || got.GetAPIVersion() != want.GetAPIVersion() ||
		got.GetGenerateName() != want.GetGenerateName() || want.GetUID() != "" && got.GetUID() != want.GetUID() ||
		got.GetDeletionTimestamp() != nil || pkiOwner(got) != "Direct" ||
		!reflect.DeepEqual(got.GetLabels(), want.GetLabels()) || !reflect.DeepEqual(got.GetAnnotations(), want.GetAnnotations()) ||
		!reflect.DeepEqual(got.GetOwnerReferences(), want.GetOwnerReferences()) || !reflect.DeepEqual(got.GetFinalizers(), want.GetFinalizers()) {
		return false
	}
	old, oldExists, _ := u.NestedMap(want.Object, "spec")
	next, nextExists, _ := u.NestedMap(got.Object, "spec")
	return oldExists && nextExists && pkiIssuerSpecAdmitted(old, next)
}
