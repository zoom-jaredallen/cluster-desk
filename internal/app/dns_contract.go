package app

import (
	"clusterdesk.local/clusterdesk/api/client"
	"context"
)

// DNSBinding is deployment configuration. No credentials or free-form API paths.
type DNSBinding struct {
	ID           string            `json:"id"`
	Kind         string            `json:"kind"` // core or external
	Zone         string            `json:"zone"`
	Audience     string            `json:"audience"` // pods, private, public
	Mode         string            `json:"mode"`     // observe, git, direct
	GitURL       string            `json:"gitURL,omitempty"`
	Resolver     string            `json:"resolver,omitempty"`   // literal IP, port 53
	Controller   string            `json:"controller,omitempty"` // namespace/name
	Namespaces   []string          `json:"namespaces,omitempty"` // writable endpoint namespaces
	Labels       map[string]string `json:"labels,omitempty"`
	Types        []string          `json:"types,omitempty"`
	Exclusive    bool              `json:"exclusive,omitempty"`
	AllowedNames []string          `json:"allowedNames,omitempty"`
	AllowPublic  bool              `json:"allowPublic,omitempty"`
}

type dnsSnapshot struct {
	Destination client.DNSDestination
	Records     []client.DNSRecord
	Warnings    []string
	Review      client.DNSReview
	// Bind also covers non-display inputs (e.g. source UID and revision).
	Bind string
	// Execute must capture live preconditions. Only invoked after a fresh review matches.
	Execute func(context.Context) error
}
