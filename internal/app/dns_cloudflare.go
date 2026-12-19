package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

var cloudflareID = regexp.MustCompile("^[0-9a-f]{32}$")

type cloudflareZone struct {
	ID, Name, Status string
	Paused           bool
	Account          struct{ ID, Name string }
}
type cloudflareResponse[T any] struct {
	Success bool
	Result  T
	Info    struct {
		Page  int
		Pages int `json:"total_pages"`
	} `json:"result_info"`
}

// Never follow redirects or relay provider response bodies, which may contain secrets.
func cloudflareRead[T any](ctx context.Context, h *http.Client, token, path string, out *cloudflareResponse[T]) error {
	return cloudflareRequest(ctx, h, token, "/zones"+path, out)
}
func cloudflareRequest[T any](ctx context.Context, h *http.Client, token, path string, out *cloudflareResponse[T]) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.cloudflare.com/client/v4"+path, nil)
	if err != nil {
		return kube.E(422, "Invalid Cloudflare zone.")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := h.Do(req)
	if err != nil {
		return kube.E(502, "Cannot reach Cloudflare. Check network access and retry.")
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 401, 403:
		return kube.E(422, "Cloudflare denied access. Check the token, zone scope, Zone Read and DNS Edit permissions.")
	case 429:
		return kube.E(429, "Cloudflare rate limit reached. Wait before retrying.")
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, (1<<20)+1))
	if res.StatusCode != 200 || err != nil || len(raw) > 1<<20 || json.Unmarshal(raw, out) != nil || !out.Success {
		return kube.E(422, "Could not verify Cloudflare access. Check the token and zone permissions.")
	}
	return nil
}

func cloudflareZones(ctx context.Context, h *http.Client, in client.DNSSetupInput) ([]client.DNSProviderChoice, error) {
	if in.Host != "" || in.AccessKey != "" {
		return nil, kube.E(422, "Use a Cloudflare API token only.")
	}
	choice := func(z cloudflareZone) (client.DNSProviderChoice, bool) {
		return client.DNSProviderChoice{Id: z.ID, Name: z.Name, Account: z.Account.ID, Hint: z.Account.Name}, z.Status == "active" && !z.Paused && validDNSHost(z.Name) && strings.Contains(z.Name, ".") && cloudflareID.MatchString(z.ID) && cloudflareID.MatchString(z.Account.ID) && len(z.Account.Name) <= 256
	}
	if in.Action == "discover" {
		var choices []client.DNSProviderChoice
		seen := map[string]bool{}
		for page := 1; page <= 20; page++ {
			var response cloudflareResponse[[]cloudflareZone]
			if err := cloudflareRead(ctx, h, in.Secret, fmt.Sprintf("?status=active&per_page=50&page=%d", page), &response); err != nil {
				return nil, err
			}
			if response.Info.Page != page || len(response.Result) > 50 || response.Info.Pages > 20 || response.Info.Pages < page && !(page == 1 && len(response.Result) == 0) {
				return nil, kube.E(422, "Cannot verify all Cloudflare pages. Restrict the token to one zone and retry.")
			}
			for _, zone := range response.Result {
				v, ok := choice(zone)
				if !ok {
					continue
				}
				if seen[v.Id] {
					return nil, kube.E(409, "Cloudflare zones changed. Refresh and try again.")
				}
				seen[v.Id] = true
				choices = append(choices, v)
			}
			if response.Info.Pages <= page {
				break
			}
		}
		if len(choices) == 0 {
			return nil, kube.E(422, "No active Cloudflare zones found. Check zone status and token scope.")
		}
		return choices, nil
	}
	stale := kube.E(409, "Cloudflare zone or account changed. Reconnect and select an active zone.")
	if !cloudflareID.MatchString(in.Target) || !cloudflareID.MatchString(in.Account) {
		return nil, stale
	}
	if in.AuthMethod != "" {
		path := "/user/tokens/verify"
		if in.AuthMethod == "cloudflare-account" {
			path = "/accounts/" + in.Account + "/tokens/verify"
		}
		var status cloudflareResponse[struct{ Status string }]
		if cloudflareRequest(ctx, h, in.Secret, path, &status) != nil || status.Result.Status != "active" {
			return nil, kube.E(422, "Check that the Cloudflare token is active and matches the selected token type and account.")
		}
	}
	var detail cloudflareResponse[cloudflareZone]
	if err := cloudflareRead(ctx, h, in.Secret, "/"+in.Target, &detail); err != nil {
		return nil, err
	}
	v, ok := choice(detail.Result)
	if !ok || v.Id != in.Target || v.Name != in.Zone || v.Account != in.Account {
		return nil, stale
	}
	var records cloudflareResponse[[]json.RawMessage]
	if err := cloudflareRead(ctx, h, in.Secret, "/"+in.Target+"/dns_records?per_page=1", &records); err != nil {
		return nil, err
	}
	if records.Result == nil {
		return nil, stale
	}
	v.Hint = fmt.Sprintf("Account %s (%s). DNS records are readable. Verify write access after connecting.", v.Hint, v.Account)
	return []client.DNSProviderChoice{v}, nil
}

// A separate, explicit read grant avoids fetching the installed workload Secret.
var dnsTestLabel = regexp.MustCompile("^cd-check-[0-9a-f]{16}$")

func verifyCloudflareRecords(ctx context.Context, tr http.RoundTripper, in client.DNSSetupInput, owner string) error {
	label, zone, ok := strings.Cut(in.TestName, ".")
	if !ok || !dnsTestLabel.MatchString(label) || zone != in.Zone || !validDNSHost(zone) || owner == "" || !validProviderSecret(in.Secret) || !cloudflareID.MatchString(in.Target) || !cloudflareID.MatchString(in.Account) {
		return kube.E(422, "Check the test name, Cloudflare profile and API token.")
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	h := &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var detail cloudflareResponse[cloudflareZone]
	if err := cloudflareRead(ctx, h, in.Secret, "/"+in.Target, &detail); err != nil {
		return err
	}
	z := detail.Result
	if z.ID != in.Target || z.Name != zone || z.Account.ID != in.Account || z.Status != "active" || z.Paused {
		return kube.E(409, "Cloudflare zone changed. Reconnect the profile.")
	}
	for _, name := range []string{in.TestName, "k8s.a-" + in.TestName} {
		var page cloudflareResponse[[]struct {
			Name, Type, Content string
			Proxied             bool
		}]
		if err := cloudflareRead(ctx, h, in.Secret, "/"+in.Target+"/dns_records?name="+name+"&per_page=50", &page); err != nil {
			return err
		}
		match := false
		if len(page.Result) == 1 && page.Info.Pages <= 1 {
			r := page.Result[0]
			if r.Name == name && !r.Proxied {
				if name == in.TestName {
					match = r.Type == "A" && r.Content == "192.0.2.45"
				} else {
					fields := strings.Split(strings.Trim(r.Content, "\""), ",")
					match = r.Type == "TXT" && slices.Contains(fields, "heritage=external-dns") && slices.Contains(fields, "external-dns/owner="+owner)
				}
			}
		}
		if !match {
			return kube.E(409, "Cloudflare has not confirmed both records for this profile. Check controller access and retry.")
		}
	}
	return nil
}
