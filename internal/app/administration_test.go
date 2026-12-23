package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

type adminFixture struct {
	t         *testing.T
	resources map[string]string
	writes    []string
	mux       *http.ServeMux
}

func administrationFixture(t *testing.T, stopped bool) *adminFixture {
	t.Helper()
	f := &adminFixture{t: t, resources: runtimeFixture(false), mux: http.NewServeMux()}
	if stopped {
		delete(f.resources, rtVMI)
		f.resources[rtVM] = `{"metadata":{"name":"guest","uid":"vm","resourceVersion":"1","labels":{"team":"red","kubevirt.io/managed":"protected"},"annotations":{"description":"hello","kubectl.kubernetes.io/last-applied-configuration":"private-data","third.party/data":"private-data"}},"spec":{"running":false,"template":{"spec":{"domain":{},"volumes":[{"name":"data","dataVolume":{"name":"data"}}]}}},"status":{"printableStatus":"Stopped"}}`
	}
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != "GET" {
			b, _ := io.ReadAll(r.Body)
			f.writes = append(f.writes, r.Method+" "+r.URL.Path+" "+string(b))
			if r.Method == "PUT" && (r.Header.Get("Accept") != "*/*" || r.Header.Get("Content-Type") != "application/json") {
				t.Errorf("action media type: %v", r.Header)
			}
			if r.Method == "PATCH" {
				io.WriteString(w, `{}`)
				return
			}
			w.WriteHeader(202)
			return
		}
		data, ok := f.resources[r.URL.Path]
		if !ok {
			w.WriteHeader(404)
			io.WriteString(w, `{"message":"not found"}`)
			return
		}
		io.WriteString(w, data)
	}))
	t.Cleanup(backend.Close)
	s := Server{Cluster: &kube.Connection{Base: backend.URL, Transport: backend.Client().Transport}}
	s.registerAdministration(func(pattern string, write bool, handle func(http.ResponseWriter, *http.Request, *http.Client) error) {
		f.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if write != (r.Method != "GET") {
				t.Error("wrong write guard")
			}
			if err := handle(w, r, backend.Client()); err != nil {
				fail(w, err)
			}
		})
	})
	return f
}
func (f *adminFixture) request(method, op, body string, status int) string {
	f.t.Helper()
	req := httptest.NewRequest(method, "/api/v1/namespaces/lab/vms/guest/"+op, strings.NewReader(body))
	req.Header.Set("X-ClusterDesk-VM-UID", "vm")
	rec := httptest.NewRecorder()
	before := len(f.writes)
	f.mux.ServeHTTP(rec, req)
	if rec.Code != status {
		f.t.Fatalf("%s %s: got %d want %d: %s", method, op, rec.Code, status, rec.Body.String())
	}
	count := 0
	if method != "GET" && status < 300 {
		count = 1
	}
	if len(f.writes) != before+count {
		f.t.Fatalf("unexpected writes %v", f.writes)
	}
	return rec.Body.String()
}
func (f *adminFixture) review() client.VMAdministration {
	var response client.VMAdministration
	raw := f.request("GET", "administration", "", 200)
	if strings.Contains(raw, "private-data") {
		f.t.Fatal("returned protected annotation")
	}
	if err := json.Unmarshal([]byte(raw), &response); err != nil {
		f.t.Fatal(err)
	}
	return response
}

