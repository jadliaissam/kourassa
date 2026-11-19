package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/ai/aifake"
	"github.com/jadliaissam/kourassa/backend/internal/ai/netguard"
)

const testKey = "sk-test-SECRET-key-0123456789"

var testReq = Request{
	System: "You write questions.", User: "Topic: fractions", SchemaName: "questions",
	Schema:    json.RawMessage(`{"type":"object","properties":{"ok":{"type":"boolean"}},"required":["ok"],"additionalProperties":false}`),
	MaxTokens: 500,
}

// fakeAdapter serves fake over httptest and returns an adapter pointing at it.
func fakeAdapter(t *testing.T, fake *aifake.Server) *OpenAI {
	t.Helper()
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	return NewOpenAI(testKey, "gpt-test", srv.URL+"/v1/", netguard.New(netguard.Options{AllowInsecureLocal: true}))
}

// assertNoKey fails when the key shows in err or in the adapter's printing.
func assertNoKey(t *testing.T, err error, o *OpenAI) {
	t.Helper()
	texts := []string{fmt.Sprintf("%v", o), fmt.Sprintf("%+v", o), fmt.Sprintf("%#v", o), fmt.Sprintf("%s", o), fmt.Sprintf("%+v", *o), o.String()}
	if err != nil {
		texts = append(texts, err.Error(), fmt.Sprintf("%+v", err), fmt.Sprintf("%#v", err))
		for e := errors.Unwrap(err); e != nil; e = errors.Unwrap(e) {
			texts = append(texts, e.Error())
		}
	}
	for _, s := range texts {
		if strings.Contains(s, testKey) || strings.Contains(s, "SECRET") || strings.Contains(s, "Bearer") {
			t.Fatalf("key material in %q", s)
		}
	}
}

func TestOpenAISuccess(t *testing.T) {
	fake := aifake.New(aifake.Reply{Content: `{"ok":true}`, TokensIn: 12, TokensOut: 5})
	o := fakeAdapter(t, fake)
	resp, err := o.Complete(t.Context(), testReq)
	if err != nil {
		t.Fatal(err)
	}
	if string(resp.JSON) != `{"ok":true}` || resp.Usage != (Usage{TokensIn: 12, TokensOut: 5}) {
		t.Fatalf("resp = %s %+v", resp.JSON, resp.Usage)
	}
	r, _ := fake.Last()
	if r.Path != "/v1/chat/completions" || r.Authorization != "Bearer "+testKey {
		t.Fatalf("path %q auth %q", r.Path, r.Authorization)
	}
	var body struct {
		Model    string `json:"model"`
		Messages []struct {
			Role, Content string
		} `json:"messages"`
		ResponseFormat struct {
			Type       string `json:"type"`
			JSONSchema struct {
				Name   string          `json:"name"`
				Schema json.RawMessage `json:"schema"`
				Strict bool            `json:"strict"`
			} `json:"json_schema"`
		} `json:"response_format"`
		MaxCompletionTokens int `json:"max_completion_tokens"`
	}
	if err := json.Unmarshal(r.Body, &body); err != nil {
		t.Fatal(err)
	}
	if body.Model != "gpt-test" || len(body.Messages) != 2 || body.Messages[0].Role != "system" ||
		body.Messages[1].Role != "user" || body.Messages[1].Content != testReq.User ||
		body.ResponseFormat.Type != "json_schema" || body.ResponseFormat.JSONSchema.Name != "questions" ||
		!body.ResponseFormat.JSONSchema.Strict || string(body.ResponseFormat.JSONSchema.Schema) != string(testReq.Schema) ||
		body.MaxCompletionTokens != 500 {
		t.Fatalf("body = %s", r.Body)
	}
	assertNoKey(t, nil, o)
}

func TestOpenAIDefaultBaseURL(t *testing.T) {
	if o := NewOpenAI(testKey, "m", "", nil); o.baseURL != DefaultOpenAIBaseURL {
		t.Fatalf("base %q", o.baseURL)
	}
}

