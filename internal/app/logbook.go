package app

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
)

const (
	logbookStreams        = 8
	logbookStreamWorkers  = 4
	logbookStreamBytes    = 64 << 10
	logbookTailLines      = 200
	logbookEntries        = 300
	logbookDisplayBytes   = 256 << 10
	logbookMaxLineBytes   = 8 << 10
	logbookRequestTimeout = 12 * time.Second
	logbookTimestamp      = "2006-01-02T15:04:05.000000000Z"
)

func (s *Server) registerLogbook(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	loki := newLogbookLoki(os.Getenv("CLUSTERDESK_LOKI_URL"))
	slots := make(chan struct{}, 4)
	bounded := func(read func(http.ResponseWriter, *http.Request, *http.Client) error) func(http.ResponseWriter, *http.Request, *http.Client) error {
		return func(w http.ResponseWriter, r *http.Request, h *http.Client) error {
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			default:
				return kube.E(429, "Log request capacity reached. Try again shortly.")
			}
			return read(w, r, h)
		}
	}
	route("GET /api/v1/logbook/targets", false, bounded(func(w http.ResponseWriter, r *http.Request, h *http.Client) error {
		return s.logbookTargets(w, r, h, loki)
	}))
	route("POST /api/v1/logbook/search", false, bounded(func(w http.ResponseWriter, r *http.Request, h *http.Client) error {
		return s.logbookSearch(w, r, h, loki)
	}))
}

func (s *Server) logbookPodAccess(r *http.Request, namespace string) (diagnosticAccess, error) {
	access, err := s.operationsAccess(r, namespace)
	if err != nil || s.Mode != "managed" {
		return access, err
	}
	if !s.writable(r) || s.principal(r).role != "administrator" {
		return access, kube.E(403, "Managed Pod logs require namespace administration access.")
	}
	return access, nil
}

func logbookUID(uid string) bool {
	return uid != "" && len(uid) <= 128 && !strings.ContainsFunc(uid, func(r rune) bool {
		return unicode.IsControl(r) || unicode.IsSpace(r)
	})
}

func (s *Server) logbookTargets(w http.ResponseWriter, r *http.Request, h *http.Client, loki logbookLoki) error {
	q := r.URL.Query()
	namespace, pod, uid := q.Get("namespace"), q.Get("pod"), q.Get("uid")
	if pod == "" && uid != "" || pod != "" && (namespace == "" || !kube.Name(pod) || !logbookUID(uid)) {
		return kube.E(400, "A Pod selection requires its namespace, name and UID.")
	}
	access, err := s.logbookPodAccess(r, namespace)
	out := client.LogbookTargets{Pods: []client.LogbookPod{}, Archive: s.logbookArchiveState(r, loki)}
	if err != nil {
		if len(access.scopes) == 0 || out.Archive == "denied" {
			return err
		}
		out.State = "denied"
		return diagnosticOutput(r.Context(), w, out)
	}
	api, err := kube.NewClients(s.Cluster.Base, h).CoreV1()
	if err != nil {
		return kube.E(502, "Could not open the Pod inventory.")
	}
	ctx, cancel := context.WithTimeout(r.Context(), logbookRequestTimeout)
	defer cancel()
	if pod != "" {
		current, state := logbookPodIdentity(ctx, api.Pods(namespace), namespace, pod, uid)
		out.State = state
		if current != nil {
			out.Pods = append(out.Pods, logbookProject(current))
		}
	} else {
		read := diagnosticPodList(ctx, api, access, fields.Everything(), func(p *core.Pod) bool {
			return kube.Name(p.Name) && logbookUID(string(p.UID))
		}, func(pods []core.Pod) []client.LogbookPod {
			items := make([]client.LogbookPod, 0, len(pods))
			for i := range pods {
				items = append(items, logbookProject(&pods[i]))
			}
			return items
		})
		out.Pods, out.State = read.items, read.state
		if len(out.Pods) == 0 && out.State == "available" {
			out.State = "empty"
		}
		slices.SortFunc(out.Pods, func(a, b client.LogbookPod) int {
			return cmp.Or(strings.Compare(a.Namespace, b.Namespace), strings.Compare(a.Pod, b.Pod))
		})
	}
	return diagnosticOutput(r.Context(), w, out)
}

