package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/catalog/externaldns"
	"clusterdesk.local/clusterdesk/internal/kube"
	auth "k8s.io/api/authorization/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

const dnsMarketPath = "/api/v1/marketplace/external-dns"
const dnsRegistryName = "clusterdesk-dns-profiles"

type dnsRegistry struct {
	cm                *core.ConfigMap
	configured, added []DNSBinding
}

func joinDNS(a, b []DNSBinding) ([]DNSBinding, error) {
	data, e := json.Marshal(slices.Concat(a, b))
	if e != nil {
		return nil, e
	}
	if len(a)+len(b) == 0 {
		return []DNSBinding{}, nil
	}
	v, e := parseDNS(string(data))
	if e != nil {
		return nil, kube.E(409, "Check duplicate IDs, overlapping zones and reserved suffixes. Up to 12 destinations are supported.")
	}
	return v, nil
}

func readDNSRegistry(ctx context.Context, c *kube.Clients) (dnsRegistry, error) {
	var d dnsRegistry
	var err error
	d.configured, err = parseDNS(os.Getenv("CLUSTERDESK_DNS"))
	if err != nil {
		return d, err
	}
	api, err := c.CoreV1()
	if err != nil {
		return d, coreAPIError(err)
	}
	cm, err := api.ConfigMaps(coreNS).Get(ctx, dnsRegistryName, meta.GetOptions{})
	if coreMissing(err) {
		d.cm = &core.ConfigMap{ObjectMeta: meta.ObjectMeta{Name: dnsRegistryName, Namespace: coreNS, Labels: map[string]string{"clusterdesk.local/dns-registry": "v1"}}, Data: map[string]string{}}
		return d, nil
	}
	if err != nil {
		return d, operationError(err, "Cannot read the DNS setup ConfigMap in kube-system. Check cluster availability and administrator access.")
	}
	if cm.Name != dnsRegistryName || cm.Labels["clusterdesk.local/dns-registry"] != "v1" || coreOwner(cm) != "Direct" || cm.UID == "" || cm.ResourceVersion == "" || cm.DeletionTimestamp != nil || cm.Data == nil {
		return d, kube.E(409, "The DNS configuration is externally managed or incomplete. Check its owner.")
	}
	d.cm = cm
	d.added, err = parseDNS(cm.Data["profiles"])
	return d, err
}

func (d dnsRegistry) save(ctx context.Context, c *kube.Clients) error {
	api, err := c.CoreV1()
	if err != nil {
		return err
	}
	maps := api.ConfigMaps(coreNS)
	b, err := json.Marshal(d.added)
	if err != nil {
		return err
	}
	d.cm.Data["schema"] = "v1"
	delete(d.cm.Data, "profiles")
	if len(d.added) > 0 {
		d.cm.Data["profiles"] = string(b)
	}
	if d.cm.UID == "" {
		_, err = maps.Create(ctx, d.cm, meta.CreateOptions{})
	} else {
		_, err = maps.Update(ctx, d.cm, meta.UpdateOptions{})
	}
	if err != nil {
		return operationError(err, "Could not save the DNS registry. Check ConfigMap permissions and refresh before retrying.")
	}
	return nil
}

func dnsAdminBindings(ctx context.Context, c *kube.Clients) ([]DNSBinding, error) {
	d, e := readDNSRegistry(ctx, c)
	// A missing optional installer grant must not break built-in or Helm destinations.
	if e != nil {
		return parseDNS(os.Getenv("CLUSTERDESK_DNS"))
	}
	all, e := joinDNS(d.configured, d.added)
	if e != nil {
		return d.configured, nil
	}
	return all, nil
}

type dnsSetupPlan struct {
	result client.DNSSetupState
	proof  []string
	apply  func() error
}

func (s *Server) dnsSetup(grants *dnsGrants) func(http.ResponseWriter, *http.Request, *http.Client) error {
	return func(w http.ResponseWriter, r *http.Request, h *http.Client) error {
		return s.serveDNSSetup(w, r, h, grants)
	}
}

