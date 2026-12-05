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
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
)

func logbookFixture(s *Server) http.Handler {
	mux := http.NewServeMux()
	s.registerLogbook(func(pattern string, write bool, f func(http.ResponseWriter, *http.Request, *http.Client) error) {
		if write {
			panic("Logbook must use read authorization")
		}
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if err := f(w, r, s.Cluster.Client(s.Sessions.Token(r))); err != nil {
				fail(w, err)
			}
		})
	})
	return mux
}

func logbookRequest(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer caller")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func logbookTestPod(name, uid string) string {
	return fmt.Sprintf(`{"apiVersion":"v1","kind":"Pod","metadata":{"name":%q,"namespace":"lab","uid":%q,"resourceVersion":"1","annotations":{"note":"private inventory"}},"spec":{"containers":[{"name":"worker"},{"name":"sidecar"}],"initContainers":[{"name":"setup"}],"ephemeralContainers":[{"name":"debug"}]}}`, name, uid)
}

func TestLogbookTargetsKeepCallerAndProjectPodIdentity(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer caller" || r.URL.Path != "/api/v1/namespaces/lab/pods" || r.URL.Query().Get("limit") != "100" {
			t.Errorf("unexpected upstream request to %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"apiVersion":"v1","kind":"PodList","items":[%s]}`, logbookTestPod("runner", "original"))
	}))
	defer upstream.Close()
	s := &Server{Mode: "cluster", Cluster: &kube.Connection{Base: upstream.URL, Transport: upstream.Client().Transport}}
	w := logbookRequest(logbookFixture(s), "GET", "/api/v1/logbook/targets?namespace=lab", "")
	body := w.Body.String()
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(body, "private inventory") {
		t.Fatalf("targets status %d body %s", w.Code, body)
	}
	for _, val := range []string{`"uid":"original"`, `"worker"`, `"sidecar"`, `"setup"`, `"debug"`, `"archive":"denied"`} {
		if !strings.Contains(body, val) {
			t.Fatalf("missing %s in %s", val, body)
		}
	}
}

