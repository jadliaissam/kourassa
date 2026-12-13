// Package safefetch downloads a file from a public address for the server
// (MCP-T09: a course file fetched by Kourassa), guarded against SSRF: https
// only, every address dialed (redirects included) must be a public unicast
// one, checked at connect time so a DNS answer cannot swap in a private one
// after the check; no proxy, no credentials in the address, a few
// redirects, a timeout and a size cap.
package safefetch

import (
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
)

// Defaults of a Fetcher.
const (
	DefaultTimeout   = 2 * time.Minute
	DefaultRedirects = 3
)

// Fetcher downloads with the guard. The zero value is not usable: New.
type Fetcher struct {
	client *http.Client
	// allow, when set (tests only), admits the addresses it reports true
	// for besides the public ones.
	allow func(netip.Addr) bool
}

// New returns a Fetcher that allows public addresses only.
func New() *Fetcher { return newFetcher(nil, nil) }

// NewForTest returns a Fetcher that also admits the addresses allow
// reports true for (a local test server) and trusts roots for TLS.
func NewForTest(allow func(netip.Addr) bool, tr *http.Transport) *Fetcher {
	return newFetcher(allow, tr)
}

func newFetcher(allow func(netip.Addr) bool, base *http.Transport) *Fetcher {
	f := &Fetcher{allow: allow}
	d := &net.Dialer{Timeout: 15 * time.Second, Control: f.control}
	tr := &http.Transport{
		// Never through a proxy: the guard checks the address dialed.
		Proxy:                 nil,
		DialContext:           d.DialContext,
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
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
			return checkURL(req.URL)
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
	if !Public(a) {
		return ErrBlocked
	}
	return nil
}

// blocked are the ranges no fetch reaches besides the ones netip names
// (private, loopback, link-local, multicast, unspecified).
var blocked = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"), // carrier-grade NAT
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

// checkURL admits an https URL with a host and no credentials.
func checkURL(u *url.URL) error {
	if u == nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Opaque != "" {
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

// Get downloads raw (an https URL) and its body up to max bytes: more is
// ErrTooLarge, read no further.
func (f *Fetcher) Get(ctx context.Context, raw string, max int64) (Result, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || checkURL(u) != nil || len(raw) > 2000 {
		return Result{}, ErrURL
	}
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
		case errors.Is(err, ErrURL):
			return Result{}, ErrURL
		}
		return Result{}, fmt.Errorf("%w: %v", ErrStatus, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Result{}, fmt.Errorf("%w: HTTP %d", ErrStatus, resp.StatusCode)
	}
	if resp.ContentLength > max {
		return Result{}, ErrTooLarge
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return Result{}, fmt.Errorf("%w: %v", ErrStatus, err)
	}
	if int64(len(data)) > max {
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