func logbookProject(p *core.Pod) client.LogbookPod {
	pod := client.LogbookPod{Namespace: p.Namespace, Pod: p.Name, UID: string(p.UID), Containers: []string{}}
	for _, c := range p.Spec.Containers {
		if kube.Label(c.Name) {
			pod.Containers = append(pod.Containers, c.Name)
		}
	}
	for _, c := range p.Spec.InitContainers {
		if kube.Label(c.Name) {
			pod.Containers = append(pod.Containers, c.Name)
		}
	}
	for _, c := range p.Spec.EphemeralContainers {
		if kube.Label(c.Name) {
			pod.Containers = append(pod.Containers, c.Name)
		}
	}
	return pod
}

func logbookPodIdentity(ctx context.Context, pods coreclient.PodInterface, namespace, name, uid string) (*core.Pod, string) {
	current, err := pods.Get(ctx, name, meta.GetOptions{})
	if err != nil {
		state := storageReadState(err, false)
		if state == "missing" {
			state = "stale"
		}
		return nil, state
	}
	if !diagnosticIdentity(current, namespace, name) {
		return nil, "unavailable"
	}
	if string(current.UID) != uid {
		return nil, "stale"
	}
	return current, "available"
}

func (s *Server) logbookSearch(w http.ResponseWriter, r *http.Request, h *http.Client, loki logbookLoki) error {
	var in client.LogbookSearchRequest
	if r.URL.RawQuery != "" {
		return kube.E(400, "Send log search criteria in the request body.")
	}
	if err := decodeLimit(w, r, &in, 8<<10); err != nil {
		return err
	}
	if len(in.Text) > 256 || strings.ContainsFunc(in.Text, unicode.IsControl) {
		return kube.E(400, "Enter up to 256 bytes of single-line search text.")
	}

	ctx, cancel := context.WithTimeout(r.Context(), logbookRequestTimeout)
	defer cancel()
	now := time.Now().UTC()
	out := client.LogbookResult{
		ObservedAt: now.Format(logbookTimestamp),
		Lines:      []client.LogbookLine{},
		Streams:    []client.LogbookStream{},
	}
	switch in.Source {
	case "pods":
		if err := s.logbookKubernetes(ctx, r, h, in, &out); err != nil {
			return err
		}
	case "archive":
		if err := s.logbookArchive(ctx, r, loki, in, now, &out); err != nil {
			return err
		}
	default:
		return kube.E(400, "Select a log source.")
	}
	logbookLimitResult(&out)
	return diagnosticOutput(r.Context(), w, out)
}

func (s *Server) logbookKubernetes(ctx context.Context, r *http.Request, h *http.Client, in client.LogbookSearchRequest, out *client.LogbookResult) error {
	if _, err := s.logbookPodAccess(r, in.Namespace); err != nil {
		return err
	}
	if len(in.Targets) == 0 || len(in.Targets) > logbookStreams || in.Range != "" || in.Pod != "" || in.Container != "" {
		return kube.E(400, "Select between one and eight Pod streams.")
	}
	type streamKey struct{ namespace, pod, container string }
	seen := make(map[streamKey]bool, len(in.Targets))
	type result struct {
		lines     []client.LogbookLine
		truncated bool
	}
	parts := make([]result, len(in.Targets))
	out.Streams = make([]client.LogbookStream, len(in.Targets))
	work := make(chan int, len(in.Targets))
	for i, target := range in.Targets {
		key := streamKey{target.Namespace, target.Pod, target.Container}
		if !kube.Label(target.Namespace) || !kube.Name(target.Pod) || !kube.Label(target.Container) || !logbookUID(target.UID) ||
			in.Namespace != "" && target.Namespace != in.Namespace || seen[key] {
			return kube.E(400, "Invalid, duplicate or out-of-scope Pod stream.")
		}
		seen[key] = true
		stream := &out.Streams[i]
		stream.Namespace, stream.Pod, stream.Container = target.Namespace, target.Pod, target.Container
		if _, err := s.logbookPodAccess(r, target.Namespace); err != nil {
			stream.State = "denied"
		} else {
			work <- i
		}
	}
	close(work)
	api, err := kube.NewClients(s.Cluster.Base, h).CoreV1()
	if err != nil {
		return kube.E(502, "Could not open the Pod log API.")
	}
	var wg sync.WaitGroup
	for range min(len(work), logbookStreamWorkers) {
		wg.Go(func() {
			for i := range work {
				target := in.Targets[i]
				lines, truncated, state := logbookReadStream(ctx, api.Pods(target.Namespace), target, in.Previous != nil && *in.Previous, in.Text)
				parts[i] = result{lines, truncated}
				out.Streams[i].State = state
			}
		})
	}
	wg.Wait()
	for _, part := range parts {
		out.Lines = append(out.Lines, part.lines...)
		out.Truncated = out.Truncated || part.truncated
	}
	out.State = logbookStreamState(out.Streams, len(out.Lines))
	return nil
}

