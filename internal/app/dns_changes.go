package app

import (
	"net/http"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

func (op dnsOperation) review(w http.ResponseWriter, r *http.Request) error {
	var in client.DNSIntent
	if e := decode(w, r, &in); e != nil {
		return e
	}
	b, e := dnsFind(op.bindings, in.Destination)
	if e != nil {
		return e
	}
	if e = normalizeDNS(b, &in); e != nil {
		return e
	}
	dnsAudit(w, in)
	x, d, e := dnsPlan(r.Context(), op.clients, op.bindings, b, in)
	if e != nil {
		return e
	}
	if x.Review.Mode == "direct" {
		if !op.server.writable(r) {
			return kube.E(403, "Direct DNS changes require write access.")
		}
		x.Review.Ticket, e = op.grants.put(dnsGrant{actor: op.actor, expires: time.Now().Add(5 * time.Minute), intent: in, digest: d, confirm: x.Review.Confirm})
		if e != nil {
			return e
		}
	}
	output(w, 200, x.Review)
	return nil
}

func (op dnsOperation) apply(w http.ResponseWriter, r *http.Request) error {
	var req client.DNSApply
	if e := decode(w, r, &req); e != nil {
		return e
	}
	g, ok := op.grants.take(req.Ticket, op.actor)
	stale := kube.E(409, "The review expired or the DNS source changed. Refresh and review again.")
	if !ok || req.Confirm != g.confirm {
		return stale
	}
	in := g.intent
	dnsAudit(w, in)
	b, e := dnsFind(op.bindings, in.Destination)
	if e != nil {
		return stale
	}
	if e = normalizeDNS(b, &in); e != nil {
		return stale
	}
	x, d, e := dnsPlan(r.Context(), op.clients, op.bindings, b, in)
	if e != nil {
		return e
	}
	if d != g.digest || x.Execute == nil {
		return stale
	}
	if e = x.Execute(r.Context()); e != nil {
		return e
	}
	msg := "Source saved. Check the resolver after propagation."
	if in.Action == "delete" {
		msg = "Source removed. Check for retained provider records and cached answers."
	}
	output(w, 200, client.DNSResult{Message: msg})
	return nil
}
