package app

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"net/mail"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/validation"
)

const (
	pkiLEStaging    = "https://acme-staging-v02.api.letsencrypt.org/directory"
	pkiLEProduction = "https://acme-v02.api.letsencrypt.org/directory"
)

type pkiIssuerField struct {
	key, path, kind string
}

type pkiIssuerShape struct {
	path   string
	fields []pkiIssuerField
}

var pkiIssuerProviders = map[string]pkiIssuerShape{
	"selfSigned": {"selfSigned", []pkiIssuerField{{"crl", "crlDistributionPoints", "list"}}},
	"ca": {"ca", []pkiIssuerField{
		{"signingSecret", "secretName", "name"},
		{"crl", "crlDistributionPoints", "list"},
		{"ocsp", "ocspServers", "list"},
	}},
	"acme": {"acme", []pkiIssuerField{
		{"server", "server", "endpoint"},
		{"email", "email", "email"},
		{"accountKey", "privateKeySecretRef", "ref"},
		{"reuseAccount", "disableAccountKeyGeneration", "bool"},
		{"eabKeyID", "externalAccountBinding.keyID", "text"},
		{"eabSecret", "externalAccountBinding.keySecretRef", "ref"},
		{"profile", "profile", "text"},
		{"preferredChain", "preferredChain", "text"},
		{"caBundle", "caBundle", "bundle"},
	}},
	"vault": {"vault", []pkiIssuerField{
		{"server", "server", "endpoint"},
		{"path", "path", "text"},
		{"vaultNamespace", "namespace", "text"},
		{"tokenSecret", "auth.tokenSecretRef", "ref"},
		{"caSecret", "caBundleSecretRef", "ref"},
		{"serverName", "serverName", "name"},
	}},
	"venafiCloud": {"venafi", []pkiIssuerField{
		{"zone", "zone", "text"},
		{"server", "cloud.url", "endpoint"},
		{"apiToken", "cloud.apiTokenSecretRef", "ref"},
	}},
	"venafiTPP": {"venafi", []pkiIssuerField{
		{"zone", "zone", "text"},
		{"server", "tpp.url", "endpoint"},
		{"loginSecret", "tpp.credentialsRef", "objectRef"},
		{"caSecret", "tpp.caBundleSecretRef", "ref"},
	}},
}

var pkiIssuerSolvers = map[string]pkiIssuerShape{
	"route53": {"dns01.route53", []pkiIssuerField{
		{"zoneID", "hostedZoneID", "text"},
		{"region", "region", "text"},
		{"role", "role", "text"},
		{"accessKeyID", "accessKeyID", "text"},
		{"accessKey", "accessKeyIDSecretRef", "ref"},
		{"secretAccessKey", "secretAccessKeySecretRef", "ref"},
	}},
	"cloudflare": {"dns01.cloudflare", []pkiIssuerField{
		{"apiToken", "apiTokenSecretRef", "ref"},
		{"apiKey", "apiKeySecretRef", "ref"},
		{"email", "email", "email"},
	}},
	"httpIngress": {"http01.ingress", []pkiIssuerField{
		{"ingressClass", "ingressClassName", "name"},
		{"serviceType", "serviceType", "service"},
	}},
	"httpGateway": {"http01.gatewayHTTPRoute", []pkiIssuerField{
		{"serviceType", "serviceType", "service"},
	}},
}

func pkiReadSettings(raw map[string]any, shape pkiIssuerShape) map[string]string {
	out := map[string]string{}
	for _, f := range shape.fields {
		path := strings.Split(f.path, ".")
		switch f.kind {
		case "ref", "objectRef":
			name := certString(raw, append(path, "name")...)
			key := certString(raw, append(path, "key")...)
			if kube.Name(name) && f.kind == "ref" && (key == "" || pkiSecretKey(key)) {
				out[f.key] = name
				if key != "" {
					out[f.key] += "/" + key
				}
			} else if f.kind == "objectRef" && kube.Name(name) {
				out[f.key] = name
			}
		case "bool":
			v, _, _ := u.NestedBool(raw, path...)
			if v {
				out[f.key] = "true"
			}
		case "list":
			v, _, _ := u.NestedStringSlice(raw, path...)
			if len(v) > 0 && len(v) <= 16 {
				out[f.key] = strings.Join(v, ", ")
			}
		default:
			v := certString(raw, path...)
			if v != "" && pkiFieldValue(f.kind, v) == nil {
				out[f.key] = v
			}
		}
	}
	return out
}

