package files

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Store is where file contents live. Browsers move the bytes themselves,
// with presigned URLs; the API only signs and checks.
type Store interface {
	// PresignPut returns a PUT that stores exactly size bytes of contentType
	// at key: both are signed, so the storage refuses any other length or
	// type (docs/specs/files.md).
	PresignPut(key string, size int64, contentType string, ttl time.Duration) Presigned
	// PresignGet returns a URL that reads key until ttl elapses, answered
	// with the given Content-Disposition.
	PresignGet(key string, ttl time.Duration, disposition string) string
	// PresignMedia returns a GET of key signed as of signedAt (a logo's or
	// banner's URL is signed at the start of the hour, so it stays the same
	// all hour), valid ttl from then, answered with cacheControl as its
	// Cache-Control (MD-T01s).
	PresignMedia(key string, signedAt time.Time, ttl time.Duration, cacheControl string) string
	// Put stores data at key with contentType, from the API itself: a logo's
	// or banner's checked copy (MD-T01s), at most 1 MiB.
	Put(ctx context.Context, key string, data []byte, contentType string) error
	// Stat returns the stored object's size and type, or ErrNotFound.
	Stat(ctx context.Context, key string) (Object, error)
	// Open streams the object's bytes to the API (a file the server parses,
	// such as a roster), or ErrNotFound.
	Open(ctx context.Context, key string) (io.ReadCloser, error)
	// Delete removes the object; a missing one is no error (M1-T23b: a
	// purge retried after a partial run).
	Delete(ctx context.Context, key string) error
}

// Presigned is a request the browser sends as is: Headers must be set
// verbatim (the browser adds Content-Length from the body).
type Presigned struct {
	Method    string            `json:"method"`
	URL       string            `json:"url"`
	Headers   map[string]string `json:"headers"`
	ExpiresAt time.Time         `json:"expires_at"`
}

// Object is what Stat reports.
type Object struct {
	Size        int64
	ContentType string
}

// ErrNotFound is returned by Stat for a missing object.
var ErrNotFound = errors.New("files: object not found")

// S3 is the Store on an S3-compatible API (Cloudflare R2, MinIO), signing
// with AWS Signature Version 4 in query-string form. Requests are path-style
// (<endpoint>/<bucket>/<key>), which both R2 and MinIO serve.
type S3 struct {
	endpoint *url.URL
	bucket   string
	region   string
	keyID    string
	secret   string
	client   *http.Client
	now      func() time.Time
}

// S3Config names the bucket and the credentials.
type S3Config struct {
	Endpoint        string // origin, e.g. https://<account>.r2.cloudflarestorage.com
	Bucket          string
	Region          string // "auto" for R2
	AccessKeyID     string
	SecretAccessKey string
}

// statTimeout bounds one Stat round trip.
const statTimeout = 10 * time.Second

// NewS3 returns the S3 store for c.
func NewS3(c S3Config) (*S3, error) {
	u, err := url.Parse(c.Endpoint)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("files: bad endpoint %q", c.Endpoint)
	}
	return &S3{
		endpoint: u, bucket: c.Bucket, region: c.Region, keyID: c.AccessKeyID, secret: c.SecretAccessKey,
		client: &http.Client{Timeout: statTimeout}, now: time.Now,
	}, nil
}

// PresignPut implements Store. Signing Content-Length and Content-Type is
// what makes the limits hold at the storage: SigV4 recomputes the signature
// from the headers actually sent, so a body of another size or another type
// gets 403 SignatureDoesNotMatch.
func (s *S3) PresignPut(key string, size int64, contentType string, ttl time.Duration) Presigned {
	now := s.now()
	u := s.presign(http.MethodPut, key, now, ttl, map[string]string{
		"content-length": strconv.FormatInt(size, 10),
		"content-type":   contentType,
	}, nil)
	return Presigned{Method: http.MethodPut, URL: u, Headers: map[string]string{"Content-Type": contentType}, ExpiresAt: now.Add(ttl).UTC()}
}

// PresignGet implements Store.
func (s *S3) PresignGet(key string, ttl time.Duration, disposition string) string {
	q := url.Values{}
	if disposition != "" {
		q.Set("response-content-disposition", disposition)
	}
	return s.presign(http.MethodGet, key, s.now(), ttl, nil, q)
}

// PresignMedia implements Store.
func (s *S3) PresignMedia(key string, signedAt time.Time, ttl time.Duration, cacheControl string) string {
	q := url.Values{}
	if cacheControl != "" {
		q.Set("response-cache-control", cacheControl)
	}
	return s.presign(http.MethodGet, key, signedAt, ttl, nil, q)
}

// Put implements Store with a presigned PUT sent by the API.
func (s *S3) Put(ctx context.Context, key string, data []byte, contentType string) error {
	p := s.PresignPut(key, int64(len(data)), contentType, time.Minute)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, p.URL, bytes.NewReader(data))
	if err != nil {
		return err
	}
	for k, v := range p.Headers {
		req.Header.Set(k, v)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("files: put: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("files: put: HTTP %d", resp.StatusCode)
	}
	return nil
}

