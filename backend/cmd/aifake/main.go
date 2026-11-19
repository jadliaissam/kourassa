// Command aifake serves the fake AI provider (internal/ai/aifake) on a
// loopback port for the local stack: `make dev` and `make e2e-local` point an
// OpenAI-compatible key's base URL at it (http://127.0.0.1:<port>/v1, allowed
// by AI_ALLOW_INSECURE_LOCAL=true). Never part of a deployed image.
//
// A key containing "reject" is refused (401, provider code invalid_api_key);
// any other key gets {"ok": true}, the key test's answer.
package main

import (
	"flag"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/jadliaissam/kourassa/backend/internal/ai/aifake"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8099", "listen address (loopback only)")
	flag.Parse()
	host, _, err := net.SplitHostPort(*addr)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		log.Fatalf("aifake: -addr must be a loopback address, got %q", *addr)
	}

	ok := aifake.New()
	ok.SetDefault(aifake.Reply{Content: `{"ok":true}`, TokensIn: 12, TokensOut: 3})
	rejected := aifake.New()
	rejected.SetDefault(aifake.Reply{Status: http.StatusUnauthorized, ErrorCode: "invalid_api_key", ErrorType: "invalid_request_error"})

	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.Header.Get("Authorization"), "reject") {
			rejected.ServeHTTP(w, r)
			return
		}
		ok.ServeHTTP(w, r)
	})
	srv := &http.Server{Addr: *addr, Handler: h, ReadHeaderTimeout: 5 * time.Second}
	log.Printf("aifake: listening on http://%s/v1", *addr)
	log.Fatal(srv.ListenAndServe())
}
