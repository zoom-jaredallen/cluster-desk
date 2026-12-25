package app

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
)

type activityQuery struct {
	actor                    string
	all                      bool
	resource, namespace      *string
	category, certificateUID string
	limit                    int
	cursor                   string
}

type activityPage struct {
	Items []ActivityEntry `json:"items"`
	Next  string          `json:"next,omitempty"`
}

func (s *Server) activityReport(w http.ResponseWriter, r *http.Request, _ *http.Client) error {
	p := s.principal(r)
	q := activityQuery{actor: p.actor, all: s.Mode == "managed" && p.role == "administrator"}
	params, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return kube.E(400, "Invalid Activity query.")
	}
	for _, key := range []string{"resource", "namespace", "category", "limit", "cursor"} {
		if len(params[key]) > 1 {
			return kube.E(400, "Specify each Activity filter only once.")
		}
	}
	if params.Has("category") {
		q.category = params.Get("category")
		if q.category != "marketplace" && q.category != "certificates" {
			return kube.E(400, "Choose a valid Activity category.")
		}
	}
	if params.Has("resource") {
		q.resource = &params["resource"][0]
	}
	if params.Has("namespace") {
		q.namespace = &params["namespace"][0]
	}
	if params.Has("limit") {
		q.limit, err = strconv.Atoi(params.Get("limit"))
		if err != nil || q.limit < 1 || q.limit > activityLimit {
			return kube.E(400, "Choose an Activity limit from 1 to 500.")
		}
	}
	q.cursor = params.Get("cursor")
	page, err := s.Activity.read(r.Context(), q)
	if err != nil {
		return err
	}
	output(w, 200, page)
	return nil
}

// Bind a continuation to one visible row and scope, independent of insertions.
// Preserve the original digest for callers holding an older cursor.
func (q activityQuery) cursorDigest(key string) [sha256.Size]byte {
	fields := []any{q.actor, q.all, q.resource, q.namespace, key}
	if q.category != "" || q.certificateUID != "" {
		fields = append(fields, q.category, q.certificateUID)
	}
	data, _ := json.Marshal(fields)
	return sha256.Sum256(data)
}

const cursorTimeBytes = 12 // signed Unix seconds and nanoseconds

func (q activityQuery) token(key string) string {
	sum := q.cursorDigest(key)
	// Encode only the public timestamp as a seek hint. The private suffix
	// remains part of the digest, including for several rows at the same time.
	stamp, _, ok := strings.Cut(key, "-")
	at, err := time.Parse("20060102T150405.000000000", stamp)
	if ok && err == nil && activityKey(ActivityEntry{Time: at}, "") == stamp+"-" {
		var buf [cursorTimeBytes + sha256.Size]byte
		binary.BigEndian.PutUint64(buf[:8], uint64(at.Unix()))
		binary.BigEndian.PutUint32(buf[8:12], uint32(at.Nanosecond()))
		copy(buf[cursorTimeBytes:], sum[:])
		return base64.RawURLEncoding.EncodeToString(buf[:])
	}
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

type activityAnchor struct {
	prefix string
	digest [sha256.Size]byte
}

func (q activityQuery) anchor() (activityAnchor, error) {
	if q.cursor == "" {
		return activityAnchor{}, nil
	}
	bad := kube.E(400, "Invalid Activity cursor or missing limit.")
	if q.limit == 0 || len(q.cursor) > base64.RawURLEncoding.EncodedLen(cursorTimeBytes+sha256.Size) || strings.ContainsAny(q.cursor, "\r\n") {
		return activityAnchor{}, bad
	}
	b, err := base64.RawURLEncoding.Strict().DecodeString(q.cursor)
	if err != nil {
		return activityAnchor{}, bad
	}
	switch len(b) {
	case sha256.Size:
		// Legacy opaque cursors need one linear scan. The next page upgrades.
		return activityAnchor{digest: [sha256.Size]byte(b)}, nil
	case cursorTimeBytes + sha256.Size:
		seconds := int64(binary.BigEndian.Uint64(b[:8]))
		nanos := binary.BigEndian.Uint32(b[8:12])
		at := time.Unix(seconds, int64(nanos)).UTC()
		if nanos >= 1e9 || at.Year() < 0 || at.Year() > 9999 {
			return activityAnchor{}, bad
		}
		return activityAnchor{
			prefix: activityKey(ActivityEntry{Time: at}, ""),
			digest: [sha256.Size]byte(b[cursorTimeBytes:]),
		}, nil
	}
	return activityAnchor{}, bad
}

func (a *Activity) read(ctx context.Context, q activityQuery) (activityPage, error) {
	anchor, err := q.anchor()
	if err != nil {
		return activityPage{}, err
	}
	page := activityPage{Items: make([]ActivityEntry, 0, q.limit)}
	var last string
	visit := func(key string, e ActivityEntry) bool {
		if !q.all && e.Actor != q.actor {
			return true
		}
		if (q.resource != nil && e.Resource != *q.resource) || (q.namespace != nil && e.Namespace != *q.namespace) {
			return true
		}
		if !q.matchesHistory(e) {
			return true
		}
		if q.cursor != "" {
			if strings.HasPrefix(key, anchor.prefix) && q.cursorDigest(key) == anchor.digest {
				q.cursor = ""
			}
			return true
		}
		if q.limit > 0 && len(page.Items) == q.limit {
			page.Next = q.token(last)
			return false
		}
		page.Items = append(page.Items, e)
		last = key
		return true
	}
	if a.db != nil {
		// Store.View provides a consistent snapshot. Leave the retry buffer and
		// readiness mutex available to writers for the entire read.
		err := a.db.View(func(tx state.Tx) error {
			var readErr error
			var before string
			if anchor.prefix != "" {
				// '.' immediately follows '-' in byte order. Include every
				// key at this timestamp without trusting the hint as an ID.
				before = strings.TrimSuffix(anchor.prefix, "-") + "."
			}
			tx.NewestBefore(state.Activity, before, func(key string, raw []byte) bool {
				if ctx.Err() != nil {
					return false
				}
				if q.cursor != "" && !strings.HasPrefix(key, anchor.prefix) {
					return false // past a missing or no longer visible anchor
				}
				var e ActivityEntry
				readErr = json.Unmarshal(raw, &e)
				return readErr == nil && visit(key, e)
			})
			return readErr
		})
		if err != nil {
			return activityPage{}, kube.E(503, "Activity is unavailable. Refresh to try again.")
		}
	} else {
		a.mu.Lock()
		defer a.mu.Unlock()
		for i, e := range a.items {
			// Count from the oldest entry so prepending does not move the anchor.
			var key string
			if q.limit > 0 {
				key = activityKey(e, e.RequestID) + "-" + strconv.Itoa(a.pruned+len(a.items)-i)
			}
			if ctx.Err() != nil || !visit(key, e) {
				break
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return activityPage{}, err
	}
	if q.cursor != "" {
		return activityPage{}, kube.E(409, "Activity history changed. Refresh to start again.")
	}
	return page, nil
}