func TestLogbookMergesPreviousLogsAndDropsLinesForReplacedPod(t *testing.T) {
	var podChecks atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer caller" {
			t.Error("caller identity not forwarded to Kubernetes")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/namespaces/lab/pods/runner":
			fmt.Fprint(w, logbookTestPod("runner", "stable"))
		case "/api/v1/namespaces/lab/pods/replaced":
			uid := "original"
			if podChecks.Add(1) > 1 {
				uid = "replacement"
			}
			fmt.Fprint(w, logbookTestPod("replaced", uid))
		case "/api/v1/namespaces/lab/pods/runner/log", "/api/v1/namespaces/lab/pods/replaced/log":
			q := r.URL.Query()
			if q.Get("previous") != "true" || q.Get("timestamps") != "true" || q.Get("follow") == "true" || q.Get("tailLines") == "" || q.Get("limitBytes") == "" || strings.Contains(r.URL.String(), "marker") {
				t.Errorf("unexpected PodLogOptions at %s", r.URL.Path)
			}
			switch {
			case strings.Contains(r.URL.Path, "replaced"):
				fmt.Fprintln(w, "2026-12-01T00:00:00Z marker replacement private")
			case q.Get("container") == "worker":
				fmt.Fprintln(w, "2026-12-01T00:00:01.5Z marker first password=private-value")
				fmt.Fprintln(w, "2026-12-01T00:00:02Z ignored because no literal")
			case q.Get("container") == "sidecar":
				fmt.Fprintln(w, "2026-12-01T00:00:01.09Z marker earlier")
			default:
				t.Error("unexpected stream")
			}
		case "/api/v1/namespaces/lab/pods/denied":
			http.Error(w, "private upstream failure", 403)
		default:
			t.Errorf("unexpected upstream path %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer upstream.Close()
	s := &Server{Mode: "cluster", Cluster: &kube.Connection{Base: upstream.URL, Transport: upstream.Client().Transport}}
	w := logbookRequest(logbookFixture(s), "POST", "/api/v1/logbook/search", `{"namespace":"lab","source":"pods","previous":true,"text":"marker","targets":[{"namespace":"lab","pod":"runner","uid":"stable","container":"worker"},{"namespace":"lab","pod":"runner","uid":"stable","container":"sidecar"},{"namespace":"lab","pod":"replaced","uid":"original","container":"worker"},{"namespace":"lab","pod":"denied","uid":"any","container":"worker"}]}`)
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("search status %d body %s", w.Code, w.Body)
	}
	var out struct {
		State   string
		Lines   []struct{ Pod, Container, Text string }
		Streams []struct{ Pod, State string }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.State != "partial" || len(out.Lines) != 2 || out.Lines[0].Container != "sidecar" || out.Lines[1].Container != "worker" || !strings.Contains(out.Lines[1].Text, "[redacted]") {
		t.Fatalf("unexpected result %v", out)
	}
	for _, value := range []string{"private", "no literal"} {
		if strings.Contains(w.Body.String(), value) {
			t.Fatalf("response exposed %q", value)
		}
	}
	states := map[string]string{}
	for _, stream := range out.Streams {
		if stream.State != "available" {
			states[stream.Pod] = stream.State
		}
	}
	if states["replaced"] != "stale" || states["denied"] != "denied" {
		t.Fatalf("unexpected stream states %v", states)
	}
}

func TestLogbookScopeAndRolesFailBeforeAnyUpstreamRequest(t *testing.T) {
	t.Setenv("CLUSTERDESK_LOKI_URL", "http://127.0.0.1:1")
	for _, c := range []struct {
		mode, role, path, body string
		status                 int
	}{
		{"proxy-viewer", "viewer", "/api/v1/logbook/targets", "", 403},
		{"managed", "operator", "/api/v1/logbook/targets?namespace=lab", "", 403},
		{"managed", "administrator", "/api/v1/logbook/targets?namespace=other", "", 403},
		{"cluster", "", "/api/v1/logbook/search", `{"namespace":"lab","source":"archive","range":"1h"}`, 403},
		{"managed", "administrator", "/api/v1/logbook/search", `{"namespace":"lab","source":"archive","range":"1h"}`, 403},
		{"cluster", "", "/api/v1/logbook/search", `{"namespace":"lab","source":"pods","targets":[{"namespace":"other","pod":"runner","uid":"stable","container":"worker"}]}`, 400},
		{"cluster", "", "/api/v1/logbook/search", `{"namespace":"lab","source":"pods","targets":[{"namespace":"lab","pod":"runner","uid":"stable","container":"../other"}]}`, 400},
		{"local", "", "/api/v1/logbook/search", `{"namespace":"lab","source":"archive","range":"1h","query":"{namespace=~\".*\"}"}`, 400},
	} {
		t.Run(c.mode+"/"+c.role+"/"+c.path+"/"+c.body, func(t *testing.T) {
			s := &Server{Mode: c.mode, Writes: true, Managed: &Managed{namespaces: []string{"lab"}}, Cluster: &kube.Connection{Base: "http://127.0.0.1:1"}}
			method := "GET"
			if c.body != "" {
				method = "POST"
			}
			r := httptest.NewRequest(method, c.path, strings.NewReader(c.body))
			r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{role: c.role}))
			w := httptest.NewRecorder()
			logbookFixture(s).ServeHTTP(w, r)
			if w.Code != c.status {
				t.Fatalf("status %d body %s", w.Code, w.Body)
			}
		})
	}
}

