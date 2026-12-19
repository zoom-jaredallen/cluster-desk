package app

import (
	"context"
	"reflect"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	auth "k8s.io/api/authorization/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func dnsTestName(name, zone string) bool {
	label, suffix, ok := strings.Cut(name, ".")
	return ok && suffix == zone && dnsTestLabel.MatchString(label)
}

// Persist the recovery name before issuing the reviewed write. A lost response
// cannot leave an untraceable provider record or trigger a second publish.
func trackDNSTest(ctx context.Context, c *kube.Clients, b DNSBinding, in client.DNSIntent, x *dnsSnapshot) error {
	deny := kube.E(409, "Check the managed domain and resume any unfinished DNS test.")
	if b.Kind != "external" || b.Mode != "direct" || x.Execute == nil || in.Action != "create" || in.Type != "A" || in.Ttl != 60 || !slices.Equal(in.Values, []string{"192.0.2.45"}) || !dnsTestName(in.Name, b.Zone) {
		return deny
	}
	d, err := readDNSRegistry(ctx, c)
	if err != nil {
		return err
	}
	live, err := dnsFind(d.added, b.ID)
	if err != nil || !reflect.DeepEqual(live, b) || !slices.Equal(live.Namespaces, []string{in.Namespace}) || d.cm.Data["pending"] != "" {
		return deny
	}
	m, ok := d.managed(live)
	if !ok || m.Profile.TestName != "" || m.Profile.Phase != "" || m.Profile.Previous != "" {
		return deny
	}
	if err := dnsPermissions(ctx, c, auth.ResourceAttributes{Verb: "update", Resource: "configmaps", Namespace: coreNS, Name: dnsRegistryName}); err != nil {
		return err
	}
	x.Review.Confirm = in.Name
	x.Review.Warning += " Cluster Desk will keep the test name on this profile until you confirm cleanup."
	x.Bind += "|test:" + string(d.cm.UID) + ":" + d.cm.ResourceVersion
	publish := x.Execute
	x.Execute = func(ctx context.Context) error {
		m.Profile.TestName = in.Name
		d.remember(m)
		if err := d.save(ctx, c); err != nil {
			return err
		}
		return publish(ctx)
	}
	return nil
}

// This only clears the reminder. Provider deletion is outside the upsert-only
// profile's authority. Never treat a failed read as proof of removal.
func (p *dnsSetupPlan) finishTest(ctx context.Context, c *kube.Clients, d dnsRegistry, b DNSBinding, m dnsManaged, in client.DNSSetupInput) error {
	if len(b.Namespaces) != 1 || !dnsTestName(in.TestName, b.Zone) || in.TestName != m.Profile.TestName {
		return kube.E(409, "This test changed. Open Domains and resume the current test.")
	}
	dyn, err := c.Dynamic()
	if err != nil {
		return err
	}
	_, err = dyn.Resource(externalGVR).Namespace(b.Namespaces[0]).Get(ctx, externalObjectName(b, in.TestName, "A"), meta.GetOptions{})
	if !coreMissing(err) {
		return kube.E(409, "Remove the test source first. Check Records and your access before continuing.")
	}
	p.result.Summary = "Confirm you checked " + in.TestName + " and k8s.a-" + in.TestName + " at your provider."
	p.result.Warning = "This clears the reminder only. It does not delete provider records."
	p.result.Message = "DNS test cleanup acknowledged."
	p.apply = func() error {
		m.Profile.TestName = ""
		d.remember(m)
		return d.save(ctx, c)
	}
	return nil
}
