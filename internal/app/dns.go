package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

func (s *Server) dnsAdmin(r *http.Request) bool { return s.Mode == "local" || s.allNamespaceAdmin(r) }

type dnsGrant struct {
	actor   string
	expires time.Time
	intent  client.DNSIntent
	digest  [32]byte
	confirm string
}
type dnsGrants struct {
	mu      sync.Mutex
	pending map[string]dnsGrant
	last    time.Time
	count   int
}

func newDNSGrants() *dnsGrants { return &dnsGrants{pending: map[string]dnsGrant{}} }
func (g *dnsGrants) put(v dnsGrant) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for id, x := range g.pending {
		if !time.Now().Before(x.expires) {
			delete(g.pending, id)
		}
	}
	if len(g.pending) >= 128 {
		return "", kube.E(429, "Too many pending DNS reviews. Wait for older reviews to expire.")
	}
	id := rand.Text()
	g.pending[id] = v
	return id, nil
}
func (g *dnsGrants) take(id, actor string) (dnsGrant, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	v, ok := g.pending[id]
	delete(g.pending, id)
	return v, ok && v.actor == actor && time.Now().Before(v.expires)
}
func (g *dnsGrants) allowLookup() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if time.Since(g.last) >= time.Minute {
		g.last = time.Now()
		g.count = 0
	}
	g.count++
	return g.count <= 60
}

func dnsFind(all []DNSBinding, id string) (DNSBinding, error) {
	for _, b := range all {
		if b.ID == id {
			return b, nil
		}
	}
	return DNSBinding{}, kube.E(422, "Select an enrolled DNS destination.")
}
func dnsWritable(b DNSBinding) bool {
	return b.Mode != "observe" && (b.Audience != "public" || b.AllowPublic) && (b.Kind == "core" || b.Mode != "direct" || b.Exclusive)
}
func dnsRead(ctx context.Context, c *kube.Clients, all []DNSBinding, b DNSBinding, in *client.DNSIntent) (dnsSnapshot, error) {
	if b.Kind == "core" {
		return dnsCore(ctx, c, b, in)
	}
	return dnsExternal(ctx, c, b, all, in)
}
func dnsAudit(w http.ResponseWriter, in client.DNSIntent) {
	if a, ok := w.(*activityWriter); ok {
		a.scope = in.Namespace
		a.resource = in.Destination + "/" + in.Name
		a.action = in.Action
	}
}

const dnsCompleteBytes = 2 << 20

type dnsRecordQuery struct {
	namespace, cursor string
	complete          bool
}

func (q dnsRecordQuery) page(x dnsSnapshot, write bool) (client.DNSRecords, error) {
	rows := make([]client.DNSRecord, 0, len(x.Records))
	for _, v := range x.Records {
		if q.namespace != "" && v.Namespace != "" && q.namespace != v.Namespace {
			continue
		}
		v.Editable = v.Editable && write
		if v.Values == nil {
			v.Values = []string{}
		}
		rows = append(rows, v)
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		return a.Name+"/"+a.Type+"/"+a.Namespace+"/"+a.SourceKind+"/"+a.SourceName < b.Name+"/"+b.Type+"/"+b.Namespace+"/"+b.SourceKind+"/"+b.SourceName
	})
	page := client.DNSRecords{Items: rows, Warnings: append([]string{}, x.Warnings...)}
	if !q.complete && q.cursor == "" && len(rows) <= 100 {
		return page, nil
	}

	// Hash the same JSON array as the original cursor format, one page at
	// a time. A large projection should never need a second full-size buffer.
	hash := sha256.New()
	hash.Write([]byte("["))
	payload := 0
	for chunk := range slices.Chunk(rows, 100) {
		data, err := json.Marshal(chunk)
		if err != nil {
			return client.DNSRecords{}, err
		}
		if payload > 0 {
			hash.Write([]byte(","))
			payload++
		}
		data = data[1 : len(data)-1]
		hash.Write(data)
		payload += len(data)
	}
	hash.Write([]byte("]"))
	if q.complete {
		envelope, err := json.Marshal(client.DNSRecords{Items: rows[:0], Warnings: page.Warnings})
		if err != nil {
			return client.DNSRecords{}, err
		}
		// output uses json.Encoder, which appends a newline.
		if payload+len(envelope)+1 <= dnsCompleteBytes {
			return page, nil
		}
	}
	stamp := fmt.Sprintf("%x.", hash.Sum(nil))
	start := 0
	if q.cursor != "" {
		n, err := strconv.Atoi(strings.TrimPrefix(q.cursor, stamp))
		if err != nil || !strings.HasPrefix(q.cursor, stamp) || n < 1 || n >= len(rows) {
			return client.DNSRecords{}, kube.E(409, "DNS inventory changed. Refresh to start again.")
		}
		start = n
	}
	end := min(len(rows), start+100)
	page.Items = rows[start:end]
	if end < len(rows) {
		page.Next = stamp + strconv.Itoa(end)
	}
	if q.complete {
		data, err := json.Marshal(page)
		if err != nil {
			return client.DNSRecords{}, err
		}
		if len(data)+1 > dnsCompleteBytes {
			return client.DNSRecords{}, kube.E(413, "DNS records exceed the response limit. Narrow the namespace and refresh.")
		}
	}
	return page, nil
}

