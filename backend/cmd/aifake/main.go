// Command aifake serves the fake AI provider (internal/ai/aifake) on a
// loopback port for the local stack: `make dev` and `make e2e-local` point an
// OpenAI-compatible key's base URL at it (http://127.0.0.1:<port>/v1), and
// the Anthropic and Gemini adapters too (AI_ANTHROPIC_BASE_URL and
// AI_GEMINI_BASE_URL = http://127.0.0.1:<port>), all allowed only by
// AI_ALLOW_INSECURE_LOCAL=true. Never part of a deployed image.
//
// A key containing "reject" is refused (401; provider code invalid_api_key,
// authentication_error or API_KEY_INVALID, as each provider says it); any
// other key gets {"ok": true}, the key test's answer; a question generation
// (its schema names "questions", M9-T04) gets six French questions, one of
// each kind the bank generates plus an invalid one (a single-choice question
// with no right choice, second in the list), so a generation of five kinds
// keeps five drafts and drops one.
package main

import (
	"bytes"
	"flag"
	"io"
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
	gen := aifake.New()
	gen.SetDefault(aifake.Reply{Content: generated, TokensIn: 900, TokensOut: 600})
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
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		if bytes.Contains(body, []byte(`"questions"`)) {
			gen.ServeHTTP(w, r)
			return
		}
		ok.ServeHTTP(w, r)
	})
	srv := &http.Server{Addr: *addr, Handler: h, ReadHeaderTimeout: 5 * time.Second}
	log.Printf("aifake: listening on http://%s (OpenAI base URL http://%s/v1)", *addr, *addr)
	log.Fatal(srv.ListenAndServe())
}

// generated is the fake's answer to a question generation.
const generated = `{"questions":[` +
	`{"kind":"single","prompt":"Quelle structure suit le principe **FIFO** ?","choices":[{"text":"Une file","correct":true},{"text":"Une pile","correct":false},{"text":"Un arbre","correct":false}],"value":null,"number":null,"tolerance":null,"accepted":[]},` +
	`{"kind":"single","prompt":"Question sans bonne réponse","choices":[{"text":"A","correct":false},{"text":"B","correct":false}],"value":null,"number":null,"tolerance":null,"accepted":[]},` +
	`{"kind":"multiple","prompt":"Quelles structures sont linéaires ?","choices":[{"text":"Une liste","correct":true},{"text":"Une pile","correct":true},{"text":"Un graphe","correct":false}],"value":null,"number":null,"tolerance":null,"accepted":[]},` +
	`{"kind":"true_false","prompt":"Une pile suit le principe LIFO.","choices":[],"value":true,"number":null,"tolerance":null,"accepted":[]},` +
	`{"kind":"numeric","prompt":"Combien de comparaisons au pire pour une recherche dichotomique dans 1024 éléments ?","choices":[],"value":null,"number":10,"tolerance":1,"accepted":[]},` +
	`{"kind":"short_text","prompt":"Comment appelle-t-on une fonction qui s’appelle elle-même ?","choices":[],"value":null,"number":null,"tolerance":null,"accepted":["récursive","une fonction récursive"]}` +
	`]}`
