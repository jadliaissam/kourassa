package provider

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/ai/aifake"
	"github.com/jadliaissam/kourassa/backend/internal/ai/netguard"
)

// adapterCase builds one adapter against a base URL; the contract tests run
// every case against the same fake (M9-T03: the same contract for the three).
type adapterCase struct {
	name  string
	shape string
	make  func(key, base string, c *http.Client) Provider
	// base turns the fake's origin into the adapter's base URL.
	base func(origin string) string
}

var adapters = []adapterCase{
	{"openai", aifake.ShapeOpenAI, func(k, b string, c *http.Client) Provider { return NewOpenAI(k, "gpt-test", b, c) },
		func(o string) string { return o + "/v1" }},
	{"anthropic", aifake.ShapeAnthropic, func(k, b string, c *http.Client) Provider { return NewAnthropic(k, "claude-test", b, c) },
		func(o string) string { return o }},
	{"gemini", aifake.ShapeGemini, func(k, b string, c *http.Client) Provider { return NewGemini(k, "gemini-test", b, c) },
		func(o string) string { return o }},
}

func (a adapterCase) against(t *testing.T, fake *aifake.Server, key string) Provider {
	t.Helper()
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	return a.make(key, a.base(srv.URL), netguard.New(netguard.Options{AllowInsecureLocal: true}))
}

// noKeyIn fails when key shows in err (and its chain) or in p's printing.
func noKeyIn(t *testing.T, key string, err error, p Provider) {
	t.Helper()
	texts := []string{fmt.Sprintf("%v", p), fmt.Sprintf("%+v", p), fmt.Sprintf("%#v", p), fmt.Sprintf("%s", p),
		fmt.Sprintf("%+v", []any{p}), fmt.Sprintf("%#v", map[string]any{"p": p})}
	if err != nil {
		texts = append(texts, err.Error(), fmt.Sprintf("%+v", err), fmt.Sprintf("%#v", err))
		for e := errors.Unwrap(err); e != nil; e = errors.Unwrap(e) {
			texts = append(texts, e.Error())
		}
	}
	for _, s := range texts {
		if strings.Contains(s, key) || strings.Contains(s, "SECRET") || strings.Contains(s, "must not reach") {
			t.Fatalf("key or provider message in %q", s)
		}
	}
}

func TestContractSuccess(t *testing.T) {
	for _, a := range adapters {
		t.Run(a.name, func(t *testing.T) {
			fake := aifake.New(aifake.Reply{Content: ` {"ok":true} `, TokensIn: 12, TokensOut: 5})
			p := a.against(t, fake, testKey)
			resp, err := p.Complete(t.Context(), testReq)
			if err != nil {
				t.Fatal(err)
			}
			if string(resp.JSON) != `{"ok":true}` || resp.Usage != (Usage{TokensIn: 12, TokensOut: 5}) {
				t.Fatalf("resp = %s %+v", resp.JSON, resp.Usage)
			}
			r, _ := fake.Last()
			if r.Shape != a.shape || r.Key != testKey {
				t.Fatalf("shape %q key sent %v", r.Shape, r.Key == testKey)
			}
			if strings.Contains(r.Path, testKey) || strings.Contains(r.RawQuery, testKey) || r.RawQuery != "" {
				t.Fatalf("key or query in the URL: %q ? %q", r.Path, r.RawQuery)
			}
			if !strings.Contains(string(r.Body), testReq.User) || !strings.Contains(string(r.Body), testReq.System) {
				t.Fatalf("prompt not sent: %s", r.Body)
			}
			if strings.Contains(string(r.Body), testKey) {
				t.Fatal("key in the body")
			}
			noKeyIn(t, testKey, nil, p)
		})
	}
}