// Stat implements Store with a presigned HEAD.
func (s *S3) Stat(ctx context.Context, key string) (Object, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, s.presign(http.MethodHead, key, s.now(), time.Minute, nil, nil), nil)
	if err != nil {
		return Object{}, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return Object{}, fmt.Errorf("files: stat: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	switch resp.StatusCode {
	case http.StatusOK:
		return Object{Size: resp.ContentLength, ContentType: resp.Header.Get("Content-Type")}, nil
	case http.StatusNotFound:
		return Object{}, ErrNotFound
	}
	return Object{}, fmt.Errorf("files: stat: HTTP %d", resp.StatusCode)
}

// Open implements Store with a presigned GET; the caller closes the body.
func (s *S3) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.presign(http.MethodGet, key, s.now(), time.Minute, nil, nil), nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("files: open: %w", err)
	}
	switch resp.StatusCode {
	case http.StatusOK:
		return resp.Body, nil
	case http.StatusNotFound:
		resp.Body.Close()
		return nil, ErrNotFound
	}
	resp.Body.Close()
	return nil, fmt.Errorf("files: open: HTTP %d", resp.StatusCode)
}

// Delete implements Store with a presigned DELETE (S3 answers 204, also for
// a missing key).
func (s *S3) Delete(ctx context.Context, key string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, s.presign(http.MethodDelete, key, s.now(), time.Minute, nil, nil), nil)
	if err != nil {
		return err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("files: delete: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	switch resp.StatusCode {
	case http.StatusOK, http.StatusNoContent, http.StatusNotFound:
		return nil
	}
	return fmt.Errorf("files: delete: HTTP %d", resp.StatusCode)
}

// presign builds a SigV4 query-signed URL for method on key (the bucket
// itself when key is empty). headers are signed and must be sent with exactly
// these values (lowercase names); host is always signed. extra is added to
// the signed query (response-* overrides).
func (s *S3) presign(method, key string, now time.Time, ttl time.Duration, headers map[string]string, extra url.Values) string {
	path := "/" + s.bucket
	if key != "" {
		path += "/" + uriEncode(key, false)
	}
	return s.endpoint.Scheme + "://" + s.endpoint.Host + path + "?" + s.signedQuery(method, s.endpoint.Host, path, now, ttl, headers, extra)
}

// signedQuery returns the query string, signature included, of a presigned
// request for path (already URI-encoded) on host.
func (s *S3) signedQuery(method, host, path string, now time.Time, ttl time.Duration, headers map[string]string, extra url.Values) string {
	now = now.UTC()
	amzDate := now.Format("20060102T150405Z")
	day := now.Format("20060102")
	scope := day + "/" + s.region + "/s3/aws4_request"

	signed := map[string]string{"host": host}
	for k, v := range headers {
		signed[k] = v
	}
	names := make([]string, 0, len(signed))
	for k := range signed {
		names = append(names, k)
	}
	sort.Strings(names)
	var canonHeaders strings.Builder
	for _, k := range names {
		canonHeaders.WriteString(k + ":" + strings.TrimSpace(signed[k]) + "\n")
	}

	q := url.Values{}
	for k, vs := range extra {
		q[k] = vs
	}
	q.Set("X-Amz-Algorithm", "AWS4-HMAC-SHA256")
	q.Set("X-Amz-Credential", s.keyID+"/"+scope)
	q.Set("X-Amz-Date", amzDate)
	q.Set("X-Amz-Expires", strconv.Itoa(max(int(ttl/time.Second), 1)))
	q.Set("X-Amz-SignedHeaders", strings.Join(names, ";"))
	query := canonicalQuery(q)

	canonical := strings.Join([]string{method, path, query, canonHeaders.String(), strings.Join(names, ";"), "UNSIGNED-PAYLOAD"}, "\n")
	sum := sha256.Sum256([]byte(canonical))
	toSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + hex.EncodeToString(sum[:])

	k := hmacSHA256([]byte("AWS4"+s.secret), day)
	for _, part := range []string{s.region, "s3", "aws4_request"} {
		k = hmacSHA256(k, part)
	}
	return query + "&X-Amz-Signature=" + hex.EncodeToString(hmacSHA256(k, toSign))
}

func hmacSHA256(key []byte, data string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(data))
	return m.Sum(nil)
}

// canonicalQuery sorts by name and encodes names and values the SigV4 way;
// the same string is sent, so what is signed is what the server sees.
func canonicalQuery(q url.Values) string {
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		vs := append([]string(nil), q[k]...)
		sort.Strings(vs)
		for _, v := range vs {
			parts = append(parts, uriEncode(k, true)+"="+uriEncode(v, true))
		}
	}
	return strings.Join(parts, "&")
}

// uriEncode percent-encodes every byte except the RFC 3986 unreserved
// characters (and '/' when encodeSlash is false), as SigV4 requires.
func uriEncode(s string, encodeSlash bool) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case 'A' <= c && c <= 'Z', 'a' <= c && c <= 'z', '0' <= c && c <= '9', c == '-', c == '_', c == '.', c == '~':
			b.WriteByte(c)
		case c == '/' && !encodeSlash:
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}
