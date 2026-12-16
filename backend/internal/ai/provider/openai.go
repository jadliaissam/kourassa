package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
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

// openAIMessage's content is a string, or, for a user message with images,
// content parts: the images (data URLs), then the text.
type openAIMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type openAIPart struct {
	Type     string       `json:"type"`
	Text     string       `json:"text,omitempty"`
	ImageURL *openAIImage `json:"image_url,omitempty"`
}

type openAIImage struct {
	URL string `json:"url"`
}

func openAIContent(req Request) any {
	if len(req.Images) == 0 {
		return req.User
	}
	parts := make([]openAIPart, 0, len(req.Images)+1)
	for _, im := range req.Images {
		parts = append(parts, openAIPart{Type: "image_url", ImageURL: &openAIImage{URL: "data:" + im.MediaType + ";base64," + im.b64()}})
	}
	return append(parts, openAIPart{Type: "text", Text: req.User})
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
	body.Messages = append(body.Messages, openAIMessage{Role: "user", Content: openAIContent(req)})
	body.ResponseFormat.Type = "json_schema"
	body.ResponseFormat.JSONSchema.Name = req.SchemaName
	body.ResponseFormat.JSONSchema.Schema = req.Schema
	body.ResponseFormat.JSONSchema.Strict = true
	body.MaxCompletionTokens = req.MaxTokens
	h := http.Header{}
	h.Set("Authorization", "Bearer "+o.key.v)
	data, err := post(ctx, o.client, o.baseURL+"/chat/completions", h, body, func(_ int, b []byte) (int, string) {
		return 0, openAIErrorCode(b, o.key.v)
	})
	if err != nil {
		return Response{}, err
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
	return firstCode(key, env.Error.Code, env.Error.Type)
}