func (s *Server) serveDNSSetup(w http.ResponseWriter, r *http.Request, h *http.Client, grants *dnsGrants) error {
	w.Header().Set("Cache-Control", "no-store")
	if !s.dnsAdmin(r) {
		return kube.E(403, "DNS setup requires a cluster administrator.")
	}
	ctx := r.Context()
	c := kube.NewClients(s.Cluster.Base, h)
	d, err := readDNSRegistry(ctx, c)
	if err != nil {
		return err
	}
	pkg, result := d.setupState()
	if r.Method == http.MethodGet {
		d.describeProfiles(&result)
		output(w, http.StatusOK, result)
		return nil
	}
	if !s.writable(r) {
		return kube.E(403, "Write access is required.")
	}
	var in client.DNSSetupInput
	if e := decodeLimit(w, r, &in, 8192); e != nil {
		return e
	}

	if err := d.checkPackage(in, pkg, result, r.URL.Path == dnsMarketPath); err != nil {
		return err
	}
	profile, err := d.resolveProfile(&in, result.Installed)
	if err != nil {
		return err
	}
	var authProof []string
	if providerLookup(in.Action) {
		if err := s.authorizeLookup(r, grants, result.Installed); err != nil {
			return err
		}
		authProof, err = profile.lookup(ctx, c, s.dnsProviderTransport, &in, &result)
		if err != nil {
			return err
		}
		if in.Action != "connect" && in.Action != "rotate" {
			output(w, http.StatusOK, result)
			return nil
		}
	}
	all, err := joinDNS(d.configured, d.added)
	if err != nil {
		return err
	}
	if err := d.authorizeWrite(ctx, c); err != nil {
		return err
	}
	plan := dnsSetupPlan{result: result, proof: []string{string(d.cm.UID), d.cm.ResourceVersion}}

	if err := plan.prepare(ctx, c, d, all, pkg, profile, in); err != nil {
		return err
	}
	plan.describeCredentials(in, authProof)
	return plan.submit(w, grants, s.principal(r).actor, in, all, result.Installed)
}

func (d dnsRegistry) authorizeWrite(ctx context.Context, c *kube.Clients) error {
	registryWrite := auth.ResourceAttributes{Verb: "update", Resource: "configmaps", Namespace: coreNS, Name: dnsRegistryName}
	if d.cm.UID == "" {
		registryWrite.Verb = "create"
		registryWrite.Name = ""
	}
	return dnsPermissions(ctx, c, registryWrite)
}

func (d dnsRegistry) setupState() (*externaldns.Package, client.DNSSetupState) {
	pkg, pkgErr := externaldns.Load()
	result := client.DNSSetupState{Choices: []client.DNSProviderChoice{}}
	if pkgErr != nil {
		return nil, result
	}
	pkg = d.describePackage(&result, pkg)
	if pkg == nil || result.PendingVersion != "" {
		return pkg, result
	}
	result.Authentication = pkg.Authentication
	for _, profile := range pkg.Template.Spec.Deployment.Profiles {
		if _, ok := dnsProviders[profile.ID]; ok {
			result.Providers = append(result.Providers, profile.ID)
		}
	}
	return pkg, result
}

func (d dnsRegistry) describeProfiles(result *client.DNSSetupState) {
	if info, _ := gitConfig(); info.Configured {
		result.GitRepository = info.Repository + " @ " + info.Branch
	}
	for _, v := range d.added {
		if m, ok := d.managed(v); ok {
			result.Profiles = append(result.Profiles, m.Profile)
		}
	}
	for _, v := range d.added {
		if v.Kind == "core" {
			result.PodProfile = v.ID
			break
		}
	}
}

