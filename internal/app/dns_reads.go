package app

import (
	"net/http"
	"net/url"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

func (op dnsOperation) destinations(w http.ResponseWriter, r *http.Request) error {
	if !op.admin {
		output(w, 200, op.server.dnsScopedDestinations(r, op.bindings))
		return nil
	}
	out := client.DNSDestinations{Items: []client.DNSDestination{}}
	if r.URL.Query().Get("discover") == "true" {
		out.Hints = dnsDiscover(r.Context(), op.clients)
	}
	for _, b := range op.bindings {
		x, e := dnsRead(r.Context(), op.clients, op.bindings, b, nil)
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
		v.CanReview = v.CanReview && (op.server.writable(r) || x.Destination.Mode == "git") && dnsWritable(b)
		if b.Kind == "external" {
			v.CanLookup = b.Resolver != ""
		}
		out.Items = append(out.Items, v)
	}
	output(w, 200, out)
	return nil
}

func (op dnsOperation) records(w http.ResponseWriter, r *http.Request) error {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(q["complete"]) > 1 || len(q["cursor"]) > 1 || len(q["namespace"]) > 1 || len(q["destination"]) > 1 {
		return kube.E(400, "Invalid DNS records query.")
	}
	query := dnsRecordQuery{namespace: q.Get("namespace"), cursor: q.Get("cursor"), complete: q.Get("complete") == "true"}
	if (q.Has("complete") && !query.complete && q.Get("complete") != "false") || (query.complete && query.cursor != "") {
		return kube.E(400, "Choose true or false for complete. Omit the cursor when requesting all DNS records.")
	}
	b, e := dnsFind(op.bindings, q.Get("destination"))
	if e != nil {
		return e
	}
	if !op.admin {
		page, err := op.server.dnsScopedPage(r, op.clients, b, query)
		if err != nil {
			return err
		}
		output(w, 200, page)
		return nil
	}
	if query.namespace != "" && !kube.Label(query.namespace) {
		return kube.E(422, "Invalid DNS namespace.")
	}
	x, e := dnsRead(r.Context(), op.clients, op.bindings, b, nil)
	if e != nil {
		return e
	}
	page, e := query.page(x, (op.server.writable(r) || x.Destination.Mode == "git") && dnsWritable(b))
	if e != nil {
		return e
	}
	output(w, 200, page)
	return nil
}

func (op dnsOperation) lookup(w http.ResponseWriter, r *http.Request) error {
	var q client.DNSQuery
	if e := decode(w, r, &q); e != nil {
		return e
	}
	b, e := dnsFind(op.bindings, q.Destination)
	if e != nil {
		return e
	}
	if !op.grants.allowLookup() {
		return kube.E(429, "Wait a minute before checking DNS again.")
	}
	answer, e := dnsLookup(r.Context(), op.clients, b, q)
	if e != nil {
		return e
	}
	output(w, 200, answer)
	return nil
}