func dnsPlan(ctx context.Context, c *kube.Clients, all []DNSBinding, b DNSBinding, in client.DNSIntent) (dnsSnapshot, [32]byte, error) {
	var zero [32]byte
	if !dnsWritable(b) {
		return dnsSnapshot{}, zero, kube.E(403, "This DNS destination is read-only.")
	}
	x, err := dnsRead(ctx, c, all, b, &in)
	if err != nil {
		return x, zero, err
	}
	x.Review.Ticket = ""
	x.Review.GitURL = b.GitURL
	if in.Action == "delete" || b.Audience == "public" {
		x.Review.Confirm = in.Name
	}
	switch x.Review.Mode {
	case "git":
		x.Execute = nil
		if x.Review.Fragment == "" {
			return x, zero, kube.E(409, "No safe DNS merge fragment is available.")
		}
	case "direct":
		if b.Mode != "direct" || x.Execute == nil || in.Action == "bootstrap" {
			return x, zero, kube.E(403, "Direct DNS changes are disabled.")
		}
	default:
		return x, zero, kube.E(409, "Review the source and destination before making a change.")
	}
	if in.Verification != nil && *in.Verification {
		if err := trackDNSTest(ctx, c, b, in, &x); err != nil {
			return x, zero, err
		}
	}
	data, err := json.Marshal([]any{all, in, x.Bind, x.Review, x.Destination})
	return x, sha256.Sum256(data), err
}

