package files

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

// The presigned-URL example of the AWS S3 documentation ("Authenticating
// Requests: Using Query Parameters"): same inputs, same signature.
func TestSignatureMatchesAWSExample(t *testing.T) {
	s := &S3{region: "us-east-1", keyID: "AKIAIOSFODNN7EXAMPLE", secret: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"}
	at := time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC)
	q := s.signedQuery("GET", "examplebucket.s3.amazonaws.com", "/test.txt", at, 86400*time.Second, nil, nil)
	const want = "X-Amz-Signature=aeeed9bbccd4d02ee5c0109b86d86835f995330da4c265957d157751f604d404"
	if !strings.HasSuffix(q, want) {
		t.Fatalf("query %s\nwant suffix %s", q, want)
	}
}

func TestURIEncode(t *testing.T) {
	if got := uriEncode("a b/é~", false); got != "a%20b/%C3%A9~" {
		t.Errorf("path: %s", got)
	}
	if got := uriEncode("attachment; filename=\"a b\"", true); got != "attachment%3B%20filename%3D%22a%20b%22" {
		t.Errorf("query: %s", got)
	}
}

// testBucket is created in the test S3 server if missing; keys are random,
// so runs and parallel tests never collide.
const testBucket = "kourassa-test"

// testStore returns an S3 store on S3_TEST_ENDPOINT (MinIO: `make db-up`;
// `make backend-test` sets it), skipping when unset outside CI. To run the
// storage checks against R2 itself, also set S3_TEST_BUCKET (an existing
// bucket; it is not created) and S3_TEST_ACCESS_KEY_ID /
// S3_TEST_SECRET_ACCESS_KEY (docs/specs/files.md).
func testStore(t testing.TB) *S3 {
	t.Helper()
	ep := os.Getenv("S3_TEST_ENDPOINT")
	if ep == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("S3_TEST_ENDPOINT must be set in CI")
		}
		t.Skip("S3_TEST_ENDPOINT not set (run `make db-up`; `make backend-test` sets it)")
	}
	bucket := os.Getenv("S3_TEST_BUCKET")
	s, err := NewS3(S3Config{
		Endpoint: ep, Bucket: cmp.Or(bucket, testBucket), Region: "auto",
		// The dev MinIO's throwaway credentials (docker-compose.dev.yml).
		AccessKeyID:     cmp.Or(os.Getenv("S3_TEST_ACCESS_KEY_ID"), "kourassa-dev"),
		SecretAccessKey: cmp.Or(os.Getenv("S3_TEST_SECRET_ACCESS_KEY"), "kourassa-dev-secret"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if bucket == "" {
		resp := do(t, http.MethodPut, s.presign(http.MethodPut, "", time.Now(), time.Minute, nil, nil), nil, nil)
		if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusConflict {
			t.Fatalf("create test bucket: HTTP %d %s", resp.StatusCode, resp.body)
		}
	}
	return s
}

type response struct {
	*http.Response
	body string
}

func do(t testing.TB, method, u string, body []byte, headers map[string]string) response {
	t.Helper()
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, u, rd)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return response{resp, string(b)}
}

func randomKey(t testing.TB) string {
	return "t/" + strings.ReplaceAll(t.Name(), "/", "_") + "/" + time.Now().Format("150405.000000000")
}

// The acceptance check of M0-T21: the storage itself refuses an upload whose
// size or type differs from what was signed.
func TestPresignedPutEnforcesSizeAndType(t *testing.T) {
	s := testStore(t)
	body := []byte("\x89PNG\r\n\x1a\n fake image bytes")
	put := func(key string, data []byte, contentType string) response {
		p := s.PresignPut(key, int64(len(body)), "image/png", time.Minute)
		return do(t, p.Method, p.URL, data, map[string]string{"Content-Type": contentType})
	}

	for name, tc := range map[string]struct {
		data []byte
		ct   string
	}{
		"one byte more":  {append(append([]byte(nil), body...), 'x'), "image/png"},
		"one byte less":  {body[:len(body)-1], "image/png"},
		"other type":     {body, "text/html"},
		"type parameter": {body, "image/png; charset=utf-8"},
	} {
		key := randomKey(t) + "-" + strings.ReplaceAll(name, " ", "-")
		if r := put(key, tc.data, tc.ct); r.StatusCode != http.StatusForbidden {
			t.Errorf("%s: HTTP %d %s, want 403", name, r.StatusCode, r.body)
		}
		if _, err := s.Stat(context.Background(), key); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: refused upload was stored (stat err %v)", name, err)
		}
	}

	key := randomKey(t)
	if r := put(key, body, "image/png"); r.StatusCode != http.StatusOK {
		t.Fatalf("exact upload: HTTP %d %s", r.StatusCode, r.body)
	}
	obj, err := s.Stat(context.Background(), key)
	if err != nil || obj.Size != int64(len(body)) || obj.ContentType != "image/png" {
		t.Fatalf("stat: %+v %v", obj, err)
	}
}

