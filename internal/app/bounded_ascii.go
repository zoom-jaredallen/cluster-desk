package app

import "regexp"

// boundedASCII keeps length limits out of the compiled regexp. Go expands
// counted repetitions into instructions that stay in memory for the life
// of the server. Byte counts are equivalent to character counts only for
// these anchored patterns that accept ASCII exclusively.
type boundedASCII struct {
	minBytes, maxBytes int
	pattern            *regexp.Regexp
}

func mustBoundedASCII(minBytes, maxBytes int, pattern string) boundedASCII {
	return boundedASCII{minBytes, maxBytes, regexp.MustCompile(pattern)}
}

func (p boundedASCII) MatchString(value string) bool {
	return len(value) >= p.minBytes && len(value) <= p.maxBytes && p.pattern.MatchString(value)
}
