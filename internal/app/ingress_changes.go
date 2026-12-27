package app

import (
	"context"
	"crypto/hmac"
	"maps"
	"net"
	"net/http"
	"reflect"
	"regexp"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	netv1 "k8s.io/api/networking/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	networking "k8s.io/client-go/kubernetes/typed/networking/v1"
)

var ingressPath = regexp.MustCompile(`^/[a-zA-Z0-9._~/-]*$`)
var ingressDNSLetter = regexp.MustCompile(`[a-z]`)

// Serialize confirmed creations in this process so the second host check
// sees an Ingress saved by another Cluster Desk request.
var ingressCreates = make(chan struct{}, 1)

type ingressRevision struct {
	UID     string
	Version string
}

func ingressIdentity(v meta.Object) ingressRevision {
	return ingressRevision{UID: string(v.GetUID()), Version: v.GetResourceVersion()}
}

func (v ingressRevision) known() bool {
	return v.UID != "" && v.Version != ""
}

func ingressHostMatches(pattern, host string) bool {
	if strings.HasPrefix(pattern, "*.") {
		_, suffix, dotted := strings.Cut(host, ".")
		return dotted && pattern[2:] == suffix
	}
	return pattern == host
}

func validateIngress(in client.IngressCreate) error {
	if !kube.Name(in.Name) || !kube.Name(in.ClassName) || !validServiceName(in.Service) {
		return kube.E(400, "Specify a valid Ingress name, Ingress class and Service name.")
	}
	if in.DeploymentName != "" || in.DeploymentUID != "" || in.ServiceVersion != "" {
		if !kube.Name(in.DeploymentName) || in.DeploymentUID == "" || in.ServiceUID == "" || in.ServiceVersion == "" {
			return kube.E(400, "Select a Deployment and a specific Service revision in Workloads.")
		}
	}
	_, domain, dotted := strings.Cut(in.Host, ".")
	tld := domain[strings.LastIndex(domain, ".")+1:]
	if !dotted || !kube.Name(in.Host) || net.ParseIP(in.Host) != nil || !ingressDNSLetter.MatchString(tld) {
		return kube.E(400, "Enter an exact, lowercase DNS hostname such as app.example.test.")
	}
	if len(in.Path) > 512 || !ingressPath.MatchString(in.Path) || strings.Contains(in.Path, "//") {
		return kube.E(400, "Enter a simple absolute HTTP path such as / or /docs.")
	}
	for _, segment := range strings.Split(in.Path, "/") {
		if segment == "." || segment == ".." {
			return kube.E(400, "HTTP paths cannot contain dot segments.")
		}
	}
	if in.PathType != string(netv1.PathTypePrefix) && in.PathType != string(netv1.PathTypeExact) {
		return kube.E(400, "Choose the Prefix or Exact path type.")
	}
	if in.Port < 1 || in.Port > 65535 {
		return kube.E(400, "Choose a valid TCP Service port.")
	}
	if (in.Secret != "" && !kube.Name(in.Secret)) || (in.Certificate != "" && !kube.Name(in.Certificate)) || (in.Secret != "" && in.Certificate != "") {
		return kube.E(400, "Choose one same-namespace Certificate or TLS Secret by name.")
	}
	return nil
}

func checkIngressHost(ctx context.Context, network networking.NetworkingV1Interface, namespace, name, host string) error {
	return visitIngresses(ctx, network, "", func(v *netv1.Ingress) error {
		if v.Namespace == namespace && v.Name == name {
			return kube.E(409, "An Ingress already uses this name in the namespace.")
		}
		for _, rule := range v.Spec.Rules {
			if rule.Host == "" || ingressHostMatches(rule.Host, host) {
				return kube.E(409, "An existing Ingress rule already covers this hostname.")
			}
		}
		for _, tls := range v.Spec.TLS {
			for _, tlsHost := range tls.Hosts {
				if ingressHostMatches(tlsHost, host) {
					return kube.E(409, "An existing Ingress claims TLS for this hostname.")
				}
			}
		}
		return nil
	})
}

func ingressAudit(w http.ResponseWriter, ns, name, action string) {
	if recorder, ok := w.(*activityWriter); ok {
		recorder.scope, recorder.resource, recorder.action = ns, name, action
	}
}

