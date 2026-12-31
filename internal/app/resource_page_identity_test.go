package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

func TestApplicationTraceRowTypeIdentity(t *testing.T) {
	for _, tc := range []struct {
		name, fields string
		ok           bool
	}{
		{"omitted", "", true},
		{"expected", `,"kind":"Deployment","apiVersion":"apps/v1"`, true},
		{"empty kind", `,"kind":""`, false},
		{"null version", `,"apiVersion":null`, false},
		{"wrong version", `,"apiVersion":"apps/v1/extra"`, false},
		{"duplicate kind", `,"kind":"StatefulSet","kind":"Deployment"`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := []byte(`{"metadata":{"namespace":"lab","name":"web","uid":"web-uid","resourceVersion":"1"}` + tc.fields + "}")
			got, err := decodeTraceObject(body, "Deployment", "lab", "")
			if (err == nil) != tc.ok || tc.ok && (got.Kind != "Deployment" || got.APIVersion != "apps/v1") {
				t.Fatalf("trace: %+v, %v", got, err)
			}
		})
	}
}

func TestImageConsumerPageRejectsInvalidType(t *testing.T) {
	const image = "example.org/web:v1"
	for _, tc := range []struct {
		name, fields string
		valid        bool
	}{
		{"omitted", "", true},
		{"valid", `,"kind":"Deployment","apiVersion":"apps/v1"`, true},
		{"malformed", `,"kind":"Deployment","apiVersion":"apps/v1/extra"`, false},
		{"empty kind", `,"kind":""`, false},
		{"null version", `,"apiVersion":null`, false},
		{"duplicate namespace", `,"metadata":{"namespace":"lab","name":"web","uid":"web","resourceVersion":"1"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch req.URL.Path {
				case "/apis/apps/v1/namespaces/lab/deployments":
					fmt.Fprintf(w, `{"apiVersion":"apps/v1","kind":"DeploymentList","metadata":{"resourceVersion":"1"},"items":[{"metadata":{"namespace":"lab","name":"web","uid":"web","resourceVersion":"1"},"spec":{"template":{"spec":{"containers":[{"image":%q}]}}}%s}]}`, image, tc.fields)
				case "/api/v1/nodes":
					fmt.Fprint(w, `{"apiVersion":"v1","kind":"NodeList","metadata":{"resourceVersion":"1"},"items":[]}`)
				default:
					t.Errorf("unexpected path %s", req.URL.Path)
					http.NotFound(w, req)
				}
			}))
			defer h.Close()
			s := &Server{Cluster: &kube.Connection{Base: h.URL}}
			out := client.ImageResolution{Image: image, State: "complete"}
			s.imageObservations(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil), h.Client(), "lab", &out)
			if tc.valid {
				if len(out.Consumers) != 1 || out.Consumers[0] != "web" || out.State != "complete" {
					t.Fatal(out)
				}
			} else if len(out.Consumers) != 0 || out.State != "partial" || len(out.Warnings) != 1 {
				t.Fatal(out)
			}
		})
	}
}

func TestAutoscalerPageRejectsInvalidType(t *testing.T) {
	for _, tc := range []struct {
		fields string
		valid  bool
	}{
		{"", true},
		{`,"kind":"HorizontalPodAutoscaler","apiVersion":"autoscaling/v2"`, true},
		{`,"apiVersion":""`, false},
		{`,"kind":null`, false},
		{`,"kind":"Deployment","kind":"HorizontalPodAutoscaler"`, false},
	} {
		t.Run(tc.fields, func(t *testing.T) {
			h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch req.URL.Path {
				case "/apis/autoscaling/v2":
					fmt.Fprint(w, `{"groupVersion":"autoscaling/v2","resources":[{"name":"horizontalpodautoscalers","kind":"HorizontalPodAutoscaler","namespaced":true,"verbs":["list"]}]}`)
				case "/apis/autoscaling/v2/namespaces/lab/horizontalpodautoscalers":
					fmt.Fprintf(w, `{"apiVersion":"autoscaling/v2","kind":"HorizontalPodAutoscalerList","items":[{"metadata":{"name":"web","namespace":"lab","uid":"hpa","resourceVersion":"1"}%s}]}`, tc.fields)
				default:
					t.Errorf("unexpected path %s", req.URL.Path)
					http.NotFound(w, req)
				}
			}))
			defer h.Close()
			page := horizontalInventory(t.Context(), kube.NewClients(h.URL, h.Client()), "lab")
			if tc.valid {
				if page.state != "available" || len(page.items) != 1 || page.items[0].Name != "web" {
					t.Fatal(page)
				}
			} else if page.state == "available" || len(page.items) != 0 {
				t.Fatal(page)
			}
		})
	}
}
