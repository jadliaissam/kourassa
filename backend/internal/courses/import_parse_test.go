package courses_test

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/courses"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// outlineCase is one case of testdata/import_outline.json, the fixtures the
// web's prompt test shares (UX6-T07): a text at a level, and the outline or
// the error with its line.
type outlineCase struct {
	Name  string        `json:"name"`
	Level string        `json:"level"`
	Text  string        `json:"text"`
	Want  []outlineNode `json:"want"`
	Error *struct {
		Code string `json:"code"`
		Line int    `json:"line"`
	} `json:"error"`
}

type outlineNode struct {
	Title    string        `json:"title"`
	Line     int           `json:"line"`
	Body     string        `json:"body"`
	Chapters []outlineNode `json:"chapters,omitempty"`
}

func simplify(xs []courses.ImportNode) []outlineNode {
	out := []outlineNode{}
	for _, x := range xs {
		if x.HasBody != (x.Body != "") {
			return nil
		}
		v := outlineNode{Title: x.Title, Line: x.Line, Body: x.Body}
		if x.Chapters != nil {
			v.Chapters = simplify(*x.Chapters)
		}
		out = append(out, v)
	}
	return out
}

func checkParse(t *testing.T, name, text string, chapters bool, want []outlineNode, code string, line int) {
	t.Helper()
	got, err := courses.ParseOutline(text, chapters)
	if code != "" {
		var he *httpx.Error
		if !errors.As(err, &he) || he.Code != code || he.Line != line {
			t.Errorf("%s: got %v (line %v), want %s at line %d", name, err, func() int {
				if he != nil {
					return he.Line
				}
				return -1
			}(), code, line)
		}
		return
	}
	if err != nil {
		t.Errorf("%s: %v", name, err)
		return
	}
	// Chapters at the course level are always present (possibly empty).
	norm := func(xs []outlineNode) []outlineNode {
		for i := range xs {
			if xs[i].Chapters == nil && !chapters {
				xs[i].Chapters = []outlineNode{}
			}
		}
		return xs
	}
	if g, w := norm(simplify(got)), norm(want); !reflect.DeepEqual(g, w) {
		t.Errorf("%s:\n got  %+v\n want %+v", name, g, w)
	}
}

// TestParseOutline (UX6-T06s): the shared fixtures (both levels, bodies,
// headings order, bad titles, CRLF, Arabic), then the limits.
func TestParseOutline(t *testing.T) {
	raw, err := os.ReadFile("testdata/import_outline.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []outlineCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("no fixtures")
	}
	for _, c := range cases {
		if c.Level != "course" && c.Level != "section" {
			t.Fatalf("%s: level %q", c.Name, c.Level)
		}
		code, line := "", 0
		if c.Error != nil {
			code, line = c.Error.Code, c.Error.Line
		}
		checkParse(t, c.Name, c.Text, c.Level == "section", c.Want, code, line)
	}

	title200 := strings.Repeat("é", 200)
	checkParse(t, "a title of 200 characters", "# "+title200+"\n", false, []outlineNode{{Title: title200, Line: 1}}, "", 0)
	checkParse(t, "a title of 201 characters", "# A\n## "+title200+"x\n", false, nil, "invalid_title", 2)
	body := strings.Repeat("ب", courses.MaxPageMD)
	checkParse(t, "a body of 100000 characters", "# A\n"+body+"\n", true, []outlineNode{{Title: "A", Line: 1, Body: body}}, "", 0)
	checkParse(t, "a body over 100000 characters", "# A\nok\n# B\n"+body+"x\n", true, nil, "invalid_body", 3)
	long := strings.Repeat("# T\n"+strings.Repeat("x", 95)+"\n", courses.MaxImportChars/100) // 100 characters each
	if _, err := courses.ParseOutline(long, false); err != nil {
		t.Errorf("200000 characters: %v", err)
	}
	var he *httpx.Error
	if _, err := courses.ParseOutline(long+"y", false); !errors.As(err, &he) || he.Code != "too_long" {
		t.Errorf("over 200000 characters: %v", err)
	}
}
