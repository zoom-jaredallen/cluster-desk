package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/internal/kube"
)

const (
	rtVirt       = "/apis/kubevirt.io/v1/namespaces/lab/"
	rtVM         = rtVirt + "virtualmachines/guest"
	rtVMI        = rtVirt + "virtualmachineinstances/guest"
	rtMigrations = rtVirt + "virtualmachineinstancemigrations"
	rtCore       = "/api/v1/namespaces/lab/"
	rtDV         = "/apis/cdi.kubevirt.io/v1beta1/namespaces/lab/datavolumes"
	rtSSAR       = "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews"
	rtSub        = "/apis/subresources.kubevirt.io/v1/namespaces/lab/virtualmachines/guest/"
	rtVersion    = `"resourceVersion":"1","instanceUID":"instance","instanceVersion":"2"`
	rtMove       = `{` + rtVersion + `,"node":"two","nodeUID":"node2"}`
	rtAdd        = `{` + rtVersion + `,"disk":"data","diskUID":"dv","claimUID":"claim","action":"attach"}`
	rtRemove     = `{` + rtVersion + `,"disk":"data","diskUID":"dv","claimUID":"claim","action":"detach","unmounted":true}`
)

func runtimeFixture(attached bool) map[string]string {
	spec := `{"architecture":"amd64","domain":{"devices":{"disks":[{"name":"boot","disk":{"bus":"virtio"}}]}},"volumes":[{"name":"boot","containerDisk":{"image":"test"}}]}`
	if attached {
		spec = strings.Replace(spec, `"bus":"virtio"}}`, `"bus":"virtio"}},{"name":"data","disk":{"bus":"scsi"}}`, 1)
		spec = strings.Replace(spec, `"image":"test"}}`, `"image":"test"}},{"name":"data","dataVolume":{"name":"data","hotpluggable":true}}`, 1)
	}
	vm := `{"metadata":{"name":"guest","uid":"vm","resourceVersion":"1"},"spec":{"template":{"spec":` + spec + `}},"status":{"printableStatus":"Running"}}`
	volumes := "[]"
	if attached {
		volumes = `[{"name":"data","target":"sdb","phase":"Ready","hotplugVolume":{}}]`
	}
	vmi := `{"metadata":{"name":"guest","uid":"instance","resourceVersion":"2","ownerReferences":[{"kind":"VirtualMachine","name":"guest","uid":"vm","controller":true}]},"spec":` + spec + `,"status":{"nodeName":"one","phase":"Running","volumeStatus":` + volumes + `,"conditions":[{"type":"LiveMigratable","status":"True"}]}}`
	node := `{"metadata":{"name":"two","uid":"node2","labels":{"kubernetes.io/hostname":"host2","kubernetes.io/arch":"amd64","kubevirt.io/schedulable":"true"}},"status":{"nodeInfo":{"architecture":"amd64","operatingSystem":"linux"},"conditions":[{"type":"Ready","status":"True"}]}}`
	return map[string]string{
		"/api/v1/persistentvolumes/pv":         `{"spec":{"claimRef":{"uid":"claim"},"csi":{"driver":"storage.example"}}}`,
		"/apis/storage.k8s.io/v1/csinodes/one": `{"spec":{"drivers":[{"name":"storage.example"}]}}`,
		rtVM:                                   vm, rtVMI: vmi, rtVirt + "virtualmachines": `{"items":[` + vm + `]}`, rtVirt + "virtualmachineinstances": `{"items":[` + vmi + `]}`,
		rtMigrations: `{"items":[]}`, rtCore + "pods": `{"items":[]}`,
		"/api/v1/nodes":                   `{"items":[` + strings.NewReplacer("two", "one", "node2", "node1", "host2", "host1").Replace(node) + "," + node + `]}`,
		rtDV:                              `{"items":[{"metadata":{"name":"data","namespace":"lab","resourceVersion":"3","uid":"dv"},"spec":{"source":{"blank":{}}},"status":{"phase":"Succeeded","claimName":"data"}}]}`,
		rtCore + "persistentvolumeclaims": `{"items":[{"metadata":{"name":"data","namespace":"lab","resourceVersion":"4","uid":"claim","ownerReferences":[{"kind":"DataVolume","uid":"dv","controller":true}]},"status":{"phase":"Bound"},"spec":{"volumeName":"pv","accessModes":["ReadWriteOnce"]}}]}`,
		rtSSAR:                            `{"status":{"allowed":true}}`,
	}
}