func pkiProvider(obj *u.Unstructured) string {
	spec, _, _ := u.NestedFieldNoCopy(obj.Object, "spec")
	fields, _ := spec.(map[string]any)
	if len(fields) != 1 {
		return "unsupported"
	}
	for key, value := range fields {
		content, valid := value.(map[string]any)
		if !valid {
			break
		}
		switch key {
		case "selfSigned", "ca", "acme", "vault":
			return key
		case "venafi":
			if _, ngts := content["ngts"]; ngts {
				break
			}
			_, cloud := content["cloud"].(map[string]any)
			_, tpp := content["tpp"].(map[string]any)
			if cloud && !tpp {
				return "venafiCloud"
			}
			if tpp && !cloud {
				return "venafiTPP"
			}
		}
	}
	return "unsupported"
}

func pkiConfig(obj *u.Unstructured) (client.PKIIssuerConfig, bool) {
	provider := pkiProvider(obj)
	out := client.PKIIssuerConfig{Provider: provider, Settings: map[string]string{}}
	shape, supported := pkiIssuerProviders[provider]
	if !supported {
		return out, false
	}
	raw, _, _ := u.NestedMap(obj.Object, "spec", shape.path)
	out.Settings = pkiReadSettings(raw, shape)
	if provider == "acme" {
		skipTLS, _, _ := u.NestedBool(raw, "skipTLSVerify")
		challenges, _, _ := u.NestedSlice(raw, "solvers")
		editable := !skipTLS && len(challenges) <= 8
		for _, item := range challenges[:min(len(challenges), 8)] {
			solverRaw, _ := item.(map[string]any)
			solver, ok := pkiSolverConfig(solverRaw)
			out.Solvers = append(out.Solvers, solver)
			editable = editable && ok
		}
		return out, editable
	}
	if provider == "vault" {
		auth, _, _ := u.NestedMap(raw, "auth")
		return out, len(auth) == 1 && out.Settings["tokenSecret"] != ""
	}
	return out, true
}

func pkiSolverConfig(raw map[string]any) (client.PKIIssuerSolver, bool) {
	out := client.PKIIssuerSolver{Type: "unsupported", Settings: map[string]string{}}
	selector, _, _ := u.NestedMap(raw, "selector")
	out.DnsNames, _, _ = u.NestedStringSlice(selector, "dnsNames")
	out.DnsZones, _, _ = u.NestedStringSlice(selector, "dnsZones")
	out.MatchLabels, _, _ = u.NestedStringMap(selector, "matchLabels")
	for _, kind := range []string{"route53", "cloudflare", "httpIngress", "httpGateway"} {
		shape := pkiIssuerSolvers[kind]
		settings, found, _ := u.NestedMap(raw, strings.Split(shape.path, ".")...)
		if !found {
			continue
		}
		out.Type = kind
		out.Settings = pkiReadSettings(settings, shape)
		if strings.HasPrefix(kind, "http") {
			http, _, _ := u.NestedMap(raw, "http01")
			if len(http) != 1 || len(certString(settings, "name")) > 0 || len(certString(settings, "class")) > 0 {
				return out, false
			}
		} else {
			dns, _, _ := u.NestedMap(raw, "dns01")
			modes := len(dns)
			if cname, ok := dns["cnameStrategy"].(string); ok {
				out.Settings["cnameStrategy"] = cname
				modes--
			}
			if modes != 1 {
				return out, false
			}
			if kind == "route53" {
				if _, present := settings["auth"]; present {
					return out, false
				}
			}
		}
		if kind == "httpGateway" {
			refs, _, _ := u.NestedSlice(settings, "parentRefs")
			if len(refs) != 1 {
				return out, false
			}
			ref, ok := refs[0].(map[string]any)
			if !ok || certString(ref, "kind") != "" && certString(ref, "kind") != "Gateway" ||
				certString(ref, "group") != "" && certString(ref, "group") != "gateway.networking.k8s.io" {
				return out, false
			}
			out.Settings["gatewayName"] = certString(ref, "name")
			out.Settings["gatewayNamespace"] = certString(ref, "namespace")
			out.Settings["gatewaySection"] = certString(ref, "sectionName")
		}
		return out, true
	}
	return out, false
}

func pkiSecretKey(key string) bool {
	return key != "" && len(validation.IsConfigMapKey(key)) == 0
}

func pkiRef(value string) (name, key string) {
	name, key, _ = strings.Cut(value, "/")
	return
}

