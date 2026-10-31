package roster

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"io"
	"path"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Parser caps (docs/specs/roster.md). The file itself is at most
// files.RosterMaxBytes; these bound what it expands to.
const (
	MaxRows = 2000
	MaxCols = 20
	// maxCell is the runes kept per cell; longer values are cut (no field
	// accepts more).
	maxCell = 200
	// maxPart caps one decompressed XLSX part (a zip bomb stops here).
	maxPart = 16 << 20
	// maxShared caps the shared strings table.
	maxShared = 100_000
	// maxTableBytes caps the kept cells, which every preview reloads.
	maxTableBytes = 2 << 20
)

// Table is a parsed sheet: the header row and the data rows (empty rows
// dropped, trailing empty cells trimmed).
type Table struct {
	Headers []string   `json:"headers"`
	Rows    [][]string `json:"rows"`
}

var (
	errUnreadable = httpx.BadRequest("roster_unreadable", "the file is not a readable CSV or XLSX sheet")
	errEncoding   = httpx.BadRequest("roster_encoding", "save the CSV as UTF-8 (or upload the XLSX)")
	errEmpty      = httpx.BadRequest("roster_empty", "the sheet has no rows under its header")
	errTooLarge   = httpx.BadRequest("roster_too_large", "the sheet has more than 2000 rows or 20 columns")
)

// Parse reads a CSV or XLSX file (ext) of at most the roster file size.
func Parse(r io.Reader, ext string) (Table, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return Table{}, err
	}
	var rows [][]string
	switch ext {
	case "csv":
		rows, err = parseCSV(b)
	case "xlsx":
		rows, err = parseXLSX(b)
	default:
		return Table{}, errUnreadable
	}
	if err != nil {
		return Table{}, err
	}
	return toTable(rows)
}

// toTable cleans cells, drops empty rows and splits off the header.
func toTable(rows [][]string) (Table, error) {
	var out [][]string
	total := 0
	for _, row := range rows {
		for i, c := range row {
			row[i] = cell(c)
		}
		for len(row) > 0 && row[len(row)-1] == "" {
			row = row[:len(row)-1]
		}
		if len(row) == 0 {
			continue
		}
		if len(row) > MaxCols || len(out) > MaxRows {
			return Table{}, errTooLarge
		}
		for _, c := range row {
			total += len(c)
		}
		if total > maxTableBytes {
			return Table{}, errTooLarge
		}
		out = append(out, row)
	}
	if len(out) < 2 {
		return Table{}, errEmpty
	}
	return Table{Headers: out[0], Rows: out[1:]}, nil
}

// cell trims a value, folds whitespace and drops control and format
// characters (bidi overrides), keeping at most maxCell runes.
func cell(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > maxCell {
		s = string([]rune(s)[:maxCell])
	}
	return s
}

func parseCSV(b []byte) ([][]string, error) {
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	if !utf8.Valid(b) {
		return nil, errEncoding
	}
	r := csv.NewReader(bytes.NewReader(b))
	r.Comma = delimiter(b)
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	var rows [][]string
	for {
		rec, err := r.Read()
		if err == io.EOF {
			return rows, nil
		}
		if err != nil {
			return nil, errUnreadable
		}
		if len(rows) > MaxRows+1 {
			return nil, errTooLarge
		}
		rows = append(rows, rec)
	}
}

// delimiter picks ';' (a French Excel's CSV), tab or ',' from the first
// line, outside quotes.
func delimiter(b []byte) rune {
	line, _, _ := bytes.Cut(b, []byte("\n"))
	counts := map[rune]int{}
	quoted := false
	for _, r := range string(line) {
		if r == '"' {
			quoted = !quoted
		} else if !quoted {
			counts[r]++
		}
	}
	best := ','
	for _, d := range []rune{';', '\t'} {
		if counts[d] > counts[best] {
			best = d
		}
	}
	return best
}

func parseXLSX(b []byte) ([][]string, error) {
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, errUnreadable
	}
	parts := map[string]*zip.File{}
	for _, f := range z.File {
		parts[f.Name] = f
	}
	sheet := firstSheet(parts)
	if parts[sheet] == nil {
		return nil, errUnreadable
	}
	var shared []string
	if f := parts["xl/sharedStrings.xml"]; f != nil {
		if shared, err = sharedStrings(f); err != nil {
			return nil, err
		}
	}
	return sheetRows(parts[sheet], shared)
}

func open(f *zip.File) (*xml.Decoder, func(), error) {
	rc, err := f.Open()
	if err != nil {
		return nil, nil, errUnreadable
	}
	return xml.NewDecoder(io.LimitReader(rc, maxPart)), func() { rc.Close() }, nil
}

// firstSheet is the workbook's first sheet's part, through the workbook's
// relationships; sheet1.xml when they cannot be read.
func firstSheet(parts map[string]*zip.File) string {
	const fallback = "xl/worksheets/sheet1.xml"
	var wb struct {
		Sheets []struct {
			RID string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		} `xml:"sheets>sheet"`
	}
	var rels struct {
		Rels []struct {
			ID     string `xml:"Id,attr"`
			Target string `xml:"Target,attr"`
		} `xml:"Relationship"`
	}
	if decodePart(parts["xl/workbook.xml"], &wb) != nil || len(wb.Sheets) == 0 ||
		decodePart(parts["xl/_rels/workbook.xml.rels"], &rels) != nil {
		return fallback
	}
	for _, r := range rels.Rels {
		if r.ID == wb.Sheets[0].RID {
			if strings.HasPrefix(r.Target, "/") {
				return strings.TrimPrefix(r.Target, "/")
			}
			return path.Clean("xl/" + r.Target)
		}
	}
	return fallback
}

