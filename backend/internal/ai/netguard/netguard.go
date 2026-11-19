// Package netguard is the one outbound HTTP client for AI providers (M9
// decision 5, docs/specs/ai.md "Outbound calls"). It refuses to reach
// anything but a public address:
//
//   - https only; plain http only to a loopback host when AllowInsecureLocal
//     is set (tests and local fakes; refused at startup with COOKIE_SECURE);
//   - the host is resolved once and every address is checked; one refused
//     address refuses the call;
//   - the connection is dialed to the checked address itself (pinned), so a
//     second DNS answer cannot move it; TLS still verifies the host name;
//   - no proxy from the environment, redirects refused, a 60 s overall
//     timeout, and ReadBody caps an answer at 1 MiB.
//
// Errors name no header and no key; ErrAddressRefused marks a refusal.
package netguard

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

// Defaults of a Client.
const (
	DefaultTimeout = 60 * time.Second
	// MaxBody is the largest answer ReadBody accepts (1 MiB).
	MaxBody = 1 << 20

	dialTimeout      = 10 * time.Second
	handshakeTimeout = 10 * time.Second
)

var (
	// ErrAddressRefused: the scheme, host or a resolved address is not
	// allowed (callers map it to ai_address_refused).
	ErrAddressRefused = errors.New("netguard: address refused")
	// ErrRedirect: the server answered with a redirect, which is never followed.
	ErrRedirect = errors.New("netguard: redirect refused")
	// ErrTooLarge: the answer is over the ReadBody limit.
	ErrTooLarge = errors.New("netguard: response too large")
)

// Resolver looks a host name up; *net.Resolver satisfies it.
type Resolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

// DialFunc connects to addr, always an "ip:port" literal that was checked.
type DialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

// Options configure New. The zero value is the production client.
type Options struct {
	// AllowInsecureLocal (AI_ALLOW_INSECURE_LOCAL) allows plain http to a
	// loopback host, and loopback addresses for any scheme. Nothing else.
	AllowInsecureLocal bool
	// Resolver defaults to net.DefaultResolver.
	Resolver Resolver
	// Dial defaults to a net.Dialer with a 10 s timeout (a test hook).
	Dial DialFunc
	// Timeout is the whole call's limit; DefaultTimeout when zero.
	Timeout time.Duration
	// TLSConfig is cloned for the transport (tests set RootCAs); MinVersion
	// is raised to TLS 1.2.
	TLSConfig *tls.Config
}

// New returns the guarded client.
func New(o Options) *http.Client {
	g := &guard{insecureLocal: o.AllowInsecureLocal, resolver: o.Resolver, dial: o.Dial}
	if g.resolver == nil {
		g.resolver = net.DefaultResolver
	}
	if g.dial == nil {
		d := &net.Dialer{Timeout: dialTimeout}
		g.dial = d.DialContext
	}
	tlsCfg := &tls.Config{}
	if o.TLSConfig != nil {
		tlsCfg = o.TLSConfig.Clone()
	}
	if tlsCfg.MinVersion < tls.VersionTLS12 {
		tlsCfg.MinVersion = tls.VersionTLS12
	}
	timeout := o.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	tr := &http.Transport{
		Proxy:                 nil, // an env proxy must never bypass the guard
		DialContext:           g.dialContext,
		TLSClientConfig:       tlsCfg,
		TLSHandshakeTimeout:   handshakeTimeout,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          20,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       90 * time.Second,
		ExpectContinueTimeout: time.Second,
	}
	return &http.Client{
		Transport: &schemeCheck{insecureLocal: o.AllowInsecureLocal, next: tr},
		Timeout:   timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return ErrRedirect
		},
	}
}

// ReadBody reads at most limit bytes (MaxBody when limit <= 0) and returns
// ErrTooLarge, without reading further, when the body is longer.
func ReadBody(r io.Reader, limit int64) ([]byte, error) {
	if limit <= 0 {
		limit = MaxBody
	}
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, ErrTooLarge
	}
	return b, nil
}

// schemeCheck refuses a request before any connection unless it is https,
// or http to a loopback host name or literal in insecure-local mode.
type schemeCheck struct {
	insecureLocal bool
	next          http.RoundTripper
}

func (s *schemeCheck) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := CheckURLScheme(req.URL.Scheme, req.URL.Hostname(), s.insecureLocal); err != nil {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, err
	}
	return s.next.RoundTrip(req)
}

// CheckURLScheme reports whether scheme and host may be called at all:
// https with a host, or http to a loopback host in insecure-local mode.
// The addresses are checked again when dialing.
func CheckURLScheme(scheme, host string, insecureLocal bool) error {
	if host == "" {
		return fmt.Errorf("%w: no host", ErrAddressRefused)
	}
	switch strings.ToLower(scheme) {
	case "https":
		return nil
	case "http":
		if insecureLocal && isLoopbackHost(host) {
			return nil
		}
		return fmt.Errorf("%w: http is not allowed", ErrAddressRefused)
	default:
		return fmt.Errorf("%w: scheme not allowed", ErrAddressRefused)
	}
}

// IsLoopbackHost reports whether host names this machine only: `localhost`,
// `*.localhost`, or a loopback literal (no zone). The key save uses it to
// accept a plain-http base URL in insecure-local mode, as the call does.
func IsLoopbackHost(host string) bool { return isLoopbackHost(host) }