func (d dnsRegistry) checkPackage(in client.DNSSetupInput, pkg *externaldns.Package, result client.DNSSetupState, marketplace bool) error {
	if in.Action != "core" && pkg == nil {
		return kube.E(409, "ExternalDNS package verification failed.")
	}
	change := in.Action == "upgrade" || in.Action == "rollbackPackage"
	market := in.Action == "install" || in.Action == "uninstall" || change
	if !change && in.Action != "core" && d.cm.Data["pending"] != "" {
		return kube.E(409, "Finish the ExternalDNS version change in Marketplace first.")
	}
	expected := result.Digest
	if in.Action == "uninstall" {
		expected = result.InstalledDigest
	}
	if marketplace != market || market && !change && (in.Digest == "" || in.Digest != expected) {
		return kube.E(409, "Refresh Marketplace and select the verified ExternalDNS package.")
	}
	if !market && in.Action != "core" && !slices.Contains(result.Providers, in.Provider) {
		return kube.E(409, "This provider is unavailable. Check the installed ExternalDNS version in Marketplace.")
	}

	return nil
}

type dnsSetupProfile struct {
	binding DNSBinding
	managed dnsManaged
}

// Resolve the live owner before using any caller-supplied provider details.
func (d dnsRegistry) resolveProfile(in *client.DNSSetupInput, installed bool) (dnsSetupProfile, error) {
	if !slices.Contains([]string{"rotate", "retire", "rollback", "remove", "finishTest", "verifyRecords"}, in.Action) {
		return dnsSetupProfile{}, nil
	}
	binding, err := dnsFind(d.added, in.Id)
	managed, ok := d.managed(binding)
	if err != nil || !ok || !installed || in.Zone != binding.Zone || in.Host != managed.Profile.Host || in.Provider != managed.Profile.Provider {
		return dnsSetupProfile{}, kube.E(409, "Refresh the installed profile. Its identity or ownership changed.")
	}
	if in.Action == "rotate" {
		if (in.AuthMethod == "unifi-cloud") != (managed.Profile.ConsoleId != "") || in.ConsoleId != "" && in.ConsoleId != managed.Profile.ConsoleId {
			return dnsSetupProfile{}, kube.E(409, "Keep the same UniFi console when rotating credentials.")
		}
		in.ConsoleId = managed.Profile.ConsoleId
	}
	in.Target = managed.Target
	in.Account = managed.Account
	in.Resolver = binding.Resolver
	in.Flux = managed.Profile.Flux

	return dnsSetupProfile{binding: binding, managed: managed}, nil
}

func providerLookup(action string) bool {
	switch action {
	case "consoles", "verifyRecords", "probe", "inspect", "discover", "connect", "rotate":
		return true
	}
	return false
}

func (s *Server) authorizeLookup(r *http.Request, grants *dnsGrants, installed bool) error {
	if s.Mode != "local" && (!strings.HasPrefix(r.Header.Get("Origin"), "https://") || (r.TLS == nil && !strings.HasPrefix(s.PublicURL, "https://"))) {
		return kube.E(403, "Use the secure Cluster Desk origin to connect a provider.")
	}
	if !installed {
		return kube.E(409, "Install the verified ExternalDNS application first.")
	}
	if !grants.allowLookup() {
		return kube.E(429, "Wait before retrying provider discovery.")
	}

	return nil
}

func (profile dnsSetupProfile) lookup(ctx context.Context, c *kube.Clients, transport http.RoundTripper, in *client.DNSSetupInput, result *client.DNSSetupState) ([]string, error) {
	if in.Action == "verifyRecords" {
		if in.Provider != "cloudflare" || profile.managed.Profile.Phase != "" {
			return nil, kube.E(409, "Select an active Cloudflare profile.")
		}
		if err := verifyCloudflareRecords(ctx, transport, *in, profile.binding.Labels[dnsOwnerLabel]); err != nil {
			return nil, err
		}
		result.Message = "Cloudflare confirms the A record and ownership TXT."

		return nil, nil
	}
	authProof, err := resolveDNSAuth(ctx, c, in, result.Authentication)
	if err != nil {
		return nil, err
	}
	result.Choices, err = discoverDNSProviders(ctx, *in, transport)
	if err != nil {
		return nil, err
	}
	if len(result.Choices) == 0 {
		return nil, kube.E(422, "No accessible sites or public hosted zones were found.")
	}

	return authProof, nil
}