func decodePart(f *zip.File, v any) error {
	if f == nil {
		return errUnreadable
	}
	d, done, err := open(f)
	if err != nil {
		return err
	}
	defer done()
	return d.Decode(v)
}

// maxElements caps the XML elements one part may hold (cells, runs, rows):
// a few hundred thousand is far beyond any class list, and walking them
// stays cheap. Every element counts, empty or not.
const maxElements = 500_000

// walker reads a part's tokens with an element budget.
type walker struct {
	d      *xml.Decoder
	budget int
}

func (w *walker) next() (xml.Token, error) {
	tok, err := w.d.Token()
	if err != nil {
		return nil, err
	}
	if _, ok := tok.(xml.StartElement); ok {
		if w.budget--; w.budget < 0 {
			return nil, errTooLarge
		}
	}
	return tok, nil
}

// text collects, until the end of the element just opened, the character
// data of its <t> descendants (into t) and of its <v> descendants (into v),
// each kept to maxCell runes' worth of bytes.
func (w *walker) text() (t, v string, err error) {
	var tb, vb strings.Builder
	depth, in := 1, ""
	for depth > 0 {
		tok, err := w.next()
		if err != nil {
			return "", "", xmlErr(err)
		}
		switch e := tok.(type) {
		case xml.StartElement:
			depth++
			if e.Name.Local == "t" || e.Name.Local == "v" {
				in = e.Name.Local
			}
		case xml.EndElement:
			depth--
			in = ""
		case xml.CharData:
			b := &tb
			if in == "v" {
				b = &vb
			} else if in != "t" {
				continue
			}
			if room := maxCell*4 - b.Len(); room > 0 {
				b.Write(e[:min(len(e), room)])
			}
		}
	}
	return tb.String(), vb.String(), nil
}

// sharedStrings reads the table one <si> at a time (rich text runs joined).
func sharedStrings(f *zip.File) ([]string, error) {
	d, done, err := open(f)
	if err != nil {
		return nil, err
	}
	defer done()
	w := &walker{d: d, budget: maxElements}
	var out []string
	for {
		tok, err := w.next()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, xmlErr(err)
		}
		if se, ok := tok.(xml.StartElement); !ok || se.Name.Local != "si" {
			continue
		}
		t, _, err := w.text()
		if err != nil {
			return nil, err
		}
		if len(out) >= maxShared {
			return nil, errTooLarge
		}
		out = append(out, t)
	}
}

// sheetRows streams the sheet's rows into cells, placed by their reference
// (B3) so skipped cells stay empty. Rows with no value (formatting only, as
// Excel writes far below the data) are dropped and not counted.
func sheetRows(f *zip.File, shared []string) ([][]string, error) {
	d, done, err := open(f)
	if err != nil {
		return nil, err
	}
	defer done()
	w := &walker{d: d, budget: maxElements}
	var rows [][]string
	var row []string
	inRow, next := false, 0
	for {
		tok, err := w.next()
		if err == io.EOF {
			return rows, nil
		}
		if err != nil {
			return nil, xmlErr(err)
		}
		switch e := tok.(type) {
		case xml.StartElement:
			switch {
			case e.Name.Local == "row":
				inRow, row, next = true, nil, 0
			case e.Name.Local == "c" && inRow:
				col, typ := next, ""
				for _, a := range e.Attr {
					switch a.Name.Local {
					case "r":
						if col = column(a.Value); col < 0 {
							return nil, errUnreadable
						}
					case "t":
						typ = a.Value
					}
				}
				next = col + 1
				t, v, err := w.text()
				if err != nil {
					return nil, err
				}
				switch typ {
				case "s":
					n, err := strconv.Atoi(strings.TrimSpace(v))
					if err != nil || n < 0 || n >= len(shared) {
						return nil, errUnreadable
					}
					v = shared[n]
				case "inlineStr":
					v = t
				case "n", "":
					v = number(v)
				}
				if strings.TrimSpace(v) == "" {
					continue
				}
				if col >= MaxCols {
					return nil, errTooLarge
				}
				for len(row) <= col {
					row = append(row, "")
				}
				row[col] = v
			}
		case xml.EndElement:
			if e.Name.Local == "row" && inRow {
				inRow = false
				if len(row) == 0 {
					continue
				}
				if len(rows) > MaxRows {
					return nil, errTooLarge
				}
				rows = append(rows, row)
			}
		}
	}
}

// column is the zero-based column of a cell reference (AB12 → 27).
func column(ref string) int {
	n := 0
	for i, r := range ref {
		if r >= 'A' && r <= 'Z' {
			n = n*26 + int(r-'A'+1)
			if n > 16384 {
				return -1
			}
			continue
		}
		if i == 0 {
			return -1
		}
		break
	}
	return n - 1
}

// number keeps an integral number without exponent or ".0" (an Apogee ID
// typed as a number: 1.2345678E7 → 12345678).
func number(v string) string {
	if !strings.ContainsAny(v, ".eE") {
		return v
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || f != float64(int64(f)) || f > 1e15 || f < -1e15 {
		return v
	}
	return strconv.FormatInt(int64(f), 10)
}

func xmlErr(err error) error {
	var he *httpx.Error
	if errors.As(err, &he) {
		return err
	}
	return errUnreadable
}