func TestRuntime(t *testing.T) {
	for _, tc := range []struct {
		name, path, body, key, old, new string
		code                            int
		write                           string
	}{
		{"review", "runtime", "", "", "", "", 200, ""},
		{"cancelled target", "runtime", "", rtVMI, `"nodeName":"one"`, `"nodeName":"one","migrationState":{"failed":true,"abortStatus":"Succeeded","sourceNode":"one","targetNode":"two","failureReason":"obsolete failure"}`, 200, ""},
		{"retry target", "runtime", "", rtVMI, `"nodeName":"one"`, `"nodeName":"one","migrationState":{"failed":true,"targetNode":"two"}`, 200, ""},
		{"different target", "runtime", "", rtVMI, `"nodeName":"one"`, `"nodeName":"one","migrationState":{"failed":true,"targetNode":"elsewhere"}`, 200, ""},
		{"kernel drift", "runtime", "", "/api/v1/nodes", `"nodeInfo":{"architecture"`, `"nodeInfo":{"kernelVersion":"6.1","architecture"`, 200, ""},
		{"failed before handoff", "runtime", "", rtMigrations, "[]", `[{"metadata":{"name":"failed-move","creationTimestamp":"2026-01-01T00:00:00Z"},"spec":{"vmiName":"guest"},"status":{"phase":"Failed","migrationState":{"failureReason":"Target unavailable"}}}]`, 200, ""},
		{"late replacement", "migrate", rtMove, "", "", "", 409, ""},
		{"late transfer", "migrate", rtMove, "", "", "", 409, ""},
		{"taint", "migrate", rtMove, "/api/v1/nodes", `{"metadata":{"name":"two"`, `{"spec":{"taints":[{"key":"dedicated","effect":"NoSchedule"}]},"metadata":{"name":"two"`, 409, ""},
		{"selector", "migrate", rtMove, rtVMI, `"architecture"`, `"nodeSelector":{"zone":"west"},"architecture"`, 409, ""},
		{"missing cpu feature", "migrate", rtMove, rtVMI, `"devices"`, `"cpu":{"features":[{"name":"avx2","policy":"require"}]},"devices"`, 409, ""},
		{"missing cpu model", "migrate", rtMove, rtVMI, `"devices"`, `"cpu":{"model":"Skylake-Client"},"devices"`, 409, ""},
		{"first disk", "hotplug", rtRemove, rtVMI, `{"name":"boot","disk":{"bus":"virtio"}},`, "", 409, ""},
		{"managed volume", "hotplug", rtRemove, rtDV, `"uid":"dv"`, `"uid":"dv","ownerReferences":[{"kind":"VirtualMachine"}]`, 409, ""},
		{"pending disk", "hotplug", rtAdd, rtVM, `"printableStatus"`, `"volumeRequests":[{}],"printableStatus"`, 409, ""},
		{"move", "migrate", rtMove, "", "", "", 202, "migrate"},
		{"attach", "hotplug", rtAdd, "", "", "", 202, "addvolume"},
		{"detach", "hotplug", rtRemove, "", "", "", 202, "removevolume"},
		{"read only", "migrate", rtMove, "", "", "", 403, ""},
		{"stale VM", "migrate", rtMove, rtVM, `"uid":"vm"`, `"uid":"new"`, 409, ""},
		{"stale instance", "hotplug", rtAdd, rtVMI, "instance", "new", 409, ""},
		{"wrong owner", "hotplug", rtAdd, rtVMI, `"uid":"vm"`, `"uid":"other"`, 409, ""},
		{"revision", "migrate", rtMove, rtVMI, `"2"`, `"3"`, 409, ""},
		{"stopped", "migrate", rtMove, rtVMI, "Running", "Succeeded", 409, ""},
		{"migrating", "hotplug", rtAdd, rtMigrations, "[]", `[{"spec":{"vmiName":"guest"},"status":{"phase":"Pending"}}]`, 409, ""},
		{"blocked", "migrate", rtMove, rtVMI, "True", "False", 409, ""},
		{"architecture", "migrate", rtMove, "/api/v1/nodes", `"host2","kubernetes.io/arch":"amd64"`, `"host2","kubernetes.io/arch":"arm64"`, 409, ""},
		{"replaced node", "migrate", rtMove, "/api/v1/nodes", "node2", "replacement", 409, ""},
		{"ambiguous hostname", "migrate", rtMove, "/api/v1/nodes", "host2", "host1", 409, ""},
		{"pinned", "migrate", rtMove, rtVMI, `"architecture"`, `"affinity":{"nodeAffinity":{"requiredDuringSchedulingIgnoredDuringExecution":{"nodeSelectorTerms":[{"matchFields":[{"key":"metadata.name","operator":"In","values":["one"]}]}]}}},"architecture"`, 409, ""},
		{"denied", "hotplug", rtAdd, rtSSAR, "true", "false", 403, ""},
		{"feature gate", "hotplug", rtAdd, "", "", "", 400, "addvolume"},
		{"replacement disk", "hotplug", rtAdd, rtDV, `"dv"`, `"new"`, 409, ""},
		{"replacement claim", "hotplug", rtAdd, rtCore + "persistentvolumeclaims", "claim", "other", 409, ""},
		{"late disk replacement", "hotplug", rtAdd, rtDV, `"uid":"dv"`, `"uid":"other"`, 409, ""},
		{"late claim replacement", "hotplug", rtRemove, rtCore + "persistentvolumeclaims", `"uid":"claim"`, `"uid":"other"`, 409, ""},
		{"late owner change", "hotplug", rtAdd, rtCore + "persistentvolumeclaims", `"uid":"dv"`, `"uid":"other"`, 409, ""},
		{"late disk unavailable", "hotplug", rtRemove, rtDV, "Succeeded", "Failed", 409, ""},
		{"late partial claim", "hotplug", rtAdd, rtCore + "persistentvolumeclaims", `"items":`, `"metadata":{"continue":"next"},"items":`, 409, ""},
		{"late foreign disk", "hotplug", rtAdd, rtDV, `"namespace":"lab"`, `"namespace":"other"`, 409, ""},
		{"late unknown claim revision", "hotplug", rtRemove, rtCore + "persistentvolumeclaims", `"resourceVersion":"4"`, `"resourceVersion":""`, 409, ""},
		{"late claim denied", "hotplug", rtAdd, "", "", "", 403, ""},
		{"unfinished", "hotplug", rtAdd, rtDV, "Succeeded", "Pending", 409, ""},
		{"missing CSI driver", "hotplug", rtAdd, "/apis/storage.k8s.io/v1/csinodes/one", "storage.example", "other.example", 409, ""},
		{"rebound PV", "hotplug", rtAdd, "/api/v1/persistentvolumes/pv", "claim", "other", 409, ""},
		{"ISO only", "hotplug", rtAdd, rtVM, `"disk":{"bus":"virtio"}`, `"cdrom":{"bus":"scsi"}`, 409, ""},
		{"memory dump", "hotplug", rtAdd, rtVirt + "virtualmachines", `"containerDisk":{"image":"test"}`, `"memoryDump":{"claimName":"data"}`, 409, ""},
		{"paged consumer", "hotplug", rtAdd, rtCore + "pods", `"items":[]`, `"metadata":{"continue":"next+"},"items":[]`, 409, ""},
		{"pod consumer", "hotplug", rtAdd, rtCore + "pods", "[]", `[{"spec":{"volumes":[{"persistentVolumeClaim":{"claimName":"data"}}]}}]`, 409, ""},
		{"another VM", "hotplug", rtAdd, rtVirt + "virtualmachines", `"containerDisk":{"image":"test"}`, `"dataVolume":{"name":"data"}`, 409, ""},
		{"guest mounted", "hotplug", strings.Replace(rtRemove, "true", "false", 1), "", "", "", 400, ""},
		{"boot order", "hotplug", rtRemove, rtVM, `"bus":"scsi"}`, `"bus":"scsi"},"bootOrder":1`, 409, ""},
		{"not hotplug", "hotplug", rtRemove, rtVMI, "true}}]", "false}}]", 409, ""},
		{"detaching", "hotplug", rtRemove, rtVMI, "Ready", "Detaching", 409, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := runtimeFixture(strings.Contains(tc.body, "detach"))
			if tc.name == "kernel drift" {
				data[tc.key] = strings.Replace(data[tc.key], `"nodeInfo":{"architecture"`, `"nodeInfo":{"kernelVersion":"6.6","architecture"`, 1)
			}
			lateDiskChange := tc.path == "hotplug" && strings.HasPrefix(tc.name, "late ")
			if tc.key != "" && !lateDiskChange {
				if !strings.Contains(data[tc.key], tc.old) {
					t.Fatal("fixture missing replacement")
				}
				data[tc.key] = strings.Replace(data[tc.key], tc.old, tc.new, 1)
			}
			writes := 0
			reads := 0
			migrationReads := 0
			authorized := false
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer caller" {
					t.Error("lost caller identity")
				}
				w.Header().Set("Content-Type", "application/json")
				if tc.name == "paged consumer" && r.URL.Path == rtCore+"pods" && r.URL.Query().Get("continue") == "next+" {
					io.WriteString(w, `{"items":[{"spec":{"volumes":[{"persistentVolumeClaim":{"claimName":"data"}}]}}]}`)
					return
				}
				if r.Method == "PUT" {
					writes++
					raw, _ := io.ReadAll(r.Body)
					if r.URL.Path != rtSub+tc.write || r.Header.Get("Accept") != "*/*" || r.Header.Get("Content-Type") != "application/json" {
						t.Errorf("unexpected write %s %v", r.URL, r.Header)
					}
					for _, part := range map[string][]string{"migrate": {`"kubernetes.io/hostname":"host2"`, `"kubernetes.io/arch":"amd64"`}, "addvolume": {`"name":"data"`, `"bus":"scsi"`, `"dataVolume":`}, "removevolume": {`"name":"data"`}}[tc.write] {
						if !strings.Contains(string(raw), part) {
							t.Errorf("missing %s in %s", part, raw)
						}
					}
					if tc.name == "feature gate" {
						w.WriteHeader(400)
						io.WriteString(w, `{"message":"Hotplug disabled"}`)
						return
					}
					w.WriteHeader(202)
					return
				}
				body, ok := data[r.URL.Path]
				if tc.name == "late replacement" && r.URL.Path == rtVMI {
					reads++
					if reads > 1 {
						body = strings.Replace(body, "instance", "replacement", 1)
					}
				}
				if tc.name == "late transfer" && r.URL.Path == rtMigrations {
					migrationReads++
					if migrationReads > 1 {
						body = `{"items":[{"metadata":{"name":"pending-move","uid":"pending"},"spec":{"vmiName":"guest"},"status":{"phase":"Pending"}}]}`
					}
				}
				if tc.path == "hotplug" && authorized && (r.URL.Path == rtDV || r.URL.Path == rtCore+"persistentvolumeclaims") {
					if r.URL.Query().Get("fieldSelector") != "metadata.name=data" || r.URL.Query().Get("limit") != "2" {
						t.Errorf("expected a bounded name lookup, got %s", r.URL)
					}
					if tc.name == "late claim denied" && r.URL.Path == rtCore+"persistentvolumeclaims" {
						w.WriteHeader(http.StatusForbidden)
						return
					}
					if lateDiskChange && r.URL.Path == tc.key {
						body = strings.Replace(body, tc.old, tc.new, 1)
					}
				}
				if r.URL.Path == rtSSAR {
					authorized = true
					var review struct {
						Spec struct {
							ResourceAttributes struct{ Group, Namespace, Name, Verb, Resource, Subresource string }
						}
					}
					if err := json.NewDecoder(r.Body).Decode(&review); err != nil {
						t.Error(err)
					}
					a := review.Spec.ResourceAttributes
					if a.Group != "subresources.kubevirt.io" || a.Namespace != "lab" || a.Name != "guest" || a.Resource != "virtualmachines" || a.Verb != "update" || a.Subresource == "" || tc.write != "" && tc.write != a.Subresource {
						t.Errorf("wrong permission check %+v", a)
					}
				}
				if !ok || r.Method != "GET" && !(r.Method == "POST" && r.URL.Path == rtSSAR) {
					t.Errorf("unexpected %s %s", r.Method, r.URL)
					w.WriteHeader(404)
					return
				}
				io.WriteString(w, body)
			}))
			defer upstream.Close()
			s := Server{Mode: "cluster", Writes: tc.name != "read only", Cluster: &kube.Connection{Base: upstream.URL, Transport: http.DefaultTransport}}
			method := "POST"
			if tc.body == "" {
				method = "GET"
			}
			r := httptest.NewRequest(method, "/api/v1/namespaces/lab/vms/guest/"+tc.path, strings.NewReader(tc.body))
			r.Header.Set("Authorization", "Bearer caller")
			r.Header.Set("X-ClusterDesk-VM-UID", "vm")
			r.Header.Set("X-ClusterDesk-Request", "1")
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, r)
			if w.Code != tc.code {
				t.Fatalf("got %d %s, want %d", w.Code, w.Body, tc.code)
			}
			if writes > 1 || (writes == 1) != (tc.write != "") {
				t.Fatalf("%d writes", writes)
			}
			if tc.name == "feature gate" && !strings.Contains(w.Body.String(), "Hotplug disabled") {
				t.Fatal(w.Body)
			}
			if tc.name == "failed before handoff" && (!strings.Contains(w.Body.String(), "could not be placed") || strings.Contains(w.Body.String(), "Target unavailable")) {
				t.Fatal(w.Body)
			}
			if tc.name == "cancelled target" && (!strings.Contains(w.Body.String(), "Cancelled") || strings.Contains(w.Body.String(), "obsolete failure")) {
				t.Fatal(w.Body.String())
			}
			if tc.name == "cancelled target" || tc.name == "retry target" || tc.name == "different target" || tc.name == "kernel drift" {
				var review struct {
					Targets []struct {
						Reason   string
						Warnings []string
					}
				}
				if json.Unmarshal(w.Body.Bytes(), &review) != nil || len(review.Targets) != 1 || review.Targets[0].Reason != "" {
					t.Fatal(w.Body)
				}
				warnings := review.Targets[0].Warnings
				switch tc.name {
				case "different target", "cancelled target":
					if len(warnings) != 0 {
						t.Fatal(warnings)
					}
				case "retry target":
					if len(warnings) != 1 || !strings.Contains(warnings[0], "failed") {
						t.Fatal(warnings)
					}
				case "kernel drift":
					if len(warnings) != 1 || !strings.Contains(warnings[0], "6.1") || !strings.Contains(warnings[0], "6.6") {
						t.Fatal(warnings)
					}
				}
			}
			if tc.name == "review" {
				var v struct{ Targets, Disks []json.RawMessage }
				if json.Unmarshal(w.Body.Bytes(), &v) != nil || len(v.Targets) != 1 || len(v.Disks) != 1 {
					t.Fatal(w.Body)
				}
			}
		})
	}
}
