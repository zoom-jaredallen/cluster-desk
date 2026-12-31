// Package viewer creates signed, read-only Cluster Desk v2 resource viewers.
// Offline inspection and preview never contact a cluster or grant permissions.
package viewer

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"clusterdesk.local/clusterdesk/internal/projection"
)

const APIVersion = "clusterdesk.local/v2"

// Manifest is the complete v2 viewer declaration. Encode validates it before
// writing. A draft must be signed before loading it into Cluster Desk.
type Manifest struct {
	APIVersion string     `json:"apiVersion"`
	Name       string     `json:"name"`
	Version    string     `json:"version"`
	Resources  []Resource `json:"resources"`
}

// Resource declares an API and its allowlisted projections by column label.
type Resource struct {
	Group    string            `json:"group"`
	Version  string            `json:"version"`
	Resource string            `json:"resource"`
	Kind     string            `json:"kind"`
	ListKind string            `json:"listKind,omitempty"`
	Columns  map[string]string `json:"columns"`
}

// Requirement expresses the minimum access needed by one viewer resource.
// The host verifies the live API and caller permissions independently.
type Requirement struct {
	Group    string `json:"group"`
	Version  string `json:"version"`
	Resource string `json:"resource"`
	Kind     string `json:"kind"`
	Scope    string `json:"scope"`
	Verb     string `json:"verb"`
}

// Report describes a validated draft and its exact bytes. ClusterAccess is
// always "unknown" offline. SHA256 is lowercase hexadecimal.
type Report struct {
	APIVersion    string        `json:"apiVersion"`
	Name          string        `json:"name"`
	Version       string        `json:"version"`
	SHA256        string        `json:"sha256"`
	Requirements  []Requirement `json:"requirements"`
	ClusterAccess string        `json:"clusterAccess"`
}

// Encode returns deterministic, indented JSON terminated by one newline.
func Encode(m Manifest) ([]byte, error) {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, err
	}
	data = append(data, '\n')
	if err := Check(data); err != nil {
		return nil, err
	}
	return data, nil
}

// Check runs the host's strict v2 draft validator, including reserved names.
func Check(data []byte) error { return projection.CheckDraft(data) }

// Inspect returns the API requirements without interpreting arbitrary paths.
func Inspect(data []byte) (Report, error) {
	if err := Check(data); err != nil {
		return Report{}, err
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return Report{}, err
	}
	sum := sha256.Sum256(data)
	report := Report{APIVersion: m.APIVersion, Name: m.Name, Version: m.Version, SHA256: hex.EncodeToString(sum[:]), ClusterAccess: "unknown"}
	for _, r := range m.Resources {
		report.Requirements = append(report.Requirements, Requirement{Group: r.Group, Version: r.Version, Resource: r.Resource, Kind: r.Kind, Scope: "namespaced", Verb: "list"})
	}
	return report, nil
}

// Result contains only host-projected fields from synthetic fixtures.
type Result = projection.Result

// Item is a row in a viewer result.
type Item = projection.Item

// Preview projects at most 500 synthetic objects from a JSON array of up to 1 MiB.
func Preview(data, samples []byte) (Result, error) { return projection.PreviewDraft(data, samples) }
