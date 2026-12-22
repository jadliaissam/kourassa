// Package safefetch downloads a file from a public address for the server
// (MCP-T09: a course file fetched by Kourassa), guarded against SSRF: https
// only on port 443, every address dialed (redirects included) must be a
// public unicast one, checked at connect time so a DNS answer cannot swap
// in a private one after the check; no proxy, no credentials in the
// address, a few redirects, no transparent decompression, a timeout that
// keeps the request under the server's write timeout, a size cap and a
// bound on concurrent downloads (the file is held in memory).
package safefetch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"strings"
	"syscall"
	"time"
)

// Errors a fetch answers. The caller maps them to its API codes.
var (
	ErrURL      = errors.New("safefetch: the address must be an https URL without credentials")
	ErrBlocked  = errors.New("safefetch: the address is not a public one")
	ErrTooLarge = errors.New("safefetch: the file is larger than allowed")
	ErrStatus   = errors.New("safefetch: the server did not answer the file")
	// ErrRedirect: a redirect to an address the guard refuses (not https,
	// another port, credentials).
	ErrRedirect = errors.New("safefetch: the address redirected to a refused address")
	// ErrBusy: too many downloads run at once.
	ErrBusy = errors.New("safefetch: too many downloads at once")
)

// Defaults of a Fetcher.
const (
	// DefaultTimeout keeps a fetch, and the request that runs it, under
	// the server's 30 s write timeout: a longer one would lose its answer
	// and be retried.
	DefaultTimeout   = 20 * time.Second
	DefaultRedirects = 3
	// MaxBytes bounds a fetch whatever the caller allows: the file is held
	// in memory.
	MaxBytes = 100 << 20
	// MaxConcurrent bounds the downloads running at once in a process.
	MaxConcurrent = 2
)

// Fetcher downloads with the guard. The zero value is not usable: New.
type Fetcher struct {
	client *http.Client
	// allow, when set (tests only), admits the addresses it reports true
	// for besides the public ones.
	allow func(netip.Addr) bool
	// anyPort (tests only) admits a port other than 443.
	anyPort bool
	slots   chan struct{}
}

// New returns a Fetcher that allows public addresses only.
func New() *Fetcher { return newFetcher(nil, nil) }

// NewForTest returns a Fetcher that also admits the addresses allow
// reports true for (a local test server) and trusts roots for TLS.
func NewForTest(allow func(netip.Addr) bool, tr *http.Transport) *Fetcher {
	return newFetcher(allow, tr)
}

func newFetcher(allow func(netip.Addr) bool, base *http.Transport) *Fetcher {
	f := &Fetcher{allow: allow, anyPort: allow != nil, slots: make(chan struct{}, MaxConcurrent)}
	d := &net.Dialer{Timeout: 10 * time.Second, Control: f.control}
	tr := &http.Transport{
		// Never through a proxy: the guard checks the address dialed.
		Proxy:             nil,
		DialContext:       d.DialContext,
		ForceAttemptHTTP2: true,
		// The file is stored as served: a gzip file stays one.
		DisableCompression:    true,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
		MaxIdleConns:          4,
		IdleConnTimeout:       30 * time.Second,
	}
	if base != nil && base.TLSClientConfig != nil {
		tr.TLSClientConfig = base.TLSClientConfig.Clone()
	}
	f.client = &http.Client{Transport: tr, Timeout: DefaultTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > DefaultRedirects {
				return fmt.Errorf("%w: too many redirects", ErrStatus)
			}
			if f.checkURL(req.URL) != nil {
				return ErrRedirect
			}
			return nil
		}}
	return f
}

// control refuses a connection to an address that is not public.
func (f *Fetcher) control(network, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return ErrBlocked
	}
	a := ap.Addr().Unmap()
	if f.allow != nil && f.allow(a) {
		return nil
	}
	if ap.Port() != 443 || !Public(a) {
		return ErrBlocked
	}
	return nil
}

