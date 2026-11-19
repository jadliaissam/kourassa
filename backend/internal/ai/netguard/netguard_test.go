package netguard

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeResolver answers from a list per call (the last answer repeats) and
// counts lookups.
type fakeResolver struct {
	mu      sync.Mutex
	answers [][]string
	calls   int
}

func (r *fakeResolver) LookupNetIP(_ context.Context, _, _ string) ([]netip.Addr, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := min(r.calls, len(r.answers)-1)
	r.calls++
	var out []netip.Addr
	for _, s := range r.answers[i] {
		out = append(out, netip.MustParseAddr(s))
	}
	return out, nil
}

// recordingDial records each dialed address and connects nowhere.
type recordingDial struct {
	mu    sync.Mutex
	addrs []string
}

var errStop = errors.New("test dialer: not connecting")

func (d *recordingDial) dial(_ context.Context, _, addr string) (net.Conn, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.addrs = append(d.addrs, addr)
	return nil, errStop
}

func (d *recordingDial) dialed() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.addrs...)
}

func get(t *testing.T, c *http.Client, url string) error {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Do(req)
	if err == nil {
		_ = resp.Body.Close()
	}
	return err
}

func TestRefusedTargets(t *testing.T) {
	for _, c := range []struct {
		name, url string
		answer    []string
		insecure  bool
	}{
		{name: "metadata over http", url: "http://169.254.169.254/latest/meta-data"},
		{name: "metadata over https", url: "https://169.254.169.254/"},
		{name: "private literal", url: "https://10.0.0.1/v1"},
		{name: "private literal insecure mode", url: "http://10.0.0.1/v1", insecure: true},
		{name: "private literal https insecure mode", url: "https://10.0.0.1/v1", insecure: true},
		{name: "localhost", url: "https://localhost/v1", answer: []string{"127.0.0.1"}},
		{name: "loopback http", url: "http://127.0.0.1:8080/"},
		{name: "loopback https", url: "https://127.0.0.1/"},
		{name: "ipv6 loopback", url: "https://[::1]/"},
		{name: "mapped private literal", url: "https://[::ffff:10.0.0.1]/"},
		{name: "mapped metadata literal", url: "https://[::ffff:169.254.169.254]/"},
		{name: "zoned literal", url: "https://[fe80::1%25en0]/"},
		{name: "ula literal", url: "https://[fd00::1]/"},
		{name: "dns to private", url: "https://api.example.test/v1", answer: []string{"192.168.1.10"}},
		{name: "dns to mapped private", url: "https://api.example.test/v1", answer: []string{"::ffff:172.16.0.5"}},
		{name: "dns to mixed", url: "https://api.example.test/v1", answer: []string{"93.184.215.14", "10.1.2.3"}},
		{name: "dns to metadata", url: "https://api.example.test/v1", answer: []string{"169.254.169.254"}},
		{name: "dns to cgnat", url: "https://api.example.test/v1", answer: []string{"100.64.0.1"}},
		{name: "dns to nat64", url: "https://api.example.test/v1", answer: []string{"64:ff9b::a00:1"}},
		{name: "dns to loopback in https", url: "https://api.example.test/v1", answer: []string{"127.0.0.1"}},
		{name: "public over http", url: "http://api.example.test/v1", answer: []string{"93.184.215.14"}},
		{name: "public over http insecure mode", url: "http://api.example.test/v1", answer: []string{"93.184.215.14"}, insecure: true},
		{name: "ftp", url: "ftp://api.example.test/", answer: []string{"93.184.215.14"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			res := &fakeResolver{answers: [][]string{c.answer}}
			if c.answer == nil {
				res.answers = [][]string{{"93.184.215.14"}}
			}
			d := &recordingDial{}
			cl := New(Options{AllowInsecureLocal: c.insecure, Resolver: res, Dial: d.dial})
			err := get(t, cl, c.url)
			if !errors.Is(err, ErrAddressRefused) {
				t.Fatalf("err = %v, want ErrAddressRefused", err)
			}
			if got := d.dialed(); len(got) != 0 {
				t.Fatalf("dialed %v", got)
			}
		})
	}
}

