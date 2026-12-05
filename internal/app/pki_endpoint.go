package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"k8s.io/apimachinery/pkg/util/validation"
)

var endpointSlots = make(chan struct{}, 4)

// Only the deployment administrator chooses SNI and literal destination pairs.
// Never resolve a user-controlled SAN, follow a redirect or send application data.
func pkiEndpoints(ctx context.Context, leaf *x509.Certificate, report *client.PKIReport) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	checked := 0
	for _, entry := range strings.Split(os.Getenv("CLUSTERDESK_PKI_TLS_ENDPOINTS"), ",") {
		host, target, ok := strings.Cut(strings.TrimSpace(entry), "=")
		addr, err := netip.ParseAddrPort(target)
		ip := addr.Addr().Unmap()
		if !ok || err != nil || addr.Port() == 0 || ip.Zone() != "" || (!ip.IsGlobalUnicast() && !ip.IsLoopback()) || len(validation.IsDNS1123Subdomain(host)) != 0 || net.ParseIP(host) != nil || leaf.VerifyHostname(host) != nil {
			continue
		}
		if checked == 3 || ctx.Err() != nil {
			report.Warnings = append(report.Warnings, "Endpoint checks were limited by time or count.")
			break
		}
		select {
		case endpointSlots <- struct{}{}:
		default:
			report.Warnings = append(report.Warnings, "Endpoint checks are busy. Try again shortly.")
			return
		}
		row := pkiCompareTLS(ctx, host, addr.String(), leaf)
		<-endpointSlots
		report.Items = append(report.Items, row)
		checked++
	}
}

func pkiCompareTLS(ctx context.Context, host, target string, leaf *x509.Certificate) client.PKIRecord {
	row := client.PKIRecord{Kind: "Endpoint", Name: host, State: "Unreachable", Detail: "TLS handshake unavailable from Cluster Desk.", Time: time.Now().UTC().Format(time.RFC3339)}
	// Capture the served chain even when untrusted. Verify it explicitly below.
	// Abort every handshake in VerifyConnection before a session can be used.
	cfg := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: host, InsecureSkipVerify: true, VerifyConnection: func(state tls.ConnectionState) error {
		if len(state.PeerCertificates) == 0 {
			return errors.New("no leaf")
		}
		peer := state.PeerCertificates[0]
		opts := x509.VerifyOptions{DNSName: host, Intermediates: x509.NewCertPool()}
		for _, cert := range state.PeerCertificates[1:] {
			opts.Intermediates.AddCert(cert)
		}
		trust := "Trusted by the Cluster Desk system roots"
		if _, err := peer.Verify(opts); err != nil {
			trust = "Chain, name or validity untrusted by Cluster Desk"
		}
		row.State = "Mismatch"
		if bytes.Equal(peer.Raw, leaf.Raw) {
			row.State = "Matches"
		}
		row.Detail = fmt.Sprintf("%s · Served SHA-256 %X · One TLS observation", trust, sha256.Sum256(peer.Raw))
		return errors.New("inspection complete")
	}}
	dial := tls.Dialer{NetDialer: &net.Dialer{Timeout: 2 * time.Second}, Config: cfg}
	if conn, err := dial.DialContext(ctx, "tcp", target); err == nil {
		conn.Close()
	}
	return row
}