func ingressExpiry(name, confirm, token string, expires *int) (int, error) {
	now := int(time.Now().Unix())
	if token == "" {
		if confirm != "" || expires != nil {
			return 0, kube.E(409, "Review the Ingress before confirming.")
		}
		return now + 300, nil
	}
	if len(token) != 64 || expires == nil || *expires <= now || *expires > now+300 || confirm != name {
		return 0, kube.E(409, "Review again and confirm the exact Ingress name.")
	}
	return *expires, nil
}

func ingressReviewToken(actor, method, ns string, expires int, intent, identities any) string {
	return lbToken([]any{"networking.k8s.io/ingress:v1", actor, method, ns, expires, intent, identities})
}

func ingressAdmissionMatches(want, got *netv1.Ingress) bool {
	return got.Name == want.Name && got.Namespace == want.Namespace &&
		len(got.OwnerReferences) == 0 && got.DeletionTimestamp == nil && !externallyManaged(got.ObjectMeta) && len(got.Finalizers) == 0 &&
		maps.Equal(got.Labels, want.Labels) && maps.Equal(got.Annotations, want.Annotations) &&
		reflect.DeepEqual(got.Spec, want.Spec)
}

func (s *Server) createIngress(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	ctx, ns := r.Context(), r.PathValue("ns")
	ingressAudit(w, ns, "", "review")
	var in client.IngressCreate
	if err := decodeLimit(w, r, &in, 16<<10); err != nil {
		return err
	}
	action := "review"
	if in.Token != "" {
		action = "apply"
	}
	ingressAudit(w, ns, in.Name, action)
	if err := validateIngress(in); err != nil {
		return err
	}
	expires, err := ingressExpiry(in.Name, in.ConfirmName, in.Token, in.Expires)
	if err != nil {
		return err
	}
	if in.Token != "" {
		select {
		case ingressCreates <- struct{}{}:
			defer func() { <-ingressCreates }()
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	clients := kube.NewClients(s.Cluster.Base, h)
	network, err := clients.NetworkingV1()
	if err != nil {
		return err
	}
	resolve := func() (*netv1.Ingress, string, error) {
		return s.resolveIngress(ctx, clients, network, s.principal(r).actor, ns, expires, in)
	}
	want, token, err := resolve()
	if err != nil {
		return err
	}
	api := network.Ingresses(ns)
	opts := meta.CreateOptions{FieldManager: ingressFieldManager, DryRun: []string{meta.DryRunAll}, FieldValidation: "Strict"}
	got, err := api.Create(ctx, want, opts)
	if err != nil {
		return kube.SDKError(err)
	}
	if !ingressAdmissionMatches(want, got) {
		return kube.E(409, "Admission changed the requested Ingress. Review the cluster's admission policy.")
	}
	warnings := []string{
		"The selected Ingress controller can expose this Service to clients outside the cluster.",
		"After applying, verify DNS, controller reconciliation and client reachability.",
	}
	if len(want.Spec.TLS) > 0 {
		warnings = append(warnings, "TLS uses the selected Secret. Verify trust and hostname from the intended clients.")
	}
	out := client.IngressReview{Ingress: ingressSummary(want), Warnings: warnings, Token: token, Expires: expires}
	// The preview has no live field ownership record yet. Show the verified intent.
	out.Ingress.Certificate = in.Certificate
	if in.Token != "" {
		// Admission can take seconds. Repeat the identity and destination checks before writing.
		if _, _, err = resolve(); err != nil {
			return err
		}
		if _, err := ingressExpiry(in.Name, in.ConfirmName, in.Token, in.Expires); err != nil {
			return err
		}
		opts.DryRun = nil
		got, err = api.Create(ctx, want, opts)
		if err != nil {
			return kube.SDKError(err)
		}
		if !ingressAdmissionMatches(want, got) {
			return kube.E(409, "Admission changed the applied Ingress. Inspect its live configuration.")
		}
		out.Ingress, out.Applied = ingressSummary(got), true
	}
	output(w, 200, out)
	return nil
}

func newIngress(namespace string, in client.IngressCreate) *netv1.Ingress {
	pathType := netv1.PathType(in.PathType)
	backend := &netv1.IngressServiceBackend{Name: in.Service, Port: netv1.ServiceBackendPort{Number: int32(in.Port)}}
	path := netv1.HTTPIngressPath{Path: in.Path, PathType: &pathType, Backend: netv1.IngressBackend{Service: backend}}
	v := &netv1.Ingress{
		ObjectMeta: meta.ObjectMeta{Name: in.Name, Namespace: namespace, Labels: map[string]string{ingressManager: "true"}},
		Spec: netv1.IngressSpec{
			IngressClassName: &in.ClassName,
			Rules: []netv1.IngressRule{{
				Host:             in.Host,
				IngressRuleValue: netv1.IngressRuleValue{HTTP: &netv1.HTTPIngressRuleValue{Paths: []netv1.HTTPIngressPath{path}}},
			}},
		},
	}
	if in.Certificate != "" {
		v.Annotations = map[string]string{ingressCertificate: in.Certificate}
	}
	return v
}

func (s *Server) withdrawIngress(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	ctx, ns, name := r.Context(), r.PathValue("ns"), r.PathValue("name")
	ingressAudit(w, ns, name, "review")
	var in client.IngressWithdraw
	if err := decodeLimit(w, r, &in, 16<<10); err != nil {
		return err
	}
	if in.Token != "" {
		ingressAudit(w, ns, name, "apply")
	}
	if in.Name != name || in.UID == "" || in.Version == "" {
		return kube.E(400, "Select a known Ingress to withdraw.")
	}
	expires, err := ingressExpiry(name, in.ConfirmName, in.Token, in.Expires)
	if err != nil {
		return err
	}
	network, err := kube.NewClients(s.Cluster.Base, h).NetworkingV1()
	if err != nil {
		return err
	}
	api := network.Ingresses(ns)
	live, err := api.Get(ctx, name, meta.GetOptions{})
	if err != nil {
		return kube.SDKError(err)
	}
	if live.Name != name || live.Namespace != ns || in.UID != string(live.UID) || in.Version != live.ResourceVersion {
		return kube.E(409, "The Ingress changed. Refresh and review again.")
	}
	if !ingressOwned(live) {
		return kube.E(409, "The Ingress is external or already withdrawing. Manage it at its source.")
	}
	intent := in
	intent.Token, intent.ConfirmName, intent.Expires = "", "", nil
	token := ingressReviewToken(s.principal(r).actor, r.Method, ns, expires, intent, live.Spec)
	if in.Token != "" && !hmac.Equal([]byte(in.Token), []byte(token)) {
		return kube.E(409, "The Ingress changed. Refresh and review again.")
	}
	propagation := meta.DeletePropagationOrphan
	opts := meta.DeleteOptions{
		DryRun: []string{meta.DryRunAll}, PropagationPolicy: &propagation,
		Preconditions: &meta.Preconditions{UID: &live.UID, ResourceVersion: &live.ResourceVersion},
	}
	if err := api.Delete(ctx, name, opts); err != nil {
		return kube.SDKError(err)
	}
	out := client.IngressReview{
		Ingress: ingressSummary(live), Token: token, Expires: expires,
		Warnings: []string{"Withdrawing this Ingress can interrupt client traffic. Review which clients use these hostnames before confirming."},
	}
	if in.Token != "" {
		if _, err := ingressExpiry(name, in.ConfirmName, in.Token, in.Expires); err != nil {
			return err
		}
		opts.DryRun = nil
		if err := api.Delete(ctx, name, opts); err != nil {
			return kube.SDKError(err)
		}
		out.Ingress.Withdrawing, out.Applied = true, true
	}
	output(w, 200, out)
	return nil
}

func (s *Server) ingressDeployment(ctx context.Context, clients *kube.Clients, ns string, in client.IngressCreate, selector map[string]string) (ingressRevision, error) {
	if !s.Modules.Enabled("workloads") {
		return ingressRevision{}, kube.E(404, "Workloads disabled.")
	}
	apps, err := clients.AppsV1()
	if err != nil {
		return ingressRevision{}, err
	}
	dep, err := apps.Deployments(ns).Get(ctx, in.DeploymentName, meta.GetOptions{})
	if err != nil {
		return ingressRevision{}, kube.SDKError(err)
	}
	id := ingressIdentity(dep)
	if !id.known() || dep.Namespace != ns || dep.Name != in.DeploymentName || id.UID != in.DeploymentUID {
		return ingressRevision{}, kube.E(409, "Deployment changed. Reopen it from Workloads.")
	}
	if externallyManaged(dep.ObjectMeta) || k3sManaged(dep.ObjectMeta) || len(dep.OwnerReferences) != 0 {
		return ingressRevision{}, kube.E(409, "This Deployment is being deleted or managed elsewhere. Check its source.")
	}
	sel := dep.Spec.Selector
	template := labels.Set(dep.Spec.Template.Labels)
	if sel == nil || len(sel.MatchLabels) == 0 || len(sel.MatchExpressions) != 0 ||
		!labels.SelectorFromSet(sel.MatchLabels).Matches(template) || !labels.SelectorFromSet(selector).Matches(template) {
		return ingressRevision{}, kube.E(409, "The Deployment and Service selectors must match the pod template. Reopen Workloads.")
	}
	return id, nil
}

func (s *Server) resolveIngress(ctx context.Context, clients *kube.Clients, network networking.NetworkingV1Interface, actor, ns string, expires int, in client.IngressCreate) (*netv1.Ingress, string, error) {
	class, err := network.IngressClasses().Get(ctx, in.ClassName, meta.GetOptions{})
	if err != nil {
		return nil, "", kube.SDKError(err)
	}
	classID := ingressIdentity(class)
	if !classID.known() || class.Name != in.ClassName || class.DeletionTimestamp != nil || class.Spec.Controller == "" {
		return nil, "", kube.E(409, "The selected Ingress class is unavailable. Choose it again.")
	}
	core, err := clients.CoreV1()
	if err != nil {
		return nil, "", err
	}
	service, err := core.Services(ns).Get(ctx, in.Service, meta.GetOptions{})
	if err != nil {
		return nil, "", kube.SDKError(err)
	}
	if (in.ServiceUID != "" && string(service.UID) != in.ServiceUID) || (in.ServiceVersion != "" && service.ResourceVersion != in.ServiceVersion) {
		return nil, "", kube.E(409, "The backend Service changed. Reopen the app to check access.")
	}
	serviceID := ingressIdentity(service)
	if !serviceID.known() || service.Namespace != ns || service.Name != in.Service || !ingressBackendService(service) || ingressServicePort(service, in.Port, "") == nil {
		return nil, "", kube.E(422, "Choose an active same-namespace Service with a selector and the selected TCP port.")
	}
	var deploymentID ingressRevision
	if in.DeploymentName != "" {
		deploymentID, err = s.ingressDeployment(ctx, clients, ns, in, service.Spec.Selector)
		if err != nil {
			return nil, "", err
		}
	}
	if err := verifyIngressEndpoints(ctx, clients, service); err != nil {
		return nil, "", err
	}
	want := newIngress(ns, in)
	if in.ReleaseUID != "" {
		if err := s.bindMarketRoute(ctx, clients, service, in, want, class.Spec.Controller); err != nil {
			return nil, "", err
		}
	}
	binding, err := s.ingressTLS(ctx, clients, ns, in)
	if err != nil {
		return nil, "", err
	}
	if binding.Name != "" {
		want.Spec.TLS = []netv1.IngressTLS{{Hosts: []string{in.Host}, SecretName: binding.Name}}
	}
	if err := checkIngressHost(ctx, network, ns, in.Name, in.Host); err != nil {
		return nil, "", err
	}
	intent := in
	intent.Token, intent.ConfirmName, intent.Expires = "", "", nil
	identities := []any{classID, serviceID, binding, want.Spec}
	if in.DeploymentName != "" {
		identities = append(identities, deploymentID)
	}
	token := ingressReviewToken(actor, http.MethodPost, ns, expires, intent, identities)
	if in.Token != "" && !hmac.Equal([]byte(in.Token), []byte(token)) {
		return nil, "", kube.E(409, "The Ingress or a dependency changed. Review again.")
	}
	return want, token, nil
}
