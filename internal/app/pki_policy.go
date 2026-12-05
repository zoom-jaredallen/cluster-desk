package app

import (
	"encoding/json"
	"net"
	"net/mail"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	cm "github.com/cert-manager/cert-manager/pkg/apis/certmanager/v1"
	cmmeta "github.com/cert-manager/cert-manager/pkg/apis/meta/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/yaml"
)

func pkiReadPolicy(v *u.Unstructured) *client.PKIPolicy {
	var obj cm.Certificate
	if runtime.DefaultUnstructuredConverter.FromUnstructured(v.Object, &obj) != nil {
		return nil
	}
	return pkiPolicy(obj.Spec)
}

func pkiPolicy(s cm.CertificateSpec) *client.PKIPolicy {
	p := &client.PKIPolicy{SecretName: s.SecretName, DnsNames: s.DNSNames, IpAddresses: s.IPAddresses, Uris: s.URIs, Emails: s.EmailAddresses, CommonName: s.CommonName, IsCA: &s.IsCA, IssuerKind: s.IssuerRef.Kind, IssuerName: s.IssuerRef.Name, IssuerGroup: s.IssuerRef.Group}
	if p.IssuerKind == "" {
		p.IssuerKind = "Issuer"
	}
	if p.IssuerGroup == "" {
		p.IssuerGroup = certGroup
	}
	if s.Subject != nil {
		p.Organizations = s.Subject.Organizations
		p.Countries = s.Subject.Countries
		p.Localities = s.Subject.Localities
		p.Provinces = s.Subject.Provinces
		p.OrganizationalUnits = s.Subject.OrganizationalUnits
	}
	for _, format := range s.AdditionalOutputFormats {
		p.OutputFormats = append(p.OutputFormats, string(format.Type))
	}
	if t := s.SecretTemplate; t != nil {
		p.SecretLabels = pkiVisibleMetadata(t.Labels)
		p.SecretAnnotations = pkiVisibleMetadata(t.Annotations)
	}
	if s.Duration != nil {
		p.Duration = s.Duration.Duration.String()
	}
	if s.RenewBefore != nil {
		p.RenewBefore = s.RenewBefore.Duration.String()
	}
	if s.RenewBeforePercentage != nil {
		p.RenewPercent = ptr.To(int(*s.RenewBeforePercentage))
	}
	if s.RevisionHistoryLimit != nil {
		p.RevisionLimit = ptr.To(int(*s.RevisionHistoryLimit))
	}
	if k := s.PrivateKey; k != nil {
		p.Algorithm = string(k.Algorithm)
		p.Encoding = string(k.Encoding)
		p.Rotation = string(k.RotationPolicy)
		if k.Size != 0 {
			p.Size = &k.Size
		}
	}
	for _, u := range s.Usages {
		p.Usages = append(p.Usages, string(u))
	}
	return p
}

