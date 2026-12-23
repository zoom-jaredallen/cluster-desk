package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"clusterdesk.local/clusterdesk/internal/kube"
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const evidencePodsPage = `{"metadata":{"continue":"next+/="},"items":[`

func TestApplicationEvidencePages(t *testing.T) {
	f := applicationFixture(t)
	s := &Server{ClusterName: "fixture", ApplicationPolicyDir: t.TempDir()}
	f.approve(t, s.ApplicationPolicyDir)
	fallback := plannerUpstream(t, &plannerFlags{}, &atomic.Int32{}, nil)
	defer fallback.Close()
	first := evidencePodsPage + strings.Repeat(`{},`, 499) + `{}]}`
	for _, tc := range []struct {
		name, last, want string
		status           int
	}{
		{"missing items", `{"kind":"Status"}`, "unverified", 200},
		{"null items", `{"items":null}`, "unverified", 200},
		{"trailing bytes", `{"items":[]}x`, "unverified", 200},
		{"duplicate items", `{"items":[],"items":[]}`, "unverified", 200},
		{"null row", `{"items":[null]}`, "unverified", 200},
		{"501 pods", `{"items":[{"metadata":{"namespace":"other"},"spec":{"volumes":[{"persistentVolumeClaim":{"claimName":"library"}}]}}]}`, "eligible", 200},
		{"claim on page two", `{"items":[{"metadata":{"namespace":"media"},"spec":{"volumes":[{"persistentVolumeClaim":{"claimName":"library"}}]}}]}`, "blocked", 200},
		{"requests on page two", `{"items":[{"spec":{"nodeName":"node","containers":[{"resources":{"limits":{"cpu":"2"}}}]}}]}`, "blocked", 200},
		{"repeated", evidencePodsPage + `]}`, "unverified", 200},
		{"expired", `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"Expired","code":410,"metadata":{"continue":"replacement"}}`, "unverified", 410},
		{"denied", `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"Forbidden","code":403}`, "unverified", 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v1/pods" {
					fallback.Config.Handler.ServeHTTP(w, r)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Query().Get("limit") != "500" {
					t.Error("missing page size")
				}
				switch calls.Add(1) {
				case 1:
					fmt.Fprint(w, first)
				case 2:
					if r.URL.Query().Get("continue") != "next+/=" {
						t.Error("wrong continuation")
					}
					w.WriteHeader(tc.status)
					fmt.Fprint(w, tc.last)
				default:
					t.Error("unexpected retry")
					w.WriteHeader(400)
				}
			}))
			defer upstream.Close()
			p, err := s.prepareApplication(t.Context(), kube.NewClients(upstream.URL, upstream.Client()), f, "media", f.in)
			if err != nil {
				t.Fatal(err)
			}
			if got := p.assessment; calls.Load() != 2 || got.State != tc.want || (got.PlanDigest != "") != (tc.want == "eligible") {
				t.Errorf("calls=%d want %s got %s %v", calls.Load(), tc.want, got.State, got.Blockers)
			}
		})
	}
}

func TestApplicationEvidencePagesBounds(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		rows, end, wantCalls int
		cancel               bool
		want                 error
	}{
		{"exact pages", 0, 20, 20, false, nil},
		{"extra page", 0, 21, 20, false, errIncompleteEvidence},
		{"exact items", 500, 10, 10, false, nil},
		{"extra items", 500, 11, 10, false, errIncompleteEvidence},
		{"overfull", 501, 1, 1, false, errIncompleteEvidence},
		{"cancel between pages", 1, 2, 1, true, context.Canceled},
		{"cancel final", 1, 1, 1, true, context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			calls := 0
			page := &meta.PartialObjectMetadataList{Items: make([]meta.PartialObjectMetadata, tc.rows)}
			list := func(c context.Context, opts meta.ListOptions) (*meta.PartialObjectMetadataList, error) {
				if c != ctx || opts.Continue != page.Continue || opts.Limit != 500 {
					t.Fatal("lost caller or pagination state")
				}
				calls++
				page.Continue = fmt.Sprint(calls)
				if calls == tc.end {
					page.Continue = ""
				}
				return page, nil
			}
			err := evidencePages(ctx, list, func(l *meta.PartialObjectMetadataList) []meta.PartialObjectMetadata { return l.Items }, func(_ []meta.PartialObjectMetadata) {
				if tc.cancel {
					cancel()
				}
			})
			if !errors.Is(err, tc.want) || calls != tc.wantCalls {
				t.Fatalf("calls=%d err=%v", calls, err)
			}
		})
	}
}

const evidenceNodes = `{"items":[{"metadata":{"name":"node"},"status":{"conditions":[{"type":"Ready","status":"True"}],"nodeInfo":{"architecture":"arm64","operatingSystem":"linux"},"allocatable":{"pods":"1000"}}}]}`