func TestPresignedGetAndExpiry(t *testing.T) {
	s := testStore(t)
	key := randomKey(t)
	body := []byte("%PDF-1.7 hello")
	p := s.PresignPut(key, int64(len(body)), "application/pdf", time.Minute)
	if r := do(t, p.Method, p.URL, body, p.Headers); r.StatusCode != http.StatusOK {
		t.Fatalf("upload: HTTP %d %s", r.StatusCode, r.body)
	}

	r := do(t, http.MethodGet, s.PresignGet(key, time.Minute, `attachment; filename="notes.pdf"`), nil, nil)
	if r.StatusCode != http.StatusOK || r.body != string(body) {
		t.Fatalf("get: HTTP %d %q", r.StatusCode, r.body)
	}
	if cd := r.Header.Get("Content-Disposition"); cd != `attachment; filename="notes.pdf"` {
		t.Errorf("content-disposition %q", cd)
	}
	if ct := r.Header.Get("Content-Type"); ct != "application/pdf" {
		t.Errorf("content-type %q", ct)
	}

	// A URL signed two minutes ago for one minute has expired.
	s.now = func() time.Time { return time.Now().Add(-2 * time.Minute) }
	if r := do(t, http.MethodGet, s.PresignGet(key, time.Minute, ""), nil, nil); r.StatusCode != http.StatusForbidden {
		t.Errorf("expired URL: HTTP %d, want 403", r.StatusCode)
	}
	s.now = time.Now

	// Tampering with the signed query (another disposition) is refused.
	u, _ := url.Parse(s.PresignGet(key, time.Minute, "inline"))
	q := u.RawQuery
	u.RawQuery = strings.Replace(q, "response-content-disposition=inline", "response-content-disposition=attachment", 1)
	if r := do(t, http.MethodGet, u.String(), nil, nil); r.StatusCode != http.StatusForbidden {
		t.Errorf("tampered URL: HTTP %d, want 403", r.StatusCode)
	}

	if _, err := s.Stat(context.Background(), key+"-missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("stat of a missing key: %v", err)
	}

	// The API reads an object itself (a roster).
	rc, err := s.Open(context.Background(), key)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(rc)
	rc.Close()
	if string(got) != string(body) {
		t.Errorf("open read %q", got)
	}
	if _, err := s.Open(context.Background(), key+"-missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("open of a missing key: %v", err)
	}
}

// TestPresignedMediaGet (MD-T01s, part of the R2 hard gate): a logo's URL
// signed at the start of the hour serves the object with the signed
// Cache-Control during its 2 hours, and not after; tampering with the
// Cache-Control is refused.
func TestPresignedMediaGet(t *testing.T) {
	s := testStore(t)
	key := randomKey(t)
	body := []byte("logo bytes")
	p := s.PresignPut(key, int64(len(body)), "image/png", time.Minute)
	if r := do(t, p.Method, p.URL, body, p.Headers); r.StatusCode != http.StatusOK {
		t.Fatalf("upload: HTTP %d %s", r.StatusCode, r.body)
	}
	hour := time.Now().UTC().Truncate(time.Hour)
	u := s.PresignMedia(key, hour, 2*time.Hour, "private, max-age=3600")
	r := do(t, http.MethodGet, u, nil, nil)
	if r.StatusCode != http.StatusOK || r.body != string(body) || r.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("get: HTTP %d %q %q", r.StatusCode, r.body, r.Header.Get("Content-Type"))
	}
	if cc := r.Header.Get("Cache-Control"); cc != "private, max-age=3600" {
		t.Errorf("cache-control %q", cc)
	}
	if again := s.PresignMedia(key, hour, 2*time.Hour, "private, max-age=3600"); again != u {
		t.Error("the same hour signs another URL")
	}
	// Signed three hours ago for two: expired.
	if r := do(t, http.MethodGet, s.PresignMedia(key, hour.Add(-3*time.Hour), 2*time.Hour, "private, max-age=3600"), nil, nil); r.StatusCode != http.StatusForbidden {
		t.Errorf("expired media URL: HTTP %d, want 403", r.StatusCode)
	}
	tampered := strings.Replace(u, "max-age%3D3600", "max-age%3D99999", 1)
	if tampered == u {
		t.Fatalf("no cache-control in %s", u)
	}
	if r := do(t, http.MethodGet, tampered, nil, nil); r.StatusCode != http.StatusForbidden {
		t.Errorf("tampered cache-control: HTTP %d, want 403", r.StatusCode)
	}
}

// TestDelete: a deleted object is gone (Stat, and its presigned GET); a
// second delete of the same key is no error (M1-T23b purge retries).
func TestDelete(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	key := randomKey(t)
	body := []byte("bonjour")
	p := s.PresignPut(key, int64(len(body)), "text/plain", time.Minute)
	if r := do(t, p.Method, p.URL, body, p.Headers); r.StatusCode != http.StatusOK {
		t.Fatalf("upload: HTTP %d %s", r.StatusCode, r.body)
	}
	if err := s.Delete(ctx, key); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Stat(ctx, key); !errors.Is(err, ErrNotFound) {
		t.Errorf("stat after delete: %v", err)
	}
	if r := do(t, http.MethodGet, s.PresignGet(key, time.Minute, ""), nil, nil); r.StatusCode != http.StatusNotFound {
		t.Errorf("get after delete: HTTP %d", r.StatusCode)
	}
	if err := s.Delete(ctx, key); err != nil {
		t.Errorf("second delete: %v", err)
	}
}
