package storage

import (
	"bytes"
	"clusterdesk.local/clusterdesk/internal/kube"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStreamExactBytes(t *testing.T) {
	payload := bytes.Repeat([]byte("qcow-fixture-block"), 8192)
	var received [32]byte
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer volume-only" || r.URL.Path != "/v1beta1/upload-async" {
			t.Error("wrong upload endpoint or authorization")
		}
		blob, _ := io.ReadAll(r.Body)
		received = sha256.Sum256(blob)
		w.WriteHeader(200)
	}))
	defer target.Close()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /apis/cdi.kubevirt.io/v1beta1/namespaces/lab/datavolumes/disk":
			io.WriteString(w, `{"status":{"phase":"UploadReady","claimName":"pvc-a"},"spec":{"source":{"upload":{}}}}`)
		case "POST /apis/upload.cdi.kubevirt.io/v1beta1/namespaces/lab/uploadtokenrequests":
			var token map[string]any
			json.NewDecoder(r.Body).Decode(&token)
			meta := group(token, "metadata")
			if token["apiVersion"] != "upload.cdi.kubevirt.io/v1beta1" || token["kind"] != "UploadTokenRequest" || meta["name"] != "disk" || meta["namespace"] != "lab" || group(token, "spec")["pvcName"] != "pvc-a" {
				t.Error("unexpected upload token request", token)
			}
			io.WriteString(w, `{"apiVersion":"upload.cdi.kubevirt.io/v1beta1","kind":"UploadTokenRequest","status":{"token":"volume-only"}}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer api.Close()
	p := Proxy{target.URL + "/v1beta1/upload-async", target.Client()}
	err := p.Stream(context.Background(), api.Client(), api.URL, "lab", "disk", "", bytes.NewReader(payload), int64(len(payload)))
	if err != nil || received != sha256.Sum256(payload) {
		t.Fatalf("stream failed: %v", err)
	}
}
func TestAttachments(t *testing.T) {
	for _, format := range []string{"ISO", "QCOW2"} {
		t.Run(format, func(t *testing.T) {
			obj := map[string]any{}
			json.Unmarshal([]byte(`{"metadata":{"resourceVersion":"9","uid":"vm1"},"spec":{"runStrategy":"Halted","template":{"spec":{"domain":{"devices":{}}}}}}`), &obj)
			patches := 0
			running := false
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case strings.Contains(r.URL.Path, "/datavolumes/"):
					json.NewEncoder(w).Encode(object{"metadata": object{"uid": "dv1", "annotations": object{"clusterdesk.local/format": format}}, "status": object{"phase": "Succeeded"}})
				case strings.Contains(r.URL.Path, "/virtualmachineinstances/"):
					if !running {
						w.WriteHeader(404)
					}
					io.WriteString(w, "{}")
				case r.Method == "PATCH":
					var patch object
					json.NewDecoder(r.Body).Decode(&patch)
					if group(patch, "metadata")["resourceVersion"] != "9" {
						t.Error("missing concurrency guard")
					}
					tmpl := group(group(group(patch, "spec"), "template"), "spec")
					device := entries(group(group(tmpl, "domain"), "devices"), "disks")[0].(map[string]any)
					if format == "ISO" && group(device, "cdrom")["readonly"] != true {
						t.Error("missing read-only CDROM")
					}
					if format == "QCOW2" && group(device, "disk")["bus"] != "virtio" {
						t.Error("missing virtio disk")
					}
					group(group(obj, "spec"), "template")["spec"] = tmpl
					patches++
					io.WriteString(w, "{}")
				default:
					json.NewEncoder(w).Encode(obj)
				}
			}))
			defer api.Close()
			call := func() error {
				return Attach(context.Background(), api.Client(), api.URL, "lab", "vm", Attachment{Disk: "rescue", Format: format, ExpectedVMUID: "vm1", ExpectedDiskUID: "dv1"})
			}
			for _, a := range []Attachment{{Disk: "rescue", Format: format, ExpectedVMUID: "old", ExpectedDiskUID: "dv1"}, {Disk: "rescue", Format: format, ExpectedVMUID: "vm1", ExpectedDiskUID: "old"}} {
				err := Attach(context.Background(), api.Client(), api.URL, "lab", "vm", a)
				var conflict *kube.Error
				if !errors.As(err, &conflict) || conflict.Code != 409 {
					t.Fatalf("accepted replaced object: %v", err)
				}
			}
			running = true
			err := call()
			var k *kube.Error
			if !errors.As(err, &k) || k.Code != 409 {
				t.Fatalf("running accepted: %v", err)
			}
			running = false
			if err := call(); err != nil {
				t.Fatal(err)
			}
			if err := call(); err != nil {
				t.Fatal(err)
			}
			if patches != 1 {
				t.Fatalf("applied %d patches", patches)
			}
		})
	}
}

func TestExplicitVolumeModesWorkWithoutStorageProfileDefaults(t *testing.T) {
	for _, mode := range []string{"Block", "Filesystem"} {
		t.Run(mode, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				var dv object
				if err := json.NewDecoder(r.Body).Decode(&dv); err != nil {
					t.Error(err)
					return
				}
				meta := group(dv, "metadata")
				if dv["apiVersion"] != "cdi.kubevirt.io/v1beta1" || dv["kind"] != "DataVolume" || meta["name"] != "disk" || meta["namespace"] != "lab" || group(meta, "annotations")["clusterdesk.local/format"] != "ISO" || group(group(group(dv, "spec"), "source"), "upload") == nil {
					t.Errorf("unexpected upload volume %+v", dv)
				}
				spec := group(group(dv, "spec"), "storage")
				modes := entries(spec, "accessModes")
				if spec["volumeMode"] != mode || len(modes) != 1 || modes[0] != "ReadWriteOnce" {
					t.Errorf("unexpected storage request %+v", spec)
				}
				io.WriteString(w, `{"metadata":{"uid":"disk-id"}}`)
			}))
			defer server.Close()
			uid, err := Start(context.Background(), server.Client(), server.URL, "lab", Create{Name: "disk", CapacityGiB: 1, Format: "ISO", VolumeMode: mode})
			if err != nil || uid != "disk-id" {
				t.Fatal(uid, err)
			}
		})
	}
}

func TestUploadRejectsReplacedTargetBeforeTokenRequest(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != "GET" {
			t.Error("unexpected token request")
		}
		io.WriteString(w, `{"metadata":{"uid":"replacement"},"spec":{"source":{"upload":{}}},"status":{"phase":"UploadReady"}}`)
	}))
	defer api.Close()
	p := Proxy{}
	err := p.Stream(context.Background(), api.Client(), api.URL, "lab", "disk", "original", strings.NewReader("x"), 1)
	var status *kube.Error
	if !errors.As(err, &status) || status.Code != 409 {
		t.Fatal(err)
	}
}

func TestUploadCreationRequiresReturnedUID(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"apiVersion":"cdi.kubevirt.io/v1beta1","kind":"DataVolume","metadata":{"name":"disk"}}`)
	}))
	defer api.Close()
	uid, err := Start(context.Background(), api.Client(), api.URL, "lab", Create{Name: "disk", CapacityGiB: 1, Format: "QCOW2", VolumeMode: "Filesystem"})
	if uid != "" || !hasCode(err, 502) {
		t.Fatalf("creation without UID returned %q, %v", uid, err)
	}
}
