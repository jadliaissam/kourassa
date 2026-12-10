package surveys

// The export's file formats (SV-T05s): CSV, XLSX and JSON only (owner,
// 2026-12-07). Spreadsheet formula injection is neutralised in CSV and
// XLSX as the gradebook export does: a text cell starting with =, +, -, @
// (judged on the trimmed cell), a tab or a carriage return is prefixed
// with an apostrophe. Numbers written as numbers need no prefix.

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/xlsx"
)

// The formats.
const (
	FormatCSV  = "csv"
	FormatXLSX = "xlsx"
	FormatJSON = "json"
)

// FormatConfig is the file's format and its options.
type FormatConfig struct {
	// Type: csv (default), xlsx or json.
	Type string `json:"type,omitempty"`
	// CSV: Delimiter , (default) ; or |; Quote " (default) or '; QuoteAll
	// quotes every field; BOM starts the file with the UTF-8 mark;
	// LineEnding crlf (default) or lf; DecimalComma writes numbers with a
	// comma.
	Delimiter    string `json:"delimiter,omitempty"`
	Quote        string `json:"quote,omitempty"`
	QuoteAll     bool   `json:"quote_all,omitempty"`
	BOM          bool   `json:"bom,omitempty"`
	LineEnding   string `json:"line_ending,omitempty"`
	DecimalComma bool   `json:"decimal_comma,omitempty"`
	// XLSX: the data dictionary's and the cleaning log's sheets.
	Dictionary bool `json:"dictionary,omitempty"`
	Log        bool `json:"log,omitempty"`
	// JSON: Lines writes JSON Lines (one record per line) instead of an array.
	Lines bool `json:"lines,omitempty"`
}

func checkFormat(f *FormatConfig) error {
	if f.Type == "" {
		f.Type = FormatCSV
	}
	switch f.Type {
	case FormatCSV, FormatXLSX, FormatJSON:
	default:
		return recipeError("format.type", "csv, xlsx or json")
	}
	if f.Delimiter != "" && f.Delimiter != "," && f.Delimiter != ";" && f.Delimiter != "|" {
		return recipeError("format.delimiter", ", ; or |")
	}
	if f.Quote != "" && f.Quote != `"` && f.Quote != "'" {
		return recipeError("format.quote", `" or '`)
	}
	if f.LineEnding != "" && f.LineEnding != "crlf" && f.LineEnding != "lf" {
		return recipeError("format.line_ending", "crlf or lf")
	}
	return nil
}

// neutralise keeps a text cell from being read as a formula.
func neutralise(s string) string {
	if s == "" {
		return s
	}
	if s[0] == '\t' || s[0] == '\r' {
		return "'" + s
	}
	t := strings.TrimSpace(s)
	if t == "" {
		return s
	}
	switch t[0] {
	case '=', '+', '-', '@':
		return "'" + s
	}
	for _, p := range []string{"＝", "＋", "－", "＠"} { // full-width forms some spreadsheets fold
		if strings.HasPrefix(t, p) {
			return "'" + s
		}
	}
	return s
}

var jsonNumber = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?$`)

// outCell is a final cell as the writers see it.
type outCell struct {
	s    string
	null bool
	num  bool // a number written as a number
	b    *bool
}

func finalCell(c *xcol, x cell, sep string) outCell {
	if x.null {
		return outCell{null: true}
	}
	s := x.text(sep)
	switch c.typ {
	case outInteger, outDecimal:
		if jsonNumber.MatchString(s) {
			return outCell{s: s, num: true}
		}
	case outBoolean:
		if s == "true" || s == "false" {
			b := s == "true"
			return outCell{s: s, b: &b}
		}
	}
	return outCell{s: s}
}

// jsonValue is a final cell as JSON (and the preview): a number, a
// boolean, a text or null.
func (o outCell) jsonValue() any {
	switch {
	case o.null:
		return nil
	case o.num:
		return json.Number(o.s)
	case o.b != nil:
		return *o.b
	}
	return o.s
}

// errTooLarge stops a file past the size cap.
var errTooLarge = errors.New("export too large")

// capped is a buffer that refuses to grow past max (a plain Writer: no
// WriteString to go around the cap).
type capped struct {
	buf bytes.Buffer
	max int
}

func (c *capped) Write(p []byte) (int, error) {
	if c.buf.Len()+len(p) > c.max {
		return 0, errTooLarge
	}
	return c.buf.Write(p)
}

func tooLarge() error {
	return &httpx.Error{Status: http.StatusConflict, Code: "export_too_large",
		Message: "the file would be over the size cap: narrow it with the filters or fewer columns"}
}

// output is a processed table ready to write.
type output struct {
	cols       []*xcol
	rows       int
	sep        string
	dictionary []DictionaryEntry
	log        []LogEntry
}

func (o *output) header() []string {
	h := make([]string, len(o.cols))
	for i, c := range o.cols {
		h[i] = c.name
	}
	return h
}

func (o *output) row(i int) []outCell {
	out := make([]outCell, len(o.cols))
	for j, c := range o.cols {
		out[j] = finalCell(c, c.cells[i], o.sep)
	}
	return out
}

// write writes the file.
func (o *output) write(w io.Writer, f FormatConfig) error {
	switch f.Type {
	case FormatXLSX:
		return o.writeXLSX(w, f)
	case FormatJSON:
		return o.writeJSON(w, f)
	}
	return o.writeCSV(w, f)
}

func (o *output) writeCSV(w io.Writer, f FormatConfig) error {
	delim, quote, eol := ",", `"`, "\r\n"
	if f.Delimiter != "" {
		delim = f.Delimiter
	}
	if f.Quote != "" {
		quote = f.Quote
	}
	if f.LineEnding == "lf" {
		eol = "\n"
	}
	field := func(s string) string {
		if f.QuoteAll || strings.Contains(s, delim) || strings.Contains(s, quote) || strings.ContainsAny(s, "\r\n") {
			return quote + strings.ReplaceAll(s, quote, quote+quote) + quote
		}
		return s
	}
	var b strings.Builder
	line := func(fs []string) error {
		b.Reset()
		for i, s := range fs {
			if i > 0 {
				b.WriteString(delim)
			}
			b.WriteString(field(s))
		}
		b.WriteString(eol)
		_, err := io.WriteString(w, b.String())
		return err
	}
	if f.BOM {
		if _, err := w.Write([]byte{0xEF, 0xBB, 0xBF}); err != nil {
			return err
		}
	}
	h := o.header()
	for i := range h {
		h[i] = neutralise(h[i])
	}
	if err := line(h); err != nil {
		return err
	}
	fs := make([]string, len(o.cols))
	for i := range o.rows {
		for j, c := range o.row(i) {
			switch {
			case c.null:
				fs[j] = ""
			case c.num && f.DecimalComma:
				fs[j] = strings.Replace(c.s, ".", ",", 1)
			case c.num:
				fs[j] = c.s
			default:
				fs[j] = neutralise(c.s)
			}
		}
		if err := line(fs); err != nil {
			return err
		}
	}
	return nil
}