func (s *Server) registerDNS(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	grants := newDNSGrants()
	setup := s.dnsSetup(newDNSGrants())
	route("GET "+dnsMarketPath, false, setup)
	route("POST "+dnsMarketPath, true, setup)
	route("GET /api/v1/dns/setup", false, setup)
	route("POST /api/v1/dns/setup", true, setup)
	for _, method := range []string{"GET destinations", "GET records", "POST review", "POST apply", "POST lookup"} {
		verb, op, _ := strings.Cut(method, " ")
		route(verb+" /api/v1/dns/"+op, op == "apply" || op == "review", func(w http.ResponseWriter, r *http.Request, h *http.Client) error {
			admin := s.dnsAdmin(r)
			if !admin && (!s.dnsReader(r) || (op != "destinations" && op != "records")) {
				return kube.E(403, "DNS requires a cluster administrator.")
			}
			w.Header().Set("Cache-Control", "no-store")
			ctx := r.Context()
			c := kube.NewClients(s.Cluster.Base, h)
			all, err := parseDNS(os.Getenv("CLUSTERDESK_DNS"))
			if admin {
				all, err = dnsAdminBindings(ctx, c)
			}
			if err != nil {
				return err
			}
			actor := s.principal(r).actor
			switch op {
			case "destinations":
				if !admin {
					output(w, 200, s.dnsScopedDestinations(r, all))
					return nil
				}
				out := client.DNSDestinations{Items: []client.DNSDestination{}}
				if r.URL.Query().Get("discover") == "true" {
					out.Hints = dnsDiscover(ctx, c)
				}
				for _, b := range all {
					x, e := dnsRead(ctx, c, all, b, nil)
					v := x.Destination
					if e != nil {
						v = client.DNSDestination{Status: "blocked", Message: "Destination unavailable. Check its installation and read permissions."}
						if k, ok := e.(*kube.Error); ok {
							v.Message = k.Message
							if k.Code == 403 {
								v.Status = "denied"
							}
						}
					}
					v.Id = b.ID
					v.Kind = b.Kind
					v.Zone = b.Zone
					v.Audience = b.Audience
					v.GitURL = b.GitURL
					if v.Mode == "" {
						v.Mode = b.Mode
					}
					if v.Types == nil {
						v.Types = append([]string{}, b.Types...)
					}
					v.Namespaces = append([]string{}, b.Namespaces...)
					v.CanReview = v.CanReview && (s.writable(r) || x.Destination.Mode == "git") && dnsWritable(b)
					if b.Kind == "external" {
						v.CanLookup = b.Resolver != ""
					}
					out.Items = append(out.Items, v)
				}
				output(w, 200, out)
			case "records":
				q, err := url.ParseQuery(r.URL.RawQuery)
				if err != nil || len(q["complete"]) > 1 || len(q["cursor"]) > 1 || len(q["namespace"]) > 1 || len(q["destination"]) > 1 {
					return kube.E(400, "Invalid DNS records query.")
				}
				query := dnsRecordQuery{namespace: q.Get("namespace"), cursor: q.Get("cursor"), complete: q.Get("complete") == "true"}
				if (q.Has("complete") && !query.complete && q.Get("complete") != "false") || (query.complete && query.cursor != "") {
					return kube.E(400, "Choose true or false for complete. Omit the cursor when requesting all DNS records.")
				}
				b, e := dnsFind(all, q.Get("destination"))
				if e != nil {
					return e
				}
				if !admin {
					page, err := s.dnsScopedPage(r, c, b, query)
					if err != nil {
						return err
					}
					output(w, 200, page)
					return nil
				}
				if query.namespace != "" && !kube.Label(query.namespace) {
					return kube.E(422, "Invalid DNS namespace.")
				}
				x, e := dnsRead(ctx, c, all, b, nil)
				if e != nil {
					return e
				}
				page, e := query.page(x, (s.writable(r) || x.Destination.Mode == "git") && dnsWritable(b))
				if e != nil {
					return e
				}
				output(w, 200, page)
			case "lookup":
				var q client.DNSQuery
				if e := decode(w, r, &q); e != nil {
					return e
				}
				b, e := dnsFind(all, q.Destination)
				if e != nil {
					return e
				}
				if !grants.allowLookup() {
					return kube.E(429, "Wait a minute before checking DNS again.")
				}
				answer, e := dnsLookup(ctx, c, b, q)
				if e != nil {
					return e
				}
				output(w, 200, answer)
			case "review":
				var in client.DNSIntent
				if e := decode(w, r, &in); e != nil {
					return e
				}
				b, e := dnsFind(all, in.Destination)
				if e != nil {
					return e
				}
				if e = normalizeDNS(b, &in); e != nil {
					return e
				}
				dnsAudit(w, in)
				x, d, e := dnsPlan(ctx, c, all, b, in)
				if e != nil {
					return e
				}
				if x.Review.Mode == "direct" {
					if !s.writable(r) {
						return kube.E(403, "Direct DNS changes require write access.")
					}
					x.Review.Ticket, e = grants.put(dnsGrant{actor: actor, expires: time.Now().Add(5 * time.Minute), intent: in, digest: d, confirm: x.Review.Confirm})
					if e != nil {
						return e
					}
				}
				output(w, 200, x.Review)
			case "apply":
				var req client.DNSApply
				if e := decode(w, r, &req); e != nil {
					return e
				}
				g, ok := grants.take(req.Ticket, actor)
				stale := kube.E(409, "The review expired or the DNS source changed. Refresh and review again.")
				if !ok || req.Confirm != g.confirm {
					return stale
				}
				in := g.intent
				dnsAudit(w, in)
				b, e := dnsFind(all, in.Destination)
				if e != nil {
					return stale
				}
				if e = normalizeDNS(b, &in); e != nil {
					return stale
				}
				x, d, e := dnsPlan(ctx, c, all, b, in)
				if e != nil {
					return e
				}
				if d != g.digest || x.Execute == nil {
					return stale
				}
				if e = x.Execute(ctx); e != nil {
					return e
				}
				msg := "Source saved. Check the resolver after propagation."
				if in.Action == "delete" {
					msg = "Source removed. Check for retained provider records and cached answers."
				}
				output(w, 200, client.DNSResult{Message: msg})
			}
			return nil
		})
	}
}
