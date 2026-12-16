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
// keeps five drafts and drops one. The five drafts hit each status of
// UX7-T05s: the single and the numeric are ready (with cite_source, their
// quote is the first words of the first course page in the request, or a
// fixed sentence when there is none); the multiple has no distractor
// (review); the true/false repeats the single's prompt (duplicate); with
// cite_source and a page, the short text cites a passage the page does not
// hold (off_source). When the request also asks for cloze, essay or code
// (UX7-T06s), the answer holds only the kinds asked: for those three, a
// valid question each (a cloze with a typed and a list blank, an essay with
// its guidance and a word limit, a Python question) and a cloze with no
// blank, which is dropped. A grading suggestion (its schema named
// "grading_suggestion", M9-T05) gets, with a rubric, the highest level of
// each criterion the prompt lists plus one repeat (dropped by the server),
// else 14.5 points (clamped by the server to the item's points); and a
// French comment either way. A class list photo (its schema has name_ar
// and first_name, RP-T01) gets three students. A section generation (its schema named
// "section_content", M9-T09s) gets a short French Markdown text.
package main

import (
	"bytes"
	"flag"
	"io"
	"log"
	"net"
	"net/http"
	"regexp"
	"strconv"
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
		body, err := io.ReadAll(io.LimitReader(r.Body, 16<<20))
		if err != nil {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		if bytes.Contains(body, []byte(`"name_ar"`)) && bytes.Contains(body, []byte(`"first_name"`)) {
			ros := aifake.New()
			ros.SetDefault(aifake.Reply{Content: rosterPhoto, TokensIn: 1600, TokensOut: 220})
			ros.ServeHTTP(w, r)
			return
		}
		if bytes.Contains(body, []byte(`grading_suggestion`)) {
			sug := aifake.New()
			sug.SetDefault(aifake.Reply{Content: suggestion(body), TokensIn: 700, TokensOut: 150})
			sug.ServeHTTP(w, r)
			return
		}
		if bytes.Contains(body, []byte(`section_content`)) {
			sec := aifake.New()
			sec.SetDefault(aifake.Reply{Content: `{"markdown":"## Contenu proposé

Une **pile** suit le principe LIFO : le dernier élément empilé est le premier dépilé.

- empiler
- dépiler"}`, TokensIn: 1500, TokensOut: 250})
			sec.ServeHTTP(w, r)
			return
		}
		if bytes.Contains(body, []byte(`"questions"`)) {
			gen := aifake.New()
			gen.SetDefault(aifake.Reply{Content: generated(body), TokensIn: 900, TokensOut: 600})
			gen.ServeHTTP(w, r)
			return
		}
		ok.ServeHTTP(w, r)
	})
	srv := &http.Server{Addr: *addr, Handler: h, ReadHeaderTimeout: 5 * time.Second}
	log.Printf("aifake: listening on http://%s (OpenAI base URL http://%s/v1)", *addr, *addr)
	log.Fatal(srv.ListenAndServe())
}

// rosterPhoto is the fake's reading of any class list photo: three students,
// the third with no number (the review shows it to complete).
const rosterPhoto = `{"students":[` +
	`{"institutional_id":"D130000001","last_name":"EL AMRANI","first_name":"Salma","name_ar":"سلمى العمراني","email":"","group":"G1"},` +
	`{"institutional_id":"D130000002","last_name":"BENNANI","first_name":"Youssef","name_ar":"","email":"","group":"G1"},` +
	`{"institutional_id":"","last_name":"TAZI","first_name":"Imane","name_ar":"","email":"","group":"G2"}]}`

// pageRe finds the first course page's text in a request (JSON-escaped: the
// fence's angle brackets come as \u003c).
var pageRe = regexp.MustCompile(`Course material page:\\n(?:<<<|\\u003c\\u003c\\u003c)[0-9a-f]+\\n# [^\\]*\\n\\n([^\\"]{12,80})`)

