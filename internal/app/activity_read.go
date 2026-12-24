package app

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"strconv"

	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
)

type activityQuery struct {
	actor               string
	all                 bool
	resource, namespace *string
	limit               int
	cursor              string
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
	for _, key := range []string{"resource", "namespace", "limit", "cursor"} {
		if len(params[key]) > 1 {
			return kube.E(400, "Specify each Activity filter only once.")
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
	if q.cursor != "" {
		token, err := base64.RawURLEncoding.DecodeString(q.cursor)
		if q.limit == 0 || err != nil || len(token) != sha256.Size {
			return kube.E(400, "Invalid Activity cursor or missing limit.")
		}
	}
	page, err := s.Activity.read(r.Context(), q)
	if err != nil {
		return err
	}
	output(w, 200, page)
	return nil
}

// Bind a continuation to one visible row and scope, independent of new
// insertions. Never expose storage keys or trust a cursor to grant access.
func (q activityQuery) token(key string) string {
	data, _ := json.Marshal([]any{q.actor, q.all, q.resource, q.namespace, key})
	sum := sha256.Sum256(data)
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func (a *Activity) read(ctx context.Context, q activityQuery) (activityPage, error) {
	page := activityPage{Items: make([]ActivityEntry, 0, q.limit)}
	var last string
	visit := func(key string, e ActivityEntry) bool {
		if !q.all && e.Actor != q.actor {
			return true
		}
		if (q.resource != nil && e.Resource != *q.resource) || (q.namespace != nil && e.Namespace != *q.namespace) {
			return true
		}
		if q.cursor != "" {
			if q.token(key) == q.cursor {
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
			tx.Newest(state.Activity, func(key string, raw []byte) bool {
				if ctx.Err() != nil {
					return false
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

func (a *Activity) list(actor string, all bool) []ActivityEntry {
	page, err := a.read(context.Background(), activityQuery{actor: actor, all: all})
	if err != nil {
		log.Print("activity read failed")
		return []ActivityEntry{}
	}
	return page.Items
}
