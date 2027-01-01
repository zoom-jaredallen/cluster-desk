package app

import (
	"math/rand/v2"
	"regexp"
	"strings"
	"testing"
)

// Pin the original length, alphabet and first-character rules independently
// of the more compact expressions compiled into the server.
var asciiValidators = []struct {
	name               string
	match              func(string) bool
	original           *regexp.Regexp
	minBytes, maxBytes int
}{
	{"alertLabelName", alertLabelName.MatchString, regexp.MustCompile("^[a-zA-Z_][a-zA-Z0-9_]{0,127}$"), 1, 128},
	{"placementSegment", placementSegment.MatchString, regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,62}$`), 1, 63},
	{"composeField", composeField.MatchString, regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_.-]{0,47}$`), 1, 48},
	{"deliveryOpaque", deliveryOpaque.MatchString, regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`), 1, 128},
	{"deliveryRevision", deliveryRevision.MatchString, regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:@/+~-]{0,191}$`), 1, 192},
	{"deliveryRange", deliveryRange.MatchString, regexp.MustCompile(`^[vV0-9xX*^~<>=!|][vV0-9A-Za-z*^~<>=!|., +\-]{0,95}$`), 1, 96},
	{"batchID", batchID.MatchString, regexp.MustCompile("^[a-zA-Z0-9_-]{16,80}$"), 16, 80},
	{"dnsSiteID", dnsSiteID.MatchString, regexp.MustCompile("^[a-zA-Z0-9-]{1,64}$"), 1, 64},
	{"driftKind", driftKind.MatchString, regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]{0,62}$`), 1, 63},
	{"driftDisplay", driftDisplay.MatchString, regexp.MustCompile(`^[a-zA-Z0-9_./:@+*^~=<> -]{1,256}$`), 1, 256},
	{"evacuationRequestID", evacuationRequestID.MatchString, regexp.MustCompile(`^[A-Za-z0-9_-]{16,80}$`), 16, 80},
	{"imageAuthService", imageAuthService.MatchString, regexp.MustCompile(`^[A-Za-z0-9._:-]{1,253}$`), 1, 253},
	{"imageTagPattern", imageTagPattern.MatchString, regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`), 1, 128},
	{"pkiReasonPattern", pkiReasonPattern.MatchString, regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,63}$`), 1, 64},
	{"historyUID", historyUID.MatchString, regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`), 1, 128},
	{"sgID", sgID.MatchString, regexp.MustCompile("^[a-f0-9]{16,32}$"), 16, 32},
	{"guestAccount", guestAccount.MatchString, regexp.MustCompile("^[a-z_][a-z0-9_-]{0,31}$"), 1, 32},
}

func TestBoundedASCIIEquivalence(t *testing.T) {
	for _, v := range asciiValidators {
		t.Run(v.name, func(t *testing.T) {
			check := func(s string) {
				t.Helper()
				if got, want := v.match(s), v.original.MatchString(s); got != want {
					t.Fatalf("input %q got %t, want %t", s, got, want)
				}
			}
			fill := "a"
			if v.name == "deliveryRange" {
				fill = "v"
			}
			for n := 0; n <= v.maxBytes+2; n++ {
				check(strings.Repeat(fill, n))
			}
			// Include invalid UTF-8 and test first-character restrictions separately.
			for _, n := range []int{v.minBytes, v.minBytes + 1, v.maxBytes - 1, v.maxBytes} {
				b := []byte(strings.Repeat(fill, n))
				for _, i := range []int{0, n / 2, n - 1} {
					for j := range 256 {
						b[i] = byte(j)
						check(string(b))
					}
					b[i] = fill[0]
				}
			}
			random := rand.New(rand.NewPCG(7, 31))
			for j := range 20000 {
				b := []byte(strings.Repeat(fill, 1+random.IntN(v.maxBytes+2)))
				for range 1 + j%6 {
					b[random.IntN(len(b))] = byte(random.IntN(256))
				}
				check(string(b))
			}
			for _, s := range []string{"é", "a界", "a\n", strings.Repeat("é", 70), strings.Repeat("a", 4096)} {
				check(s)
			}
		})
	}
}

func BenchmarkBoundedASCII(b *testing.B) {
	for _, tc := range []struct {
		name  string
		extra int
	}{{"typical", -1}, {"limit", 0}, {"over", 1}} {
		inputs := make([]string, len(asciiValidators))
		for i, v := range asciiValidators {
			size := v.maxBytes + tc.extra
			if tc.extra < 0 {
				size = 24
			}
			fill := "a"
			if v.name == "deliveryRange" {
				fill = "v"
			}
			inputs[i] = strings.Repeat(fill, size)
		}
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				for i, v := range asciiValidators {
					if v.match(inputs[i]) != (tc.extra <= 0) {
						b.Fatal(v.name)
					}
				}
			}
		})
	}
}
