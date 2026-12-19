package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

func TestDNSTestReminderNeedsConfirmedAbsence(t *testing.T) {
	zone := "private.example.org"
	name := "cd-check-0123456789abcdef." + zone
	b := DNSBinding{ID: "home", Zone: zone, Namespaces: []string{"cd-dns-home"}}
	m := dnsManaged{Profile: client.DNSManagedProfile{Id: b.ID, Zone: zone, TestName: name}}
	in := client.DNSSetupInput{TestName: name}
	for _, code := range []int{200, 403, 404, 500} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != "/apis/externaldns.k8s.io/v1alpha1/namespaces/cd-dns-home/dnsendpoints/"+externalObjectName(b, name, "A") {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(code)
				if code == 200 {
					fmt.Fprint(w, `{"apiVersion":"externaldns.k8s.io/v1alpha1","kind":"DNSEndpoint"}`)
					return
				}
				fmt.Fprintf(w, `{"apiVersion":"v1","kind":"Status","status":"Failure","code":%d}`, code)
			}))
			defer server.Close()
			plan := dnsSetupPlan{}
			err := plan.finishTest(context.Background(), kube.NewClients(server.URL, server.Client()), dnsRegistry{}, b, m, in)
			if (err == nil) != (code == 404) || (plan.apply != nil) != (code == 404) {
				t.Errorf("unexpected cleanup approval for %d: %v", code, err)
			}
		})
	}
	for _, other := range []string{"", "www." + zone, name + ".other", "cd-check-abcdef0123456789." + zone} {
		in.TestName = other
		plan := dnsSetupPlan{}
		if plan.finishTest(context.Background(), nil, dnsRegistry{}, b, m, in) == nil || plan.apply != nil {
			t.Errorf("allowed mismatched test %q", other)
		}
	}
}
