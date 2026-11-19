// Package aifake is a scriptable fake AI provider for tests and the local
// end-to-end stack: an http.Handler speaking three shapes, chosen by path:
// OpenAI chat completions (POST …/chat/completions), Anthropic Messages
// (POST …/v1/messages) and Gemini generateContent (POST
// …/v1beta/models/{model}:generateContent). Serve it with httptest and a
// netguard client in insecure-local mode.
//
// Each request takes the next scripted Reply; when the script is used up,
// the default reply (SetDefault) answers. Every request is recorded (headers
// included) so tests can check what was sent.
package aifake

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
)

// Reply is one scripted answer. The zero value answers HTTP 200 with the
// content `{}`.
type Reply struct {
	// Content is the message content returned with 200 (any text: invalid
	// JSON tests the retry). Empty means `{}`.
	Content string
	// Status, when not 0 or 200, answers that status with an error body in
	// the shape's form carrying ErrorCode and ErrorType (and a message the
	// client must not show): OpenAI error.code and error.type; Anthropic
	// error.type (ErrorType, else ErrorCode); Gemini error.status (ErrorType)
	// and a details reason (ErrorCode).
	Status    int
	ErrorCode string
	ErrorType string
	// BodyBytes, when > 0, answers 200 with a body of about that many bytes
	// (a content string padded with spaces).
	BodyBytes int
	// RedirectTo, when set, answers 302 to that URL.
	RedirectTo string
	// TokensIn and TokensOut are the usage reported with a 200.
	TokensIn  int
	TokensOut int
	// Stop, for Anthropic and Gemini, is the stop_reason / finishReason
	// (default end_turn / STOP).
	Stop string
}

// Shapes, as recorded in Request.Shape.
const (
	ShapeOpenAI    = "openai"
	ShapeAnthropic = "anthropic"
	ShapeGemini    = "gemini"
)

// Request is one recorded request.
type Request struct {
	Shape         string // ShapeOpenAI, ShapeAnthropic or ShapeGemini
	Method        string
	Path          string
	EscapedPath   string // the path as sent on the wire
	RawQuery      string
	Authorization string
	// Key is the key as sent: the Bearer token (OpenAI), x-api-key
	// (Anthropic) or x-goog-api-key (Gemini).
	Key    string
	Header http.Header
	Body   []byte
}

// KeyOf returns the key r carries in the header its shape uses; cmd/aifake
// reads it to refuse a key containing "reject".
func KeyOf(r *http.Request) string {
	switch ShapeOf(r.URL.Path) {
	case ShapeAnthropic:
		return r.Header.Get("x-api-key")
	case ShapeGemini:
		return r.Header.Get("x-goog-api-key")
	default:
		return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	}
}

// ShapeOf returns the shape a path is answered in, or "" (404).
func ShapeOf(path string) string {
	switch {
	case strings.HasSuffix(path, "/chat/completions"):
		return ShapeOpenAI
	case strings.HasSuffix(path, "/v1/messages"):
		return ShapeAnthropic
	case strings.Contains(path, "/v1beta/models/") && strings.HasSuffix(path, ":generateContent"):
		return ShapeGemini
	}
	return ""
}

// Server is the fake. Use New; it is safe for concurrent use.
type Server struct {
	mu       sync.Mutex
	script   []Reply
	def      Reply
	requests []Request
}

// New returns a fake answering replies in order, then the default reply
// (the zero Reply unless SetDefault).
func New(replies ...Reply) *Server { return &Server{script: replies} }

// SetDefault sets the reply used once the script is used up.
func (s *Server) SetDefault(r Reply) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.def = r
}

// Push appends replies to the script.
func (s *Server) Push(replies ...Reply) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.script = append(s.script, replies...)
}

// Requests returns the recorded requests, oldest first.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.requests...)
}

// Last returns the latest recorded request.
func (s *Server) Last() (Request, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.requests) == 0 {
		return Request{}, false
	}
	return s.requests[len(s.requests)-1], true
}

func (s *Server) next(r Request) Reply {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = append(s.requests, r)
	if len(s.script) == 0 {
		return s.def
	}
	rep := s.script[0]
	s.script = s.script[1:]
	return rep
}