func TestOpenAIStatusErrors(t *testing.T) {
	for _, c := range []struct {
		status            int
		code, typ         string
		wantCode, wantPrv string
	}{
		{401, "invalid_api_key", "invalid_request_error", CodeKeyRejected, "invalid_api_key"},
		{403, "", "permission_error", CodeKeyRejected, "permission_error"},
		{429, "rate_limit_exceeded", "requests", CodeProviderBusy, "rate_limit_exceeded"},
		{500, "", "server_error", CodeProviderError, "server_error"},
		{503, "", "", CodeProviderError, ""},
		{400, "bad value with spaces " + testKey, "invalid_request_error", CodeProviderError, "invalid_request_error"},
		{404, strings.Repeat("x", 65), "", CodeProviderError, ""},
	} {
		t.Run(fmt.Sprint(c.status), func(t *testing.T) {
			o := fakeAdapter(t, aifake.New(aifake.Reply{Status: c.status, ErrorCode: c.code, ErrorType: c.typ}))
			_, err := o.Complete(t.Context(), testReq)
			var e *Error
			if !errors.As(err, &e) || e.Code != c.wantCode || e.ProviderCode != c.wantPrv {
				t.Fatalf("err = %#v, want %s/%s", err, c.wantCode, c.wantPrv)
			}
			if strings.Contains(err.Error(), "must not reach") {
				t.Fatalf("provider message in %q", err.Error())
			}
			assertNoKey(t, err, o)
		})
	}
}

func TestOpenAIHugeBody(t *testing.T) {
	o := fakeAdapter(t, aifake.New(aifake.Reply{BodyBytes: 2 << 20}))
	_, err := o.Complete(t.Context(), testReq)
	if CodeOf(err) != CodeBadOutput || !errors.Is(err, netguard.ErrTooLarge) {
		t.Fatalf("err = %v", err)
	}
}

func TestOpenAIBadContent(t *testing.T) {
	o := fakeAdapter(t, aifake.New(aifake.Reply{Content: "Sure! Here it is: {", TokensIn: 3, TokensOut: 4}))
	resp, err := o.Complete(t.Context(), testReq)
	if CodeOf(err) != CodeBadOutput || resp.Usage != (Usage{3, 4}) {
		t.Fatalf("err = %v usage %+v", err, resp.Usage)
	}
}

func TestOpenAIRedirectRefused(t *testing.T) {
	var hits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer target.Close()
	fake := aifake.New(aifake.Reply{RedirectTo: target.URL + "/v1/chat/completions"})
	o := fakeAdapter(t, fake)
	_, err := o.Complete(t.Context(), testReq)
	if CodeOf(err) != CodeProviderError || !errors.Is(err, netguard.ErrRedirect) {
		t.Fatalf("err = %v", err)
	}
	if hits.Load() != 0 || len(fake.Requests()) != 1 {
		t.Fatalf("target hits %d, fake requests %d", hits.Load(), len(fake.Requests()))
	}
	assertNoKey(t, err, o)
}

type answerResolver []string

func (r answerResolver) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	out := make([]netip.Addr, len(r))
	for i, s := range r {
		out[i] = netip.MustParseAddr(s)
	}
	return out, nil
}

func TestOpenAIAddressRefused(t *testing.T) {
	for _, c := range []struct {
		name, base string
		answer     answerResolver
		insecure   bool
	}{
		{name: "metadata", base: "http://169.254.169.254"},
		{name: "private https", base: "https://10.0.0.1/v1"},
		{name: "localhost", base: "https://localhost/v1", answer: answerResolver{"127.0.0.1"}},
		{name: "loopback http", base: "http://127.0.0.1:9/v1"},
		{name: "dns private", base: "https://ai.example.test/v1", answer: answerResolver{"10.9.8.7"}},
		{name: "dns mapped private", base: "https://ai.example.test/v1", answer: answerResolver{"::ffff:192.168.0.2"}},
		{name: "dns mixed", base: "https://ai.example.test/v1", answer: answerResolver{"93.184.215.14", "172.20.0.1"}},
		{name: "insecure mode private", base: "http://10.0.0.1/v1", insecure: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			var dials atomic.Int32
			cl := netguard.New(netguard.Options{
				AllowInsecureLocal: c.insecure, Resolver: c.answer,
				Dial: func(context.Context, string, string) (net.Conn, error) {
					dials.Add(1)
					return nil, errors.New("no dial in tests")
				},
			})
			o := NewOpenAI(testKey, "gpt-test", c.base, cl)
			_, err := o.Complete(t.Context(), testReq)
			if CodeOf(err) != CodeAddressRefused {
				t.Fatalf("err = %v", err)
			}
			if dials.Load() != 0 {
				t.Fatal("a connection was attempted")
			}
			assertNoKey(t, err, o)
		})
	}
}