func pkiEndpointAllowed(provider, endpoint string) bool {
	switch endpoint {
	case pkiLEStaging, pkiLEProduction:
		return provider == "acme"
	case "https://api.venafi.cloud/":
		return provider == "venafiCloud"
	}
	for _, entry := range strings.Split(os.Getenv("CLUSTERDESK_PKI_ISSUER_ENDPOINTS"), ",") {
		key, allowed, found := strings.Cut(strings.TrimSpace(entry), "=")
		if found && key == provider && allowed == endpoint {
			return true
		}
	}
	return false
}

func pkiFieldValue(kind, value string) error {
	if len(value) > 1024 && kind != "bundle" || strings.ContainsFunc(value, unicode.IsControl) {
		return errors.New("value exceeds field limits")
	}
	switch kind {
	case "name", "objectRef":
		if !kube.Name(value) {
			return errors.New("use a Kubernetes resource name")
		}
	case "ref":
		name, key := pkiRef(value)
		if !kube.Name(name) || strings.Contains(value, "/") && !pkiSecretKey(key) {
			return errors.New("use a Secret name with an optional key, separated by a slash")
		}
	case "endpoint":
		endpoint, err := url.Parse(value)
		if err != nil || endpoint.Scheme != "https" || endpoint.Hostname() == "" || endpoint.User != nil ||
			endpoint.RawQuery != "" || strings.ContainsAny(value, "?#\\") {
			return errors.New("use an HTTPS endpoint without credentials, query parameters or a fragment")
		}
	case "email":
		addr, err := mail.ParseAddress(value)
		if err != nil || addr.Address != value {
			return errors.New("use a single email address")
		}
	case "bool":
		if value != "true" && value != "false" {
			return errors.New("select true or false")
		}
	case "service":
		if value != "NodePort" && value != "ClusterIP" {
			return errors.New("select NodePort or ClusterIP")
		}
	case "list":
		if len(strings.Split(value, ",")) > 16 {
			return errors.New("use up to sixteen comma-separated URLs")
		}
		for _, part := range strings.Split(value, ",") {
			link, err := url.Parse(strings.TrimSpace(part))
			if err != nil || link.Hostname() == "" || link.User != nil || link.RawQuery != "" || link.Fragment != "" || (link.Scheme != "http" && link.Scheme != "https") {
				return errors.New("use HTTP or HTTPS URLs without credentials")
			}
		}
	case "bundle":
		decoded, err := base64.StdEncoding.DecodeString(value)
		if err != nil || len(decoded) > 16384 || !pkiPublicBundle(decoded) {
			return errors.New("use base64-encoded public PEM certificates")
		}
	}
	return nil
}

func pkiSetSettings(raw map[string]any, shape pkiIssuerShape, settings map[string]string, safeExtras ...string) error {
	known := make(map[string]bool)
	for _, key := range safeExtras {
		known[key] = true
	}
	for _, f := range shape.fields {
		known[f.key] = true
		value := strings.TrimSpace(settings[f.key])
		path := strings.Split(f.path, ".")
		if value == "" || f.kind == "bool" && value == "false" {
			u.RemoveNestedField(raw, path...)
			continue
		}
		if err := pkiFieldValue(f.kind, value); err != nil {
			return kube.E(400, f.key+": "+err.Error()+".")
		}
		var fieldValue any = value
		switch f.kind {
		case "ref", "objectRef":
			name, key := pkiRef(value)
			ref := map[string]any{"name": name}
			if key != "" {
				ref["key"] = key
			}
			fieldValue = ref
		case "bool":
			fieldValue = true
		case "list":
			parts := strings.Split(value, ",")
			entries := make([]any, len(parts))
			for i := range parts {
				entries[i] = strings.TrimSpace(parts[i])
			}
			fieldValue = entries
		}
		// References can gain API fields in later versions. Preserve these.
		if ref, ok := fieldValue.(map[string]any); ok {
			existing, found, _ := u.NestedMap(raw, path...)
			if found {
				existing["name"] = ref["name"]
				if key, supplied := ref["key"]; supplied {
					existing["key"] = key
				} else {
					delete(existing, "key")
				}
				fieldValue = existing
			}
		}
		if err := u.SetNestedField(raw, fieldValue, path...); err != nil {
			return kube.E(409, "The installed issuer configuration cannot be edited safely.")
		}
	}
	for key := range settings {
		if !known[key] {
			return kube.E(400, "The configuration contains an unsupported setting.")
		}
	}
	return nil
}