func TestLogbookLokiUsesFixedLiteralPostAndRejectsRedirect(t *testing.T) {
	var rogueCalls atomic.Int32
	rogue := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rogueCalls.Add(1)
	}))
	defer rogue.Close()
	payload := "needle\"} |~ \"oops\\literal"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.RequestURI() != "/loki/api/v1/query_range" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("X-Scope-OrgID") != "" {
			t.Error("unexpected Loki request metadata")
		}
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		query := r.PostForm.Get("query")
		if strings.Contains(query, "redirect") {
			http.Redirect(w, r, rogue.URL, http.StatusTemporaryRedirect)
			return
		}
		if query != `{namespace="lab",pod="runner",container="worker"} |= "needle\"} |~ \"oops\\literal"` || r.PostForm.Get("limit") != "300" || r.PostForm.Get("direction") != "backward" {
			t.Error("unexpected Loki query or limits")
		}
		start, end := r.PostForm.Get("start"), r.PostForm.Get("end")
		startTime, err1 := time.Parse(time.RFC3339Nano, start)
		endTime, err2 := time.Parse(time.RFC3339Nano, end)
		if err1 != nil || err2 != nil || endTime.Sub(startTime) != time.Hour {
			t.Error("unexpected Loki range")
			w.WriteHeader(400)
			return
		}
		fmt.Fprintf(w, `{"status":"success","data":{"resultType":"streams","result":[{"stream":{"namespace":"lab","pod":"runner","container":"worker","private":"internal"},"values":[["%d",%q]]},{"stream":{"namespace":"other","pod":"runner","container":"worker"},"values":[["%d","private cross namespace"]]}]}}`, endTime.Add(-time.Second).UnixNano(), payload+" token=private-token", endTime.UnixNano())
	}))
	defer upstream.Close()
	t.Setenv("CLUSTERDESK_LOKI_URL", upstream.URL)
	s := &Server{Mode: "local", Cluster: &kube.Connection{Base: "http://127.0.0.1:1"}}
	h := logbookFixture(s)
	for _, tc := range []struct{ text, expected string }{{payload, "partial"}, {"redirect", "unavailable"}} {
		body, _ := json.Marshal(map[string]string{"namespace": "lab", "source": "archive", "range": "1h", "pod": "runner", "container": "worker", "text": tc.text})
		w := logbookRequest(h, "POST", "/api/v1/logbook/search", string(body))
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"state":"`+tc.expected+`"`) || strings.Contains(w.Body.String(), "private") || tc.expected == "partial" && !strings.Contains(w.Body.String(), "[redacted]") {
			t.Fatalf("search status %d body %s", w.Code, w.Body)
		}
	}
	if rogueCalls.Load() != 0 {
		t.Fatal("Loki redirect was followed")
	}
}

func TestLogbookArchiveAuthorizationWithReadOnlyAdministrator(t *testing.T) {
	t.Setenv("CLUSTERDESK_LOKI_URL", "http://127.0.0.1:1")
	s := &Server{Mode: "managed", Managed: &Managed{allAdmins: true}, Cluster: &kube.Connection{Base: "http://127.0.0.1:1"}}
	r := httptest.NewRequest("GET", "/api/v1/logbook/targets?namespace=lab", nil)
	r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{role: "administrator"}))
	w := httptest.NewRecorder()
	logbookFixture(s).ServeHTTP(w, r)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"state":"denied"`) || !strings.Contains(w.Body.String(), `"archive":"available"`) {
		t.Fatalf("targets status %d body %s", w.Code, w.Body)
	}
}

func TestLogbookRejectsOversizedArchiveResponse(t *testing.T) {
	loki := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, strings.Repeat("x", (1<<20)+1))
	}))
	defer loki.Close()
	t.Setenv("CLUSTERDESK_LOKI_URL", loki.URL)
	s := &Server{Mode: "local", Cluster: &kube.Connection{Base: "http://127.0.0.1:1"}}
	w := logbookRequest(logbookFixture(s), "POST", "/api/v1/logbook/search", `{"namespace":"lab","source":"archive","range":"1h"}`)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"state":"unavailable"`) || !strings.Contains(w.Body.String(), `"truncated":true`) || w.Body.Len() > 256 {
		t.Fatalf("search status %d body length %d", w.Code, w.Body.Len())
	}
}
