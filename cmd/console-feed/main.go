// Sign an operator-reviewed release index offline. No tag, publication or deployment.
package main

import (
	su "clusterdesk.local/clusterdesk/internal/selfupdate"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: console-feed private-seed-file < reviewed.json > signed.json")
		os.Exit(2)
	}
	info, e := os.Stat(os.Args[1])
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		panic("supply a private mode 0600 seed file")
	}
	raw, e := os.ReadFile(os.Args[1])
	if e != nil {
		panic("unavailable seed")
	}
	seed, e := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if e != nil || len(seed) != ed25519.SeedSize {
		panic("expected base64 Ed25519 seed")
	}
	key := ed25519.NewKeyFromSeed(seed)
	var feed su.Feed
	decoder := json.NewDecoder(os.Stdin)
	decoder.DisallowUnknownFields()
	if decoder.Decode(&feed) != nil || decoder.Decode(new(any)) != io.EOF {
		panic("invalid release index")
	}
	b, e := su.Sign(feed, key)
	if e != nil {
		panic(e)
	}
	pub := key.Public().(ed25519.PublicKey)
	if _, e = su.Verify(b, pub, feed.Channel, 1, time.Now()); e != nil {
		panic(e)
	}
	fmt.Fprintln(os.Stderr, "Public key", base64.StdEncoding.EncodeToString(pub))
	if _, e = os.Stdout.Write(b); e != nil {
		panic(e)
	}
}
