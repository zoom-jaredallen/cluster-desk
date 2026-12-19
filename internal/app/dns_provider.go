package app

import (
	"clusterdesk.local/clusterdesk/internal/catalog/externaldns"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	d "golang.org/x/net/dns/dnsmessage"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/route53"
)

// Only reviewed providers present in the installed signed template are available.
type dnsProviderSpec struct {
	public         bool
	secret, access string
}

var dnsProviders = map[string]dnsProviderSpec{
	"unifi":      {secret: "UNIFI_API_KEY"},
	"route53":    {public: true, secret: "AWS_SECRET_ACCESS_KEY", access: "AWS_ACCESS_KEY_ID"},
	"cloudflare": {public: true, secret: "CF_API_TOKEN"},
}

var dnsSiteID = regexp.MustCompile("^[a-zA-Z0-9-]{1,64}$")
var dnsAccessKey = regexp.MustCompile("^AKIA[A-Z0-9]{16}$")

func validProviderSecret(secret string) bool {
	return len(secret) >= 8 && len(secret) <= 512 && !strings.ContainsAny(secret, " \t\r\n")
}

// Discovery never uses the Kubernetes transport or ambient AWS credentials.
func providerChoices(ctx context.Context, in client.DNSSetupInput) ([]client.DNSProviderChoice, error) {
	return discoverDNSProviders(ctx, in, nil)
}
func discoverDNSProviders(ctx context.Context, in client.DNSSetupInput, transport http.RoundTripper) ([]client.DNSProviderChoice, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	spec, ok := dnsProviders[in.Provider]
	if !ok || (spec.access == "" && in.AccessKey != "") || (spec.public && in.Host != "") {
		return nil, kube.E(422, "Select an available DNS provider.")
	}
	probe := in.Action == "probe"
	if probe && (in.Provider != "unifi" || in.Secret != "" || in.AccessKey != "") {
		return nil, kube.E(422, "Check the console before entering credentials.")
	}
	if !probe && !validProviderSecret(in.Secret) {
		return nil, kube.E(422, "Enter a valid provider credential.")
	}
	h := &http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	switch in.Provider {
	case "cloudflare":
		return cloudflareZones(ctx, h, in)
	case "route53":
		if !dnsAccessKey.MatchString(in.AccessKey) || in.Host != "" {
			return nil, kube.E(422, "Use a dedicated IAM access key for Route 53.")
		}
		svc := route53.New(route53.Options{Region: "us-east-1", HTTPClient: h, RetryMaxAttempts: 1, Credentials: aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
			return aws.Credentials{AccessKeyID: in.AccessKey, SecretAccessKey: in.Secret}, nil
		})})
		choices, err := routeZones(ctx, svc)
		if err != nil {
			return nil, err
		}
		if in.AuthMethod == "aws-stack" {
			var scoped []client.DNSProviderChoice
			for _, choice := range choices {
				if choice.Id == in.StackZone {
					scoped = append(scoped, choice)
				}
			}
			if len(scoped) != 1 {
				return nil, kube.E(422, "The stack zone is missing or private. Check PublicZoneId and the AWS account.")
			}
			choices = scoped
		}
		if in.Action == "connect" || in.Action == "rotate" || in.Action == "inspect" {
			if _, err = dnsProfile(in, choices, "check"); err != nil {
				return nil, err
			}
			if _, err = svc.ListResourceRecordSets(ctx, &route53.ListResourceRecordSetsInput{HostedZoneId: aws.String(in.Target), MaxItems: aws.Int32(1)}); err != nil {
				return nil, kube.E(422, "AWS denied access to records in this hosted zone. Select the zone granted to the IAM user.")
			}
		}
		if in.Action == "inspect" {
			hint := "Records are readable. Public delegation is unconfirmed."
			if transport == nil {
				hint = zoneHint(ctx, in.Zone)
			}
			return []client.DNSProviderChoice{{Id: in.Target, Name: in.Zone, Hint: hint}}, nil
		}
		return choices, nil
	case "unifi":
		if !validDNSHost(in.Host) || in.AccessKey != "" {
			return nil, kube.E(422, "Enter the local UniFi console hostname without a path or port.")
		}
		cloud := in.AuthMethod == "unifi-cloud"
		if cloud {
			if in.Host != "api.ui.com" || probe {
				return nil, kube.E(422, "Select UniFi Site Manager.")
			}
			if in.Action == "consoles" {
				return unifiConsoles(ctx, h, in.Secret)
			}
			if !externaldns.ValidConsoleID(in.ConsoleId) {
				return nil, kube.E(422, "Select a UniFi console.")
			}
		} else {
			// Verify HTTPS against system roots. Pin each connection to a private LAN address.
			tr := &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", in.Host)
				if err == nil {
					for _, ip := range ips {
						if ip.IsPrivate() {
							return (&net.Dialer{}).DialContext(ctx, "tcp4", net.JoinHostPort(ip.String(), "443"))
						}
					}
				}
				return nil, fmt.Errorf("private console address required")
			}}
			defer tr.CloseIdleConnections()
			if transport == nil {
				h.Transport = tr
			}
			if probe {
				return checkConsole(ctx, h, in.Host)
			}
		}
		sites, e := unifiSites(ctx, h, in)
		if e != nil {
			return nil, e
		}
		if in.Action == "inspect" || in.Action == "connect" || in.Action == "rotate" {
			checked, err := inspectSite(ctx, h, in, sites)
			if !cloud && err == nil && in.Action == "inspect" && transport == nil {
				suggestResolver(ctx, in.Host, &checked[0])
			}
			return checked, err
		}
		return sites, nil
	}
	return nil, kube.E(422, "Select an available DNS provider.")
}