func pkiIssuerSpec(config client.PKIIssuerConfig, previous map[string]any) (map[string]any, error) {
	shape, ok := pkiIssuerProviders[config.Provider]
	if !ok || len(config.Settings) > 20 {
		return nil, kube.E(400, "Select a supported issuer provider.")
	}
	if server := strings.TrimSpace(config.Settings["server"]); server != "" && !pkiEndpointAllowed(config.Provider, server) {
		return nil, kube.E(400, "Choose a directory or server URL approved for this issuer provider.")
	}
	raw, found, _ := u.NestedMap(previous, shape.path)
	if !found {
		raw = map[string]any{}
	}
	if err := pkiSetSettings(raw, shape, config.Settings); err != nil {
		return nil, err
	}
	settings := config.Settings
	required := []string{}
	switch config.Provider {
	case "ca":
		required = []string{"signingSecret"}
	case "acme":
		required = []string{"server", "accountKey"}
		if (settings["eabKeyID"] == "") != (settings["eabSecret"] == "") {
			return nil, kube.E(400, "Supply both external account binding fields.")
		}
		if len(config.Solvers) < 1 || len(config.Solvers) > 8 {
			return nil, kube.E(400, "Configure one to eight ACME challenge solvers.")
		}
		if settings["eabKeyID"] == "" {
			delete(raw, "externalAccountBinding")
		}
		oldSolvers, _, _ := u.NestedSlice(raw, "solvers")
		// Existing solver lists are atomic. Retain each indexed config and only
		// allow adding new solvers at the end, so opaque settings never travel
		// to a different solver or disappear as a side effect of an edit.
		if len(oldSolvers) > len(config.Solvers) {
			return nil, kube.E(409, "Use a replacement issuer to remove an existing ACME solver.")
		}
		solvers := make([]any, len(config.Solvers))
		for i, solver := range config.Solvers {
			var old map[string]any
			if i < len(oldSolvers) {
				old, _ = oldSolvers[i].(map[string]any)
				projected, ok := pkiSolverConfig(old)
				if !ok || projected.Type != solver.Type {
					return nil, kube.E(409, "Use a replacement issuer to switch an existing ACME solver type.")
				}
			}
			projected, err := pkiIssuerSolverSpec(solver, old)
			if err != nil {
				return nil, err
			}
			solvers[i] = projected
		}
		raw["solvers"] = solvers
	case "vault":
		required = []string{"server", "path", "tokenSecret"}
		if !strings.Contains(settings["path"], "/sign/") || strings.ContainsAny(settings["path"], "?\\#") {
			return nil, kube.E(400, "Supply a Vault PKI sign path such as pki/sign/role.")
		}
	case "venafiCloud":
		required = []string{"zone", "apiToken"}
	case "venafiTPP":
		required = []string{"zone", "server", "loginSecret"}
	}
	for _, key := range required {
		if strings.TrimSpace(settings[key]) == "" {
			return nil, kube.E(400, "Complete the required "+key+" field.")
		}
	}
	if config.Provider != "acme" && len(config.Solvers) > 0 {
		return nil, kube.E(400, "Solvers require an ACME issuer.")
	}
	return map[string]any{shape.path: raw}, nil
}