// The provider's own status codes map to the same three codes.
func TestContractStatusErrors(t *testing.T) {
	for _, a := range adapters {
		for _, c := range []struct {
			status int
			want   string
		}{
			{401, CodeKeyRejected}, {403, CodeKeyRejected}, {429, CodeProviderBusy},
			{500, CodeProviderError}, {502, CodeProviderError}, {400, CodeProviderError}, {404, CodeProviderError},
		} {
			t.Run(fmt.Sprintf("%s/%d", a.name, c.status), func(t *testing.T) {
				p := a.against(t, aifake.New(aifake.Reply{Status: c.status, ErrorCode: "some_code", ErrorType: "some_type"}), testKey)
				_, err := p.Complete(t.Context(), testReq)
				var e *Error
				if !errors.As(err, &e) || e.Code != c.want || e.ProviderCode == "" {
					t.Fatalf("err = %#v, want %s with a provider code", err, c.want)
				}
				noKeyIn(t, testKey, err, p)
			})
		}
	}
}

// An error body echoing the key never puts it into the provider code.
func TestContractKeyEchoDropped(t *testing.T) {
	const short = "sk-SECRETshortkey123"
	for _, a := range adapters {
		t.Run(a.name, func(t *testing.T) {
			p := a.against(t, aifake.New(aifake.Reply{Status: 401, ErrorCode: short, ErrorType: short}), short)
			_, err := p.Complete(t.Context(), testReq)
			var e *Error
			if !errors.As(err, &e) || e.Code != CodeKeyRejected || e.ProviderCode != "" {
				t.Fatalf("err = %#v", err)
			}
			noKeyIn(t, short, err, p)
		})
	}
}

