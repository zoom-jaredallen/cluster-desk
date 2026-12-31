package app

import (
	"bytes"
	"encoding/json"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/state"
)

// A status read never uses ownership data to authorize a restore or deletion.
// Decode the same committed JSON and check both map shapes without building
// either map. Keep this projection in sync with remoteJournal.
func readRemoteDisplay(raw []byte) (client.RemoteStatus, error) {
	var display struct {
		Status      client.RemoteStatus
		Owned, Tags journalStringMap
		VerifiedTag string
	}
	if err := json.Unmarshal(raw, &display); err != nil {
		return client.RemoteStatus{}, err
	}
	if !display.Owned {
		return client.RemoteStatus{}, state.ErrArchive
	}
	return display.Status, nil
}

// encoding/json validates the complete value before calling UnmarshalJSON.
// For an object, every key is already a string. To match map[string]string,
// only strings and null may occur as values. This check retains no buffer,
// keys or tags and never unescapes a private value.
type journalStringMap bool

func (m *journalStringMap) UnmarshalJSON(raw []byte) error {
	*m = false
	if bytes.Equal(raw, []byte("null")) {
		return nil
	}
	if len(raw) < 2 || raw[0] != '{' || raw[len(raw)-1] != '}' {
		return state.ErrArchive
	}
	for i := 1; i < len(raw)-1; i++ {
		switch raw[i] {
		case ' ', '\t', '\n', '\r', ':', ',':
		case 'n':
			// The only JSON token beginning with n is null.
			i += 3
		case '"':
			for i++; i < len(raw) && raw[i] != '"'; i++ {
				if raw[i] == '\\' {
					i++
				}
			}
		default:
			return state.ErrArchive
		}
	}
	*m = true
	return nil
}