func (plan *dnsSetupPlan) prepare(ctx context.Context, c *kube.Clients, d dnsRegistry, all []DNSBinding, pkg *externaldns.Package, profile dnsSetupProfile, in client.DNSSetupInput) error {
	binding, managed := profile.binding, profile.managed
	switch in.Action {
	case "upgrade", "rollbackPackage":
		return plan.changeVersion(ctx, c, d, pkg, in)
	case "uninstall":
		if !plan.result.Installed || in.Zone != "ExternalDNS" || slices.ContainsFunc(d.added, func(v DNSBinding) bool { return v.Kind == "external" }) {
			return kube.E(409, "Remove all installed provider profiles before uninstalling ExternalDNS.")
		}
		plan.result.Summary = "Uninstall ExternalDNS from Marketplace."
		plan.result.Warning = "CoreDNS, the shared DNSEndpoint API, namespaces and provider records will remain."
		plan.result.Message = "ExternalDNS uninstalled."
		plan.apply = func() error {
			delete(d.cm.Data, "package")
			delete(d.cm.Data, "rollback")
			return d.save(ctx, c)
		}
		return nil
	case "finishTest":
		return plan.finishTest(ctx, c, d, binding, managed, in)
	case "rotate", "retire", "rollback", "remove":
		if in.Action == "remove" && managed.Profile.TestName != "" {
			return kube.E(409, "Resume the DNS test and confirm cleanup before disconnecting this domain.")
		}
		return plan.lifecycle(ctx, c, d, pkg, binding, managed, in)
	case "install":
		if plan.result.Installed || d.cm.Data["package"] != "" {
			return kube.E(409, "ExternalDNS already has an installation. Refresh the application.")
		}
		return plan.install(ctx, c, d, pkg)
	case "core":
		return plan.core(ctx, c, d, all, in)
	case "connect":
		return plan.connect(ctx, c, d, all, pkg, in)
	default:
		return kube.E(422, "Choose a supported DNS setup operation.")
	}
}

func (plan *dnsSetupPlan) describeCredentials(in client.DNSSetupInput, authProof []string) {
	if in.Provider == "cloudflare" && (in.Action == "connect" || in.Action == "rotate") {
		plan.result.Summary += " Cloudflare account " + in.Account + "."
		plan.result.Warning += " DNS Edit permits deletion. Changing an address can replace the old record. Removing a source leaves provider records behind."
	}
	if len(authProof) > 0 {
		plan.proof = append(plan.proof, authProof...)
		plan.result.Warning += " Copy credentials once from " + in.SecretNamespace + "/" + in.SecretName + ". Rotate to import changes. The source Secret stays in place."
	}
}

func (plan *dnsSetupPlan) submit(w http.ResponseWriter, grants *dnsGrants, actor string, in client.DNSSetupInput, all []DNSBinding, installed bool) error {
	ticket, confirm := in.Ticket, in.Confirm
	in.Ticket = ""
	in.Confirm = ""
	// The browser resubmits credentials. The pending grant retains only a digest.
	data, err := json.Marshal([]any{"dns-setup", in, plan.proof, plan.result.Digest, all})
	if err != nil {
		return err
	}
	digest := sha256.Sum256(data)
	if a, ok := w.(*activityWriter); ok {
		a.action = "review-" + in.Action
		if ticket != "" {
			a.action = "apply-" + in.Action
		}
	}
	if ticket == "" {
		plan.result.Ticket, err = grants.put(dnsGrant{actor: actor, digest: digest, expires: time.Now().Add(5 * time.Minute)})
		if err != nil {
			return err
		}
		output(w, 200, plan.result)
		return nil
	}
	g, ok := grants.take(ticket, actor)
	if !ok || g.digest != digest || confirm != in.Zone {
		return kube.E(409, "Review expired or configuration changed. Review again.")
	}
	if err = plan.apply(); err != nil {
		return err
	}
	plan.result.Installed = in.Action != "uninstall" && (installed || in.Action == "install")
	output(w, 200, plan.result)
	return nil
}