func TestPinnedDial(t *testing.T) {
	// A rebinding resolver: public first, private on any later lookup.
	res := &fakeResolver{answers: [][]string{{"93.184.215.14", "2606:2800:21f:cb07:6820:80da:af6b:8b2c"}, {"10.0.0.1"}}}
	d := &recordingDial{}
	cl := New(Options{Resolver: res, Dial: d.dial})
	err := get(t, cl, "https://api.example.test/v1/chat")
	if !errors.Is(err, errStop) {
		t.Fatalf("err = %v, want the test dialer's error", err)
	}
	if res.calls != 1 {
		t.Fatalf("resolver called %d times, want 1", res.calls)
	}
	got := d.dialed()
	want := []string{"93.184.215.14:443", "[2606:2800:21f:cb07:6820:80da:af6b:8b2c]:443"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("dialed %v, want %v", got, want)
	}
}

func TestMappedAddressDialedAsIPv4(t *testing.T) {
	res := &fakeResolver{answers: [][]string{{"::ffff:93.184.215.14"}}}
	d := &recordingDial{}
	_ = get(t, New(Options{Resolver: res, Dial: d.dial}), "https://api.example.test:8443/")
	if got := d.dialed(); len(got) != 1 || got[0] != "93.184.215.14:8443" {
		t.Fatalf("dialed %v", got)
	}
}

func TestInsecureLocalAllowsLoopback(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = io.WriteString(w, "ok")
	}))
	defer srv.Close()
	if !strings.HasPrefix(srv.URL, "http://127.0.0.1:") {
		t.Fatalf("unexpected test server URL %s", srv.URL)
	}
	if err := get(t, New(Options{}), srv.URL); !errors.Is(err, ErrAddressRefused) {
		t.Fatalf("without insecure mode: err = %v", err)
	}
	if hits.Load() != 0 {
		t.Fatal("the server was reached without insecure mode")
	}
	if err := get(t, New(Options{AllowInsecureLocal: true}), srv.URL); err != nil {
		t.Fatalf("insecure mode: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("hits = %d", hits.Load())
	}
}

func TestTLSUsesHostName(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	defer srv.Close()
	port := srv.URL[strings.LastIndex(srv.URL, ":")+1:]
	tlsCfg := srv.Client().Transport.(*http.Transport).TLSClientConfig
	// The test certificate is for example.com and 127.0.0.1: a name it
	// covers passes, another fails verification even at the same address.
	res := &fakeResolver{answers: [][]string{{"127.0.0.1"}}}
	cl := New(Options{AllowInsecureLocal: true, Resolver: res, TLSConfig: tlsCfg})
	if err := get(t, cl, "https://example.com:"+port+"/"); err != nil {
		t.Fatalf("matching name: %v", err)
	}
	if err := get(t, cl, "https://other.example.test:"+port+"/"); err == nil || errors.Is(err, ErrAddressRefused) {
		t.Fatalf("other name: err = %v, want a certificate error", err)
	}
}

func TestRedirectRefused(t *testing.T) {
	var targetHits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { targetHits.Add(1) }))
	defer target.Close()
	src := httptest.NewServer(http.RedirectHandler(target.URL, http.StatusFound))
	defer src.Close()
	err := get(t, New(Options{AllowInsecureLocal: true}), src.URL)
	if !errors.Is(err, ErrRedirect) {
		t.Fatalf("err = %v, want ErrRedirect", err)
	}
	if targetHits.Load() != 0 {
		t.Fatal("the redirect target was reached")
	}
}