func TestOpenAITransportFailure(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close() // nothing listens any more
	o := NewOpenAI(testKey, "m", url, netguard.New(netguard.Options{AllowInsecureLocal: true}))
	_, err := o.Complete(t.Context(), testReq)
	if CodeOf(err) != CodeProviderError {
		t.Fatalf("err = %v", err)
	}
	assertNoKey(t, err, o)
}

func TestCompleteJSONRetry(t *testing.T) {
	fake := aifake.New(
		aifake.Reply{Content: "not json", TokensIn: 10, TokensOut: 2},
		aifake.Reply{Content: `{"ok":true}`, TokensIn: 11, TokensOut: 3},
	)
	o := fakeAdapter(t, fake)
	resp, err := CompleteJSON(t.Context(), o, testReq, nil)
	if err != nil || string(resp.JSON) != `{"ok":true}` || resp.Usage != (Usage{21, 5}) {
		t.Fatalf("resp %s %+v err %v", resp.JSON, resp.Usage, err)
	}
	if n := len(fake.Requests()); n != 2 {
		t.Fatalf("%d requests", n)
	}
}

func TestCompleteJSONValidationRetry(t *testing.T) {
	fake := aifake.New(
		aifake.Reply{Content: `{"ok":"yes"}`, TokensIn: 1, TokensOut: 1},
		aifake.Reply{Content: `{"ok":true}`, TokensIn: 1, TokensOut: 1},
	)
	validate := func(raw json.RawMessage) error {
		var v struct {
			OK bool `json:"ok"`
		}
		return json.Unmarshal(raw, &v)
	}
	resp, err := CompleteJSON(t.Context(), fakeAdapter(t, fake), testReq, validate)
	if err != nil || resp.Usage != (Usage{2, 2}) {
		t.Fatalf("resp %+v err %v", resp, err)
	}
}

func TestCompleteJSONTwiceInvalid(t *testing.T) {
	fake := aifake.New(
		aifake.Reply{Content: "nope", TokensIn: 4, TokensOut: 1},
		aifake.Reply{Content: "still nope", TokensIn: 5, TokensOut: 2},
		aifake.Reply{Content: `{"ok":true}`},
	)
	resp, err := CompleteJSON(t.Context(), fakeAdapter(t, fake), testReq, nil)
	if CodeOf(err) != CodeBadOutput || resp.Usage != (Usage{9, 3}) {
		t.Fatalf("err %v usage %+v", err, resp.Usage)
	}
	if n := len(fake.Requests()); n != 2 {
		t.Fatalf("%d requests, want 2 (one retry)", n)
	}
}

func TestCompleteJSONNoRetryOnOtherErrors(t *testing.T) {
	fake := aifake.New(aifake.Reply{Status: 429, ErrorCode: "rate_limit_exceeded"})
	_, err := CompleteJSON(t.Context(), fakeAdapter(t, fake), testReq, nil)
	if CodeOf(err) != CodeProviderBusy || len(fake.Requests()) != 1 {
		t.Fatalf("err %v, %d requests", err, len(fake.Requests()))
	}
}

func TestSanitizeCode(t *testing.T) {
	for in, want := range map[string]string{
		"invalid_api_key": "invalid_api_key", "model.not-found_2": "model.not-found_2",
		"": "", "has space": "", "quote\"": "", "é": "", strings.Repeat("a", 64): strings.Repeat("a", 64), strings.Repeat("a", 65): "",
	} {
		if got := SanitizeCode(in); got != want {
			t.Errorf("SanitizeCode(%q) = %q", in, got)
		}
	}
	if CodeOf(nil) != "" || CodeOf(errors.New("x")) != CodeProviderError {
		t.Error("CodeOf")
	}
}
