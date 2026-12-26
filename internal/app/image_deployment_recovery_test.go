package app

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	apps "k8s.io/api/apps/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Intercept individual Kubernetes responses while retaining the normal
// receipt store and real SDK transport for every other request.
func imageIntercept(f *imageTestCluster, intercept func(*http.Request) (*http.Response, error)) {
	mux := http.NewServeMux()
	h := &http.Client{Transport: workloadTransport(intercept)}
	f.server.registerImageDeployments(func(pattern string, _ bool, handler func(http.ResponseWriter, *http.Request, *http.Client) error) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if err := handler(w, r, h); err != nil {
				fail(w, err)
			}
		})
	})
	f.handler = mux
}
func imageJSON(raw string) (*http.Response, error) {
	w := httptest.NewRecorder()
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprint(w, raw)
	return w.Result(), nil
}
func imageReady(f *imageTestCluster) {
	f.dep.Status = apps.DeploymentStatus{ObservedGeneration: 1, ReadyReplicas: 2, AvailableReplicas: 2, UpdatedReplicas: 2, Replicas: 2}
}

func TestImageDeploymentRecoveredUID(t *testing.T) {
	f := imageFixture(t)
	in := imageTestInput()
	f.drop = "/deployments"
	lost := false
	imageIntercept(f, func(r *http.Request) (*http.Response, error) {
		if !lost && f.dep != nil && strings.HasSuffix(r.URL.Path, "/deployments/demo") {
			lost = true
			return nil, errors.New("readback interrupted")
		}
		return f.RoundTrip(r)
	})
	if out := f.call("apply", f.review(in), 200); out.State != "uncertain" {
		t.Fatalf("%+v", out)
	}
	if out := f.call("status", in, 200); out.DeploymentUID != "deployment1" {
		t.Fatalf("%+v", out)
	}
	f.register()
	f.dep.UID = "other"
	f.call("status", in, 409)
	in.Action = "delete"
	f.call("review", in, 409)
}