func TestContractHugeBody(t *testing.T) {
	for _, a := range adapters {
		t.Run(a.name, func(t *testing.T) {
			_, err := a.against(t, aifake.New(aifake.Reply{BodyBytes: 2 << 20}), testKey).Complete(t.Context(), testReq)
			if CodeOf(err) != CodeBadOutput || !errors.Is(err, netguard.ErrTooLarge) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestContractBadContent(t *testing.T) {
	for _, a := range adapters {
		t.Run(a.name, func(t *testing.T) {
			resp, err := a.against(t, aifake.New(aifake.Reply{Content: "Sure! {", TokensIn: 3, TokensOut: 4}), testKey).Complete(t.Context(), testReq)
			if CodeOf(err) != CodeBadOutput || resp.Usage != (Usage{3, 4}) {
				t.Fatalf("err = %v usage %+v", err, resp.Usage)
			}
		})
	}
}

// CompleteJSON asks once more after a non-JSON answer, for every adapter.
func TestContractRetry(t *testing.T) {
	for _, a := range adapters {
		t.Run(a.name, func(t *testing.T) {
			fake := aifake.New(aifake.Reply{Content: "nope", TokensIn: 1, TokensOut: 1}, aifake.Reply{Content: `{"ok":true}`, TokensIn: 2, TokensOut: 2})
			resp, err := CompleteJSON(t.Context(), a.against(t, fake, testKey), testReq, nil)
			if err != nil || string(resp.JSON) != `{"ok":true}` || resp.Usage != (Usage{3, 3}) || len(fake.Requests()) != 2 {
				t.Fatalf("err %v resp %s %+v requests %d", err, resp.JSON, resp.Usage, len(fake.Requests()))
			}
		})
	}
}

func TestContractRedirectRefused(t *testing.T) {
	for _, a := range adapters {
		t.Run(a.name, func(t *testing.T) {
			var hits atomic.Int32
			target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
			defer target.Close()
			p := a.against(t, aifake.New(aifake.Reply{RedirectTo: target.URL + "/x"}), testKey)
			_, err := p.Complete(t.Context(), testReq)
			if CodeOf(err) != CodeProviderError || !errors.Is(err, netguard.ErrRedirect) || hits.Load() != 0 {
				t.Fatalf("err = %v hits %d", err, hits.Load())
			}
		})
	}
}

// Without insecure-local mode, the fixed hosts' stand-in on loopback is refused.
func TestContractAddressRefused(t *testing.T) {
	for _, a := range adapters {
		t.Run(a.name, func(t *testing.T) {
			fake := aifake.New()
			srv := httptest.NewServer(fake)
			defer srv.Close()
			p := a.make(testKey, a.base(srv.URL), netguard.New(netguard.Options{}))
			_, err := p.Complete(t.Context(), testReq)
			if CodeOf(err) != CodeAddressRefused || len(fake.Requests()) != 0 {
				t.Fatalf("err = %v requests %d", err, len(fake.Requests()))
			}
		})
	}
}

func TestAnthropicRequestShape(t *testing.T) {
	fake := aifake.New(aifake.Reply{Content: `{"ok":true}`})
	p := adapters[1].against(t, fake, testKey)
	req := testReq
	req.MaxTokens = 0
	if _, err := p.Complete(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	r, _ := fake.Last()
	if r.Path != "/v1/messages" || r.Header.Get("anthropic-version") != AnthropicVersion || r.Header.Get("Authorization") != "" {
		t.Fatalf("path %q version %q", r.Path, r.Header.Get("anthropic-version"))
	}
	var body struct {
		Model     string `json:"model"`
		MaxTokens int    `json:"max_tokens"`
		System    string `json:"system"`
		Messages  []struct {
			Role, Content string
		} `json:"messages"`
		OutputConfig struct {
			Format struct {
				Type   string          `json:"type"`
				Schema json.RawMessage `json:"schema"`
			} `json:"format"`
		} `json:"output_config"`
		Temperature *float64 `json:"temperature"`
	}
	if err := json.Unmarshal(r.Body, &body); err != nil {
		t.Fatal(err)
	}
	if body.Model != "claude-test" || body.MaxTokens != anthropicMaxTokens || body.System != testReq.System ||
		len(body.Messages) != 1 || body.Messages[0].Role != "user" || body.Messages[0].Content != testReq.User ||
		body.OutputConfig.Format.Type != "json_schema" || string(body.OutputConfig.Format.Schema) != string(testReq.Schema) ||
		body.Temperature != nil {
		t.Fatalf("body = %s", r.Body)
	}
}

func TestAnthropicStopsAndOverload(t *testing.T) {
	for _, c := range []struct {
		reply      aifake.Reply
		code, prov string
	}{
		{aifake.Reply{Content: `{"ok":true}`, Stop: "refusal"}, CodeBadOutput, "refusal"},
		{aifake.Reply{Content: `{"ok":`, Stop: "max_tokens"}, CodeBadOutput, "max_tokens"},
		{aifake.Reply{Status: 529, ErrorType: "overloaded_error"}, CodeProviderBusy, "overloaded_error"},
		{aifake.Reply{Status: 401, ErrorType: "authentication_error"}, CodeKeyRejected, "authentication_error"},
	} {
		_, err := adapters[1].against(t, aifake.New(c.reply), testKey).Complete(t.Context(), testReq)
		var e *Error
		if !errors.As(err, &e) || e.Code != c.code || e.ProviderCode != c.prov {
			t.Fatalf("%+v: err = %#v", c.reply, err)
		}
	}
}

func TestAnthropicSkipsNonTextAndCountsCache(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"content":[{"type":"thinking","thinking":""},{"type":"text","text":"{\"ok\":"},{"type":"text","text":"true}"}],
			"stop_reason":"end_turn","usage":{"input_tokens":5,"cache_creation_input_tokens":7,"cache_read_input_tokens":11,"output_tokens":3}}`))
	}))
	defer srv.Close()
	resp, err := NewAnthropic(testKey, "m", srv.URL, netguard.New(netguard.Options{AllowInsecureLocal: true})).Complete(t.Context(), testReq)
	if err != nil || string(resp.JSON) != `{"ok":true}` || resp.Usage != (Usage{23, 3}) {
		t.Fatalf("err %v resp %s %+v", err, resp.JSON, resp.Usage)
	}
}

func TestGeminiRequestShape(t *testing.T) {
	fake := aifake.New()
	fake.SetDefault(aifake.Reply{Content: `{"ok":true}`})
	srv := httptest.NewServer(fake)
	defer srv.Close()
	cl := netguard.New(netguard.Options{AllowInsecureLocal: true})
	for _, c := range []struct{ model, path string }{
		{"gemini-test", "/v1beta/models/gemini-test:generateContent"},
		{"models/gemini-2.5-flash", "/v1beta/models/gemini-2.5-flash:generateContent"},
		{"a/../b:streamGenerateContent", "/v1beta/models/a%2F..%2Fb%3AstreamGenerateContent:generateContent"},
	} {
		if _, err := NewGemini(testKey, c.model, srv.URL, cl).Complete(t.Context(), testReq); err != nil {
			t.Fatalf("model %q: %v", c.model, err)
		}
		// On the wire, as escaped: one path segment, the method unchanged.
		if r, _ := fake.Last(); r.EscapedPath != c.path {
			t.Fatalf("model %q: sent %q, want %q", c.model, r.EscapedPath, c.path)
		}
	}
	r := fake.Requests()[0]
	if r.Header.Get("x-goog-api-key") != testKey || r.RawQuery != "" || r.Header.Get("Authorization") != "" {
		t.Fatal("the key is not in x-goog-api-key only")
	}
	var body struct {
		SystemInstruction struct {
			Parts []struct{ Text string } `json:"parts"`
		} `json:"systemInstruction"`
		Contents []struct {
			Role  string                  `json:"role"`
			Parts []struct{ Text string } `json:"parts"`
		} `json:"contents"`
		GenerationConfig struct {
			ResponseMimeType   string          `json:"responseMimeType"`
			ResponseJSONSchema json.RawMessage `json:"responseJsonSchema"`
			MaxOutputTokens    int             `json:"maxOutputTokens"`
		} `json:"generationConfig"`
	}
	if err := json.Unmarshal(r.Body, &body); err != nil {
		t.Fatal(err)
	}
	if len(body.SystemInstruction.Parts) != 1 || body.SystemInstruction.Parts[0].Text != testReq.System ||
		len(body.Contents) != 1 || body.Contents[0].Role != "user" || body.Contents[0].Parts[0].Text != testReq.User ||
		body.GenerationConfig.ResponseMimeType != "application/json" ||
		string(body.GenerationConfig.ResponseJSONSchema) != string(testReq.Schema) || body.GenerationConfig.MaxOutputTokens != 500 {
		t.Fatalf("body = %s", r.Body)
	}
}

func TestGeminiErrorsAndStops(t *testing.T) {
	for _, c := range []struct {
		reply      aifake.Reply
		code, prov string
	}{
		{aifake.Reply{Status: 400, ErrorCode: "API_KEY_INVALID", ErrorType: "INVALID_ARGUMENT"}, CodeKeyRejected, "API_KEY_INVALID"},
		{aifake.Reply{Status: 400, ErrorType: "INVALID_ARGUMENT"}, CodeProviderError, "INVALID_ARGUMENT"},
		{aifake.Reply{Status: 403, ErrorType: "PERMISSION_DENIED"}, CodeKeyRejected, "PERMISSION_DENIED"},
		{aifake.Reply{Status: 429, ErrorType: "RESOURCE_EXHAUSTED"}, CodeProviderBusy, "RESOURCE_EXHAUSTED"},
		{aifake.Reply{Status: 503, ErrorType: "UNAVAILABLE"}, CodeProviderBusy, "UNAVAILABLE"},
		{aifake.Reply{Status: 500, ErrorType: "INTERNAL"}, CodeProviderError, "INTERNAL"},
		{aifake.Reply{Content: `{"ok":`, Stop: "MAX_TOKENS"}, CodeBadOutput, "MAX_TOKENS"},
		{aifake.Reply{Content: `{"ok":true}`, Stop: "SAFETY"}, CodeBadOutput, "SAFETY"},
	} {
		_, err := adapters[2].against(t, aifake.New(c.reply), testKey).Complete(t.Context(), testReq)
		var e *Error
		if !errors.As(err, &e) || e.Code != c.code || e.ProviderCode != c.prov {
			t.Fatalf("%+v: err = %#v", c.reply, err)
		}
	}
}

func TestGeminiBlockedAndThoughts(t *testing.T) {
	for _, c := range []struct {
		body       string
		json, prov string
		usage      Usage
	}{
		{`{"promptFeedback":{"blockReason":"SAFETY"},"usageMetadata":{"promptTokenCount":4}}`, "", "SAFETY", Usage{4, 0}},
		{`{"candidates":[{"content":{"parts":[{"text":"hmm","thought":true},{"text":"{\"ok\":true}"}]},"finishReason":"STOP"}],
		  "usageMetadata":{"promptTokenCount":4,"candidatesTokenCount":2,"thoughtsTokenCount":9}}`, `{"ok":true}`, "", Usage{4, 11}},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(c.body)) }))
		resp, err := NewGemini(testKey, "m", srv.URL, netguard.New(netguard.Options{AllowInsecureLocal: true})).Complete(t.Context(), testReq)
		srv.Close()
		var e *Error
		if c.json != "" {
			if err != nil || string(resp.JSON) != c.json || resp.Usage != c.usage {
				t.Fatalf("err %v resp %s %+v", err, resp.JSON, resp.Usage)
			}
			continue
		}
		if !errors.As(err, &e) || e.Code != CodeBadOutput || e.ProviderCode != c.prov || resp.Usage != c.usage {
			t.Fatalf("err %#v usage %+v", err, resp.Usage)
		}
	}
}

func TestFixedDefaultHosts(t *testing.T) {
	if a := NewAnthropic(testKey, "m", "", nil); a.baseURL != "https://api.anthropic.com" {
		t.Fatal(a.baseURL)
	}
	if g := NewGemini(testKey, "m", " ", nil); g.baseURL != "https://generativelanguage.googleapis.com" {
		t.Fatal(g.baseURL)
	}
}

// TestContractImages: a request with images sends each one, in its
// provider's form, before the user text; a text-only request still sends the
// text as a plain string (OpenAI, Anthropic).
func TestContractImages(t *testing.T) {
	img := Image{MediaType: "image/jpeg", Data: []byte("\xff\xd8\xffphoto")}
	b64 := img.b64()
	for _, a := range adapters {
		t.Run(a.name, func(t *testing.T) {
			fake := aifake.New(aifake.Reply{Content: `{"ok":true}`})
			p := a.against(t, fake, testKey)
			req := testReq
			req.Images = []Image{img}
			if _, err := p.Complete(t.Context(), req); err != nil {
				t.Fatal(err)
			}
			r, _ := fake.Last()
			var body map[string]any
			if err := json.Unmarshal(r.Body, &body); err != nil {
				t.Fatal(err)
			}
			var parts []any
			switch a.shape {
			case aifake.ShapeOpenAI:
				msgs := body["messages"].([]any)
				parts = msgs[len(msgs)-1].(map[string]any)["content"].([]any)
				img0 := parts[0].(map[string]any)
				if img0["type"] != "image_url" || img0["image_url"].(map[string]any)["url"] != "data:image/jpeg;base64,"+b64 {
					t.Fatalf("image part %v", img0)
				}
			case aifake.ShapeAnthropic:
				parts = body["messages"].([]any)[0].(map[string]any)["content"].([]any)
				src := parts[0].(map[string]any)["source"].(map[string]any)
				if parts[0].(map[string]any)["type"] != "image" || src["type"] != "base64" || src["media_type"] != "image/jpeg" || src["data"] != b64 {
					t.Fatalf("image block %v", parts[0])
				}
			case aifake.ShapeGemini:
				parts = body["contents"].([]any)[0].(map[string]any)["parts"].([]any)
				in := parts[0].(map[string]any)["inlineData"].(map[string]any)
				if in["mimeType"] != "image/jpeg" || in["data"] != b64 || parts[0].(map[string]any)["text"] != nil {
					t.Fatalf("inline part %v", parts[0])
				}
			}
			if len(parts) != 2 || parts[1].(map[string]any)["text"] != testReq.User {
				t.Fatalf("parts %v", parts)
			}

			// Without images: the text alone, as before.
			if _, err := p.Complete(t.Context(), testReq); err != nil {
				t.Fatal(err)
			}
			r, _ = fake.Last()
			if strings.Contains(string(r.Body), "image") || strings.Contains(string(r.Body), "inlineData") {
				t.Fatalf("text-only request carries an image field: %s", r.Body)
			}
		})
	}
}