func TestApplicationEvidencePagesNodesAndQuota(t *testing.T) {
	const scope = "/api/v1/namespaces/media/"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/pods" {
			fmt.Fprint(w, `{"items":[]}`)
			return
		}
		if r.URL.Query().Get("continue") == "" {
			fmt.Fprint(w, `{"metadata":{"continue":"next"},"items":[]}`)
			return
		}
		switch r.URL.Path {
		case "/api/v1/nodes":
			fmt.Fprint(w, evidenceNodes)
		case scope + "limitranges":
			fmt.Fprint(w, `{"items":[]}`)
		case scope + "resourcequotas":
			fmt.Fprint(w, `{"items":[{"metadata":{"uid":"quota","resourceVersion":"2"},"spec":{"hard":{"pods":"1"}},"status":{"hard":{"pods":"1"},"used":{"pods":"1"}}}]}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(400)
		}
	}))
	defer upstream.Close()
	api, err := kube.NewClients(upstream.URL, upstream.Client()).CoreV1()
	if err != nil {
		t.Fatal(err)
	}
	if got := applicationPlacementEvidence(t.Context(), api, "media", nil, nil, core.Pod{}, 1); got.State != a.Satisfied {
		t.Error(got)
	}
	if got := applicationQuotaEvidence(t.Context(), api, "media", core.Pod{}, 1); got.State != a.Incompatible || got.Identity != a.Digest([]string{"quota/2"}) {
		t.Error(got)
	}
}

type evidenceTransport func(*http.Request) (*http.Response, error)

func (f evidenceTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func BenchmarkApplicationEvidencePages(b *testing.B) {
	benchmarkPlacement(b, `{"spec":{"nodeName":"node","containers":[{"name":"app"}]}}`)
}

func BenchmarkApplicationEvidenceHeavy(b *testing.B) {
	env := make([]string, 32)
	for i := range env {
		env[i] = fmt.Sprintf(`{"name":"VAR%d","value":"synthetic"}`, i)
	}
	benchmarkPlacement(b, `{"metadata":{"annotations":{"lab.example/note":"`+strings.Repeat("x", 4096)+`"}},"spec":{"nodeName":"node","containers":[{"name":"app","env":[`+strings.Join(env, ",")+`]}]}}`)
}

func benchmarkPlacement(b *testing.B, row string) {
	for _, count := range []int{500, 501} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			first := `{"items":[`
			lists := 2
			if count > 500 {
				first = evidencePodsPage
				lists++
			}
			first += strings.Repeat(row+",", 499) + row + `]}`
			calls := 0
			transport := evidenceTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				data := first
				if r.URL.Path == "/api/v1/nodes" {
					data = evidenceNodes
				} else if r.URL.Query().Get("continue") != "" {
					data = `{"items":[` + row + `]}`
				}
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(data))}, nil
			})
			api, err := kube.NewClients("https://fixture.invalid", &http.Client{Transport: transport}).CoreV1()
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				if got := applicationPlacementEvidence(b.Context(), api, "media", nil, nil, core.Pod{}, 1); got.State != a.Satisfied {
					b.Fatal(got)
				}
			}
			if calls != b.N*lists {
				b.Fatalf("got %d requests", calls)
			}
			b.ReportMetric(float64(calls)/float64(b.N), "lists/op")
		})
	}
}

func TestPlacementPodProjection(t *testing.T) {
	page, err := decodePlacementPods(t.Context(), strings.NewReader(`{"kind":"PodList","apiVersion":"v1","items":[{
 "metadata":{"namespace":"media","annotations":{"unused":"ignored"}},
 "spec":{"nodeName":"pi","resources":{"requests":{"cpu":"1"}},"overhead":{"memory":"2Mi"},
 "containers":[{"env":[{"name":"UNUSED","value":"ignored"}],"resources":{"limits":{"cpu":"2"}}}],
 "initContainers":[{"restartPolicy":"Always","resources":{"requests":{"cpu":"100m"}}}],
 "volumes":[{"persistentVolumeClaim":{"claimName":"library"}}]},"status":{"phase":"Running"}
 }],"metadata":{"continue":"next"}}`))
	if err != nil || page.Continue != "next" || len(page.Items) != 1 {
		t.Fatal(err)
	}
	p := page.Items[0].pod()
	if p.Namespace != "media" || p.Spec.NodeName != "pi" || p.Status.Phase != core.PodRunning ||
		p.Spec.Resources.Requests.Cpu().MilliValue() != 1000 || p.Spec.Overhead.Memory().Value() != 2<<20 ||
		p.Spec.Containers[0].Resources.Limits.Cpu().MilliValue() != 2000 ||
		p.Spec.InitContainers[0].Resources.Requests.Cpu().MilliValue() != 100 ||
		*p.Spec.InitContainers[0].RestartPolicy != core.ContainerRestartPolicyAlways ||
		p.Spec.Volumes[0].PersistentVolumeClaim.ClaimName != "library" || p.Annotations != nil || p.Spec.Containers[0].Env != nil {
		t.Fatal("incorrect scheduling projection")
	}
}
