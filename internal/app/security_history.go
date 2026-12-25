package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
)

func sgLines(g client.SGGroup) []string {
	if g.Id == "" {
		return nil
	}
	kind := "Group"
	if g.Template != nil && *g.Template {
		kind = "Template"
	}
	out := []string{kind + " " + g.Name, fmt.Sprintf("Isolate inbound %t, outbound %t", g.Ingress, g.Egress)}
	if g.Description != "" {
		out = append(out, "Description "+g.Description)
	}
	for _, r := range g.Rules {
		ports := fmt.Sprint(r.Port)
		if r.EndPort != nil {
			ports += fmt.Sprintf("–%d", *r.EndPort)
		}
		peer := r.Cidr
		if r.Peer != "" {
			peer = "group " + r.Peer
		}
		line := fmt.Sprintf("%s %s %s · %s", r.Direction, r.Protocol, ports, peer)
		if r.Description != "" {
			line += " · " + r.Description
		}
		out = append(out, line)
	}
	for _, m := range g.Members {
		out = append(out, "Interface "+m.Namespace+"/"+m.Vm+" · "+m.Network+" · "+m.UID+" "+m.AttachmentUID)
	}
	return out
}

func sgDifference(prefix string, a, b []string) []string {
	seen := map[string]bool{}
	for _, v := range b {
		seen[v] = true
	}
	var lines []string
	for _, v := range a {
		if !seen[v] {
			lines = append(lines, prefix+" "+v)
		}
	}
	return lines
}

// Keep the journal in the same compare-and-swap write as the library. Never
// displace a rollback definition to make room for older journal entries.
func (next *sgRegistry) record(prev sgRegistry, op, actor string, at int) {
	old := map[string]client.SGGroup{}
	for _, g := range prev.Groups {
		old[g.Id] = g
	}
	changes := []client.SGHistory{}
	add := func(a, b client.SGGroup) {
		left, right := sgLines(a), sgLines(b)
		lines := append(sgDifference("Removed", left, right), sgDifference("Added", right, left)...)
		name, id := b.Name, b.Id
		if id == "" {
			name, id = a.Name, a.Id
		}
		if len(lines) == 0 {
			lines = []string{"Definition reordered"}
		}
		if len(lines) > 40 {
			lines = append(lines[:40], fmt.Sprintf("… %d more changes", len(lines)-40))
		}
		detail := fmt.Sprintf("ID %s · Revision %d → %d\n%s", id, a.Revision, b.Revision, strings.Join(lines, "\n"))
		changes = append(changes, client.SGHistory{At: at, Actor: actor, Operation: op, Subject: name, Detail: detail})
	}
	for _, g := range next.Groups {
		a := old[g.Id]
		delete(old, g.Id)
		if a.Revision != g.Revision {
			add(a, g)
		}
	}
	for _, g := range prev.Groups {
		if _, ok := old[g.Id]; ok {
			add(g, client.SGGroup{})
		}
	}
	changes = append(changes, prev.History...)
	next.History = nil
	data, _ := json.Marshal(next)
	remaining := min(128*1024, 900*1024-len(data)-32)
	for _, entry := range changes[:min(50, len(changes))] {
		encoded, _ := json.Marshal(entry)
		remaining -= len(encoded) + 1
		if remaining < 0 {
			break
		}
		next.History = append(next.History, entry)
	}
}

func (s *Server) sgHistory(r *http.Request, reg sgRegistry, state *client.SGState) {
	state.History = slices.Clone(reg.History)
	if s.Activity == nil {
		return
	}
	p := s.principal(r)
	entries, warning := s.Activity.history(r.Context(), activityQuery{actor: p.actor, all: s.Mode == "managed" && p.role == "administrator", category: "rollouts"})
	state.HistoryWarning = warning
	for _, e := range entries {
		scope := e.Namespace
		if scope == "" {
			scope = "All accessible namespaces or earlier unscoped record"
		}
		result := "Completed"
		if e.Status >= 400 {
			result = "Failed or interrupted"
		}
		state.History = append(state.History, client.SGHistory{At: int(e.Time.Unix()), Actor: e.Actor, Operation: "rollout", Subject: result, Detail: fmt.Sprintf("%s\nHTTP %d · Request %s", scope, e.Status, e.RequestID)})
	}
	slices.SortStableFunc(state.History, func(a, b client.SGHistory) int { return b.At - a.At })
}