func pkiIssuerSolverSpec(s client.PKIIssuerSolver, old map[string]any) (map[string]any, error) {
	shape, ok := pkiIssuerSolvers[s.Type]
	if !ok || len(s.Settings) > 16 {
		return nil, kube.E(400, "Select a supported challenge solver.")
	}
	if old == nil {
		old = map[string]any{}
	}
	path := strings.Split(shape.path, ".")
	raw, found, _ := u.NestedMap(old, path...)
	if !found {
		raw = map[string]any{}
	}
	p := s.Settings
	switch s.Type {
	case "route53":
		haveID := p["accessKeyID"] != "" || p["accessKey"] != ""
		if p["accessKeyID"] != "" && p["accessKey"] != "" || haveID != (p["secretAccessKey"] != "") {
			return nil, kube.E(400, "Choose ambient identity or pair one access key ID with the secret access key reference.")
		}
	case "cloudflare":
		if (p["apiToken"] == "") == (p["apiKey"] == "") || p["apiKey"] != "" && p["email"] == "" {
			return nil, kube.E(400, "Supply a Cloudflare API token, or an API key and account email.")
		}
	case "httpIngress":
		if p["ingressClass"] == "" {
			return nil, kube.E(400, "Select an Ingress class for HTTP-01.")
		}
	case "httpGateway":
		if !kube.Name(p["gatewayName"]) || p["gatewayNamespace"] != "" && !kube.Label(p["gatewayNamespace"]) ||
			p["gatewaySection"] != "" && !kube.Label(p["gatewaySection"]) {
			return nil, kube.E(400, "Supply a valid Gateway name, optional namespace and optional listener name.")
		}
		var ref map[string]any
		if previous, _, _ := u.NestedSlice(raw, "parentRefs"); len(previous) == 1 {
			ref, _ = previous[0].(map[string]any)
		}
		if ref == nil {
			ref = map[string]any{"group": "gateway.networking.k8s.io", "kind": "Gateway"}
		}
		ref["name"] = p["gatewayName"]
		for key, field := range map[string]string{"namespace": "gatewayNamespace", "sectionName": "gatewaySection"} {
			if p[field] != "" {
				ref[key] = p[field]
			} else {
				delete(ref, key)
			}
		}
		raw["parentRefs"] = []any{ref}
	}
	extras := []string{"cnameStrategy"}
	if s.Type == "httpGateway" {
		extras = []string{"gatewayName", "gatewayNamespace", "gatewaySection"}
	} else if s.Type == "httpIngress" {
		extras = nil
	}
	if err := pkiSetSettings(raw, shape, p, extras...); err != nil {
		return nil, err
	}
	if err := u.SetNestedMap(old, raw, path...); err != nil {
		return nil, kube.E(409, "The installed solver configuration cannot be edited safely.")
	}
	if strategy := p["cnameStrategy"]; strategy != "" {
		if strategy != "None" && strategy != "Follow" {
			return nil, kube.E(400, "Select a supported DNS delegation policy.")
		}
		_ = u.SetNestedField(old, strategy, "dns01", "cnameStrategy")
	} else if path[0] == "dns01" {
		u.RemoveNestedField(old, "dns01", "cnameStrategy")
	}
	for key, values := range map[string][]string{"dnsNames": s.DnsNames, "dnsZones": s.DnsZones} {
		if len(values) > 32 {
			return nil, kube.E(400, "Use at most 32 DNS selectors of each type.")
		}
		entries := make([]any, len(values))
		for i, value := range values {
			host := strings.TrimPrefix(value, "*.")
			if !kube.Name(host) || (host != value && (key == "dnsZones" || path[0] == "http01")) {
				return nil, kube.E(400, "Use valid DNS selectors. HTTP-01 does not issue wildcard certificates.")
			}
			entries[i] = value
		}
		if len(entries) == 0 {
			u.RemoveNestedField(old, "selector", key)
		} else {
			_ = u.SetNestedField(old, entries, "selector", key)
		}
	}
	if len(s.MatchLabels) > 16 {
		return nil, kube.E(400, "Use at most 16 selector labels.")
	}
	for key, value := range s.MatchLabels {
		if len(validation.IsQualifiedName(key)) != 0 || len(validation.IsValidLabelValue(value)) != 0 {
			return nil, kube.E(400, "Enter valid Kubernetes selector labels.")
		}
	}
	if len(s.MatchLabels) == 0 {
		u.RemoveNestedField(old, "selector", "matchLabels")
	} else {
		_ = u.SetNestedStringMap(old, s.MatchLabels, "selector", "matchLabels")
	}
	if selector, _, _ := u.NestedMap(old, "selector"); len(selector) == 0 {
		delete(old, "selector")
	}
	return old, nil
}

func pkiIssuerSameAuthority(before, after client.PKIIssuerConfig) bool {
	if before.Provider != after.Provider {
		return false
	}
	for _, key := range []string{"signingSecret", "server", "accountKey", "reuseAccount", "eabSecret", "eabKeyID", "vaultNamespace", "serverName", "path", "zone"} {
		if before.Settings[key] != after.Settings[key] {
			return false
		}
	}
	return true
}

// A dry run may add documented defaults. Require all requested fields and
// allow only fixed, non-privileged server defaults in the admitted spec.
func pkiIssuerSpecAdmitted(want, got map[string]any) bool {
	return pkiIssuerAdmittedAt(want, got, "")
}

