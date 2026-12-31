package app

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/internal/state"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

type s3ArchiveBucket struct {
	api            *s3.Client
	endpoint       *url.URL
	bucket, prefix string
}

func (b *s3ArchiveBucket) destination() string {
	return b.endpoint.String() + "/" + b.bucket + "/" + b.prefix
}

func (d *Desk) ConfigureRemote() error {
	env := func(k string) string { return os.Getenv("CLUSTERDESK_S3_" + k) }
	if env("ENDPOINT") == "" {
		return nil
	}
	pathStyle, e := strconv.ParseBool(env("PATH_STYLE"))
	if e != nil {
		return errors.New("set CLUSTERDESK_S3_PATH_STYLE to true or false")
	}
	b, e := newArchiveBucket(env("ENDPOINT"), env("REGION"), env("BUCKET"), env("PREFIX"), env("CREDENTIALS_DIR"), pathStyle)
	if e != nil {
		return e
	}
	days, e := daySetting("CLUSTERDESK_S3_RETENTION_DAYS", 30)
	if e != nil {
		return e
	}
	verify, e := daySetting("CLUSTERDESK_S3_VERIFY_DAYS", 7)
	if e != nil {
		return e
	}
	return d.enableRemote(b, b.destination(), days, verify)
}
func newArchiveBucket(endpoint, region, bucket, prefix, dir string, pathStyle bool) (*s3ArchiveBucket, error) {
	u, e := url.Parse(endpoint)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Opaque != "" || strings.TrimSuffix(endpoint, "/") != "https://"+u.Host || strings.HasSuffix(u.Host, ":") {
		return nil, errors.New("S3 requires an HTTPS origin without credentials, path, query or fragment")
	}
	if u.Port() != "" {
		n, e := strconv.ParseUint(u.Port(), 10, 16)
		if e != nil || n == 0 {
			return nil, errors.New("invalid S3 endpoint port")
		}
	}
	u.Path = ""
	prefix = strings.TrimSuffix(prefix, "/")
	if !regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`).MatchString(bucket) || strings.Contains(bucket, "..") || net.ParseIP(bucket) != nil || !regexp.MustCompile(`^[a-zA-Z0-9-]{1,64}$`).MatchString(region) || !filepath.IsAbs(dir) || len(prefix) > 512 {
		return nil, errors.New("invalid S3 bucket, region, credential directory or prefix")
	}
	segment := regexp.MustCompile(`^[a-zA-Z0-9_-][a-zA-Z0-9._-]*$`)
	for _, s := range strings.Split(prefix, "/") {
		if !segment.MatchString(s) {
			return nil, errors.New("set a dedicated S3 prefix with simple path segments")
		}
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	ca, e := os.ReadFile(filepath.Join(dir, "ca.crt"))
	if e == nil {
		roots := x509.NewCertPool()
		if !roots.AppendCertsFromPEM(ca) {
			return nil, errors.New("invalid S3 CA bundle")
		}
		transport.TLSClientConfig.RootCAs = roots
	} else if !os.IsNotExist(e) {
		return nil, errors.New("cannot read S3 CA bundle")
	}
	client := &http.Client{Transport: transport, Timeout: 45 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	// Read the projected Secret for each signature so rotation requires no restart.
	credentials := aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
		read := func(name string, optional bool) (string, error) {
			data, e := os.ReadFile(filepath.Join(dir, name))
			if optional && os.IsNotExist(e) {
				return "", nil
			}
			value := strings.TrimSpace(string(data))
			if e != nil || value == "" || len(value) > 16384 {
				return "", errors.New("missing or invalid mounted S3 credential")
			}
			return value, nil
		}
		id, e := read("accessKeyId", false)
		if e != nil {
			return aws.Credentials{}, e
		}
		secret, e := read("secretAccessKey", false)
		if e != nil {
			return aws.Credentials{}, e
		}
		token, e := read("sessionToken", true)
		if e != nil {
			return aws.Credentials{}, e
		}
		return aws.Credentials{AccessKeyID: id, SecretAccessKey: secret, SessionToken: token, Source: "mounted Secret"}, nil
	})
	api := s3.New(s3.Options{Region: region, BaseEndpoint: aws.String(u.String()), UsePathStyle: pathStyle, HTTPClient: client, Credentials: credentials, RetryMaxAttempts: 2, RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired, ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired})
	return &s3ArchiveBucket{api: api, endpoint: u, bucket: bucket, prefix: prefix + "/"}, nil
}

// A maximum policy of 3,650 days at one scheduled archive per hour
// produces 87,600 objects. Leave room for manual and safety copies.
const (
	remotePageLimit = 100
	remotePageSize  = 1000
)

func (b *s3ArchiveBucket) List(ctx context.Context, owned int) (remoteInventory, error) {
	prefix := b.prefix + "desk-"
	p := s3.NewListObjectsV2Paginator(b.api, &s3.ListObjectsV2Input{Bucket: aws.String(b.bucket), Prefix: aws.String(prefix), MaxKeys: aws.Int32(remotePageSize)})
	var result remoteInventory
	tokens := make(map[string]bool)
	for page := 0; p.HasMorePages(); page++ {
		if page >= remotePageLimit {
			return nil, errRemoteInventoryLimit
		}
		out, e := p.NextPage(ctx)
		if e != nil {
			return nil, e
		}
		next := aws.ToString(out.NextContinuationToken)
		if out.IsTruncated == nil || *out.IsTruncated != (next != "") || tokens[next] ||
			len(out.Contents) > remotePageSize || (out.KeyCount != nil && int(*out.KeyCount) != len(out.Contents)) {
			return nil, errors.New("incomplete remote inventory")
		}
		tokens[next] = true
		if page == 0 {
			// Size for a repeat sync only after pagination is confirmed. The
			// journal cannot set the page limit or supply inventory evidence.
			capacity := len(out.Contents)
			if *out.IsTruncated {
				capacity = max(capacity, min(owned, remotePageLimit*remotePageSize))
			}
			result = make(remoteInventory, capacity)
		}
		for _, o := range out.Contents {
			key := aws.ToString(o.Key)
			if !strings.HasPrefix(key, prefix) {
				return nil, errors.New("missing or out-of-scope remote object key")
			}
			name := strings.TrimPrefix(key, b.prefix)
			if !backupName.MatchString(name) {
				continue
			}
			if _, duplicate := result[name]; duplicate || o.Size == nil || aws.ToInt64(o.Size) < 0 || aws.ToString(o.ETag) == "" {
				return nil, errors.New("ambiguous remote archive metadata")
			}
			result[name] = remoteObject{Tag: aws.ToString(o.ETag), Modified: aws.ToTime(o.LastModified), Size: *o.Size}
		}
	}
	return result, nil
}
func (b *s3ArchiveBucket) Put(ctx context.Context, name string, data []byte) (string, error) {
	if !backupName.MatchString(name) || len(data) > state.MaxArchive {
		return "", state.ErrArchive
	}
	out, e := b.api.PutObject(ctx, &s3.PutObjectInput{Bucket: aws.String(b.bucket), Key: aws.String(b.prefix + name), Body: bytes.NewReader(data), ContentType: aws.String("application/octet-stream"), IfNoneMatch: aws.String("*")})
	if e != nil {
		var response interface{ HTTPStatusCode() int }
		if errors.As(e, &response) && response.HTTPStatusCode() == http.StatusPreconditionFailed {
			return "", errRemoteExists
		}
		return "", e
	}
	return aws.ToString(out.ETag), nil
}
func (b *s3ArchiveBucket) Get(ctx context.Context, name, tag string) ([]byte, error) {
	if !backupName.MatchString(name) || tag == "" {
		return nil, state.ErrArchive
	}
	out, e := b.api.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(b.bucket), Key: aws.String(b.prefix + name), IfMatch: aws.String(tag)})
	if e != nil {
		return nil, e
	}
	defer out.Body.Close()
	if aws.ToString(out.ETag) != tag {
		return nil, state.ErrArchive
	}
	data, e := io.ReadAll(io.LimitReader(out.Body, state.MaxArchive+1))
	if e != nil || len(data) > state.MaxArchive {
		return nil, state.ErrArchive
	}
	return data, nil
}
func (b *s3ArchiveBucket) Delete(ctx context.Context, name, tag string) error {
	if !backupName.MatchString(name) || tag == "" {
		return state.ErrArchive
	}
	bucket, key := aws.String(b.bucket), aws.String(b.prefix+name)
	// Some compatible servers ignore conditional DELETE. Require an exclusive
	// prefix and check the current ETag immediately before sending If-Match.
	head, e := b.api.HeadObject(ctx, &s3.HeadObjectInput{Bucket: bucket, Key: key})
	if e != nil {
		return e
	}
	if aws.ToString(head.ETag) != tag {
		return errors.New("remote archive changed")
	}
	_, e = b.api.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: bucket, Key: key, IfMatch: aws.String(tag)})
	return e
}
