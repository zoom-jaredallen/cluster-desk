package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	su "clusterdesk.local/clusterdesk/internal/selfupdate"
)

func TestOfflineChannel(t *testing.T) {
	root := t.TempDir()
	seed := filepath.Join(root, "private")
	var pub, signed bytes.Buffer
	if err := run([]string{"init", seed}, nil, &pub); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(seed)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("seed permissions")
	}
	if run([]string{"init", seed}, nil, &pub) == nil {
		t.Fatal("overwrote signing identity")
	}
	chart := []byte("reviewed chart bytes")
	v := "1.5.0-rc.80"
	name := filepath.Join(root, "cluster-desk-"+v+".tgz")
	write := func(p string, b []byte) {
		t.Helper()
		if err := os.WriteFile(p, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(name, chart)
	key := filepath.Join(root, "pub")
	write(key, pub.Bytes())
	release := su.Release{Version: v, Commit: strings.Repeat("a", 40), Chart: su.Hash(chart), Index: su.Hash([]byte("index")), ARM64: su.Hash([]byte("arm")), AMD64: su.Hash([]byte("amd")), Protocol: 1, MinimumKubernetes: "1.30.0"}
	data, err := json.Marshal(su.Feed{Channel: "preview", Revision: 5, Expires: time.Now().Add(time.Hour), Releases: []su.Release{release}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(seed, 0644); err != nil {
		t.Fatal(err)
	}
	if run([]string{seed}, bytes.NewReader(data), &signed) == nil || signed.Len() != 0 {
		t.Fatal("signed with an exposed seed")
	}
	if err := os.Chmod(seed, 0600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{seed}, bytes.NewReader(data), &signed); err != nil {
		t.Fatal(err)
	}
	verify := func(channel, floor string) error {
		return run([]string{"verify", key, channel, floor, root}, bytes.NewReader(signed.Bytes()), &bytes.Buffer{})
	}
	if err := verify("preview", "5"); err != nil {
		t.Fatal(err)
	}
	if verify("stable", "5") == nil || verify("preview", "6") == nil || verify("preview", "0") == nil {
		t.Fatal("invalid channel or revision accepted")
	}
	var other bytes.Buffer
	if err := run([]string{"init", filepath.Join(root, "different")}, nil, &other); err != nil {
		t.Fatal(err)
	}
	write(key, other.Bytes())
	if verify("preview", "5") == nil {
		t.Fatal("untrusted signer accepted")
	}
	write(key, pub.Bytes())
	write(name, []byte("wrong archive"))
	if verify("preview", "5") == nil {
		t.Fatal("changed chart accepted")
	}
	write(name, chart)
	signed.WriteString("x")
	if verify("preview", "5") == nil {
		t.Fatal("malformed signature envelope accepted")
	}
}