func pkiIssuerAdmittedAt(want, got map[string]any, path string) bool {
	for key, value := range got {
		old, exists := want[key]
		if exists && reflect.DeepEqual(old, value) {
			continue
		}
		if exists {
			switch v := value.(type) {
			case map[string]any:
				if branch, ok := old.(map[string]any); ok && pkiIssuerAdmittedAt(branch, v, path+"."+key) {
					continue
				}
			case []any:
				if prior, ok := old.([]any); ok && len(prior) == len(v) {
					all := true
					for i, item := range v {
						a, aok := prior[i].(map[string]any)
						b, bok := item.(map[string]any)
						all = all && (reflect.DeepEqual(prior[i], item) || aok && bok && pkiIssuerAdmittedAt(a, b, path+"."+key+"[]"))
					}
					if all {
						continue
					}
				}
			}
			return false
		}
		switch path + "." + key {
		case ".acme.solvers[].dns01.cnameStrategy":
			if value == "None" {
				continue
			}
		case ".acme.solvers[].http01.ingress.serviceType", ".acme.solvers[].http01.gatewayHTTPRoute.serviceType":
			if value == "NodePort" {
				continue
			}
		case ".acme.externalAccountBinding.keyAlgorithm":
			if value == "HS256" {
				continue
			}
		}
		return false
	}
	for key := range want {
		if _, ok := got[key]; !ok {
			return false
		}
	}
	return true
}

func pkiIssuerWarnings(config client.PKIIssuerConfig) []string {
	warnings := []string{}
	switch config.Provider {
	case "acme":
		warnings = append(warnings, "This issuer can register an ACME account. Confirm the directory and CA terms. Account registration does not prove challenge access.")
		for _, solver := range config.Solvers {
			if solver.Type == "route53" && solver.Settings["secretAccessKey"] == "" {
				warnings = append(warnings, "Route 53 will use the controller’s ambient AWS identity if enabled. Confirm zone and IAM permissions before issuing.")
				break
			}
		}
		if slices.ContainsFunc(config.Solvers, func(s client.PKIIssuerSolver) bool { return strings.HasPrefix(s.Type, "http") }) {
			warnings = append(warnings, "HTTP-01 requires a reachable route on port 80 and cannot sign wildcard names.")
		}
	case "selfSigned":
		warnings = append(warnings, "Self-signed certificates require explicit trust. Use this issuer to bootstrap a CA, then create a separate CA issuer.")
	case "ca":
		warnings = append(warnings, "Keep leaf lifetimes within the signing CA’s validity. Plan overlapping trust and reissue leaves before replacing the CA.")
	case "vault", "venafiCloud", "venafiTPP":
		warnings = append(warnings, "Verify this connection with a test certificate before migrating dependants. Availability depends on your external PKI and its policy.")
	}
	return warnings
}

// Review only the paths the structured editor changed. Never include the live
// values of removed settings or the unchanged parts of an atomic solver list.
func pkiIssuerSourcePatch(live, proposed *u.Unstructured) string {
	var patch []map[string]any
	var diff func(string, any, any)
	diff = func(path string, before, after any) {
		if reflect.DeepEqual(before, after) {
			return
		}
		oldObject, oldIsObject := before.(map[string]any)
		newObject, newIsObject := after.(map[string]any)
		if oldIsObject && newIsObject {
			for _, key := range slices.Sorted(maps.Keys(newObject)) {
				p := path + "/" + strings.ReplaceAll(strings.ReplaceAll(key, "~", "~0"), "/", "~1")
				if old, found := oldObject[key]; found {
					diff(p, old, newObject[key])
				} else {
					patch = append(patch, map[string]any{"op": "add", "path": p, "value": newObject[key]})
				}
			}
			for _, key := range slices.Sorted(maps.Keys(oldObject)) {
				if _, retained := newObject[key]; !retained {
					p := path + "/" + strings.ReplaceAll(strings.ReplaceAll(key, "~", "~0"), "/", "~1")
					patch = append(patch, map[string]any{"op": "remove", "path": p})
				}
			}
			return
		}
		oldArray, oldIsArray := before.([]any)
		newArray, newIsArray := after.([]any)
		if oldIsArray && newIsArray && len(newArray) >= len(oldArray) {
			for i, item := range oldArray {
				diff(path+"/"+strconv.Itoa(i), item, newArray[i])
			}
			for _, item := range newArray[len(oldArray):] {
				patch = append(patch, map[string]any{"op": "add", "path": path + "/-", "value": item})
			}
			return
		}
		patch = append(patch, map[string]any{"op": "replace", "path": path, "value": after})
	}
	diff("/spec", live.Object["spec"], proposed.Object["spec"])
	if len(patch) == 0 {
		return ""
	}
	raw, _ := json.MarshalIndent(patch, "", "  ")
	return string(raw)
}