func logbookReadStream(parent context.Context, pods coreclient.PodInterface, target client.LogbookTarget, previous bool, text string) ([]client.LogbookLine, bool, string) {
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	current, state := logbookPodIdentity(ctx, pods, target.Namespace, target.Pod, target.UID)
	if current == nil {
		return nil, false, state
	}
	if !slices.Contains(logbookProject(current).Containers, target.Container) {
		return nil, false, "missing"
	}
	tail, limit := int64(logbookTailLines), int64(logbookStreamBytes)
	stream, err := pods.GetLogs(target.Pod, &core.PodLogOptions{
		Container: target.Container, Previous: previous, Timestamps: true, TailLines: &tail, LimitBytes: &limit,
	}).MaxRetries(0).Stream(ctx)
	if err != nil {
		var status *kube.Error
		if errors.As(kube.SDKError(err), &status) && status.Code == http.StatusBadRequest {
			return nil, false, "missing"
		}
		return nil, false, storageReadState(err, false)
	}
	raw, err := io.ReadAll(io.LimitReader(stream, logbookStreamBytes+1))
	stream.Close()
	if err != nil {
		return nil, false, "unavailable"
	}
	// The log API only addresses a name. Discard its result if identity or
	// authorization changes between the preflight and the completed read.
	if current, state = logbookPodIdentity(ctx, pods, target.Namespace, target.Pod, target.UID); current == nil {
		return nil, false, state
	}
	return logbookParseStream(raw, target, text)
}

func logbookParseStream(raw []byte, target client.LogbookTarget, text string) ([]client.LogbookLine, bool, string) {
	if len(raw) == 0 {
		return nil, false, "empty"
	}
	truncated := len(raw) >= logbookStreamBytes
	state := "available"
	if truncated {
		state = "partial"
		raw = raw[:logbookStreamBytes]
		if last := bytes.LastIndexByte(raw, '\n'); last >= 0 {
			raw = raw[:last+1]
		} else {
			raw = nil
		}
	}
	var redactor logbookRedactor
	var lines []client.LogbookLine
	for i, rawLine := range bytes.Split(bytes.TrimSuffix(raw, []byte{'\n'}), []byte{'\n'}) {
		if i >= logbookTailLines {
			return lines, true, "partial"
		}
		timestamp, message, ok := strings.Cut(strings.TrimSuffix(string(rawLine), "\r"), " ")
		stamp, err := time.Parse(time.RFC3339Nano, timestamp)
		if !ok || err != nil {
			state = "partial"
			continue
		}
		safe, shortened := redactor.line(message)
		truncated = truncated || shortened
		if strings.Contains(message, text) {
			lines = append(lines, client.LogbookLine{
				Namespace: target.Namespace, Pod: target.Pod, Container: target.Container,
				Timestamp: stamp.UTC().Format(logbookTimestamp), Text: safe,
			})
		}
	}
	return lines, truncated, state
}

func logbookStreamState(streams []client.LogbookStream, lines int) string {
	first := streams[0].State
	if !slices.ContainsFunc(streams, func(stream client.LogbookStream) bool { return stream.State != first }) {
		if first == "available" && lines == 0 {
			return "empty"
		}
		return first
	}
	if !slices.ContainsFunc(streams, func(stream client.LogbookStream) bool {
		return stream.State != "available" && stream.State != "empty"
	}) {
		if lines == 0 {
			return "empty"
		}
		return "available"
	}
	return "partial"
}

func logbookLimitResult(out *client.LogbookResult) {
	slices.SortStableFunc(out.Lines, func(a, b client.LogbookLine) int {
		return cmp.Or(
			strings.Compare(a.Timestamp, b.Timestamp), strings.Compare(a.Namespace, b.Namespace),
			strings.Compare(a.Pod, b.Pod), strings.Compare(a.Container, b.Container),
		)
	})
	keep, size := len(out.Lines), 0
	for keep > 0 && len(out.Lines)-keep < logbookEntries {
		size += len(out.Lines[keep-1].Text)
		if size > logbookDisplayBytes {
			break
		}
		keep--
	}
	out.Truncated = out.Truncated || keep != 0
	out.Lines = out.Lines[keep:]
}
