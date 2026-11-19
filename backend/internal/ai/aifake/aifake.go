// Package aifake is a scriptable fake AI provider for tests and the local
// end-to-end stack: an http.Handler speaking the OpenAI chat completions
// shape (POST …/chat/completions). Serve it with httptest and a netguard
// client in insecure-local mode.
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
	// Status, when not 0 or 200, answers that status with an OpenAI-style
	// error body carrying ErrorCode and ErrorType (and a message the client
	// must not show).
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
}

// Request is one recorded request.
type Request struct {
	Method        string
	Path          string
	Authorization string
	Header        http.Header
	Body          []byte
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

// ServeHTTP answers POST …/chat/completions; anything else is 404.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/chat/completions") {
		writeJSON(w, http.StatusNotFound, errorBody("not_found", "invalid_request_error"))
		return
	}
	rep := s.next(Request{
		Method: r.Method, Path: r.URL.Path, Authorization: r.Header.Get("Authorization"),
		Header: r.Header.Clone(), Body: body,
	})
	switch {
	case rep.RedirectTo != "":
		http.Redirect(w, r, rep.RedirectTo, http.StatusFound)
	case rep.Status != 0 && rep.Status != http.StatusOK:
		writeJSON(w, rep.Status, errorBody(rep.ErrorCode, rep.ErrorType))
	case rep.BodyBytes > 0:
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"`)
		pad := bytes.Repeat([]byte(" "), 64<<10)
		for n := 0; n < rep.BodyBytes; n += len(pad) {
			if _, err := w.Write(pad); err != nil {
				return // the client stopped reading
			}
		}
		_, _ = io.WriteString(w, `"}}]}`)
	default:
		content := rep.Content
		if content == "" {
			content = "{}"
		}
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

func errorBody(code, typ string) map[string]any {
	e := map[string]any{"message": "fake provider error: this text must not reach the user", "type": nil, "code": nil}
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
