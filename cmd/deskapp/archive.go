package main

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"

	"clusterdesk.local/clusterdesk/sdk/viewer"
)

// A viewer distribution is a transport for exactly the two files accepted
// by Marketplace. Never walk the project tree or package the signer's key.
func distribution(manifest []byte, signature string) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range []struct {
		name string
		data []byte
	}{
		{"app.json", manifest}, {"app.json.sig", []byte(signature)},
	} {
		// Store exact bytes, with a fixed DOS date of 1980-01-01.
		entry, err := zw.CreateHeader(&zip.FileHeader{Name: f.name, Method: zip.Store, ModifiedDate: 33})
		if err != nil {
			return nil, err
		}
		if _, err := entry.Write(f.data); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func verifyDistribution(archive []byte, pub ed25519.PublicKey) (viewer.Report, error) {
	var empty viewer.Report
	invalid := errors.New("expected a deskapp ZIP containing only app.json and app.json.sig")
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil || len(zr.File) != 2 {
		return empty, invalid
	}
	var pair [2][]byte
	for i, f := range zr.File {
		limit := []int64{64 << 10, 256}[i]
		if f.Name != []string{"app.json", "app.json.sig"}[i] || f.Method != zip.Store || !f.Mode().IsRegular() || f.UncompressedSize64 > uint64(limit) {
			return empty, invalid
		}
		reader, err := f.Open()
		if err != nil {
			return empty, invalid
		}
		pair[i], err = io.ReadAll(io.LimitReader(reader, limit+1))
		reader.Close()
		if err != nil || int64(len(pair[i])) > limit {
			return empty, invalid
		}
	}
	signature := string(pair[1])
	if err := viewer.Verify(pair[0], signature, pub); err != nil {
		return empty, err
	}
	// Reject extra local entries, comments, trailing bytes and alternate paths.
	canonical, err := distribution(pair[0], signature)
	if err != nil || !bytes.Equal(canonical, archive) {
		return empty, invalid
	}
	return viewer.Inspect(pair[0])
}

func createDistribution(dir, keyPath, out string) error {
	root, err := openProject(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	data, _, err := projectManifest(root)
	if err != nil {
		return err
	}
	if err := verifyReport(root, data); err != nil {
		return err
	}
	info, err := os.Stat(keyPath)
	if err != nil {
		return err
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return errors.New("restrict the signing key to the owner (chmod 600)")
	}
	keyBytes, err := read(keyPath, 4096)
	if err != nil {
		return err
	}
	defer clear(keyBytes)
	key, err := viewer.ParsePrivateKey(keyBytes)
	if err != nil {
		return err
	}
	defer clear(key)
	signature, err := viewer.Sign(data, key)
	if err != nil {
		return err
	}
	archive, err := distribution(data, signature)
	if err != nil {
		return err
	}
	pub := key.Public().(ed25519.PublicKey)
	report, err := verifyDistribution(archive, pub)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(archive)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		os.Remove(out)
		return err
	}
	return printDistribution(archive, report, pub)
}

func printDistribution(data []byte, report viewer.Report, pub ed25519.PublicKey) error {
	return json.NewEncoder(os.Stdout).Encode(struct {
		viewer.Report
		ArchiveSHA256        string `json:"archiveSHA256"`
		PublisherFingerprint string `json:"publisherFingerprint"`
	}{report, fmt.Sprintf("%x", sha256.Sum256(data)), viewer.Fingerprint(pub)})
}

func runArchive(command string, args []string) error {
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	if command == "package" {
		key := flags.String("key", "", "private Ed25519 signing key in PKCS#8 PEM format")
		out := flags.String("out", "", "path of new ZIP file")
		if err := flags.Parse(args); err != nil {
			return err
		}
		if *key == "" || *out == "" || flags.NArg() > 1 {
			return errors.New("usage: deskapp package -key SIGNING.pem -out VIEWER.zip [DIRECTORY]")
		}
		return createDistribution(flags.Arg(0), *key, *out)
	}
	trusted := flags.String("public-key", "", "trusted Ed25519 public key in PKIX PEM format")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *trusted == "" || flags.NArg() != 1 {
		return errors.New("usage: deskapp verify -public-key TRUSTED.pem VIEWER.zip")
	}
	keyBytes, err := read(*trusted, 4096)
	if err != nil {
		return err
	}
	pub, err := viewer.ParsePublicKey(keyBytes)
	if err != nil {
		return err
	}
	data, err := read(flags.Arg(0), 70<<10)
	if err != nil {
		return err
	}
	report, err := verifyDistribution(data, pub)
	if err != nil {
		return err
	}
	return printDistribution(data, report, pub)
}
