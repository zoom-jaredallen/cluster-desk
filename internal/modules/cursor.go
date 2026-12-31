package modules

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"slices"
)

const (
	maxCursorLength  = 8192
	maxCursorHistory = 32
	cursorHeader     = 3
	cursorFormat     = 1
)

type cursorDigest [16]byte

func cursorFingerprint(token string) cursorDigest {
	sum := sha256.Sum256([]byte(token))
	return cursorDigest(sum[:len(cursorDigest{})])
}

// A cursor is only a position. Every call still checks discovery and reads
// Kubernetes with the active caller's client. Restarting invalidates cursors.
type position struct {
	Resource int
	Continue string
	recent   []cursorDigest
}

var cursorKey = func() []byte { b := make([]byte, 32); rand.Read(b); return b }()

func cursorMAC(scope string, b []byte) []byte {
	m := hmac.New(sha256.New, cursorKey)
	m.Write([]byte(scope))
	m.Write(b)
	return m.Sum(nil)
}

func (p *position) advance(next string) bool {
	if next == p.Continue || slices.Contains(p.recent, cursorFingerprint(next)) {
		return false
	}
	if p.Continue != "" {
		if len(p.recent) == maxCursorHistory {
			p.recent = p.recent[1:]
		}
		p.recent = append(p.recent, cursorFingerprint(p.Continue))
	}
	p.Continue = next
	return true
}

func (p position) encode(scope string) string {
	// Compact payload keeps room for at least the latest digest at the
	// previous JSON cursor size. Discard older digests first at the bound.
	room := maxCursorLength*3/4 - sha256.Size - cursorHeader - len(p.Continue)
	if room < 0 {
		return ""
	}
	count := min(len(p.recent), room/len(cursorDigest{}))
	payload := make([]byte, 0, cursorHeader+count*len(cursorDigest{})+len(p.Continue))
	payload = append(payload, cursorFormat, byte(p.Resource), byte(count))
	for _, digest := range p.recent[len(p.recent)-count:] {
		payload = append(payload, digest[:]...)
	}
	payload = append(payload, p.Continue...)
	return base64.RawURLEncoding.EncodeToString(append(cursorMAC(scope, payload), payload...))
}

func (p *position) decode(scope, token string) bool {
	if token == "" {
		return true
	}
	if len(token) > maxCursorLength {
		return false
	}
	b, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil || len(b) <= sha256.Size || !hmac.Equal(b[:sha256.Size], cursorMAC(scope, b[sha256.Size:])) {
		return false
	}
	payload := b[sha256.Size:]
	if payload[0] == '{' {
		// Previously issued positions have no cursor history.
		return json.Unmarshal(payload, p) == nil
	}
	if len(payload) < cursorHeader || payload[0] != cursorFormat {
		return false
	}
	count := int(payload[2])
	end := cursorHeader + count*len(cursorDigest{})
	if count > maxCursorHistory || end > len(payload) {
		return false
	}
	p.Resource = int(payload[1])
	p.recent = make([]cursorDigest, count)
	for i := range p.recent {
		start := cursorHeader + i*len(cursorDigest{})
		copy(p.recent[i][:], payload[start:start+len(cursorDigest{})])
	}
	p.Continue = string(payload[end:])
	return true
}
