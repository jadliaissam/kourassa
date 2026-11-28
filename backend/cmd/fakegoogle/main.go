// Command fakegoogle serves the fake OpenID provider
// (internal/auth/googlefake) on a loopback address, for local development
// and the end-to-end tests: set GOOGLE_ISSUER_URL to its origin.
package main

import (
	"flag"
	"log"
	"net"
	"net/http"
	"time"

	"github.com/jadliaissam/kourassa/backend/internal/auth/googlefake"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8098", "loopback address to listen on")
	flag.Parse()
	host, _, err := net.SplitHostPort(*addr)
	if ip := net.ParseIP(host); err != nil || (host != "localhost" && (ip == nil || !ip.IsLoopback())) {
		log.Fatalf("fakegoogle: -addr must be a loopback address, got %q", *addr)
	}
	fake := googlefake.New()
	fake.Issuer = "http://" + *addr
	srv := &http.Server{Addr: *addr, Handler: fake, ReadHeaderTimeout: 5 * time.Second}
	log.Printf("fake Google provider on %s", fake.Issuer)
	log.Fatal(srv.ListenAndServe())
}