func TestImageDeploymentDanglingIngress(t *testing.T) {
	for name, spec := range map[string]string{
		"default": `{"defaultBackend":{"service":{"name":"demo","port":{"number":80}}}}`,
		"path":    `{"rules":[{"http":{"paths":[{"path":"/","backend":{"service":{"name":"demo","port":{"number":80}}}}]}}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			f := imageFixture(t)
			in := imageTestInput()
			f.call("apply", f.review(in), 200)
			imageReady(f)
			in.Action = "resume"
			active := false
			imageIntercept(f, func(r *http.Request) (*http.Response, error) {
				if active && strings.HasSuffix(r.URL.Path, "/ingresses") {
					return imageJSON(`{"items":[{"metadata":{"name":"public","namespace":"lab","uid":"ing1","resourceVersion":"1"},"spec":` + spec + `}]}`)
				}
				return f.RoundTrip(r)
			})
			confirm := f.review(in)
			active = true
			f.call("apply", confirm, 409)
			f.call("review", in, 409)
			if len(f.writes) != 1 || f.svc != nil {
				t.Fatal("unreviewed public route")
			}
		})
	}
}

func TestImageDeploymentOwnedClaim(t *testing.T) {
	for _, owner := range []string{
		`{"kind":"Deployment","name":"demo","uid":"deployment1","apiVersion":"apps/v1"}`,
		`{"kind":"ReplicaSet","name":"demo-child","uid":"child1","apiVersion":"apps/v1"}`,
		`{"kind":"Pod","name":"demo-pod","uid":"pod1","apiVersion":"v1"}`,
	} {
		f := imageFixture(t)
		in := imageTestInput()
		f.call("apply", f.review(in), 200)
		in.Action = "delete"
		active := false
		imageIntercept(f, func(r *http.Request) (*http.Response, error) {
			if active && strings.HasSuffix(r.URL.Path, "/persistentvolumeclaims/data") {
				return imageJSON(`{"metadata":{"name":"data","namespace":"lab","uid":"pv1","resourceVersion":"2","ownerReferences":[` + owner + `]},"spec":{"accessModes":["ReadWriteMany"],"volumeName":"volume"},"status":{"phase":"Bound"}}`)
			}
			return f.RoundTrip(r)
		})
		confirm := f.review(in)
		active = true
		f.call("apply", confirm, 409)
		f.call("review", in, 409)
		if len(f.writes) != 1 || f.dep == nil {
			t.Fatal("destructive cascade")
		}
	}

}

func TestImageDeploymentFinalizers(t *testing.T) {
	for _, action := range []string{"withdraw", "delete"} {
		t.Run(action, func(t *testing.T) {
			f := imageFixture(t)
			in := imageTestInput()
			f.call("apply", f.review(in), 200)
			imageReady(f)
			if action == "withdraw" {
				in.Action = "resume"
				f.call("apply", f.review(in), 200)
			}
			in.Action = action
			imageIntercept(f, func(r *http.Request) (*http.Response, error) {
				dep, svc := f.dep, f.svc
				response, err := f.RoundTrip(r)
				if r.Method == "DELETE" && (dep != nil && f.dep == nil || svc != nil && f.svc == nil) {
					f.dep, f.svc = dep, svc
					m := &dep.ObjectMeta
					if action == "withdraw" {
						m = &svc.ObjectMeta
					}
					now := meta.Now()
					m.DeletionTimestamp = &now
					m.Finalizers = []string{"lab.example/hold"}
				}
				return response, err
			})
			confirm := f.review(in)
			writes := len(f.writes)
			for _, op := range []string{"apply", "status", "apply"} {
				if out := f.call(op, confirm, 200); out.State != "pending" || out.NextAction != "refresh" {
					t.Fatalf("%+v", out)
				}
			}
			f.call("review", in, 409)
			if len(f.writes) != writes+1 {
				t.Fatal("repeated delete")
			}
			if action == "withdraw" {
				f.svc = nil
			} else {
				f.dep = nil
			}
			if out := f.call("status", in, 200); out.State != "verified" {
				t.Fatalf("%+v", out)
			}
		})
	}
}

func TestImageDeploymentVolumeConstraints(t *testing.T) {
	for _, scenario := range []string{"topology", "exclusive"} {
		t.Run(scenario, func(t *testing.T) {
			f := imageFixture(t)
			in := imageTestInput()
			in.Draft.Replicas = 1
			in.Draft.Architecture = "amd64"
			imageIntercept(f, func(r *http.Request) (*http.Response, error) {
				if scenario == "topology" && strings.HasSuffix(r.URL.Path, "/persistentvolumes/volume") {
					return imageJSON(`{"metadata":{"name":"volume","uid":"disk1","resourceVersion":"1"},"spec":{"claimRef":{"name":"data","namespace":"lab","uid":"pv1"},"nodeAffinity":{"required":{"nodeSelectorTerms":[{"matchExpressions":[{"key":"kubernetes.io/arch","operator":"In","values":["arm64"]}]}]}}},"status":{"phase":"Bound"}}`)
				}
				if scenario == "exclusive" {
					if strings.HasSuffix(r.URL.Path, "/persistentvolumeclaims/data") {
						return imageJSON(`{"metadata":{"name":"data","namespace":"lab","uid":"pv1","resourceVersion":"1"},"spec":{"accessModes":["ReadWriteOncePod"],"volumeName":"volume"},"status":{"phase":"Bound"}}`)
					}
					if strings.HasSuffix(r.URL.Path, "/pods") {
						return imageJSON(`{"items":[{"metadata":{"namespace":"lab","name":"busy","uid":"busy1","resourceVersion":"1"},"spec":{"volumes":[{"name":"mydata","persistentVolumeClaim":{"claimName":"data"}}]},"status":{"phase":"Running"}}]}`)
					}
				}
				return f.RoundTrip(r)
			})
			f.call("review", in, 409)
			if len(f.writes) != 0 {
				t.Fatal("unexpected create")
			}
		})
	}
}

func TestImageDeploymentRecoveredServiceUID(t *testing.T) {
	f := imageFixture(t)
	in := imageTestInput()
	f.call("apply", f.review(in), 200)
	imageReady(f)
	in.Action = "resume"
	f.drop = "/services"
	lost := false
	imageIntercept(f, func(r *http.Request) (*http.Response, error) {
		if !lost && f.svc != nil && strings.HasSuffix(r.URL.Path, "/services/demo") {
			lost = true
			return nil, errors.New("readback interrupted")
		}
		return f.RoundTrip(r)
	})
	if out := f.call("apply", f.review(in), 200); out.State != "uncertain" {
		t.Fatalf("%+v", out)
	}
	if out := f.call("status", in, 200); out.ServiceUID != "service1" {
		t.Fatalf("%+v", out)
	}
	f.register()
	f.svc.UID = "other"
	in.Action = "withdraw"
	f.call("review", in, 409)
}

func TestImageDeploymentIncompleteIngressList(t *testing.T) {
	f := imageFixture(t)
	in := imageTestInput()
	imageIntercept(f, func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/ingresses") {
			return imageJSON(`{"items":null}`)
		}
		return f.RoundTrip(r)
	})
	f.call("review", in, 502)
	if len(f.writes) != 0 {
		t.Fatal("review attempted a write")
	}
}