func routeZones(ctx context.Context, svc route53.ListHostedZonesAPIClient) ([]client.DNSProviderChoice, error) {
	var choices []client.DNSProviderChoice
	pages := route53.NewListHostedZonesPaginator(svc, &route53.ListHostedZonesInput{})
	for i := 0; pages.HasMorePages(); i++ {
		if i >= 20 {
			return nil, kube.E(422, "Too many hosted zones for this connection.")
		}
		page, err := pages.NextPage(ctx)
		if err != nil {
			return nil, kube.E(422, "Cannot list Route 53 hosted zones. Check the key and ListHostedZones permission.")
		}
		for _, zone := range page.HostedZones {
			id := strings.TrimPrefix(aws.ToString(zone.Id), "/hostedzone/")
			name := strings.TrimSuffix(aws.ToString(zone.Name), ".")
			if zone.Config != nil && !zone.Config.PrivateZone && dnsSiteID.MatchString(id) && validDNSHost(name) {
				choices = append(choices, client.DNSProviderChoice{Id: id, Name: name})
			}
		}
	}
	return choices, nil
}

func unifiSites(ctx context.Context, h *http.Client, in client.DNSSetupInput) ([]client.DNSProviderChoice, error) {
	var choices []client.DNSProviderChoice
	fail := kube.E(422, "Cannot read UniFi sites. Check the local API key, console address, Network version and trusted TLS certificate.")
	if in.AuthMethod == "unifi-cloud" {
		fail = kube.E(422, "Check Site Manager access and the console’s Network integration.")
	}
	for i := 0; i < 20; i++ {
		url := fmt.Sprintf("%s?offset=%d&limit=100", unifiSitesURL(in), len(choices))
		req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
		if err != nil {
			return nil, fail
		}
		req.Header.Set("X-API-Key", in.Secret)
		res, err := h.Do(req)
		if err != nil {
			return nil, fail
		}
		raw, err := io.ReadAll(io.LimitReader(res.Body, 256<<10))
		res.Body.Close()
		var page struct {
			Data       []struct{ Id, Name string }
			TotalCount int
		}
		if err != nil || res.StatusCode != 200 || json.Unmarshal(raw, &page) != nil || len(page.Data) > 100 {
			return nil, fail
		}
		for _, site := range page.Data {
			if !dnsSiteID.MatchString(site.Id) || len(site.Name) > 256 || site.Name == "" {
				return nil, fail
			}
		}
		for _, v := range page.Data {
			choices = append(choices, client.DNSProviderChoice{Id: v.Id, Name: v.Name})
		}
		if len(choices) >= page.TotalCount {
			return choices, nil
		}
		if len(page.Data) == 0 {
			return nil, fail
		}
	}
	return nil, fail
}

