package app

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

const logbookLokiBytes = 1 << 20

type logbookLoki struct {
	endpoint string
	client   *http.Client
	state    string
}

func newLogbookLoki(config string) logbookLoki {
	if config == "" {
		return logbookLoki{state: "disabled"}
	}
	u, err := url.Parse(config)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" ||
		u.Scheme != "http" && u.Scheme != "https" || u.EscapedPath() != "" && u.EscapedPath() != "/" {
		return logbookLoki{state: "unavailable"}
	}
	u.Path = "/loki/api/v1/query_range"
	return logbookLoki{
		endpoint: u.String(),
		state:    "available",
		client: &http.Client{
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			Transport: &http.Transport{
				DialContext:         (&net.Dialer{Timeout: 4 * time.Second}).DialContext,
				TLSHandshakeTimeout: 4 * time.Second,
				MaxIdleConnsPerHost: 2,
				IdleConnTimeout:     30 * time.Second,
			},
		},
	}
}

func (s *Server) logbookArchiveState(r *http.Request, loki logbookLoki) string {
	if !s.sharedObservability(r) {
		return "denied"
	}
	return loki.state
}

func (s *Server) logbookArchive(ctx context.Context, r *http.Request, loki logbookLoki, in client.LogbookSearchRequest, now time.Time, out *client.LogbookResult) error {
	if _, err := s.operationsAccess(r, in.Namespace); err != nil {
		return err
	}
	if !s.sharedObservability(r) {
		return kube.E(403, "Loki archive access is denied for this session.")
	}
	if !kube.Label(in.Namespace) || in.Pod != "" && !kube.Name(in.Pod) || in.Container != "" && !kube.Label(in.Container) ||
		len(in.Targets) > 0 || in.Previous != nil {
		return kube.E(400, "Select a valid archive namespace and optional Pod and container names.")
	}
	var duration time.Duration
	switch in.Range {
	case "15m":
		duration = 15 * time.Minute
	case "1h":
		duration = time.Hour
	case "6h":
		duration = 6 * time.Hour
	case "24h":
		duration = 24 * time.Hour
	default:
		return kube.E(400, "Select a supported archive time range.")
	}
	if loki.state != "available" {
		out.State = loki.state
		return nil
	}
	start := now.Add(-duration)
	query := "{namespace=" + strconv.Quote(in.Namespace)
	if in.Pod != "" {
		query += ",pod=" + strconv.Quote(in.Pod)
	}
	if in.Container != "" {
		query += ",container=" + strconv.Quote(in.Container)
	}
	query += "}"
	if in.Text != "" {
		query += " |= " + strconv.Quote(in.Text)
	}
	form := url.Values{
		"query":     {query},
		"direction": {"backward"},
		"limit":     {strconv.Itoa(logbookEntries)},
		"start":     {start.Format(time.RFC3339Nano)},
		"end":       {now.Format(time.RFC3339Nano)},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, loki.endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		out.State = "unavailable"
		return nil
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	res, err := loki.client.Do(req)
	if err != nil {
		out.State = "unavailable"
		return nil
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
		logbookReadArchive(res.Body, in, start, now, out)
	case http.StatusUnauthorized, http.StatusForbidden:
		out.State = "denied"
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		out.State = "missing"
	default:
		out.State = "unavailable"
	}
	return nil
}

func logbookReadArchive(body io.Reader, in client.LogbookSearchRequest, start, end time.Time, out *client.LogbookResult) {
	raw, err := io.ReadAll(io.LimitReader(body, logbookLokiBytes+1))
	out.State = "unavailable"
	if err != nil || len(raw) > logbookLokiBytes {
		out.Truncated = len(raw) > logbookLokiBytes
		return
	}
	var response struct {
		Status string
		Data   struct {
			ResultType string
			Result     []struct {
				Stream struct{ Namespace, Pod, Container string }
				Values [][]json.RawMessage
			}
		}
	}
	if json.Unmarshal(raw, &response) != nil || response.Status != "success" || response.Data.ResultType != "streams" || response.Data.Result == nil {
		return
	}
	out.State = "available"
	count := 0
	for _, stream := range response.Data.Result {
		label := stream.Stream
		if label.Namespace != in.Namespace || in.Pod != "" && label.Pod != in.Pod || in.Container != "" && label.Container != in.Container ||
			label.Pod != "" && !kube.Name(label.Pod) || label.Container != "" && !kube.Label(label.Container) {
			out.State = "partial"
			continue
		}
		// Loki returns each stream newest first. Redact in forward order so
		// a visible private key header covers nearby lines in that stream.
		var redactor logbookRedactor
		for i := len(stream.Values) - 1; i >= 0; i-- {
			value := stream.Values[i]
			count++
			if count > logbookEntries {
				out.State, out.Truncated = "partial", true
				return
			}
			var ns, message string
			if len(value) < 2 || json.Unmarshal(value[0], &ns) != nil || json.Unmarshal(value[1], &message) != nil {
				out.State = "partial"
				continue
			}
			nanoseconds, err := strconv.ParseInt(ns, 10, 64)
			stamp := time.Unix(0, nanoseconds).UTC()
			if err != nil || stamp.Before(start) || stamp.After(end) || !strings.Contains(message, in.Text) {
				out.State = "partial"
				continue
			}
			safe, shortened := redactor.line(message)
			out.Truncated = out.Truncated || shortened
			out.Lines = append(out.Lines, client.LogbookLine{
				Namespace: label.Namespace, Pod: label.Pod, Container: label.Container,
				Timestamp: stamp.Format(logbookTimestamp), Text: safe,
			})
		}
	}
	out.Truncated = out.Truncated || count >= logbookEntries
	if len(out.Lines) == 0 && out.State == "available" {
		out.State = "empty"
	}
}
