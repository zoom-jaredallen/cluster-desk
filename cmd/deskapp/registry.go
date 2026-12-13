package main

import (
	"clusterdesk.local/clusterdesk/sdk/marketplace"
	"clusterdesk.local/clusterdesk/sdk/viewer"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// Transport is deliberately offline. Neither Git credentials nor an OCI
// registry token are sent to Cluster Desk. Git and OCI clients stage content.
func snapshot(source, root, pin string) ([]byte, error) {
	switch source {
	case "git":
		if !regexp.MustCompile("^[a-f0-9]{40}$").MatchString(pin) {
			return nil, errors.New("expected a full Git commit")
		}
		git := func(args ...string) ([]byte, error) {
			return exec.Command("git", append([]string{"--no-replace-objects", "-C", root, "cat-file"}, args...)...).Output()
		}
		if t, e := git("-t", pin); e != nil || string(t) != "commit\n" {
			return nil, errors.New("unknown Git commit")
		}
		ref := pin + ":index.json"
		n, e := git("-s", ref)
		var size int
		if e != nil {
			return nil, e
		}
		if _, e = fmt.Sscan(string(n), &size); e != nil || size < 1 || size > marketplace.MaxBytes {
			return nil, errors.New("invalid Git index size")
		}
		return git("blob", ref)
	case "oci":
		if !regexp.MustCompile("^sha256:[a-f0-9]{64}$").MatchString(pin) {
			return nil, errors.New("expected SHA-256 OCI layer digest")
		}
		b, e := read(filepath.Join(root, "blobs", "sha256", strings.TrimPrefix(pin, "sha256:")), marketplace.MaxBytes)
		if e != nil {
			return nil, e
		}
		if fmt.Sprintf("sha256:%x", sha256.Sum256(b)) != pin {
			return nil, errors.New("OCI layer digest mismatch")
		}
		return b, nil
	}
	return nil, errors.New("expected git or oci")
}
func registry(args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	switch args[0] {
	case "sign":
		if len(args) != 3 {
			return errors.New(usage)
		}
		info, e := os.Stat(args[2])
		if e != nil || info.Mode().Perm()&0077 != 0 {
			return errors.New("restrict the publisher private key to the owner (chmod 600)")
		}
		pem, e := read(args[2], 4096)
		if e != nil {
			return e
		}
		defer clear(pem)
		key, e := viewer.ParsePrivateKey(pem)
		if e != nil {
			return e
		}
		defer clear(key)
		b, e := read(args[1], marketplace.MaxBytes)
		if e != nil {
			return e
		}
		sig, e := marketplace.Sign(b, key)
		if e != nil {
			return e
		}
		fmt.Println(sig)
		return nil
	case "verify", "git", "oci":
		var b []byte
		var err error
		if args[0] == "verify" && len(args) == 4 {
			b, err = read(args[1], marketplace.MaxBytes)
		} else if args[0] != "verify" && len(args) == 5 {
			b, err = snapshot(args[0], args[1], args[2])
		} else {
			return errors.New(usage)
		}
		if err != nil {
			return err
		}
		sig, e := read(args[len(args)-2], 256)
		if e != nil {
			return e
		}
		raw, e := read(args[len(args)-1], marketplace.MaxBytes)
		if e != nil {
			return e
		}
		policy, e := marketplace.NewStore(raw)
		if e != nil {
			return e
		}
		idx, fp, e := policy.Verify(b, string(sig))
		if e != nil {
			return e
		}
		if args[0] == "verify" {
			fmt.Printf("Verified %s/%s revision %d (%d packages), SHA-256 key %s\n", idx.Publisher, idx.Repository, idx.Revision, len(idx.Packages), fp)
			return nil
		}
		_, e = os.Stdout.Write(b)
		return e
	}
	return errors.New(usage)
}
