// Command aifake serves the fake AI provider (internal/ai/aifake) on a
// loopback port for the local stack: `make dev` and `make e2e-local` point an
// OpenAI-compatible key's base URL at it (http://127.0.0.1:<port>/v1), and
// the Anthropic and Gemini adapters too (AI_ANTHROPIC_BASE_URL and
// AI_GEMINI_BASE_URL = http://127.0.0.1:<port>), all allowed only by
// AI_ALLOW_INSECURE_LOCAL=true. Never part of a deployed image.
//
// A key containing "reject" is refused (401; provider code invalid_api_key,
// authentication_error or API_KEY_INVALID, as each provider says it); any
// other key gets {"ok": true}, the key test's answer.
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
	// Each provider refuses a key its own way (Gemini: 400 API_KEY_INVALID).
	rejected := map[string]*aifake.Server{
		aifake.ShapeOpenAI:    aifake.New(),
		aifake.ShapeAnthropic: aifake.New(),
		aifake.ShapeGemini:    aifake.New(),
	}
	rejected[aifake.ShapeOpenAI].SetDefault(aifake.Reply{Status: http.StatusUnauthorized, ErrorCode: "invalid_api_key", ErrorType: "invalid_request_error"})
	rejected[aifake.ShapeAnthropic].SetDefault(aifake.Reply{Status: http.StatusUnauthorized, ErrorType: "authentication_error"})
	rejected[aifake.ShapeGemini].SetDefault(aifake.Reply{Status: http.StatusBadRequest, ErrorCode: "API_KEY_INVALID", ErrorType: "INVALID_ARGUMENT"})

	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(aifake.KeyOf(r), "reject") {
			if rj, found := rejected[aifake.ShapeOf(r.URL.Path)]; found {
				rj.ServeHTTP(w, r)
				return
			}
		}
		ok.ServeHTTP(w, r)
	})
	srv := &http.Server{Addr: *addr, Handler: h, ReadHeaderTimeout: 5 * time.Second}
	log.Printf("aifake: listening on http://%s (OpenAI base URL http://%s/v1)", *addr, *addr)
	log.Fatal(srv.ListenAndServe())
}