func (p *dnsSetupPlan) core(ctx context.Context, c *kube.Clients, d dnsRegistry, all []DNSBinding, in client.DNSSetupInput) error {
	b := DNSBinding{ID: in.Id, Kind: "core", Audience: "pods", Mode: "direct", Zone: in.Zone}
	resume := slices.ContainsFunc(d.added, func(v DNSBinding) bool {
		return v.Kind == "core" && v.ID == b.ID && v.Zone == b.Zone && v.Mode == "direct"
	})
	if !resume {
		if _, e := joinDNS(all, []DNSBinding{b}); e != nil {
			return e
		}
	}
	state, e := readCore(ctx, c, b)
	if e != nil {
		return e
	}
	dest := state.snapshot.Destination
	cm := state.custom
	if coreOwner(cm) != "Direct" || !dest.CanReview {
		return kube.E(409, "Cannot set up this zone directly. Check CoreDNS ownership and imports. "+dest.Message)
	}
	if dest.Policy != "bootstrap" {
		return kube.E(409, "A zone already exists with this identity. Check its owner.")
	}
	grant := auth.ResourceAttributes{Verb: "patch", Resource: "configmaps", Name: coreCustom, Namespace: coreNS}
	if cm.UID == "" {
		grant.Name = ""
		grant.Verb = "create"
	}
	if err := dnsPermissions(ctx, c, grant); err != nil {
		return err
	}
	z := state.zone
	contents, e := z.render()
	if e != nil {
		return e
	}
	changes := map[string]string{z.serverKey(): z.server(), z.zoneKey(): contents}
	if !coreFits(cm, changes) {
		return kube.E(422, "The custom ConfigMap is full.")
	}
	p.proof = append(p.proof, state.snapshot.Bind, string(cm.UID), cm.ResourceVersion)
	p.result.Summary = fmt.Sprintf("Set up %s for pods. Add %s and %s to kube-system/coredns-custom.", in.Zone, z.serverKey(), z.zoneKey())
	p.result.Warning = "This suffix will shadow upstream answers. Confirm that no other resolver or pending Git change owns it."
	p.result.Message = "Pod zone configured. Allow time for CoreDNS to reload."
	p.apply = func() error {
		api, e := c.CoreV1()
		if e != nil {
			return e
		}
		maps := api.ConfigMaps(coreNS)
		if cm.Data == nil {
			cm.Data = map[string]string{}
		}
		for key, v := range changes {
			cm.Data[key] = v
		}
		if !resume {
			d.added = append(d.added, b)
			if e = d.save(ctx, c); e != nil {
				return e
			}
		}
		if cm.UID == "" {
			_, e = maps.Create(ctx, cm, meta.CreateOptions{})
		} else {
			raw, _ := json.Marshal(map[string]any{"metadata": map[string]string{"uid": string(cm.UID), "resourceVersion": cm.ResourceVersion}, "data": changes})
			_, e = maps.Patch(ctx, coreCustom, types.MergePatchType, raw, meta.PatchOptions{})
		}
		if e != nil {
			return kube.E(409, "Enrollment saved. CoreDNS setup is incomplete. Refresh and check ownership and permissions.")
		}
		return nil
	}
	return nil
}

func profileOwner(uid, id string) string {
	return fmt.Sprintf("cd-%x", sha256.Sum256([]byte(strings.Join([]string{uid, id}, "/"))))[:23]
}

// Review caller privileges before making the first change, including on retry.
func dnsPermissions(ctx context.Context, c *kube.Clients, resources ...auth.ResourceAttributes) error {
	for _, r := range resources {
		if r.Version == "" {
			r.Version = "v1"
		}
		if ok, err := c.Review(ctx, r); err != nil || !ok {
			return kube.E(403, fmt.Sprintf("Cannot confirm permission to %s %s. Check cluster administrator access before setup.", r.Verb, r.Resource))
		}
	}
	return nil
}
