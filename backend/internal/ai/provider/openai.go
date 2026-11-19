package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/jadliaissam/kourassa/backend/internal/ai/netguard"
)

// DefaultOpenAIBaseURL is used when a key has no base URL.
const DefaultOpenAIBaseURL = "https://api.openai.com/v1"

// secret holds a key. It is reached only through a pointer, so fmt printing
// any struct that holds it (even through unexported fields, where fmt cannot
// call methods) shows an address, never the text; its own methods redact.
type secret struct{ v string }

func (*secret) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, "[redacted]") }
func (*secret) String() string             { return "[redacted]" }
func (*secret) GoString() string           { return "[redacted]" }

// OpenAI is the OpenAI-compatible chat completions adapter. The key is held
// only in memory and never printed: %v, %+v, %#v and %s show it redacted.
type OpenAI struct {
	key     *secret
	model   string
	baseURL string
	client  *http.Client
}

// NewOpenAI returns an adapter for key and model at baseURL (empty: the
// OpenAI API). client must be a netguard client.
func NewOpenAI(key, model, baseURL string, client *http.Client) *OpenAI {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = DefaultOpenAIBaseURL
	}
	return &OpenAI{key: &secret{v: key}, model: model, baseURL: baseURL, client: client}
}

// Format prints the adapter without its key, for every verb.
func (o OpenAI) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "provider.OpenAI{model: %q, base_url: %q, key: [redacted]}", o.model, o.baseURL)
}

// String is Format's text.
func (o OpenAI) String() string { return fmt.Sprintf("%v", o) }

// GoString is Format's text.
func (o OpenAI) GoString() string { return o.String() }

type openAIMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type openAIRequest struct {
	Model          string          `json:"model"`
	Messages       []openAIMessage `json:"messages"`
	ResponseFormat struct {
		Type       string `json:"type"`
		JSONSchema struct {
			Name   string          `json:"name"`
			Schema json.RawMessage `json:"schema"`
			Strict bool            `json:"strict"`
		} `json:"json_schema"`
	} `json:"response_format"`
	MaxCompletionTokens int `json:"max_completion_tokens,omitempty"`
}

type openAIResponse struct {
	Choices []struct {
		Message struct {
			Content *string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

// Complete sends one chat completion asking for JSON matching req.Schema.
func (o *OpenAI) Complete(ctx context.Context, req Request) (Response, error) {
	var body openAIRequest
	body.Model = o.model
	if req.System != "" {
		body.Messages = append(body.Messages, openAIMessage{Role: "system", Content: req.System})
	}
	body.Messages = append(body.Messages, openAIMessage{Role: "user", Content: req.User})
	body.ResponseFormat.Type = "json_schema"
	body.ResponseFormat.JSONSchema.Name = req.SchemaName
	body.ResponseFormat.JSONSchema.Schema = req.Schema
	body.ResponseFormat.JSONSchema.Strict = true
	body.MaxCompletionTokens = req.MaxTokens
	raw, err := json.Marshal(body)
	if err != nil {
		return Response{}, fmt.Errorf("ai: encoding the request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, o.baseURL+"/chat/completions", bytes.NewReader(raw))
	if err != nil {
		// Only a malformed stored base URL gets here; refuse it like the guard.
		return Response{}, NewError(CodeAddressRefused, "", netguard.ErrAddressRefused)
	}
	httpReq.Header.Set("Authorization", "Bearer "+o.key.v)
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")

	resp, err := o.client.Do(httpReq)
	if err != nil {
		return Response{}, transportError(err)
	}
	defer func() {
		// Drain a little so the connection can be reused, then close.
		_, _ = io.CopyN(io.Discard, resp.Body, 4096)
		_ = resp.Body.Close()
	}()
	data, err := netguard.ReadBody(resp.Body, netguard.MaxBody)
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		code := ""
		if err == nil {
			code = openAIErrorCode(data, o.key.v)
		}
		return Response{}, statusError(resp.StatusCode, code)
	}
	if err != nil {
		if errors.Is(err, netguard.ErrTooLarge) {
			return Response{}, NewError(CodeBadOutput, "", netguard.ErrTooLarge)
		}
		return Response{}, transportError(err)
	}
	var env openAIResponse
	if err := json.Unmarshal(data, &env); err != nil {
		return Response{}, NewError(CodeBadOutput, "", nil)
	}
	usage := Usage{TokensIn: env.Usage.PromptTokens, TokensOut: env.Usage.CompletionTokens}
	if len(env.Choices) == 0 || env.Choices[0].Message.Content == nil {
		return Response{Usage: usage}, NewError(CodeBadOutput, "", nil)
	}
	content := strings.TrimSpace(*env.Choices[0].Message.Content)
	if !json.Valid([]byte(content)) {
		return Response{Usage: usage}, NewError(CodeBadOutput, "", nil)
	}
	return Response{JSON: json.RawMessage(content), Usage: usage}, nil
}

// openAIErrorCode reads error.code, else error.type, from an error body
// (`{"error": {"message": …, "type": …, "code": …}}`), skipping a value that
// is not a code or may be the key; the message is never read.
func openAIErrorCode(data []byte, key string) string {
	var env struct {
		Error struct {
			Code json.RawMessage `json:"code"`
			Type json.RawMessage `json:"type"`
		} `json:"error"`
	}
	if json.Unmarshal(data, &env) != nil {
		return ""
	}
	for _, raw := range []json.RawMessage{env.Error.Code, env.Error.Type} {
		var s string
		if json.Unmarshal(raw, &s) == nil {
			if c := codeWithoutKey(SanitizeCode(s), key); c != "" {
				return c
			}
		}
	}
	return ""
}