func dnsProfile(in client.DNSSetupInput, choices []client.DNSProviderChoice, owner string) (DNSBinding, error) {
	b := DNSBinding{Kind: "external", ID: in.Id, Zone: in.Zone, Mode: "direct", Audience: "private", Types: []string{"A"}, Exclusive: true, Resolver: in.Resolver, Labels: map[string]string{"clusterdesk.local/dns-profile": owner}}
	ns := "cd-dns-" + in.Id
	b.Controller = ns + "/external-dns"
	b.Namespaces = []string{ns}
	if !kube.Label(in.Id) || len(in.Id) > 40 || !dnsSiteID.MatchString(in.Target) {
		return b, kube.E(422, "Choose a profile ID of up to 40 lowercase letters, numbers and hyphens and select a site or zone.")
	}
	for _, v := range choices {
		if v.Id != in.Target {
			continue
		}
		if dnsProviders[in.Provider].public && in.Zone == v.Name && in.Account == v.Account {
			b.AllowPublic = true
			b.Audience = "public"
			b.Resolver = "1.1.1.1"
			return b, nil
		}
		if in.Provider == "unifi" {
			if ip, e := netip.ParseAddr(in.Resolver); e != nil || !ip.IsPrivate() {
				return b, kube.E(422, "Enter a private DNS resolver IP.")
			}
			return b, nil
		}
	}
	return b, kube.E(409, "The selected site or hosted zone is unavailable. Reconnect and select it again.")
}

func checkConsole(ctx context.Context, h *http.Client, host string) ([]client.DNSProviderChoice, error) {
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+host+"/proxy/network/integration/v1/sites?limit=1", nil)
	if e != nil {
		return nil, kube.E(422, "Check the console hostname.")
	}
	r, e := h.Do(req)
	if e != nil {
		var cert *tls.CertificateVerificationError
		if errors.As(e, &cert) {
			return nil, kube.E(422, "The console certificate is not trusted. Check the hostname and certificate chain on Cluster Desk and the webhook.")
		}
		return nil, kube.E(422, "Cannot reach the console. Check private IPv4 DNS and HTTPS on port 443 from Cluster Desk.")
	}
	defer r.Body.Close()
	if r.StatusCode != 401 && r.StatusCode != 403 && r.StatusCode != 200 {
		return nil, kube.E(422, "The UniFi integration endpoint was unavailable. Check the console address and Network version.")
	}
	if r.StatusCode == 200 && !strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		return nil, kube.E(422, "Expected the UniFi integration API. Check the console hostname.")
	}
	choice := client.DNSProviderChoice{Id: "console", Name: host, Hint: "HTTPS is reachable. Verify the site and DNS API with a local key."}
	return []client.DNSProviderChoice{choice}, nil
}

// Confirm the selected site's DNS API separately from permission to list sites.
// A consistent suffix is a suggestion only. Never infer a zone from a lone name.
func inspectSite(ctx context.Context, h *http.Client, in client.DNSSetupInput, sites []client.DNSProviderChoice) ([]client.DNSProviderChoice, error) {
	var site client.DNSProviderChoice
	for _, v := range sites {
		if v.Id == in.Target {
			site = v
			break
		}
	}
	if site.Id == "" {
		return nil, kube.E(409, "Select a site from the current console.")
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, unifiSitesURL(in)+"/"+site.Id+"/dns/policies?limit=100&offset=0", nil)
	if e != nil {
		return nil, kube.E(422, "Check the console hostname.")
	}
	req.Header.Set("X-API-Key", in.Secret)
	res, e := h.Do(req)
	if e != nil {
		return nil, kube.E(422, "Cannot reach the DNS policy API. Check the console connection.")
	}
	defer res.Body.Close()
	var page struct{ Data []struct{ Domain string } }
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 256<<10)).Decode(&page) != nil || page.Data == nil {
		return nil, kube.E(422, "Cannot read DNS policies for this site. Check site permissions and UniFi Network 10.3.58 or later.")
	}
	site.Hint = "Site DNS policies are readable. Confirm the private suffix and resolver."
	parents := map[string]map[string]bool{}
	for _, p := range page.Data {
		name := strings.TrimSuffix(strings.ToLower(p.Domain), ".")
		_, suffix, ok := strings.Cut(name, ".")
		if !ok || !validDNSHost(name) || !strings.Contains(suffix, ".") {
			continue
		}
		if parents[suffix] == nil {
			parents[suffix] = map[string]bool{}
		}
		parents[suffix][name] = true
	}
	for suffix, names := range parents {
		if len(parents) == 1 && len(names) >= 2 {
			site.Suffix = suffix
			site.Hint += " The suggested suffix comes from existing records."
		}
	}
	return []client.DNSProviderChoice{site}, nil
}

