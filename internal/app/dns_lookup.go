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
	for _, network := range []string{"udp", "tcp"} {
		conn, e := (&net.Dialer{}).DialContext(ctx, network, addr)
		if e != nil {
			return d.Message{}, e
		}
		m, e := dnsQuestion(ctx, conn, network == "tcp", name, typ, true)
		conn.Close()
		if e != nil || !m.Truncated {
			return m, e
		}
	}
	return d.Message{}, errors.New("truncated DNS response")
}

// Keep the Service backend fixed between authority validation and the private
// question. A second connection can reach a replica that still forwards upstream.
func dnsPodExchange(ctx context.Context, addr, zone string, serial uint32, name string, typ d.Type) (d.Message, bool, error) {
	conn, e := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	if e != nil {
		return d.Message{}, false, e
	}
	defer conn.Close()
	soa, e := dnsQuestion(ctx, conn, true, zone, d.TypeSOA, false)
	if e != nil || !dnsAuthorityMatches(soa, zone, serial) {
		return d.Message{}, false, e
	}
	m, e := dnsQuestion(ctx, conn, true, name, typ, false)
	return m, m.Authoritative, e
}

func dnsQuestion(ctx context.Context, conn net.Conn, tcp bool, name string, typ d.Type, recurse bool) (d.Message, error) {
	var empty d.Message
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	conn.SetDeadline(deadline)
	n, e := d.NewName(name + ".")
	if e != nil {
		return empty, e
	}
	var nonce [2]byte
	if _, e = rand.Read(nonce[:]); e != nil {
		return empty, e
	}
	q := d.Message{Header: d.Header{ID: binary.BigEndian.Uint16(nonce[:]), RecursionDesired: recurse}, Questions: []d.Question{{Name: n, Type: typ, Class: d.ClassINET}}}
	wire, e := q.Pack()
	if e != nil {
		return empty, e
	}
	invalid := errors.New("invalid DNS response")
	data := wire
	if tcp {
		data = append(binary.BigEndian.AppendUint16(nil, uint16(len(wire))), wire...)
	}
	if _, e = conn.Write(data); e != nil {
		return empty, e
	}
	var buf []byte
	if tcp {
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
	if h.Truncated && !tcp {
		return d.Message{Header: h}, nil
	}
	var m d.Message
	if h.Truncated || m.Unpack(buf) != nil || len(m.Questions) != 1 {
		return empty, invalid
	}
	return m, nil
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
	var m d.Message
	if b.Kind == "core" {
		var ready bool
		m, ready, e = dnsPodExchange(ctx, addr, b.Zone, serial, name, typ)
		if e == nil && !ready {
			a.Status = "pending"
			a.Message = "Waiting for an authoritative answer at the expected zone serial. Check projection and reload before retrying."
			return a, nil
		}
	} else {
		m, e = dnsExchange(ctx, addr, name, typ)
	}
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