// blocked are the ranges no fetch reaches besides the ones netip names
// (private, loopback, link-local, multicast, unspecified).
var blocked = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("192.88.99.0/24"), // 6to4 relay anycast
	netip.MustParsePrefix("100.64.0.0/10"),  // carrier-grade NAT
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("255.255.255.255/32"),
	netip.MustParsePrefix("64:ff9b::/96"), // NAT64 can reach IPv4 inside
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"), // 6to4
	netip.MustParsePrefix("2001::/32"), // Teredo
	netip.MustParsePrefix("100::/64"),
	netip.MustParsePrefix("::/96"),           // IPv4-compatible
	netip.MustParsePrefix("::ffff:0:0:0/96"), // SIIT
	netip.MustParsePrefix("fec0::/10"),       // site-local
}

// Public reports whether a is a public unicast address a fetch may reach.
func Public(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsValid() || a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() ||
		a.IsInterfaceLocalMulticast() || a.IsMulticast() || a.IsUnspecified() || !a.IsGlobalUnicast() {
		return false
	}
	for _, p := range blocked {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

// checkURL admits an https URL with a host, on port 443, and no
// credentials.
func (f *Fetcher) checkURL(u *url.URL) error {
	if u == nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Opaque != "" {
		return ErrURL
	}
	if p := u.Port(); p != "" && p != "443" && !f.anyPort {
		return ErrURL
	}
	return nil
}

// Result is a fetched file.
type Result struct {
	Data []byte
	// Name is the file name the server gave (Content-Disposition) or the
	// last part of the final address's path ("" when neither has one).
	Name string
}

// Get downloads raw (an https URL) and its body up to limit bytes (and
// MaxBytes): more is
// ErrTooLarge, read no further.
func (f *Fetcher) Get(ctx context.Context, raw string, limit int64) (Result, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || f.checkURL(u) != nil || len(raw) > 2000 {
		return Result{}, ErrURL
	}
	limit = min(limit, MaxBytes)
	select {
	case f.slots <- struct{}{}:
		defer func() { <-f.slots }()
	default:
		return Result{}, ErrBusy
	}
	ctx, cancel := context.WithTimeout(ctx, DefaultTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return Result{}, ErrURL
	}
	req.Header.Set("User-Agent", "Kourassa-file-fetch/1")
	resp, err := f.client.Do(req)
	if err != nil {
		switch {
		case errors.Is(err, ErrBlocked):
			return Result{}, ErrBlocked
		case errors.Is(err, ErrRedirect):
			return Result{}, ErrRedirect
		case errors.Is(err, ErrURL):
			return Result{}, ErrURL
		}
		return Result{}, fmt.Errorf("%w: %v", ErrStatus, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Result{}, fmt.Errorf("%w: HTTP %d", ErrStatus, resp.StatusCode)
	}
	if resp.ContentLength > limit {
		return Result{}, ErrTooLarge
	}
	// One buffer of the announced size when there is one (ReadAll would
	// double its way up).
	buf := bytes.NewBuffer(make([]byte, 0, max(0, min(resp.ContentLength, limit)+1)))
	_, err = buf.ReadFrom(io.LimitReader(resp.Body, limit+1))
	data := buf.Bytes()
	if err != nil {
		return Result{}, fmt.Errorf("%w: %v", ErrStatus, err)
	}
	if int64(len(data)) > limit {
		return Result{}, ErrTooLarge
	}
	return Result{Data: data, Name: nameOf(resp)}, nil
}

// nameOf is the file name of a response: its Content-Disposition's, or its
// final address's last path part.
func nameOf(resp *http.Response) string {
	if _, p, err := mime.ParseMediaType(resp.Header.Get("Content-Disposition")); err == nil && p["filename"] != "" {
		return path.Base(p["filename"])
	}
	if resp.Request != nil && resp.Request.URL != nil {
		if b := path.Base(resp.Request.URL.Path); b != "/" && b != "." {
			if s, err := url.PathUnescape(b); err == nil {
				return s
			}
			return b
		}
	}
	return ""
}