func pkiDuration(raw string) (*meta.Duration, error) {
	if raw == "" {
		return nil, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 || d%time.Second != 0 {
		return nil, kube.E(400, "Use a positive duration in whole seconds, minutes or hours.")
	}
	return &meta.Duration{Duration: d}, nil
}

func pkiSpec(p client.PKIPolicy, base cm.CertificateSpec) (cm.CertificateSpec, error) {
	s := *base.DeepCopy()
	if p.IssuerGroup == "" {
		p.IssuerGroup = certGroup
	}
	if p.IssuerGroup != certGroup || !slices.Contains([]string{"Issuer", "ClusterIssuer"}, p.IssuerKind) || !kube.Name(p.IssuerName) {
		return s, kube.E(400, "Select a supported issuer.")
	}
	s.IssuerRef = cmmeta.IssuerReference{Name: p.IssuerName, Kind: p.IssuerKind, Group: p.IssuerGroup}
	s.SecretName = p.SecretName
	s.CommonName = p.CommonName
	if len(p.Organizations)+len(p.Countries)+len(p.Localities)+len(p.Provinces)+len(p.OrganizationalUnits) > 0 && s.Subject == nil {
		s.Subject = &cm.X509Subject{}
	}
	if s.Subject != nil {
		s.Subject.Organizations = p.Organizations
		s.Subject.Countries = p.Countries
		s.Subject.Localities = p.Localities
		s.Subject.Provinces = p.Provinces
		s.Subject.OrganizationalUnits = p.OrganizationalUnits
	}
	s.AdditionalOutputFormats = nil
	for _, format := range p.OutputFormats {
		if format != "DER" && format != "CombinedPEM" {
			return s, kube.E(400, "Unsupported extra key format.")
		}
		s.AdditionalOutputFormats = append(s.AdditionalOutputFormats, cm.CertificateAdditionalOutputFormat{Type: cm.CertificateOutputFormatType(format)})
	}
	if p.SecretLabels != nil || p.SecretAnnotations != nil {
		if s.SecretTemplate == nil {
			s.SecretTemplate = &cm.CertificateSecretTemplate{}
		}
		if err := pkiSetMetadata(&s.SecretTemplate.Labels, p.SecretLabels); err != nil {
			return s, err
		}
		if err := pkiSetMetadata(&s.SecretTemplate.Annotations, p.SecretAnnotations); err != nil {
			return s, err
		}
	}
	s.IsCA = ptr.Deref(p.IsCA, false)
	if (s.IsCA || slices.Contains(p.Usages, "cert sign") || slices.Contains(p.Usages, "crl sign")) && os.Getenv("CLUSTERDESK_PKI_CA") != "true" {
		return s, kube.E(403, "CA issuance requires the separate CA capability.")
	}
	if len(p.DnsNames)+len(p.IpAddresses)+len(p.Emails)+len(p.Uris) > 100 {
		return s, kube.E(400, "Request at most 100 alternative names.")
	}
	s.DNSNames = nil
	seen := map[string]bool{}
	for _, raw := range p.DnsNames {
		name := strings.ToLower(strings.TrimSpace(raw))
		valid := len(validation.IsDNS1123Subdomain(name)) == 0 || len(validation.IsWildcardDNS1123Subdomain(name)) == 0
		if !valid || net.ParseIP(name) != nil || seen[name] {
			return s, kube.E(400, "Use distinct DNS names. Wildcards must occupy the leftmost label.")
		}
		seen[name] = true
		s.DNSNames = append(s.DNSNames, name)
	}
	for _, ip := range p.IpAddresses {
		if net.ParseIP(ip) == nil {
			return s, kube.E(400, "Invalid IP address.")
		}
	}
	for _, v := range p.Emails {
		a, err := mail.ParseAddress(v)
		if err != nil || a.Address != v {
			return s, kube.E(400, "Invalid email address.")
		}
	}
	for _, v := range p.Uris {
		uri, err := url.Parse(v)
		if err != nil || !uri.IsAbs() || uri.User != nil || uri.RawQuery != "" {
			return s, kube.E(400, "Use an absolute URI without credentials or query parameters.")
		}
	}
	s.IPAddresses = p.IpAddresses
	s.EmailAddresses = p.Emails
	s.URIs = p.Uris
	var err error
	if s.Duration, err = pkiDuration(p.Duration); err != nil {
		return s, err
	}
	if s.RenewBefore, err = pkiDuration(p.RenewBefore); err != nil {
		return s, err
	}
	s.RenewBeforePercentage = nil
	if n := ptr.Deref(p.RenewPercent, 0); n != 0 {
		if n < 1 || n > 99 || s.RenewBefore != nil {
			return s, kube.E(400, "Choose a renewal interval or a percentage from 1 to 99.")
		}
		s.RenewBeforePercentage = ptr.To(int32(n))
	}
	if p.RevisionLimit != nil {
		if *p.RevisionLimit < 1 || *p.RevisionLimit > 2147483647 {
			return s, kube.E(400, "Revision history must be a positive integer.")
		}
		s.RevisionHistoryLimit = ptr.To(int32(*p.RevisionLimit))
	}
	s.PrivateKey = &cm.CertificatePrivateKey{Algorithm: cm.PrivateKeyAlgorithm(p.Algorithm), Encoding: cm.PrivateKeyEncoding(p.Encoding), RotationPolicy: cm.PrivateKeyRotationPolicy(p.Rotation), Size: ptr.Deref(p.Size, 0)}
	if *s.PrivateKey == (cm.CertificatePrivateKey{}) {
		s.PrivateKey = nil
	}
	s.Usages = nil
	for _, v := range p.Usages {
		s.Usages = append(s.Usages, cm.KeyUsage(v))
	}
	return s, nil
}

// Build a merge patch from only the edited fields. A newly served field that
// the pinned SDK cannot decode must survive an edit, including inside subject.
func pkiSpecPatch(before, after cm.CertificateSpec) map[string]any {
	project := func(s cm.CertificateSpec) map[string]any {
		b, _ := json.Marshal(s)
		var fields map[string]any
		json.Unmarshal(b, &fields)
		return fields
	}
	return pkiChangedFields(project(before), project(after))
}

func pkiChangedFields(a, b map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range a {
		if reflect.DeepEqual(v, b[k]) {
			continue
		}
		if left, ok := v.(map[string]any); ok {
			right, _ := b[k].(map[string]any)
			out[k] = pkiChangedFields(left, right)
		} else {
			out[k] = b[k]
		}
	}
	for k, v := range b {
		if _, ok := a[k]; !ok {
			out[k] = v
		}
	}
	return out
}

func pkiYAML(value any) string {
	b, _ := yaml.Marshal(value)
	return string(b)
}

const pkiMetadataPrefix = "pki.clusterdesk.local/"

func pkiVisibleMetadata(m map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		if strings.HasPrefix(k, pkiMetadataPrefix) && len(validation.IsValidLabelValue(v)) == 0 {
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
func pkiSetMetadata(dst *map[string]string, values map[string]string) error {
	if values == nil {
		return nil
	}
	if *dst == nil {
		*dst = map[string]string{}
	}
	for k := range pkiVisibleMetadata(*dst) {
		delete(*dst, k)
	}
	for k, v := range values {
		if !strings.HasPrefix(k, pkiMetadataPrefix) || len(validation.IsQualifiedName(k)) != 0 || len(validation.IsValidLabelValue(v)) != 0 {
			return kube.E(400, "Use public label values under pki.clusterdesk.local/ for Secret metadata.")
		}
		(*dst)[k] = v
	}
	return nil
}