func (o *output) writeJSON(w io.Writer, f FormatConfig) error {
	keys := make([][]byte, len(o.cols))
	for i, c := range o.cols {
		keys[i], _ = json.Marshal(c.name)
	}
	if !f.Lines {
		if _, err := io.WriteString(w, "["); err != nil {
			return err
		}
	}
	var b bytes.Buffer
	for i := range o.rows {
		b.Reset()
		if i > 0 && !f.Lines {
			b.WriteString(",")
		}
		b.WriteString("{")
		for j, c := range o.row(i) {
			if j > 0 {
				b.WriteString(",")
			}
			b.Write(keys[j])
			b.WriteString(":")
			v, _ := json.Marshal(c.jsonValue())
			b.Write(v)
		}
		b.WriteString("}")
		if f.Lines {
			b.WriteString("\n")
		}
		if _, err := w.Write(b.Bytes()); err != nil {
			return err
		}
	}
	if !f.Lines {
		_, err := io.WriteString(w, "]")
		return err
	}
	return nil
}

func (o *output) writeXLSX(w io.Writer, f FormatConfig) error {
	names := []string{"responses"}
	if f.Dictionary {
		names = append(names, "dictionary")
	}
	if f.Log {
		names = append(names, "log")
	}
	book, err := xlsx.NewBook(w, names...)
	if err != nil {
		return err
	}
	sh, err := book.Sheet()
	if err != nil {
		return err
	}
	text := func(ss []string) []xlsx.Cell {
		out := make([]xlsx.Cell, len(ss))
		for i, s := range ss {
			out[i] = xlsx.Text(neutralise(s))
		}
		return out
	}
	if err := sh.Write(text(o.header())); err != nil {
		return err
	}
	cells := make([]xlsx.Cell, len(o.cols))
	for i := range o.rows {
		for j, c := range o.row(i) {
			cells[j] = xlsx.Cell{}
			if c.num {
				if v, err := strconv.ParseFloat(c.s, 64); err == nil {
					cells[j] = xlsx.Num(&v)
					continue
				}
			}
			if !c.null {
				cells[j] = xlsx.Text(neutralise(c.s))
			}
		}
		if err := sh.Write(cells); err != nil {
			return err
		}
	}
	if f.Dictionary {
		sh, err := book.Sheet()
		if err != nil {
			return err
		}
		if err := sh.Write(text([]string{"name", "source", "label", "type", "steps"})); err != nil {
			return err
		}
		for _, d := range o.dictionary {
			if err := sh.Write(text([]string{d.Name, d.Source, d.Label, d.Type, strings.Join(d.Steps, ", ")})); err != nil {
				return err
			}
		}
	}
	if f.Log {
		sh, err := book.Sheet()
		if err != nil {
			return err
		}
		if err := sh.Write(text([]string{"column", "step", "count"})); err != nil {
			return err
		}
		for _, l := range o.log {
			n := float64(l.Count)
			if err := sh.Write([]xlsx.Cell{xlsx.Text(neutralise(l.Column)), xlsx.Text(neutralise(l.Step)), xlsx.Num(&n)}); err != nil {
				return err
			}
		}
	}
	return book.Close()
}
