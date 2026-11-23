package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// The generation answer has six questions (an invalid one second), and its
// quotes come from the first course page of the request (the fence's angle
// brackets are JSON-escaped in the body), else a fixed sentence.
func TestGeneratedQuotes(t *testing.T) {
	body, _ := json.Marshal(map[string]any{"messages": []map[string]string{{"role": "user", "content": "Topic:\n<<<abcdef0123456789\nx\n>>>abcdef0123456789\n\nCourse material page:\n<<<abcdef0123456789\n# Tri\n\nLe tri fusion découpe le tableau en deux moitiés.\n>>>abcdef0123456789\n"}}})
	for _, tc := range []struct {
		body []byte
		want string
	}{{body, "Le tri fusion découpe le tableau en deux moitiés."}, {[]byte(`{"messages":[]}`), "Une file suit le principe FIFO."}} {
		var a struct {
			Questions []struct {
				Kind        string  `json:"kind"`
				Prompt      string  `json:"prompt"`
				SourceQuote *string `json:"source_quote"`
			} `json:"questions"`
		}
		if err := json.Unmarshal([]byte(generated(tc.body)), &a); err != nil || len(a.Questions) != 6 {
			t.Fatalf("answer: %v %d", err, len(a.Questions))
		}
		q := a.Questions
		if q[0].SourceQuote == nil || !strings.HasPrefix(*q[0].SourceQuote, tc.want) || q[4].SourceQuote == nil || *q[4].SourceQuote != *q[0].SourceQuote {
			t.Errorf("quotes: %v want %q", q[0].SourceQuote, tc.want)
		}
		// The true/false repeats the single's prompt (a duplicate draft); the short text cites an absent passage.
		if q[3].Prompt != q[0].Prompt || q[5].SourceQuote == nil || strings.Contains(*q[5].SourceQuote, "tri fusion") {
			t.Errorf("duplicate or off-source question: %+v", q)
		}
	}
}
