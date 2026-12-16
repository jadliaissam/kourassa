package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// DefaultGeminiBaseURL is the Gemini API origin (fixed: a Gemini key takes no
// base URL; only tests and the local fake change it).
const DefaultGeminiBaseURL = "https://generativelanguage.googleapis.com"

// Gemini is the generateContent adapter (POST
// /v1beta/models/{model}:generateContent). The key goes in the
// x-goog-api-key header, never in the URL, so it cannot reach a log line; it
// is held only in memory and never printed.
type Gemini struct {
	key     *secret
	model   string
	baseURL string
	client  *http.Client
}

// NewGemini returns an adapter for key and model at baseURL (empty: the
// Gemini API). client must be a netguard client.
func NewGemini(key, model, baseURL string, client *http.Client) *Gemini {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = DefaultGeminiBaseURL
	}
	return &Gemini{key: &secret{v: key}, model: model, baseURL: baseURL, client: client}
}

// Format prints the adapter without its key, for every verb.
func (g Gemini) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "provider.Gemini{model: %q, base_url: %q, key: [redacted]}", g.model, g.baseURL)
}

// String is Format's text.
func (g Gemini) String() string { return fmt.Sprintf("%v", g) }

// GoString is Format's text.
func (g Gemini) GoString() string { return g.String() }

// geminiPart is a text part, or an image (inlineData) sent with a request.
type geminiPart struct {
	Text       string        `json:"text,omitempty"`
	Thought    bool          `json:"thought,omitempty"`
	InlineData *geminiInline `json:"inlineData,omitempty"`
}

type geminiInline struct {
	MimeType string `json:"mimeType"`
	Data     string `json:"data"`
}

func geminiUserParts(req Request) []geminiPart {
	parts := make([]geminiPart, 0, len(req.Images)+1)
	for _, im := range req.Images {
		parts = append(parts, geminiPart{InlineData: &geminiInline{MimeType: im.MediaType, Data: im.b64()}})
	}
	return append(parts, geminiPart{Text: req.User})
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

type geminiRequest struct {
	SystemInstruction *geminiContent  `json:"systemInstruction,omitempty"`
	Contents          []geminiContent `json:"contents"`
	GenerationConfig  struct {
		ResponseMimeType   string          `json:"responseMimeType"`
		ResponseJSONSchema json.RawMessage `json:"responseJsonSchema"`
		MaxOutputTokens    int             `json:"maxOutputTokens,omitempty"`
	} `json:"generationConfig"`
}

type geminiResponse struct {
	Candidates []struct {
		Content      geminiContent `json:"content"`
		FinishReason string        `json:"finishReason"`
	} `json:"candidates"`
	PromptFeedback struct {
		BlockReason string `json:"blockReason"`
	} `json:"promptFeedback"`
	UsageMetadata struct {
		PromptTokenCount     int `json:"promptTokenCount"`
		CandidatesTokenCount int `json:"candidatesTokenCount"`
		ThoughtsTokenCount   int `json:"thoughtsTokenCount"`
	} `json:"usageMetadata"`
}

// endpoint is the generateContent URL; the model ("models/" prefix allowed)
// is one escaped path segment, ':' included, so it cannot change the path or
// the method.
func (g *Gemini) endpoint() string {
	name := strings.TrimPrefix(g.model, "models/")
	name = strings.ReplaceAll(url.PathEscape(name), ":", "%3A")
	return g.baseURL + "/v1beta/models/" + name + ":generateContent"
}

// Complete asks for JSON matching req.Schema (responseMimeType
// application/json with responseJsonSchema). A blocked prompt, or an answer
// that did not finish (MAX_TOKENS, SAFETY, …), is ai_bad_output with the
// reason as the provider code. Thought parts are skipped; their tokens are
// counted as output (they are billed).
func (g *Gemini) Complete(ctx context.Context, req Request) (Response, error) {
	var body geminiRequest
	if req.System != "" {
		body.SystemInstruction = &geminiContent{Parts: []geminiPart{{Text: req.System}}}
	}
	body.Contents = []geminiContent{{Role: "user", Parts: geminiUserParts(req)}}
	body.GenerationConfig.ResponseMimeType = "application/json"
	body.GenerationConfig.ResponseJSONSchema = req.Schema
	body.GenerationConfig.MaxOutputTokens = req.MaxTokens

	h := http.Header{}
	h.Set("x-goog-api-key", g.key.v)
	data, err := post(ctx, g.client, g.endpoint(), h, body, func(status int, b []byte) (int, string) {
		return geminiErrorCode(status, b, g.key.v)
	})
	if err != nil {
		return Response{}, err
	}
	var env geminiResponse
	if err := json.Unmarshal(data, &env); err != nil {
		return Response{}, NewError(CodeBadOutput, "", nil)
	}
	m := env.UsageMetadata
	usage := Usage{TokensIn: m.PromptTokenCount, TokensOut: m.CandidatesTokenCount + m.ThoughtsTokenCount}
	if len(env.Candidates) == 0 {
		return Response{Usage: usage}, NewError(CodeBadOutput, env.PromptFeedback.BlockReason, nil)
	}
	c := env.Candidates[0]
	if c.FinishReason != "" && c.FinishReason != "STOP" {
		return Response{Usage: usage}, NewError(CodeBadOutput, c.FinishReason, nil)
	}
	var text strings.Builder
	for _, p := range c.Content.Parts {
		if !p.Thought {
			text.WriteString(p.Text)
		}
	}
	content := strings.TrimSpace(text.String())
	if content == "" || !json.Valid([]byte(content)) {
		return Response{Usage: usage}, NewError(CodeBadOutput, "", nil)
	}
	return Response{JSON: json.RawMessage(content), Usage: usage}, nil
}

// geminiErrorCode reads an error body (`{"error": {"code": 400, "message":
// …, "status": "INVALID_ARGUMENT", "details": [{"reason": …}]}}`); the
// message is never read. A detail reason is preferred over the status. An
// invalid key is a 400 with reason API_KEY_INVALID: reported as 401. A 503
// UNAVAILABLE is Gemini's "model overloaded": reported as 429 (busy), like
// Anthropic's 529.
func geminiErrorCode(status int, data []byte, key string) (int, string) {
	var env struct {
		Error struct {
			Status  json.RawMessage `json:"status"`
			Details []struct {
				Reason json.RawMessage `json:"reason"`
			} `json:"details"`
		} `json:"error"`
	}
	remap := 0
	if status == http.StatusServiceUnavailable {
		remap = http.StatusTooManyRequests
	}
	if json.Unmarshal(data, &env) != nil {
		return remap, ""
	}
	raws := make([]json.RawMessage, 0, len(env.Error.Details)+1)
	for _, d := range env.Error.Details {
		raws = append(raws, d.Reason)
	}
	if status == http.StatusBadRequest {
		for _, r := range raws {
			var s string
			if json.Unmarshal(r, &s) == nil && s == "API_KEY_INVALID" {
				return http.StatusUnauthorized, s
			}
		}
	}
	return remap, firstCode(key, append(raws, env.Error.Status)...)
}