func TestProxyIgnored(t *testing.T) {
	sc, ok := New(Options{}).Transport.(*schemeCheck)
	if !ok {
		t.Fatal("the client's transport is not the scheme check")
	}
	tr, ok := sc.next.(*http.Transport)
	if !ok || tr.Proxy != nil {
		t.Fatal("the transport has a proxy function")
	}
	// And in use: with a proxy in the environment, a public name is still
	// dialed at its own checked address.
	t.Setenv("HTTPS_PROXY", "http://93.184.215.99:3128")
	t.Setenv("HTTP_PROXY", "http://93.184.215.99:3128")
	t.Setenv("NO_PROXY", "")
	res := &fakeResolver{answers: [][]string{{"93.184.215.14"}}}
	d := &recordingDial{}
	_ = get(t, New(Options{Resolver: res, Dial: d.dial}), "https://api.example.test/v1")
	if got := d.dialed(); len(got) != 1 || got[0] != "93.184.215.14:443" {
		t.Fatalf("dialed %v, want only the checked address", got)
	}
}

func TestTimeout(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer srv.Close()
	defer close(release)
	start := time.Now()
	err := get(t, New(Options{AllowInsecureLocal: true, Timeout: 100 * time.Millisecond}), srv.URL)
	var ne net.Error
	if !errors.As(err, &ne) || !ne.Timeout() || time.Since(start) > 5*time.Second {
		t.Fatalf("err = %v after %v, want a timeout", err, time.Since(start))
	}
	if New(Options{}).Timeout != DefaultTimeout {
		t.Fatal("the default timeout is not 60 s")
	}
}

// countingReader counts the bytes read from it.
type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

func TestReadBody(t *testing.T) {
	ok := bytes.Repeat([]byte("a"), MaxBody)
	if b, err := ReadBody(bytes.NewReader(ok), 0); err != nil || len(b) != MaxBody {
		t.Fatalf("1 MiB: %d bytes, %v", len(b), err)
	}
	cr := &countingReader{r: bytes.NewReader(bytes.Repeat([]byte("a"), 2*MaxBody))}
	if _, err := ReadBody(cr, 0); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("2 MiB: err = %v", err)
	}
	if cr.n > MaxBody+64*1024 {
		t.Fatalf("read %d bytes of a 2 MiB body", cr.n)
	}
}

func TestAllowed(t *testing.T) {
	for _, s := range []string{
		"0.0.0.0", "0.1.2.3", "10.0.0.1", "100.64.0.1", "100.127.255.254", "127.0.0.1", "127.8.9.10", "169.254.169.254",
		"172.16.0.1", "172.31.255.255", "192.0.0.8", "192.0.2.1", "192.168.0.1", "198.18.0.1", "198.19.255.255",
		"198.51.100.7", "203.0.113.9", "224.0.0.1", "239.255.255.250", "240.0.0.1", "255.255.255.255",
		"::", "::1", "::ffff:10.0.0.1", "::ffff:127.0.0.1", "::ffff:169.254.169.254", "::10.0.0.1",
		"fe80::1", "fc00::1", "fd12:3456::1", "fec0::1", "ff02::1", "2001:db8::1", "2002:a00:1::1", "2001:0:4136:e378::1",
		"64:ff9b::808:808", "64:ff9b:1::1", "100::1",
	} {
		if Allowed(netip.MustParseAddr(s), false) {
			t.Errorf("%s allowed", s)
		}
	}
	for _, s := range []string{"8.8.8.8", "93.184.215.14", "1.1.1.1", "::ffff:8.8.8.8", "2606:4700:4700::1111", "2a00:1450:4007::64"} {
		if !Allowed(netip.MustParseAddr(s), false) {
			t.Errorf("%s refused", s)
		}
	}
	if !Allowed(netip.MustParseAddr("127.0.0.1"), true) || !Allowed(netip.MustParseAddr("::1"), true) {
		t.Error("loopback refused in insecure-local mode")
	}
	if Allowed(netip.MustParseAddr("10.0.0.1"), true) || Allowed(netip.MustParseAddr("169.254.169.254"), true) {
		t.Error("insecure-local mode allows more than loopback")
	}
	if Allowed(netip.MustParseAddr("fe80::1%en0"), true) {
		t.Error("zoned address allowed")
	}
}
