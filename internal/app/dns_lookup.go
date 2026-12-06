package app

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	d "golang.org/x/net/dns/dnsmessage"
)

// Send only one absolute question to the configured resolver. Avoid system
// search domains, upstream fallback and automatic alias chasing.
func dnsExchange(ctx context.Context, addr, name string, typ d.Type) (d.Message, error) {
	var empty d.Message
	n, e := d.NewName(name + ".")
	if e != nil {
		return empty, e
	}
	var nonce [2]byte
	if _, e = rand.Read(nonce[:]); e != nil {
		return empty, e
	}
	q := d.Message{Header: d.Header{ID: binary.BigEndian.Uint16(nonce[:]), RecursionDesired: true}, Questions: []d.Question{{Name: n, Type: typ, Class: d.ClassINET}}}
	wire, e := q.Pack()
	if e != nil {
		return empty, e
	}
	invalid := errors.New("invalid DNS response")
	for _, network := range []string{"udp", "tcp"} {
		conn, e := (&net.Dialer{}).DialContext(ctx, network, addr)
		if e != nil {
			return empty, e
		}
		defer conn.Close()
		stop := context.AfterFunc(ctx, func() { conn.Close() })
		defer stop()
		deadline, _ := ctx.Deadline()
		conn.SetDeadline(deadline)
		data := wire
		if network == "tcp" {
			data = append(binary.BigEndian.AppendUint16(nil, uint16(len(wire))), wire...)
		}
		if _, e = conn.Write(data); e != nil {
			return empty, e
		}
		var buf []byte
		if network == "tcp" {
			var size [2]byte
			if _, e = io.ReadFull(conn, size[:]); e != nil {
				return empty, e
			}
			buf = make([]byte, int(binary.BigEndian.Uint16(size[:])))
			if _, e = io.ReadFull(conn, buf); e != nil {
				return empty, e
			}
		} else {
			buf = make([]byte, 65535)
			size, e := conn.Read(buf)
			if e != nil {
				return empty, e
			}
			buf = buf[:size]
		}
		var parser d.Parser
		h, e := parser.Start(buf)
		if e != nil || !h.Response || h.ID != q.ID || h.OpCode != 0 {
			return empty, invalid
		}
		question, e := parser.Question()
		if e != nil || question.Type != typ || question.Class != d.ClassINET || !strings.EqualFold(question.Name.String(), n.String()) {
			return empty, invalid
		}
		if h.Truncated && network == "udp" {
			continue
		}
		var m d.Message
		if h.Truncated || m.Unpack(buf) != nil || len(m.Questions) != 1 {
			return empty, invalid
		}
		return m, nil
	}
	return empty, invalid
}

func dnsAuthorityMatches(m d.Message, zone string, serial uint32) bool {
	if !m.Authoritative || m.RCode != d.RCodeSuccess {
		return false
	}
	for _, r := range m.Answers {
		if v, ok := r.Body.(*d.SOAResource); ok && strings.EqualFold(r.Header.Name.String(), zone+".") && strings.EqualFold(v.NS.String(), "ns."+zone+".") && v.Serial == serial {
			return true
		}
	}
	return false
}

func dnsLookup(ctx context.Context, c *kube.Clients, b DNSBinding, q client.DNSQuery) (client.DNSAnswer, error) {
	a := client.DNSAnswer{Type: q.Type, Values: []string{}, ObservedAt: time.Now().UTC().Format(time.RFC3339)}
	typ := map[string]d.Type{"A": d.TypeA, "AAAA": d.TypeAAAA, "CNAME": d.TypeCNAME}[q.Type]
	if typ == 0 {
		return a, kube.E(422, "Select A, AAAA or CNAME.")
	}
	name, e := dnsQualified(b.Zone, q.Name)
	if e != nil {
		return a, e
	}
	a.Name = name
	ip := b.Resolver
	var serial uint32
	if b.Kind == "core" {
		ip, serial, e = dnsCoreAuthority(ctx, c, b)
		if e != nil {
			return a, e
		}
	}
	if _, err := netip.ParseAddr(ip); err != nil {
		return a, kube.E(409, "No reachable resolver is configured for this destination.")
	}
	a.Resolver = ip
	addr := net.JoinHostPort(ip, "53")
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	failure := func(err error) (client.DNSAnswer, error) {
		var ne net.Error
		if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.As(err, &ne) && ne.Timeout() {
			a.Status = "timeout"
			a.Message = "The resolver timed out."
		} else {
			a.Status = "failure"
			a.Message = "No valid response. Check connectivity from Cluster Desk to the resolver."
		}
		return a, nil
	}
	if b.Kind == "core" {
		m, e := dnsExchange(ctx, addr, b.Zone, d.TypeSOA)
		if e != nil {
			return failure(e)
		}
		if !dnsAuthorityMatches(m, b.Zone, serial) {
			a.Status = "pending"
			a.Message = "The resolver has not served the expected zone serial yet. Check projection and reload before retrying."
			return a, nil
		}
	}
	m, e := dnsExchange(ctx, addr, name, typ)
	if e != nil {
		return failure(e)
	}
	switch m.RCode {
	case d.RCodeNameError:
		a.Status = "nxdomain"
		a.Message = "The name does not exist at this resolver."
	case d.RCodeRefused:
		a.Status = "denied"
		a.Message = "The resolver refused this query."
	case d.RCodeSuccess:
		a.Status = "nodata"
		a.Message = "No records of this type were returned for the name."
		for _, r := range m.Answers {
			if r.Header.Class != d.ClassINET || r.Header.Type != typ || !strings.EqualFold(r.Header.Name.String(), name+".") {
				continue
			}
			var v string
			switch x := r.Body.(type) {
			case *d.AResource:
				v = netip.AddrFrom4(x.A).String()
			case *d.AAAAResource:
				v = netip.AddrFrom16(x.AAAA).String()
			case *d.CNAMEResource:
				v = strings.ToLower(x.CNAME.String())
			default:
				continue
			}
			if len(a.Values) == 0 || int(r.Header.TTL) < a.Ttl {
				a.Ttl = int(r.Header.TTL)
			}
			a.Values = append(a.Values, v)
		}
		if len(a.Values) > 0 {
			slices.Sort(a.Values)
			a.Status = "answer"
			a.Message = "Observed from Cluster Desk through the selected resolver."
		}
	default:
		a.Status = "failure"
		a.Message = "DNS server error (" + m.RCode.String() + ")."
	}
	return a, nil
}