// ServeHTTP answers the three shapes' POST paths; anything else is 404.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	shape := ShapeOf(r.URL.Path)
	if r.Method != http.MethodPost || shape == "" {
		writeJSON(w, http.StatusNotFound, errorBody("not_found", "invalid_request_error"))
		return
	}
	rep := s.next(Request{
		Shape: shape, Method: r.Method, Path: r.URL.Path, EscapedPath: r.URL.EscapedPath(), RawQuery: r.URL.RawQuery,
		Authorization: r.Header.Get("Authorization"), Key: KeyOf(r),
		Header: r.Header.Clone(), Body: body,
	})
	switch {
	case rep.RedirectTo != "":
		http.Redirect(w, r, rep.RedirectTo, http.StatusFound)
	case rep.Status != 0 && rep.Status != http.StatusOK:
		switch shape {
		case ShapeAnthropic:
			writeJSON(w, rep.Status, anthropicErrorBody(rep.ErrorCode, rep.ErrorType))
		case ShapeGemini:
			writeJSON(w, rep.Status, geminiErrorBody(rep.Status, rep.ErrorCode, rep.ErrorType))
		default:
			writeJSON(w, rep.Status, errorBody(rep.ErrorCode, rep.ErrorType))
		}
	case rep.BodyBytes > 0:
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		head, tail := `{"choices":[{"message":{"role":"assistant","content":"`, `"}}]}`
		switch shape {
		case ShapeAnthropic:
			head, tail = `{"content":[{"type":"text","text":"`, `"}]}`
		case ShapeGemini:
			head, tail = `{"candidates":[{"content":{"parts":[{"text":"`, `"}]}}]}`
		}
		_, _ = io.WriteString(w, head)
		pad := bytes.Repeat([]byte(" "), 64<<10)
		for n := 0; n < rep.BodyBytes; n += len(pad) {
			if _, err := w.Write(pad); err != nil {
				return // the client stopped reading
			}
		}
		_, _ = io.WriteString(w, tail)
	default:
		content := rep.Content
		if content == "" {
			content = "{}"
		}
		switch shape {
		case ShapeAnthropic:
			writeJSON(w, http.StatusOK, anthropicAnswer(body, content, rep))
		case ShapeGemini:
			writeJSON(w, http.StatusOK, geminiAnswer(content, rep))
		default:
			writeJSON(w, http.StatusOK, map[string]any{
				"id": "chatcmpl-fake", "object": "chat.completion", "model": modelOf(body),
				"choices": []any{map[string]any{
					"index": 0, "finish_reason": "stop",
					"message": map[string]any{"role": "assistant", "content": content},
				}},
				"usage": map[string]int{
					"prompt_tokens": rep.TokensIn, "completion_tokens": rep.TokensOut,
					"total_tokens": rep.TokensIn + rep.TokensOut,
				},
			})
		}
	}
}

func anthropicAnswer(body []byte, content string, rep Reply) map[string]any {
	stop := rep.Stop
	if stop == "" {
		stop = "end_turn"
	}
	return map[string]any{
		"id": "msg_fake", "type": "message", "role": "assistant", "model": modelOf(body),
		"content":     []any{map[string]any{"type": "text", "text": content}},
		"stop_reason": stop,
		"usage":       map[string]int{"input_tokens": rep.TokensIn, "output_tokens": rep.TokensOut},
	}
}

func geminiAnswer(content string, rep Reply) map[string]any {
	stop := rep.Stop
	if stop == "" {
		stop = "STOP"
	}
	return map[string]any{
		"candidates": []any{map[string]any{
			"content":      map[string]any{"role": "model", "parts": []any{map[string]any{"text": content}}},
			"finishReason": stop, "index": 0,
		}},
		"usageMetadata": map[string]int{
			"promptTokenCount": rep.TokensIn, "candidatesTokenCount": rep.TokensOut,
			"totalTokenCount": rep.TokensIn + rep.TokensOut,
		},
		"modelVersion": "fake",
	}
}

const leakMessage = "fake provider error: this text must not reach the user"

func anthropicErrorBody(code, typ string) map[string]any {
	if typ == "" {
		typ = code
	}
	return map[string]any{"type": "error", "error": map[string]any{"type": typ, "message": leakMessage}}
}

func geminiErrorBody(status int, code, typ string) map[string]any {
	e := map[string]any{"code": status, "message": leakMessage}
	if typ != "" {
		e["status"] = typ
	}
	if code != "" {
		e["details"] = []any{map[string]any{"@type": "type.googleapis.com/google.rpc.ErrorInfo", "reason": code, "domain": "googleapis.com"}}
	}
	return map[string]any{"error": e}
}

func errorBody(code, typ string) map[string]any {
	e := map[string]any{"message": leakMessage, "type": nil, "code": nil}
	if code != "" {
		e["code"] = code
	}
	if typ != "" {
		e["type"] = typ
	}
	return map[string]any{"error": e}
}

func modelOf(body []byte) string {
	var b struct {
		Model string `json:"model"`
	}
	_ = json.Unmarshal(body, &b)
	return b.Model
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
