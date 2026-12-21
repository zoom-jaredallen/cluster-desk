// Sign and verify operator-reviewed console release channels offline.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	su "clusterdesk.local/clusterdesk/internal/selfupdate"
)

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "console-feed:", err)
		os.Exit(1)
	}
}

func run(args []string, in io.Reader, out io.Writer) error {
	switch {
	case len(args) == 2 && args[0] == "init":
		return initKey(args[1], out)
	case len(args) == 5 && args[0] == "verify":
		floor, err := strconv.Atoi(args[3])
		if err != nil || floor < 1 {
			return errors.New("expected a positive minimum revision")
		}
		return verify(args[1], args[2], floor, args[4], in, out)
	case len(args) == 1 && args[0] != "init" && args[0] != "verify":
		return sign(args[0], in, out)
	default:
		return errors.New("usage: console-feed init SEED | console-feed SEED < reviewed.json | console-feed verify PUBLIC_KEY CHANNEL MIN_REVISION CHART_DIR < signed.json")
	}
}

// Exclusive creation protects the existing trust root on a repeat invocation.
func initKey(path string, out io.Writer) error {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, writeErr := fmt.Fprintln(f, base64.StdEncoding.EncodeToString(key.Seed()))
	if err := errors.Join(writeErr, f.Sync(), f.Close()); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, base64.StdEncoding.EncodeToString(pub))
	return err
}

func sign(path string, in io.Reader, out io.Writer) error {
	f, err := os.Open(path)
	if err != nil {
		return errors.New("unavailable seed")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 128 {
		return errors.New("supply a private mode 0600 seed file")
	}
	raw, err := io.ReadAll(io.LimitReader(f, 129))
	if err != nil {
		return errors.New("unavailable seed")
	}
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || len(seed) != ed25519.SeedSize {
		return errors.New("expected base64 Ed25519 seed")
	}
	key := ed25519.NewKeyFromSeed(seed)
	var feed su.Feed
	decoder := json.NewDecoder(in)
	decoder.DisallowUnknownFields()
	if decoder.Decode(&feed) != nil || decoder.Decode(new(any)) != io.EOF {
		return errors.New("invalid release index")
	}
	b, err := su.Sign(feed, key)
	if err != nil {
		return err
	}
	pub := key.Public().(ed25519.PublicKey)
	if _, err = su.Verify(b, pub, feed.Channel, 1, time.Now()); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "Public key", base64.StdEncoding.EncodeToString(pub))
	_, err = out.Write(b)
	return err
}

func verify(path, channel string, floor int, dir string, in io.Reader, out io.Writer) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	pub, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return errors.New("expected a base64 Ed25519 public key")
	}
	b, err := io.ReadAll(io.LimitReader(in, (128<<10)+1))
	if err != nil {
		return err
	}
	feed, err := su.Verify(b, pub, channel, floor, time.Now())
	if err != nil {
		return err
	}
	for _, r := range feed.Releases {
		if r.Withdrawn {
			continue
		}
		// Verify the exact archived bytes, including supported predecessors.
		f, err := os.Open(filepath.Join(dir, "cluster-desk-"+r.Version+".tgz"))
		if err != nil {
			return err
		}
		data, readErr := io.ReadAll(io.LimitReader(f, (8<<20)+1))
		if err := errors.Join(readErr, f.Close()); err != nil {
			return err
		}
		if len(data) == 0 || len(data) > 8<<20 || su.Hash(data) != r.Chart {
			return fmt.Errorf("invalid chart archive for %s", r.Version)
		}
	}
	_, err = fmt.Fprintf(out, "Verified %s revision %d\n", feed.Channel, feed.Revision)
	return err
}
