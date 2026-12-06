package app

import (
	"context"
	"encoding/binary"
	d "golang.org/x/net/dns/dnsmessage"
	"io"
	"net"
	"testing"
	"time"
)

func TestDNSFallback(t *testing.T) {
	tcp, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer tcp.Close()
	addr := tcp.Addr().String()
	udp, e := net.ListenPacket("udp4", addr)
	if e != nil {
		t.Fatal(e)
	}
	defer udp.Close()
	go func() {
		buf := make([]byte, 2048)
		n, from, e := udp.ReadFrom(buf)
		if e != nil {
			return
		}
		var m d.Message
		if m.Unpack(buf[:n]) != nil {
			return
		}
		m.Response = true
		m.Truncated = true
		wire, _ := m.Pack()
		udp.WriteTo(wire, from)
		conn, e := tcp.Accept()
		if e != nil {
			return
		}
		defer conn.Close()
		if _, e = io.ReadFull(conn, buf[:2]); e != nil {
			return
		}
		n = int(binary.BigEndian.Uint16(buf))
		if _, e = io.ReadFull(conn, buf[:n]); e != nil {
			return
		}
		m.Truncated = false
		m.Answers = []d.Resource{{Header: d.ResourceHeader{Name: m.Questions[0].Name, Class: d.ClassINET, TTL: 45}, Body: &d.AResource{A: [4]byte{192, 0, 2, 8}}}}
		wire, _ = m.Pack()
		conn.Write(binary.BigEndian.AppendUint16(nil, uint16(len(wire))))
		conn.Write(wire)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	m, e := dnsExchange(ctx, addr, "test.example.org", d.TypeA)
	if e != nil || len(m.Answers) != 1 || m.Answers[0].Header.TTL != 45 {
		t.Fatal(m, e)
	}
}
func TestDNSAuthority(t *testing.T) {
	n := d.MustNewName("pods.home.arpa.")
	m := d.Message{Header: d.Header{Authoritative: true}, Answers: []d.Resource{{Header: d.ResourceHeader{Name: n}, Body: &d.SOAResource{NS: d.MustNewName("ns.pods.home.arpa."), Serial: 4}}}}
	if !dnsAuthorityMatches(m, "pods.home.arpa", 4) || dnsAuthorityMatches(m, "pods.home.arpa", 5) || dnsAuthorityMatches(m, "other.home.arpa", 4) {
		t.Fatal("authority or serial mismatch")
	}
	m.Authoritative = false
	if dnsAuthorityMatches(m, "pods.home.arpa", 4) {
		t.Fatal("accepted recursive answer")
	}
}
