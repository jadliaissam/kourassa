package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

const (
	// DefaultAnthropicBaseURL is the Anthropic API origin (fixed: an
	// Anthropic key takes no base URL; only tests and the local fake change it).
	DefaultAnthropicBaseURL = "https://api.anthropic.com"
	// AnthropicVersion is the anthropic-version header sent.
	AnthropicVersion = "2026-10-21"
	// anthropicMaxTokens is max_tokens when the request leaves it 0: the
	// Messages API requires one, and a low one would cut a thinking model short.
	anthropicMaxTokens = 16000
)

// Anthropic is the Messages API adapter (POST /v1/messages, x-api-key). The
// key is held only in memory and never printed.
type Anthropic struct {
	key     *secret
	model   string
	baseURL string
	client  *http.Client
}

// NewAnthropic returns an adapter for key and model at baseURL (empty: the
// Anthropic API). client must be a netguard client.
func NewAnthropic(key, model, baseURL string, client *http.Client) *Anthropic {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = DefaultAnthropicBaseURL
	}
	return &Anthropic{key: &secret{v: key}, model: model, baseURL: baseURL, client: client}
}

// Format prints the adapter without its key, for every verb.
func (a Anthropic) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "provider.Anthropic{model: %q, base_url: %q, key: [redacted]}", a.model, a.baseURL)
}

// String is Format's text.
func (a Anthropic) String() string { return fmt.Sprintf("%v", a) }

// GoString is Format's text.
func (a Anthropic) GoString() string { return a.String() }

// anthropicMessage's content is the user text (a string), or, with images,
// content blocks: the images, then the text.
type anthropicMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type anthropicBlock struct {
	Type   string          `json:"type"`
	Text   string          `json:"text,omitempty"`
	Source *anthropicImage `json:"source,omitempty"`
}

type anthropicImage struct {
	Type      string `json:"type"`
	MediaType string `json:"media_type"`
	Data      string `json:"data"`
}

func anthropicContent(req Request) any {
	if len(req.Images) == 0 {
		return req.User
	}
	blocks := make([]anthropicBlock, 0, len(req.Images)+1)
	for _, im := range req.Images {
		blocks = append(blocks, anthropicBlock{Type: "image", Source: &anthropicImage{Type: "base64", MediaType: im.MediaType, Data: im.b64()}})
	}
	return append(blocks, anthropicBlock{Type: "text", Text: req.User})
}

type anthropicRequest struct {
	Model        string             `json:"model"`
	MaxTokens    int                `json:"max_tokens"`
	System       string             `json:"system,omitempty"`
	Messages     []anthropicMessage `json:"messages"`
	OutputConfig struct {
		Format struct {
			Type   string          `json:"type"`
			Schema json.RawMessage `json:"schema"`
		} `json:"format"`
	} `json:"output_config"`
}

type anthropicResponse struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	StopReason string `json:"stop_reason"`
	Usage      struct {
		InputTokens              int `json:"input_tokens"`
		CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
		CacheReadInputTokens     int `json:"cache_read_input_tokens"`
		OutputTokens             int `json:"output_tokens"`
	} `json:"usage"`
}

// Complete sends one message asking for JSON matching req.Schema
// (output_config.format json_schema). A refusal or an answer cut at
// max_tokens is ai_bad_output with the stop reason as the provider code.
func (a *Anthropic) Complete(ctx context.Context, req Request) (Response, error) {
	var body anthropicRequest
	body.Model = a.model
	body.MaxTokens = req.MaxTokens
	if body.MaxTokens <= 0 {
		body.MaxTokens = anthropicMaxTokens
	}
	body.System = req.System
	body.Messages = []anthropicMessage{{Role: "user", Content: anthropicContent(req)}}
	body.OutputConfig.Format.Type = "json_schema"
	body.OutputConfig.Format.Schema = req.Schema

	h := http.Header{}
	h.Set("x-api-key", a.key.v)
	h.Set("anthropic-version", AnthropicVersion)
	data, err := post(ctx, a.client, a.baseURL+"/v1/messages", h, body, func(status int, b []byte) (int, string) {
		return anthropicErrorCode(status, b, a.key.v)
	})
	if err != nil {
		return Response{}, err
	}
	var env anthropicResponse
	if err := json.Unmarshal(data, &env); err != nil {
		return Response{}, NewError(CodeBadOutput, "", nil)
	}
	u := env.Usage
	usage := Usage{TokensIn: u.InputTokens + u.CacheCreationInputTokens + u.CacheReadInputTokens, TokensOut: u.OutputTokens}
	if env.StopReason == "refusal" || env.StopReason == "max_tokens" {
		return Response{Usage: usage}, NewError(CodeBadOutput, env.StopReason, nil)
	}
	var text strings.Builder
	for _, c := range env.Content {
		if c.Type == "text" {
			text.WriteString(c.Text)
		}
	}
	content := strings.TrimSpace(text.String())
	if content == "" || !json.Valid([]byte(content)) {
		return Response{Usage: usage}, NewError(CodeBadOutput, "", nil)
	}
	return Response{JSON: json.RawMessage(content), Usage: usage}, nil
}

// anthropicErrorCode reads error.type from an error body
// (`{"type": "error", "error": {"type": …, "message": …}}`); the message is
// never read. 529 overloaded_error is reported as 429 (busy: try later).
func anthropicErrorCode(status int, data []byte, key string) (int, string) {
	if status == 529 {
		status = http.StatusTooManyRequests
	} else {
		status = 0
	}
	var env struct {
		Error struct {
			Type json.RawMessage `json:"type"`
		} `json:"error"`
	}
	if json.Unmarshal(data, &env) != nil {
		return status, ""
	}
	return status, firstCode(key, env.Error.Type)
}
