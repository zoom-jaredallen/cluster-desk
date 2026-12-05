package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/internal/kube"
)

func TestReviewedSnapshot(t *testing.T) {
	const restores = "/apis/snapshot.kubevirt.io/v1beta1/namespaces/lab/virtualmachinerestores"
	for _, tc := range []struct {
		name, method, block string
		want                int
	}{
		{"replaced during review", "POST", "race", 409}, {"detached template", "POST", "detached", 409},
		{"changed claim", "POST", "changedClaim", 409}, {"captured claim", "POST", "sameClaim", 202}, {"CSI unready", "POST", "pendingClaim", 409}, {"CSI denied", "POST", "deniedClaim", 409},
		{"review", "GET", "", 200}, {"rollback", "POST", "", 202}, {"remove", "DELETE", "", 202}, {"wrong confirmation", "DELETE", "confirmation", 409}, {"stale", "POST", "stale", 409}, {"replaced snapshot", "DELETE", "replaced", 409}, {"partial", "POST", "partial", 409}, {"active restore", "DELETE", "busy", 409}, {"copy in progress", "DELETE", "clone", 409}, {"running", "POST", "running", 409}, {"cannot establish consumers", "DELETE", "denied", 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writes, reads := 0, 0
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method != "GET" {
					writes++
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Error(err)
					}
					if r.Method == "DELETE" {
						p, _ := body["preconditions"].(map[string]any)
						if r.URL.Path != recoverySnapshots+"/saved" || p["uid"] != "snap-id" || p["resourceVersion"] != "22" {
							t.Errorf("unsafe delete %v", body)
						}
					} else {
						spec, _ := body["spec"].(map[string]any)
						if r.URL.Path != restores || spec["virtualMachineSnapshotName"] != "saved" || spec["targetReadinessPolicy"] != "FailImmediate" || spec["volumeRestorePolicy"] != "RandomizeNames" {
							t.Errorf("wrong restore %v", body)
						}
					}
					w.Write([]byte("{}"))
					return
				}
				result := ""
				switch r.URL.Path {
				case recoveryVMs + "guest":
					result = `{"metadata":{"name":"guest","uid":"original","resourceVersion":"11"},"spec":{"runStrategy":"Halted","template":{"spec":{"domain":{}}}},"status":{"printableStatus":"Stopped"}}`
					if strings.HasSuffix(tc.block, "Claim") {
						result = strings.Replace(result, `"domain":{}`, `"domain":{},"volumes":[{"name":"root","persistentVolumeClaim":{"claimName":"disk"}}]`, 1)
					}
					if tc.block == "detached" {
						result = strings.Replace(result, `"runStrategy"`, `"dataVolumeTemplates":[{"metadata":{"name":"old"}}],"runStrategy"`, 1)
					}
					if tc.block == "running" {
						result = strings.Replace(result, "Stopped", "Running", 1)
					}
				case recoverySnapshots + "/saved":
					result = savedSnapshot
					if tc.block != "partial" {
						result = strings.Replace(result, `"excludedVolumes":["seed"]`, `"includedVolumes":[]`, 1)
					}
					if strings.HasSuffix(tc.block, "Claim") {
						result = strings.Replace(result, `"snapshotVolumes":{"includedVolumes":[]}`, `"virtualMachineSnapshotContentName":"vmsnapshot-content-snap-id","snapshotVolumes":{"includedVolumes":["root"]}`, 1)
					}
					reads++
					if reads > 1 && tc.block == "race" {
						result = strings.Replace(result, "snap-id", "different", 1)
					}
				case recoveryContentsPath:
					result = strings.Replace(recoveryCapturedRoot, `,{"name":"extra","persistentVolumeClaim":{"claimName":"extra-data"}}`, "", 1)
				case recoveryCSIPath:
					result = recoveryCSIRoot
					if tc.block == "pendingClaim" {
						result = strings.Replace(result, `"readyToUse":true`, `"readyToUse":false`, 1)
					}
					if tc.block == "deniedClaim" {
						recoveryFailure(w, 403)
						return
					}
				case recoveryCSIBindingPath:
					result = recoveryCSIRootBinding
				case "/api/v1/namespaces/lab/persistentvolumeclaims/disk":
					result = `{"metadata":{"namespace":"lab","name":"disk","uid":"claim-id","resourceVersion":"1"}}`
					if tc.block == "changedClaim" {
						result = strings.Replace(result, "claim-id", "changed", 1)
					}
				case restores:
					result = `{"items":[]}`
					if tc.block == "busy" {
						result = `{"items":[{"spec":{"virtualMachineSnapshotName":"saved","target":{"name":"guest"}}}]}`
					}
				case recoveryClones:
					result = `{"items":[]}`
					if tc.block == "denied" {
						recoveryFailure(w, 403)
						return
					}
					if tc.block == "clone" {
						result = `{"items":[{"spec":{"source":{"kind":"VirtualMachineSnapshot","name":"saved"}}}]}`
					}
				case strings.TrimSuffix(recoveryVMs, "/"), "/apis/kubevirt.io/v1/namespaces/lab/virtualmachineinstances", "/api/v1/namespaces/lab/pods":
					result = `{"items":[]}`
				default:
					recoveryFailure(w, 404)
					return
				}
				w.Write([]byte(result))
			}))
			defer api.Close()
			s := Server{Mode: "cluster", Writes: true, Cluster: &kube.Connection{Base: api.URL, Transport: http.DefaultTransport}}
			confirm := "guest"
			if tc.method == "DELETE" {
				confirm = "saved"
			}
			if tc.block == "confirmation" {
				confirm = "wrong"
			}
			body := `{"vmVersion":"11","snapshotUID":"snap-id","snapshotVersion":"22","confirmName":"` + confirm + `","acknowledge":true}`
			if tc.block == "stale" {
				body = strings.Replace(body, "11", "10", 1)
			}
			if tc.block == "replaced" {
				body = strings.Replace(body, "snap-id", "old", 1)
			}
			r := httptest.NewRequest(tc.method, "/api/v1/namespaces/lab/vms/guest/recovery/saved", strings.NewReader(body))
			r.Header.Set("Authorization", "Bearer caller")
			r.Header.Set("X-ClusterDesk-Request", "1")
			r.Header.Set("X-ClusterDesk-VM-UID", "original")
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, r)
			if w.Code != tc.want || writes != map[int]int{202: 1}[tc.want] {
				t.Fatalf("got %d writes %d: %s", w.Code, writes, w.Body.String())
			}
		})
	}
}