func zoneHint(ctx context.Context, zone string) string {
	ctx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()
	r := net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, "1.1.1.1:53")
	}}
	names, e := r.LookupNS(ctx, zone+".")
	if e != nil || len(names) == 0 {
		return "Records are readable. Public delegation is unconfirmed. Check name servers at the parent domain."
	}
	return fmt.Sprintf("Records are readable. Public DNS returned %d name servers. Check the delegation against Route 53 before publishing.", len(names))
}

// A Network console need not be the site's DNS server. Offer the console
// address only after it answers a DNS query, never as a mandatory default.
func suggestResolver(ctx context.Context, host string, choice *client.DNSProviderChoice) {
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", host)
	if err != nil || len(ips) != 1 || !ips[0].IsPrivate() {
		return
	}
	ip := ips[0].Unmap().String()
	m, err := dnsExchange(ctx, net.JoinHostPort(ip, "53"), "arpa", d.TypeSOA)
	if err == nil && m.RCode == d.RCodeSuccess && len(m.Answers) > 0 {
		choice.Resolver = ip
		choice.Hint += " The console answered a DNS query. Confirm that clients use it."
	}
}

func unifiSitesURL(in client.DNSSetupInput) string {
	base := "https://" + in.Host
	if in.AuthMethod == "unifi-cloud" {
		base = "https://api.ui.com/v1/connector/consoles/" + in.ConsoleId
	}
	return base + "/proxy/network/integration/v1/sites"
}

func unifiConsoles(ctx context.Context, h *http.Client, key string) ([]client.DNSProviderChoice, error) {
	fail := kube.E(422, "Cannot list UniFi consoles. Check the Site Manager account key and console access.")
	var choices []client.DNSProviderChoice
	seen := map[string]bool{}
	next := ""
	for range 20 {
		endpoint := "https://api.ui.com/v1/hosts?pageSize=100"
		if next != "" {
			endpoint += "&nextToken=" + url.QueryEscape(next)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, fail
		}
		req.Header.Set("X-API-Key", key)
		res, err := h.Do(req)
		if err != nil {
			return nil, fail
		}
		raw, err := io.ReadAll(io.LimitReader(res.Body, (4<<20)+1))
		res.Body.Close()
		var page struct {
			Data []struct {
				ID, Type      string
				ReportedState struct{ Hostname, Name string }
			}
			NextToken string
		}
		if err != nil || len(raw) > 4<<20 || res.StatusCode != 200 || json.Unmarshal(raw, &page) != nil || len(page.Data) > 100 || len(page.NextToken) > 4096 {
			return nil, fail
		}
		for _, item := range page.Data {
			if item.Type != "" && !strings.EqualFold(item.Type, "console") {
				continue
			}
			if !externaldns.ValidConsoleID(item.ID) || seen[item.ID] {
				return nil, fail
			}
			seen[item.ID] = true
			name := item.ReportedState.Hostname
			if name == "" {
				name = item.ReportedState.Name
			}
			if name == "" || len(name) > 256 {
				name = item.ID
			}
			choices = append(choices, client.DNSProviderChoice{Id: item.ID, Name: name})
		}
		if page.NextToken == "" {
			if len(choices) == 0 {
				return nil, fail
			}
			return choices, nil
		}
		next = page.NextToken
	}
	return nil, fail
}
