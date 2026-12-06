package app

import (
	"fmt"
	"net/netip"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"k8s.io/api/core/v1"
)

const coreTestEmpty = `; Cluster Desk DNS v1 pods
pods.home.arpa. 300 IN SOA ns.pods.home.arpa. hostmaster.pods.home.arpa. 1 3600 600 1209600 30
pods.home.arpa. 300 IN NS ns.pods.home.arpa.
ns.pods.home.arpa. 300 IN A 10.43.0.10
`
const coreTestServer = `pods.home.arpa:53 {
    errors
    file /etc/coredns/custom/clusterdesk-pods.zone pods.home.arpa
}
`

func coreTestZone() coreZone {
	return coreZone{binding: DNSBinding{ID: "pods", Kind: "core", Mode: "direct", Audience: "pods", Zone: "pods.home.arpa", Exclusive: true}, ip: netip.MustParseAddr("10.43.0.10"), serial: 1}
}

func TestDNSCoreZoneRoundTrip(t *testing.T) {
	z := coreTestZone()
	if got, err := z.render(); err != nil || got != coreTestEmpty || z.server() != coreTestServer {
		t.Fatal(got, err, z.server())
	}
	const rows = `a.pods.home.arpa. 30 IN A 192.0.2.1
a.pods.home.arpa. 30 IN A 192.0.2.2
a.pods.home.arpa. 86400 IN AAAA 2001:db8::1
b.pods.home.arpa. 300 IN CNAME a.pods.home.arpa.
`
	if err := z.parse(coreTestEmpty + rows); err != nil || len(z.records) != 3 || len(z.records[0].Values) != 2 {
		t.Fatal(err, z.records)
	}
	z.ip = netip.MustParseAddr("fd00::10")
	if got, err := z.render(); err != nil || !strings.Contains(got, "IN AAAA fd00::10\n"+rows) {
		t.Fatal(got, err)
	}
}

func TestDNSCoreZoneRejectsDrift(t *testing.T) {
	for _, bad := range []string{
		strings.Replace(coreTestEmpty, "pods\n", "elsewhere\n", 1), strings.Replace(coreTestEmpty, "10.43.0.10", "10.43.0.11", 1),
		strings.Replace(coreTestEmpty, " 1 ", " 4294967296 ", 1), strings.Replace(coreTestEmpty, " 1 ", " 0 ", 1),
		coreTestEmpty + "; added manually\n", coreTestEmpty + "$INCLUDE /etc/data\n", coreTestEmpty + strings.Repeat("x", 256<<10),
	} {
		z := coreTestZone()
		if z.parse(bad) == nil {
			t.Error("accepted zone drift")
		}
	}
	const a = "a.pods.home.arpa. 300 IN A 192.0.2.1\n"
	for _, rows := range []string{
		"pods.home.arpa. 300 IN A 192.0.2.1\n", "ns.pods.home.arpa. 300 IN A 192.0.2.1\n", "a.other. 300 IN A 192.0.2.1\n",
		"*.pods.home.arpa. 300 IN A 192.0.2.1\n", "A.pods.home.arpa. 300 IN A 192.0.2.1\n", a + a,
		strings.Replace(a, "300", "29", 1), strings.Replace(a, "300", "86401", 1), strings.Replace(a, " A ", " TXT ", 1),
		strings.Replace(a, " A ", " AAAA ", 1), strings.Replace(a, "300", "300\r", 1), strings.TrimSpace(a), a + "a.pods.home.arpa. 301 IN A 192.0.2.2\n",
		a + "a.pods.home.arpa. 300 IN CNAME remote.test.\n", "a.pods.home.arpa. 300 IN CNAME relative\n",
		"a.pods.home.arpa. 300 IN CNAME b.pods.home.arpa.\nb.pods.home.arpa. 300 IN CNAME a.pods.home.arpa.\n",
		"a.pods.home.arpa. 300 IN CNAME b.test.\na.pods.home.arpa. 300 IN CNAME c.test.\n",
	} {
		z := coreTestZone()
		if z.parse(coreTestEmpty+rows) == nil {
			t.Errorf("accepted %q", rows)
		}
	}
}

func TestDNSCoreLimits(t *testing.T) {
	z := coreTestZone()
	for i := 0; i < 1000; i++ {
		z.records = append(z.records, client.DNSRecord{Name: fmt.Sprintf("r%d.pods.home.arpa", i), Type: "A", Ttl: 300, Values: []string{"192.0.2.1"}})
	}
	if _, err := z.render(); err != nil {
		t.Fatal(err)
	}
	z.records = append(z.records, client.DNSRecord{Name: "extra.pods.home.arpa", Type: "A", Ttl: 300, Values: []string{"192.0.2.1"}})
	if _, err := z.render(); err == nil {
		t.Fatal("over 1000 sets")
	}
	z.records = z.records[:1000]
	for i := range z.records {
		z.records[i].Name = strings.Repeat("longlabel.", 23) + z.records[i].Name
	}
	if _, err := z.render(); err == nil {
		t.Fatal("over 256 KiB")
	}
	cm := &v1.ConfigMap{BinaryData: map[string][]byte{"large": make([]byte, (1<<20)-5)}, Data: map[string]string{"changed": "old"}}
	if !coreFits(cm, map[string]string{"changed": "12345"}) || coreFits(cm, map[string]string{"changed": "123456"}) {
		t.Fatal("ConfigMap aggregate size")
	}
}