func TestAdministrationPower(t *testing.T) {
	f := administrationFixture(t, false)
	if a := f.review(); !slices.Contains(a.Actions, "restart") || !slices.Contains(a.Actions, "pause") || slices.Contains(a.Actions, "resume") || a.EditReason == "" {
		t.Fatal(a)
	}
	cmd := "{" + rtVersion + "}"
	f.request("POST", "pause", strings.Replace(cmd, "instance\"", "stale\"", 1), 409)
	f.request("POST", "resume", cmd, 409)
	f.request("POST", "restart", cmd, 202)
	f.request("POST", "pause", cmd, 202)
	f.resources[rtVMI] = strings.Replace(f.resources[rtVMI], "LiveMigratable", "Paused", 1)
	if a := f.review(); !slices.Equal(a.Actions, []string{"resume"}) {
		t.Fatal(a)
	}
	f.request("POST", "resume", cmd, 202)
	f.request("POST", "pause", cmd, 409)
	sub := strings.Replace(rtSub, "virtualmachines/", "virtualmachineinstances/", 1)
	for i, path := range []string{rtSub + "restart", sub + "pause", sub + "unpause"} {
		if !strings.HasPrefix(f.writes[i], "PUT "+path+" ") {
			t.Error(f.writes[i])
		}
	}
	f.resources[rtVMI] = strings.Replace(f.resources[rtVMI], `"uid":"vm"`, `"uid":"other"`, 1)
	f.request("POST", "resume", cmd, 409)
}
func TestAdministrationEdit(t *testing.T) {
	f := administrationFixture(t, true)
	a := f.review()
	if a.EditReason != "" || a.RunStrategy != "Halted" || len(a.Labels) != 1 || len(a.Annotations) != 1 || a.Annotations["description"] != "hello" {
		t.Fatal(a)
	}
	for _, body := range []string{`"runStrategy":"bad"`, `"priorityClassName":"system-node-critical"`, `"labels":{"kubevirt.io/managed":"changed"}`, `"annotations":{"user.clusterdesk.io/private-key":"value"}`, `"labels":{"invalid key":"value"}`} {
		f.request("PATCH", "administration", `{"resourceVersion":"1",`+body+`}`, 400)
	}
	f.request("PATCH", "administration", `{"resourceVersion":"old","runStrategy":"Manual"}`, 409)
	f.request("PATCH", "administration", `{"resourceVersion":"1","runStrategy":"Manual","priorityClassName":"lab","labels":{"example.org/team":"green"},"annotations":{}}`, 204)
	patch := f.writes[0]
	for _, part := range []string{"/metadata/uid", "/metadata/resourceVersion", "/spec/running", "/spec/runStrategy", "Manual", "/spec/template/spec/priorityClassName", "/metadata/labels/team", "/metadata/labels/example.org~1team", "/metadata/annotations/description"} {
		if !strings.Contains(patch, part) {
			t.Errorf("missing %s in %s", part, patch)
		}
	}
	if strings.Contains(patch, "protected") || strings.Contains(patch, "private-data") {
		t.Fatal("touched hidden metadata")
	}
	f.resources[rtVMI] = runtimeFixture(false)[rtVMI]
	f.request("PATCH", "administration", `{"resourceVersion":"1","runStrategy":"Always"}`, 409)
}
func deletion(a client.VMAdministration, cascade bool) string {
	raw, _ := json.Marshal(client.VMDeleteRequest{ResourceVersion: a.ResourceVersion, ConfirmName: "guest", DeleteReview: a.DeleteReview, OwnedDisks: a.OwnedDisks, RetainedDisks: a.RetainedDisks, DeleteOwnedDisks: &cascade})
	return string(raw)
}
func TestAdministrationKeep(t *testing.T) {
	f := administrationFixture(t, true)
	a := f.review()
	if a.DeleteReason != "" || a.DeleteReview == "" || !slices.Equal(a.RetainedDisks, []string{"data"}) || a.CascadeReason == "" {
		t.Fatal(a)
	}
	f.request("DELETE", "administration", deletion(a, true), 409)
	f.request("DELETE", "administration", strings.Replace(deletion(a, false), "guest", "other", 1), 400)
	f.request("DELETE", "administration", strings.Replace(deletion(a, false), `,"deleteOwnedDisks":false`, "", 1), 202)
	for _, part := range []string{"DELETE " + rtVM, `"uid":"vm"`, `"resourceVersion":"1"`, `"propagationPolicy":"Orphan"`} {
		if !strings.Contains(f.writes[0], part) {
			t.Errorf("missing %s in %s", part, f.writes[0])
		}
	}
	f.resources[rtCore+"persistentvolumeclaims"] = strings.Replace(f.resources[rtCore+"persistentvolumeclaims"], `"uid":"claim"`, `"uid":"other"`, 1)
	f.request("DELETE", "administration", deletion(a, false), 409)
}
func ownedFixture(t *testing.T) *adminFixture {
	f := administrationFixture(t, true)
	f.resources[rtVM] = strings.Replace(f.resources[rtVM], `"running":false`, `"running":false,"dataVolumeTemplates":[{"metadata":{"name":"data"}}]`, 1)
	f.resources[rtDV] = strings.Replace(f.resources[rtDV], `"uid":"dv"`, `"uid":"dv","ownerReferences":[{"apiVersion":"kubevirt.io/v1","kind":"VirtualMachine","name":"guest","uid":"vm","controller":true}]`, 1)
	f.resources[rtCore+"persistentvolumeclaims"] = strings.Replace(f.resources[rtCore+"persistentvolumeclaims"], `"kind":"DataVolume"`, `"apiVersion":"cdi.kubevirt.io/v1beta1","kind":"DataVolume","name":"data"`, 1)
	f.resources[rtVirt+"virtualmachines"] = `{"items":[` + f.resources[rtVM] + `]}`
	f.resources[rtVirt+"virtualmachineinstances"] = `{"items":[]}`
	return f
}

