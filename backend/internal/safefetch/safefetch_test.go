package safefetch

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestPublic(t *testing.T) {
	for a, want := range map[string]bool{
		"93.184.216.34": true, "2606:2800:220:1::": true,
		"127.0.0.1": false, "10.1.2.3": false, "172.16.0.1": false, "192.168.1.1": false, "169.254.169.254": false,
		"100.64.0.1": false, "0.0.0.0": false, "224.0.0.1": false, "255.255.255.255": false, "198.18.0.1": false,
		"::1": false, "fc00::1": false, "fe80::1": false, "::ffff:127.0.0.1": false, "::ffff:10.0.0.1": false,
		"64:ff9b::a00:1": false, "2002:a00:1::": false, "2001:db8::1": false,
		"::7f00:1": false, "::a00:1": false, "::ffff:0:a00:1": false, "fec0::1": false, "192.88.99.1": false,
	} {
		if got := Public(netip.MustParseAddr(a)); got != want {
			t.Errorf("%s: %v", a, got)
		}
	}
}

func loopback(a netip.Addr) bool { return a.IsLoopback() }

func TestGet(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/notes/cours%201.pdf", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("%PDF-1.7")) })
	mux.HandleFunc("/named", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Disposition", `attachment; filename="../../plan.txt"`)
		_, _ = w.Write([]byte("plan"))
	})
	mux.HandleFunc("/big", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(strings.Repeat("a", 100))) })
	mux.HandleFunc("/stream", func(w http.ResponseWriter, _ *http.Request) {
		w.(http.Flusher).Flush() // no Content-Length: the cap is counted
		_, _ = w.Write([]byte(strings.Repeat("a", 100)))
	})
	mux.HandleFunc("/missing", http.NotFound)
	mux.HandleFunc("/to-http", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://example.com/x", http.StatusFound)
	})
	mux.HandleFunc("/loop", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/loop", http.StatusFound) })
	srv := httptest.NewTLSServer(mux)
	defer srv.Close()
	tr := srv.Client().Transport.(*http.Transport)
	ctx := context.Background()

	// The real guard refuses another port than 443, and the local server
	// on any port.
	if _, err := New().Get(ctx, srv.URL+"/named", 1000); !errors.Is(err, ErrURL) {
		t.Errorf("port: %v", err)
	}
	g := newFetcher(nil, tr)
	g.anyPort = true
	if _, err := g.Get(ctx, srv.URL+"/named", 1000); !errors.Is(err, ErrBlocked) {
		t.Errorf("loopback: %v", err)
	}
	f := NewForTest(loopback, tr)
	if r, err := f.Get(ctx, srv.URL+"/notes/cours%201.pdf", 1000); err != nil || string(r.Data) != "%PDF-1.7" || r.Name != "cours 1.pdf" {
		t.Errorf("path name: %+v %v", r, err)
	}
	if r, err := f.Get(ctx, srv.URL+"/named", 1000); err != nil || r.Name != "plan.txt" {
		t.Errorf("disposition name: %+v %v", r, err)
	}
	for _, p := range []string{"/big", "/stream"} {
		if _, err := f.Get(ctx, srv.URL+p, 99); !errors.Is(err, ErrTooLarge) {
			t.Errorf("%s: %v", p, err)
		}
		if r, err := f.Get(ctx, srv.URL+p, 100); err != nil || len(r.Data) != 100 {
			t.Errorf("%s at the cap: %v", p, err)
		}
	}
	for _, p := range []string{"/missing", "/loop"} {
		if _, err := f.Get(ctx, srv.URL+p, 100); !errors.Is(err, ErrStatus) {
			t.Errorf("%s: %v", p, err)
		}
	}
	if _, err := f.Get(ctx, srv.URL+"/to-http", 100); !errors.Is(err, ErrRedirect) {
		t.Errorf("redirect to http: %v", err)
	}
	httpURL := strings.Replace(srv.URL, "https://", "http://", 1)
	for _, raw := range []string{httpURL + "/named", "https://user:pw@example.com/x", "ftp://example.com/x", "https:///x", "not a url",
		"https://example.com/" + strings.Repeat("a", 2000)} {
		if _, err := f.Get(ctx, raw, 100); !errors.Is(err, ErrURL) {
			t.Errorf("%q: %v", raw, err)
		}
	}
	// Downloads at once are bounded.
	for range MaxConcurrent {
		f.slots <- struct{}{}
	}
	if _, err := f.Get(ctx, srv.URL+"/named", 100); !errors.Is(err, ErrBusy) {
		t.Errorf("busy: %v", err)
	}
}
