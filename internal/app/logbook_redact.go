package app

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	logbookCredential = regexp.MustCompile(`(?i)(["']?(?:authorization|proxy-authorization|password|passwd|pwd|token|access[_-]?token|refresh[_-]?token|id[_-]?token|api[_-]?key|client[_-]?secret|private[_-]?key|secret|cookie|set-cookie)["']?[[:blank:]]*[:=][[:blank:]]*)(?:"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|(?:bearer|basic)[[:blank:]]+[^[:space:],;]+|[^[:space:],;]+)`)
	logbookBearer     = regexp.MustCompile(`(?i)\b(?:bearer|basic)[[:blank:]]+[A-Za-z0-9+/_.=-]{8,}`)
	logbookJWT        = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]+\.eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+`)
	logbookURLAuth    = regexp.MustCompile(`(?i)(https?://)[^/@[:space:]]+:[^/@[:space:]]+@`)
	logbookPEMBegin   = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----`)
	logbookPEMEnd     = regexp.MustCompile(`-----END [A-Z0-9 ]*PRIVATE KEY-----`)
)

type logbookRedactor struct{ privateKey bool }

func (r *logbookRedactor) line(text string) (string, bool) {
	if logbookPEMBegin.MatchString(text) {
		r.privateKey = true
	}
	if r.privateKey || logbookPEMEnd.MatchString(text) {
		if logbookPEMEnd.MatchString(text) {
			r.privateKey = false
		}
		return "[redacted]", false
	}
	text = strings.Map(func(r rune) rune {
		if r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r)) {
			return '�'
		}
		return r
	}, text)
	text = logbookCredential.ReplaceAllString(text, "${1}[redacted]")
	text = logbookBearer.ReplaceAllString(text, "[redacted]")
	text = logbookJWT.ReplaceAllString(text, "[redacted]")
	text = logbookURLAuth.ReplaceAllString(text, "${1}[redacted]@")
	if len(text) <= logbookMaxLineBytes {
		return text, false
	}
	end := logbookMaxLineBytes - len("…")
	for !utf8.RuneStart(text[end]) {
		end--
	}
	return text[:end] + "…", true
}
