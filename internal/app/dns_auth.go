package app

import (
	"context"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/catalog/externaldns"
	"clusterdesk.local/clusterdesk/internal/kube"
	auth "k8s.io/api/authorization/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
)

type dnsCredentialSource struct {
	Method, Namespace, Name string
}

func (m *dnsManaged) changeSource(in client.DNSSetupInput) {
	p := &m.Profile
	current := dnsCredentialSource{p.AuthMethod, p.SecretNamespace, p.SecretName}
	switch in.Action {
	case "rotate":
		m.PreviousSource = current
		p.AuthMethod, p.SecretNamespace, p.SecretName = in.AuthMethod, in.SecretNamespace, in.SecretName
	case "rollback":
		p.AuthMethod, p.SecretNamespace, p.SecretName = m.PreviousSource.Method, m.PreviousSource.Namespace, m.PreviousSource.Name
		m.PreviousSource = current
	case "retire":
		m.PreviousSource = dnsCredentialSource{}
	}
}

// Authentication and credential storage are independent. Older clients can
// still use the original inline form, but cannot opt into new destinations.
func validateDNSAuth(in client.DNSSetupInput, allowed []string) error {
	deny := kube.E(422, "Choose a supported sign-in method for this provider.")
	method := in.AuthMethod
	if method != "" && !slices.Contains(allowed, method) {
		return deny
	}
	if in.Action == "consoles" && method != "unifi-cloud" || in.ConsoleId != "" && method != "unifi-cloud" || in.StackZone != "" && method != "aws-stack" {
		return deny
	}
	switch in.Provider {
	case "unifi":
		if method == "unifi-cloud" {
			if in.Host != "api.ui.com" || in.Action == "probe" || (in.Action == "consoles" && in.ConsoleId != "") || (in.Action != "consoles" && !externaldns.ValidConsoleID(in.ConsoleId)) {
				return deny
			}
		} else if method != "" && method != "unifi-local" || strings.EqualFold(in.Host, "api.ui.com") || !validDNSHost(in.Host) {
			return deny
		}
	case "route53":
		if method == "aws-stack" {
			if !dnsSiteID.MatchString(in.StackZone) || !strings.HasPrefix(in.StackZone, "Z") || (in.Action != "discover" && in.Target != in.StackZone) {
				return kube.E(422, "Use the PublicZoneId from the AWS stack outputs for this hosted zone.")
			}
		} else if method != "" && method != "aws-keys" {
			return deny
		}
	case "cloudflare":
		if method != "" && method != "cloudflare-user" && method != "cloudflare-account" {
			return deny
		}
	default:
		return deny
	}
	if in.SecretName != "" || in.SecretNamespace != "" {
		if method == "" || !slices.Contains(allowed, "kubernetes-secret") || in.Action == "probe" || in.Secret != "" || in.AccessKey != "" || !kube.Label(in.SecretNamespace) || len(validation.IsDNS1123Subdomain(in.SecretName)) > 0 {
			return kube.E(422, "Use one named Kubernetes Secret or enter credentials directly.")
		}
	}
	return nil
}

// Resolve only the requested keys as the current caller. Never adopt or
// update the source. Re-reading its UID and version binds review to apply.
func resolveDNSAuth(ctx context.Context, c *kube.Clients, in *client.DNSSetupInput, allowed []string) ([]string, error) {
	if err := validateDNSAuth(*in, allowed); err != nil {
		return nil, err
	}
	if in.SecretName == "" {
		return nil, nil
	}
	if err := dnsPermissions(ctx, c, auth.ResourceAttributes{Verb: "get", Resource: "secrets", Namespace: in.SecretNamespace, Name: in.SecretName}); err != nil {
		return nil, err
	}
	api, err := c.CoreV1()
	if err != nil {
		return nil, coreAPIError(err)
	}
	secret, err := api.Secrets(in.SecretNamespace).Get(ctx, in.SecretName, meta.GetOptions{})
	if err != nil || secret.Type != core.SecretTypeOpaque || secret.UID == "" || secret.ResourceVersion == "" || secret.DeletionTimestamp != nil || secret.Labels[dnsOwnerLabel] != "" {
		return nil, kube.E(422, "Check the name and read access for an independent Opaque Secret.")
	}
	if in.AuthMethod == "unifi-local" && secret.Annotations["clusterdesk.local/unifi-host"] != in.Host {
		return nil, kube.E(422, "The Secret needs a clusterdesk.local/unifi-host annotation matching this console.")
	}
	spec := dnsProviders[in.Provider]
	in.Secret = string(secret.Data[spec.secret])
	if spec.access != "" {
		in.AccessKey = string(secret.Data[spec.access])
	}
	if !validProviderSecret(in.Secret) || (spec.access != "" && !dnsAccessKey.MatchString(in.AccessKey)) {
		return nil, kube.E(422, "The Secret is missing valid provider credentials. Check the required fields.")
	}
	return []string{string(secret.UID), secret.ResourceVersion}, nil
}
