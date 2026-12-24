package app

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

func TestDNSCompleteRecords(t *testing.T) {
	var lists atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error(r.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/namespaces/kube-system/configmaps/" + dnsRegistryName:
			http.NotFound(w, r)
		case "/apis/apps/v1/namespaces/dns/deployments/controller":
			fmt.Fprint(w, `{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"namespace":"dns","name":"controller","uid":"id","resourceVersion":"3"},"spec":{"template":{"spec":{"containers":[{"name":"external-dns","args":["--source=service","--domain-filter=example.test"]}]}}}}`)
		case "/api/v1/services":
			lists.Add(1)
			q := r.URL.Query()
			if q.Get("limit") != "100" {
				t.Error(q)
			}
			page, _ := strconv.Atoi(q.Get("continue"))
			next := ""
			if page < 4 {
				next = strconv.Itoa(page + 1)
			}
			fmt.Fprintf(w, `{"apiVersion":"v1","kind":"ServiceList","metadata":{"continue":%q},"items":[`, next)
			for i := range 100 {
				if i > 0 {
					fmt.Fprint(w, ",")
				}
				fmt.Fprintf(w, `{"metadata":{"namespace":"apps","name":"svc-%[1]d","uid":"id-%[1]d","resourceVersion":"1","annotations":{"external-dns.kubernetes.io/hostname":"svc-%[1]d.example.test"}},"spec":{"type":"LoadBalancer"},"status":{"loadBalancer":{"ingress":[{"ip":"192.0.2.20"}]}}}`, 100*page+i)
			}
			fmt.Fprint(w, "]}")
		default:
			t.Error(r.URL)
		}
	}))
	defer upstream.Close()
	t.Setenv("CLUSTERDESK_DNS", `[{"id":"lan","kind":"external","mode":"observe","zone":"example.test","audience":"private","controller":"dns/controller"}]`)
	h := (&Server{Mode: "local", Cluster: &kube.Connection{Base: upstream.URL}}).Handler()
	read := func(query string, want int) client.DNSRecords {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://localhost/api/v1/dns/records?destination=lan"+query, nil))
		if w.Code != want {
			t.Fatalf("%s got %d, want %d: %.180s", query, w.Code, want, w.Body.String())
		}
		var page client.DNSRecords
		deskOK(t, json.Unmarshal(w.Body.Bytes(), &page))
		return page
	}
	var legacy []client.DNSRecord
	query := ""
	for range 5 {
		page := read(query, 200)
		if len(page.Items) != 100 {
			t.Fatalf("%d rows, warnings %v", len(page.Items), page.Warnings)
		}
		legacy = append(legacy, page.Items...)
		query = "&cursor=" + page.Next
	}
	if query != "&cursor=" || lists.Swap(0) != 25 {
		t.Fatal("legacy pagination changed")
	}
	got := read("&complete=true", 200)
	if lists.Load() != 5 || got.Next != "" || !reflect.DeepEqual(got.Items, legacy) {
		t.Fatalf("got %d rows after %d LISTs, expected same 500 rows in five LISTs", len(got.Items), lists.Load())
	}
	read("&complete=bad", 400)
	read("&complete=true&cursor=bad", 400)
}

func TestDNSCompleteSizeAndCursor(t *testing.T) {
	snapshot := dnsSnapshot{Warnings: []string{"partial <scope>"}}
	for i := range 500 {
		snapshot.Records = append(snapshot.Records, client.DNSRecord{Name: fmt.Sprintf("name-%03d", i), Message: strings.Repeat("&", 600), Values: []string{}})
	}
	complete := dnsRecordQuery{complete: true}
	small, err := complete.page(snapshot, false)
	if err != nil || len(small.Items) != 500 || small.Next != "" || !reflect.DeepEqual(small.Warnings, snapshot.Warnings) {
		t.Fatal(len(small.Items), small.Next, err)
	}
	// Count escaped JSON bytes, including warnings and the trailing newline.
	raw, err := json.Marshal(small)
	deskOK(t, err)
	snapshot.Warnings[0] += strings.Repeat("x", dnsCompleteBytes-len(raw))
	first, err := complete.page(snapshot, false)
	deskOK(t, err)
	legacy, err := json.Marshal(snapshot.Records)
	deskOK(t, err)
	if len(first.Items) != 100 || first.Next != fmt.Sprintf("%x.100", sha256.Sum256(legacy)) {
		t.Fatal(len(first.Items), first.Next)
	}
	continuation := dnsRecordQuery{cursor: first.Next}
	second, err := continuation.page(snapshot, false)
	if err != nil || len(second.Items) != 100 || second.Items[0].Name != "name-100" {
		t.Fatal(len(second.Items), err)
	}
	snapshot.Records[499].Message = "changed"
	if _, err := continuation.page(snapshot, false); err == nil {
		t.Fatal("accepted stale projection")
	}
	snapshot.Warnings = []string{strings.Repeat("x", dnsCompleteBytes)}
	if _, err := complete.page(snapshot, false); err == nil {
		t.Fatal("sent oversized first page")
	}
}
