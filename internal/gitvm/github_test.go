package gitvm

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net/http"
	"strings"
	"testing"
	"time"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestBootstrapAndRotate(t *testing.T) {
	key, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		t.Fatal(e)
	}
	c := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, e := x509.CreateCertificate(rand.Reader, c, c, &key.PublicKey, key)
	if e != nil {
		t.Fatal(e)
	}
	cert := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	sha := strings.Repeat("a", 40)
	id := strings.Repeat("b", 40)
	files := map[string]string{"app/kustomization.yaml": "resources:\n  - deployment.yaml\n"}
	commits := 0
	token := "github_pat_disposable_test"
	g := Git{Repo: "org/lab", Branch: "main", Token: token}
	g.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://api.github.com/graphql" || r.Header.Get("Authorization") != "Bearer "+token {
			t.Fatal("destination or auth")
		}
		var q struct {
			Variables struct {
				Ref, File string
				Input     struct {
					ExpectedHeadOid string
					Branch          struct{ BranchName, RepositoryNameWithOwner string }
					FileChanges     struct {
						Additions []struct{ Path, Contents string }
					}
				}
			}
		}
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			t.Fatal("body")
		}
		v := q.Variables
		var data any
		switch {
		case v.Ref == "refs/heads/main":
			data = map[string]any{"repository": map[string]any{"ref": map[string]any{"target": map[string]string{"oid": sha}}}}
		case strings.HasPrefix(v.File, sha+":"):
			var obj any
			if s, ok := files[strings.TrimPrefix(v.File, sha+":")]; ok {
				obj = map[string]string{"text": s}
			}
			data = map[string]any{"repository": map[string]any{"object": obj}}
		default:
			i := v.Input
			if i.ExpectedHeadOid != sha || i.Branch.BranchName != "main" || i.Branch.RepositoryNameWithOwner != g.Repo {
				t.Fatal("unbound commit")
			}
			commits++
			for _, f := range i.FileChanges.Additions {
				b, e := base64.StdEncoding.DecodeString(f.Contents)
				if e != nil || strings.Contains(string(b), token) {
					t.Fatal("unsafe commit")
				}
				files[f.Path] = string(b)
			}
			data = map[string]any{"createCommitOnBranch": map[string]any{"commit": map[string]string{"oid": id}}}
		}
		b, _ := json.Marshal(map[string]any{"data": data})
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(b)))}, nil
	})
	ctx := context.Background()
	if head, e := g.Head(ctx); e != nil || head != sha {
		t.Fatal("head")
	}
	save := func() (string, error) { return g.Save(ctx, sha, "app", "desk", cert) }
	var previous string
	for range 2 {
		if got, e := save(); e != nil || got != id {
			t.Fatal(got, e)
		}
		next := files["app/"+FileName]
		if next == previous || strings.Count(files["app/kustomization.yaml"], FileName) != 1 {
			t.Fatal("rotation")
		}
		previous = next
	}
	files["app/"+FileName] = strings.Replace(previous, `"encryptedData": {`, `"encryptedData": {"other":"value",`, 1)
	if _, e := save(); e == nil || commits != 2 {
		t.Fatal("overwrote unrelated fields")
	}
	g.Transport = roundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"errors":[{"message":"` + token + `"}]}`))}, nil
	})
	if _, e := g.Commit(ctx, sha, "change", Change{Path: "vm.yaml"}); e == nil || strings.Contains(e.Error(), token) {
		t.Fatal("provider failure must be redacted")
	}
}