// generated is the fake's answer to a question generation: the quotes of the
// first and fourth questions come from the first page of the request.
func generated(body []byte) string {
	quote := "Une file suit le principe FIFO."
	if m := pageRe.FindSubmatch(body); m != nil {
		quote = strings.TrimSpace(string(m[1]))
	}
	old := []struct{ kind, json string }{
		{"single", `{"kind":"single","prompt":"Le principe **FIFO** est-il celui d’une file ?","choices":[{"text":"Oui","correct":true},{"text":"Non","correct":false}],"value":null,"number":null,"tolerance":null,"accepted":[],"source_quote":` + strconv.Quote(quote) + `}`},
		{"single", `{"kind":"single","prompt":"Question sans bonne réponse","choices":[{"text":"A","correct":false},{"text":"B","correct":false}],"value":null,"number":null,"tolerance":null,"accepted":[]}`},
		{"multiple", `{"kind":"multiple","prompt":"Quelles structures sont linéaires ?","choices":[{"text":"Une liste","correct":true},{"text":"Une pile","correct":true},{"text":"Une file","correct":true}],"value":null,"number":null,"tolerance":null,"accepted":[],"source_quote":null}`},
		{"true_false", `{"kind":"true_false","prompt":"Le principe **FIFO** est-il celui d’une file ?","choices":[],"value":true,"number":null,"tolerance":null,"accepted":[],"source_quote":null}`},
		{"numeric", `{"kind":"numeric","prompt":"Combien de comparaisons au pire pour une recherche dichotomique dans 1024 éléments ?","choices":[],"value":null,"number":10,"tolerance":1,"accepted":[],"source_quote":` + strconv.Quote(quote) + `}`},
		{"short_text", `{"kind":"short_text","prompt":"Comment appelle-t-on une fonction qui s’appelle elle-même ?","choices":[],"value":null,"number":null,"tolerance":null,"accepted":["récursive","une fonction récursive"],"source_quote":"Une fonction récursive est une fonction qui s’appelle elle-même."}`},
	}
	// UX7-T06s: when cloze, essay or code is asked (the instructions list the
	// kind), the answer has, for each kind asked, a valid question, and a cloze
	// with no blank (invalid); the fields essay and code add are always sent.
	extra := func(kind, rest string) string {
		return `{"kind":"` + kind + `","choices":[],"value":null,"number":null,"tolerance":null,"accepted":[],"source_quote":null,` + rest + `}`
	}
	added := []struct{ kind, json string }{
		{"cloze", extra("cloze", `"prompt":"Une {{pile|~file|~liste}} suit le principe {{LIFO|dernier entré, premier sorti}}.","guidance":"","max_words":null,"language":null`)},
		{"cloze", extra("cloze", `"prompt":"Un texte à trous sans aucun trou.","guidance":"","max_words":null,"language":null`)},
		{"essay", extra("essay", `"prompt":"Comparez une pile et une file : donnez deux usages de chacune.","guidance":"Une bonne réponse cite LIFO et FIFO et un usage de chacune (annuler, file d’impression).","max_words":300,"language":null`)},
		{"code", extra("code", `"prompt":"Écrivez une fonction qui inverse une liste avec une pile.","guidance":"Empiler chaque élément puis dépiler dans une nouvelle liste.","max_words":null,"language":"python"`)},
	}
	asked := func(kind string) bool { return bytes.Contains(body, []byte("- "+kind+":")) }
	withNew := false
	for _, k := range []string{"cloze", "essay", "code"} {
		withNew = withNew || asked(k)
	}
	var out []string
	if !withNew {
		for _, it := range old {
			out = append(out, it.json)
		}
	} else {
		// The old kinds' lines are always in the instructions: the line
		// "Allowed kinds: …" says which were asked.
		allowed := ""
		if m := allowedRe.FindSubmatch(body); m != nil {
			allowed = ", " + string(m[1]) + ","
		}
		for _, it := range old {
			if strings.Contains(allowed, ", "+it.kind+",") {
				out = append(out, it.json)
			}
		}
		for _, it := range added {
			if asked(it.kind) {
				out = append(out, it.json)
			}
		}
	}
	return `{"questions":[` + strings.Join(out, ",") + `]}`
}

// allowedRe finds the instructions' "Allowed kinds: a, b, c." line.
var allowedRe = regexp.MustCompile(`Allowed kinds: ([a-z_, ]+)\.`)

var levelRe = regexp.MustCompile(`C(\d{1,2})-L(\d{1,2})`)

// suggestion is the fake's answer to a grading suggestion: with a rubric
// (level labels in the request), each criterion's highest level listed and
// one repeat of the first criterion; else points.
func suggestion(body []byte) string {
	const comment = `"comment":"Réponse claire et bien structurée ; développez davantage les exemples."`
	top := map[int]int{}
	n := 0
	for _, m := range levelRe.FindAllSubmatch(body, -1) {
		c, _ := strconv.Atoi(string(m[1]))
		l, _ := strconv.Atoi(string(m[2]))
		top[c] = max(top[c], l)
		n = max(n, c)
	}
	if n == 0 {
		return `{"points":14.5,` + comment + `}`
	}
	var b strings.Builder
	b.WriteString(`{"criteria":[`)
	for c := 1; c <= n; c++ {
		if top[c] == 0 {
			continue
		}
		b.WriteString(`{"criterion":"C` + strconv.Itoa(c) + `","level":"C` + strconv.Itoa(c) + `-L` + strconv.Itoa(top[c]) + `","comment":"Critère bien traité."},`)
	}
	b.WriteString(`{"criterion":"C1","level":"C1-L1","comment":"Doublon."}],` + comment + `}`)
	return b.String()
}
