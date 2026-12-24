package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"

	cm "github.com/cert-manager/cert-manager/pkg/apis/certmanager/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestPKISourceAndScope(t *testing.T) {
	if pkiOwner(&meta.ObjectMeta{Labels: map[string]string{"kustomize.toolkit.fluxcd.io/name": "lab"}}) != "Flux" {
		t.Fatal("lost Flux ownership")
	}
	if pkiRepoLink("https://user:secret@github.com/org/project", "main", "clusters") != "" {
		t.Fatal("credential URL escaped")
	}
	if got := pkiRepoLink("ssh://git@github.com/org/project.git", "main", "./clusters/lab"); got != "https://github.com/org/project/tree/main/clusters/lab" {
		t.Fatal(got)
	}
	s := Server{Mode: "managed", Writes: true, Managed: &Managed{namespaces: []string{"lab"}}}
	r := httptest.NewRequest("POST", "/", nil)
	r.SetPathValue("ns", "lab")
	for _, role := range []string{"viewer", "operator", "administrator"} {
		r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{role: role}))
		if s.permitWrite(r, "POST /api/v1/namespaces/{ns}/pki/change") != (role == "administrator") || s.permitWrite(r, "POST /api/v1/pki/issuers") {
			t.Fatal(role)
		}
	}
}

func TestPKIReviewRejectsReplacement(t *testing.T) {
	writes := 0
	rv := "1"
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/namespaces/lab":
			fmt.Fprint(w, `{"metadata":{"name":"lab","uid":"ns"},"status":{"phase":"Active"}}`)
		case certTestNS + "/certificates/leaf":
			fmt.Fprintf(w, `{"metadata":{"name":"leaf","namespace":"lab","uid":"leaf-uid","resourceVersion":%q,"generation":1},"spec":{"secretName":"tls","issuerRef":{"name":"ca"}}}`, rv)
		case certTestNS + "/certificates/leaf/status":
			var v cm.Certificate
			if json.NewDecoder(r.Body).Decode(&v) != nil || len(v.Status.Conditions) != 1 || v.Status.Conditions[0].Reason != "ManuallyTriggered" {
				t.Error("incorrect renewal")
			}
			if r.URL.Query().Get("dryRun") != "All" {
				writes++
			}
			json.NewEncoder(w).Encode(v)
		default:
			http.NotFound(w, r)
		}
	}))
	defer up.Close()
	path := "/api/v1/namespaces/lab/pki/change"
	in := client.PKIChange{Action: "renew", Name: "leaf", UID: "leaf-uid", ResourceVersion: "1"}
	send := func(actor string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(in)
		return certTestRequest(t, up, "POST", path, actor, string(body))
	}
	res := send("alice")
	var review client.PKIResult
	if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &review) != nil || review.Expires == nil || writes != 0 {
		t.Fatal(res.Code, res.Body)
	}
	in.Confirm = &client.PKIConfirm{Name: "leaf", Token: review.Token, Expires: *review.Expires}
	if send("bob").Code != 409 {
		t.Fatal("actor replay")
	}
	rv = "2"
	if send("alice").Code != 409 || writes != 0 {
		t.Fatal("stale review")
	}
	rv = "1"
	if v := send("alice"); v.Code != 200 || writes != 1 {
		t.Fatal(v.Code, v.Body)
	}
}

func TestPKISecretLogRedaction(t *testing.T) {
	for _, line := range []string{`{"secret":"CANARY"}`, "CANARY==", "challenge token=CANARY", "https://ca/?signature=CANARY", "-----BEGIN CERTIFICATE----- CANARY", "keyAuthorization=CANARY", "aws_secret_access_key=CANARY"} {
		if strings.Contains(pkiLogText(line), "CANARY") {
			t.Fatal("sensitive log")
		}
	}
}

func TestPKITraceUsesOwnerUID(t *testing.T) {
	var scans atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/deployments") {
			scans.Add(1)
		}
		switch r.URL.Path {
		case certTestNS + "/certificates/leaf":
			fmt.Fprint(w, `{"metadata":{"name":"leaf","namespace":"lab","uid":"new","resourceVersion":"1"},"spec":{"secretName":"leaf-tls"}}`)
		case certTestNS + "/certificaterequests":
			fmt.Fprint(w, `{"items":[{"metadata":{"name":"wrong","namespace":"lab","uid":"req1","ownerReferences":[{"apiVersion":"cert-manager.io/v1","kind":"Certificate","name":"leaf","uid":"old","controller":true}]}},{"metadata":{"name":"correct","namespace":"lab","uid":"req2","ownerReferences":[{"apiVersion":"cert-manager.io/v1","kind":"Certificate","name":"leaf","uid":"new","controller":true}]}}]}`)
		default:
			fmt.Fprint(w, `{"items":[]}`)
		}
	}))
	defer up.Close()
	path := "/api/v1/namespaces/lab/pki/certificates/leaf/trace?uid=new"
	res := certTestRequest(t, up, "GET", path, "alice", "")
	if res.Code != 200 || strings.Contains(res.Body.String(), "wrong") || !strings.Contains(res.Body.String(), "correct") {
		t.Fatal(res.Code, res.Body)
	}
	if scans.Load() != 1 {
		t.Fatal("default trace skipped consumers")
	}
	progress := certTestRequest(t, up, "GET", path+"&view=issuance", "alice", "")
	if progress.Code != 200 || !strings.Contains(progress.Body.String(), "correct") || scans.Load() != 1 {
		t.Fatal("issuance poll rescanned consumers or lost status", scans.Load(), progress.Code)
	}
	if certTestRequest(t, up, "GET", strings.Replace(path, "new", "old", 1), "alice", "").Code != 409 {
		t.Fatal("stale identity accepted")
	}
}

func TestPKINarrowPolicyChange(t *testing.T) {
	var old cm.CertificateSpec
	if err := json.Unmarshal([]byte(`{"secretName":"out","dnsNames":["one.test"],"issuerRef":{"name":"issuer","kind":"Issuer","group":"cert-manager.io"},"subject":{"serialNumber":"preserve"},"secretTemplate":{"annotations":{"other.example/keep":"hidden"}}}`), &old); err != nil {
		t.Fatal(err)
	}
	policy := pkiPolicy(old)
	policy.DnsNames = []string{"*.lab.test"}
	next, err := pkiSpec(*policy, old)
	if err != nil {
		t.Fatal(err)
	}
	patch, _ := json.Marshal(pkiSpecPatch(old, next))
	if string(patch) != `{"dnsNames":["*.lab.test"]}` {
		t.Fatal(string(patch))
	}
	policy.DnsNames = []string{"invalid.*.test"}
	if _, err := pkiSpec(*policy, old); err == nil {
		t.Fatal("bad wildcard accepted")
	}
	t.Setenv("CLUSTERDESK_PKI_CA", "false")
	yes := true
	policy.IsCA = &yes
	policy.DnsNames = nil
	if _, err := pkiSpec(*policy, old); err == nil {
		t.Fatal("CA capability bypass")
	}
}

func TestPKIAdmittedDurationRoundTrip(t *testing.T) {
	var spec cm.CertificateSpec
	if err := json.Unmarshal([]byte(`{"duration":"48h0m0s","renewBefore":"12h0m0s","issuerRef":{"name":"ca","kind":"Issuer","group":"cert-manager.io"}}`), &spec); err != nil {
		t.Fatal(err)
	}
	policy := pkiPolicy(spec)
	if _, err := pkiSpec(*policy, spec); err != nil {
		t.Fatalf("duration %q renewal %q: %v", policy.Duration, policy.RenewBefore, err)
	}
}