func TestAdministrationCascade(t *testing.T) {
	f := ownedFixture(t)
	a := f.review()
	if a.CascadeReason != "" || !slices.Equal(a.OwnedDisks, []string{"data"}) {
		t.Fatal(a)
	}
	f.request("DELETE", "administration", deletion(a, true), 202)
	if !strings.Contains(f.writes[0], `"propagationPolicy":"Foreground"`) {
		t.Fatal(f.writes)
	}
	f.resources[rtCore+"pods"] = `{"items":[{"spec":{"volumes":[{"persistentVolumeClaim":{"claimName":"data"}}]}}]}`
	f.request("DELETE", "administration", deletion(a, true), 409)
	f.resources[rtCore+"pods"] = `{"items":[]}`
	f.resources[rtDV] = strings.Replace(f.resources[rtDV], `"uid":"vm"`, `"uid":"other"`, 1)
	f.request("DELETE", "administration", deletion(a, true), 409)
}

func TestAdministrationRefusesAmbiguousCascade(t *testing.T) {
	for _, tc := range []struct{ name, key, old, new string }{
		{"unknown owner API", rtDV, "kubevirt.io/v1", "unrelated.example/v1"},
		{"another VM", rtVirt + "virtualmachines", `"uid":"vm"`, `"uid":"different"`},
		{"additional dependent", rtCore + "persistentvolumeclaims", `"items":[`, `"items":[{"metadata":{"name":"extra","uid":"other","ownerReferences":[{"uid":"dv"}]}},`},
		{"partial instance list", rtVirt + "virtualmachineinstances", `"items":[]`, `"metadata":{}`},
		{"terminating claim", rtCore + "persistentvolumeclaims", `"uid":"claim"`, `"uid":"claim","deletionTimestamp":"2026-01-01T00:00:00Z"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := ownedFixture(t)
			f.resources[tc.key] = strings.Replace(f.resources[tc.key], tc.old, tc.new, 1)
			review := f.review()
			if review.CascadeReason == "" {
				t.Fatal("destructive choice remained available")
			}
			f.request("DELETE", "administration", deletion(review, true), 409)
			f.request("DELETE", "administration", deletion(review, false), 202)
		})
	}
}

func TestAdministrationClearsPriority(t *testing.T) {
	f := administrationFixture(t, true)
	f.resources[rtVM] = strings.Replace(f.resources[rtVM], `"domain":{}`, `"domain":{},"priorityClassName":"lab"`, 1)
	if f.review().PriorityClassName != "lab" {
		t.Fatal("priority not read")
	}
	f.request("PATCH", "administration", `{"resourceVersion":"1","priorityClassName":""}`, 204)
	if !strings.Contains(f.writes[0], `"op":"remove","path":"/spec/template/spec/priorityClassName"`) {
		t.Fatal(f.writes)
	}
}

func TestAdministrationBlocksControllerOwnedAndBusyGuests(t *testing.T) {
	for _, replacement := range []string{
		`"name":"guest","ownerReferences":[{"kind":"VirtualMachinePool","controller":true,"uid":"pool"}]`,
		`"name":"guest","deletionTimestamp":"2026-01-01T00:00:00Z"`,
	} {
		f := administrationFixture(t, true)
		f.resources[rtVM] = strings.Replace(f.resources[rtVM], `"name":"guest"`, replacement, 1)
		if a := f.review(); a.EditReason == "" || a.DeleteReason == "" {
			t.Fatal(a)
		}
		f.request("PATCH", "administration", `{"resourceVersion":"1","runStrategy":"Manual"}`, 409)
	}
	f := administrationFixture(t, false)
	f.resources[rtVMI] = strings.Replace(f.resources[rtVMI], `"nodeName":"one"`, `"nodeName":"one","migrationState":{"completed":false}`, 1)
	f.request("POST", "restart", "{"+rtVersion+"}", 409)
}

func TestFluxVMDeletionRequiresSourceChange(t *testing.T) {
	for _, stopped := range []bool{true, false} {
		f := administrationFixture(t, stopped)
		var vm map[string]any
		if err := json.Unmarshal([]byte(f.resources[rtVM]), &vm); err != nil {
			t.Fatal(err)
		}
		vm["metadata"].(map[string]any)["labels"] = map[string]string{"kustomize.toolkit.fluxcd.io/name": "apps", "kustomize.toolkit.fluxcd.io/namespace": "flux-system"}
		b, _ := json.Marshal(vm)
		f.resources[rtVM] = string(b)
		if a := f.review(); !strings.Contains(a.EditReason, "flux-system/apps") || !strings.Contains(a.DeleteReason, "flux-system/apps") || a.DeleteReview != "" {
			t.Fatalf("unsafe Flux review: %+v", a)
		}
	}
}

func TestHaltedDuringProvisioning(t *testing.T) {
	f := administrationFixture(t, true)
	f.resources[rtVM] = strings.NewReplacer(`"running":false`, `"runStrategy":"Halted"`, `"Stopped"`, `"Provisioning"`).Replace(f.resources[rtVM])
	a := f.review()
	if a.DeleteReason != "" || a.DeleteReview == "" || !slices.Equal(a.RetainedDisks, []string{"data"}) {
		t.Fatal(a)
	}
	f.request("DELETE", "administration", deletion(a, false), 202)
	f.resources[rtVM] = strings.Replace(f.resources[rtVM], "Halted", "Always", 1)
	if f.review().DeleteReason == "" {
		t.Fatal("enabled provisioning guest allowed deletion")
	}
}

func TestCascadeRechecksPendingCopies(t *testing.T) {
	for _, tc := range []struct{ name, key, item string }{
		{"CDI", rtDV, `{"metadata":{"name":"copy"},"spec":{"source":{"pvc":{"name":"data","namespace":"lab"}}}}`},
		{"PVC", rtCore + "persistentvolumeclaims", `{"metadata":{"name":"copy"},"spec":{"dataSource":{"kind":"PersistentVolumeClaim","name":"data"}}}`},
		{"reference", rtCore + "persistentvolumeclaims", `{"metadata":{"name":"copy"},"spec":{"dataSourceRef":{"kind":"PersistentVolumeClaim","name":"data"}}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := ownedFixture(t)
			a := f.review()
			f.resources[tc.key] = strings.Replace(f.resources[tc.key], `"items":[`, `"items":[`+tc.item+",", 1)
			f.request("DELETE", "administration", deletion(a, true), 409)
			if len(f.writes) != 0 || f.review().CascadeReason == "" {
				t.Fatal("copy source lost protection")
			}
			f.request("DELETE", "administration", deletion(f.review(), false), 202)
		})
	}
}

func TestCascadeIndependentCopies(t *testing.T) {
	f := ownedFixture(t)
	f.resources[rtDV] = strings.Replace(f.resources[rtDV], `"items":[`, `"items":[{"metadata":{"name":"done"},"spec":{"source":{"pvc":{"name":"data"}}},"status":{"phase":"Succeeded"}},{"metadata":{"name":"other"},"spec":{"source":{"pvc":{"name":"data","namespace":"other"}}}},`, 1)
	f.request("DELETE", "administration", deletion(f.review(), true), 202)
}
