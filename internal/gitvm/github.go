package gitvm

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

var oid = regexp.MustCompile(`^[0-9a-f]{40}$`)
var networkError = errors.New("GitHub could not verify the request. Check repository access and branch rules. For a submitted commit, check Git before retrying.")

type Git struct {
	Repo, Branch, Token string
	Transport           http.RoundTripper
}

func (g Git) Valid() bool {
	return strings.Count(g.Repo, "/") == 1 && SafePath(g.Repo) && SafePath(g.Branch)
}
func (g Git) call(ctx context.Context, query string, vars map[string]any, out any) error {
	if !g.Valid() || len(g.Token) < 16 || len(g.Token) > 512 || strings.ContainsAny(g.Token, " \r\n\t") {
		return networkError
	}
	payload, _ := json.Marshal(map[string]any{"query": query, "variables": vars})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.github.com/graphql", bytes.NewReader(payload))
	if err != nil {
		return networkError
	}
	req.Header.Set("Authorization", "Bearer "+g.Token)
	req.Header.Set("Content-Type", "application/json")
	h := http.Client{Timeout: 12 * time.Second, Transport: g.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := h.Do(req)
	if err != nil {
		return networkError
	}
	defer resp.Body.Close()
	var result struct {
		Data   json.RawMessage
		Errors []json.RawMessage
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&result) != nil || len(result.Errors) > 0 || json.Unmarshal(result.Data, out) != nil {
		return networkError
	}
	return nil
}
func (g Git) vars() map[string]any {
	o, n, _ := strings.Cut(g.Repo, "/")
	return map[string]any{"o": o, "n": n}
}
func (g Git) Head(ctx context.Context) (string, error) {
	var r struct {
		Repository struct {
			Ref struct{ Target struct{ OID string } }
		}
	}
	v := g.vars()
	v["ref"] = "refs/heads/" + g.Branch
	err := g.call(ctx, `query($o:String!,$n:String!,$ref:String!){repository(owner:$o,name:$n){ref(qualifiedName:$ref){target{oid}}}}`, v, &r)
	sha := r.Repository.Ref.Target.OID
	if err != nil || !oid.MatchString(sha) {
		return "", networkError
	}
	return sha, nil
}
func (g Git) File(ctx context.Context, sha, p string) (string, error) {
	if !oid.MatchString(sha) || !SafePath(p) {
		return "", unsafe
	}
	var r struct {
		Repository *struct {
			Object *struct {
				Text        *string
				IsTruncated bool
			}
		}
	}
	v := g.vars()
	v["file"] = sha + ":" + p
	err := g.call(ctx, `query($o:String!,$n:String!,$file:String!){repository(owner:$o,name:$n){object(expression:$file){... on Blob{text isTruncated}}}}`, v, &r)
	if err != nil || r.Repository == nil {
		return "", networkError
	}
	obj := r.Repository.Object
	if obj == nil {
		return "", errMissing
	}
	if obj.Text == nil || obj.IsTruncated {
		return "", unsafe
	}
	return *obj.Text, nil
}

var errMissing = errors.New("File missing at the applied revision. Check the path relative to the Flux root.")

func (g Git) Commit(ctx context.Context, sha, title string, changes ...Change) (string, error) {
	if !oid.MatchString(sha) || len(changes) == 0 {
		return "", unsafe
	}
	var additions []map[string]string
	for _, c := range changes {
		if !SafePath(c.Path) {
			return "", unsafe
		}
		additions = append(additions, map[string]string{"path": c.Path, "contents": base64.StdEncoding.EncodeToString([]byte(c.Content))})
	}
	input := map[string]any{"branch": map[string]string{"repositoryNameWithOwner": g.Repo, "branchName": g.Branch}, "expectedHeadOid": sha, "message": map[string]string{"headline": title}, "fileChanges": map[string]any{"additions": additions}}
	var r struct {
		CreateCommitOnBranch struct{ Commit struct{ OID string } }
	}
	err := g.call(ctx, `mutation($input:CreateCommitOnBranchInput!){createCommitOnBranch(input:$input){commit{oid}}}`, map[string]any{"input": input}, &r)
	id := r.CreateCommitOnBranch.Commit.OID
	if err != nil || !oid.MatchString(id) {
		return "", networkError
	}
	return id, nil
}