func isLoopbackHost(host string) bool {
	h := strings.TrimSuffix(strings.ToLower(host), ".")
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	a, err := netip.ParseAddr(h)
	return err == nil && a.Zone() == "" && a.Unmap().IsLoopback()
}

type guard struct {
	insecureLocal bool
	resolver      Resolver
	dial          DialFunc
}

// dialContext resolves the host once, checks every address and dials the
// checked addresses themselves, in order, until one connects.
func (g *guard) dialContext(ctx context.Context, network, hostport string) (net.Conn, error) {
	host, portStr, err := net.SplitHostPort(hostport)
	if err != nil {
		return nil, fmt.Errorf("%w: bad address", ErrAddressRefused)
	}
	port, err := strconv.ParseUint(portStr, 10, 16)
	if err != nil || port == 0 {
		return nil, fmt.Errorf("%w: bad port", ErrAddressRefused)
	}
	addrs, err := g.resolve(ctx, host)
	if err != nil {
		return nil, err
	}
	var last error
	for _, a := range addrs {
		c, err := g.dial(ctx, network, netip.AddrPortFrom(a, uint16(port)).String())
		if err == nil {
			return c, nil
		}
		last = err
		if ctx.Err() != nil {
			break
		}
	}
	return nil, last
}

func (g *guard) resolve(ctx context.Context, host string) ([]netip.Addr, error) {
	if strings.Contains(host, "%") {
		return nil, fmt.Errorf("%w: zoned address", ErrAddressRefused)
	}
	if a, err := netip.ParseAddr(host); err == nil {
		if !Allowed(a, g.insecureLocal) {
			return nil, fmt.Errorf("%w: address not public", ErrAddressRefused)
		}
		return []netip.Addr{a.Unmap()}, nil
	}
	h := strings.TrimSuffix(strings.ToLower(host), ".")
	if !g.insecureLocal && (h == "localhost" || strings.HasSuffix(h, ".localhost")) {
		return nil, fmt.Errorf("%w: local host name", ErrAddressRefused)
	}
	addrs, err := g.resolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, fmt.Errorf("netguard: cannot resolve the host: %w", err)
	}
	if len(addrs) == 0 {
		return nil, errors.New("netguard: the host has no address")
	}
	out := make([]netip.Addr, 0, len(addrs))
	for _, a := range addrs {
		if !Allowed(a, g.insecureLocal) {
			return nil, fmt.Errorf("%w: the host resolves to an address that is not public", ErrAddressRefused)
		}
		out = append(out, a.Unmap())
	}
	return out, nil
}

// refusedV4 and refusedV6 are the non-public ranges (loopback is handled
// apart, as insecure-local mode allows it).
var refusedV4 = prefixes(
	"0.0.0.0/8",       // "this network", unspecified
	"10.0.0.0/8",      // private
	"100.64.0.0/10",   // CGNAT
	"169.254.0.0/16",  // link-local, cloud metadata 169.254.169.254
	"172.16.0.0/12",   // private
	"192.0.0.0/24",    // IETF protocol assignments
	"192.0.2.0/24",    // documentation
	"192.88.99.0/24",  // 6to4 relay anycast
	"192.168.0.0/16",  // private
	"198.18.0.0/15",   // benchmarking
	"198.51.100.0/24", // documentation
	"203.0.113.0/24",  // documentation
	"224.0.0.0/4",     // multicast
	"240.0.0.0/4",     // reserved, broadcast 255.255.255.255
)

var refusedV6 = prefixes(
	"64:ff9b::/96",   // NAT64
	"64:ff9b:1::/48", // local NAT64
	"100::/64",       // discard
	"2001::/32",      // Teredo
	"2001:db8::/32",  // documentation
	"2002::/16",      // 6to4
	"fc00::/7",       // unique local
	"fe80::/10",      // link-local
	"fec0::/10",      // site-local (deprecated)
	"ff00::/8",       // multicast
)

// globalUnicastV6 is the only IPv6 range that may be public (2000::/3);
// everything outside it (unspecified, IPv4-compatible, the ranges above that
// lie outside it) is refused.
var globalUnicastV6 = netip.MustParsePrefix("2000::/3")

func prefixes(ss ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(ss))
	for i, s := range ss {
		out[i] = netip.MustParsePrefix(s)
	}
	return out
}

// Allowed reports whether a may be dialed: a public unicast address, or a
// loopback address when allowLoopback. IPv4-mapped IPv6 addresses are checked
// as IPv4; a zoned address is refused.
func Allowed(a netip.Addr, allowLoopback bool) bool {
	if !a.IsValid() || a.Zone() != "" {
		return false
	}
	a = a.Unmap()
	if a.IsLoopback() {
		return allowLoopback
	}
	if a.IsUnspecified() || a.IsMulticast() || a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() ||
		a.IsInterfaceLocalMulticast() || a.IsPrivate() {
		return false
	}
	list := refusedV4
	if a.Is6() {
		if !globalUnicastV6.Contains(a) {
			return false
		}
		list = refusedV6
	}
	for _, p := range list {
		if p.Contains(a) {
			return false
		}
	}
	return true
}
