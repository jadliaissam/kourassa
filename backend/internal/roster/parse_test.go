package roster

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// XLSX builds a minimal workbook: the first row's cells as shared strings,
// the other rows as inline strings, except cells starting with "#", which
// are numbers. extra adds parts (name → content).
func XLSX(rows [][]string, extra map[string]string) []byte {
	var sheet, shared strings.Builder
	n := 0
	for r, row := range rows {
		fmt.Fprintf(&sheet, `<row r="%d">`, r+1)
		for c, v := range row {
			ref := fmt.Sprintf("%c%d", 'A'+c, r+1)
			switch {
			case v == "":
			case strings.HasPrefix(v, "#"):
				fmt.Fprintf(&sheet, `<c r="%s"><v>%s</v></c>`, ref, v[1:])
			case r == 0:
				fmt.Fprintf(&shared, `<si><t>%s</t></si>`, v)
				fmt.Fprintf(&sheet, `<c r="%s" t="s"><v>%d</v></c>`, ref, n)
				n++
			default:
				fmt.Fprintf(&sheet, `<c r="%s" t="inlineStr"><is><t>%s</t></is></c>`, ref, v)
			}
		}
		sheet.WriteString(`</row>`)
	}
	parts := map[string]string{
		"xl/workbook.xml":            `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Liste" sheetId="1" r:id="rId7"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId7" Type="worksheet" Target="worksheets/liste.xml"/></Relationships>`,
		"xl/sharedStrings.xml":       `<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">` + shared.String() + `</sst>`,
		"xl/worksheets/liste.xml":    `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>` + sheet.String() + `</sheetData></worksheet>`,
	}
	for k, v := range extra {
		parts[k] = v
	}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, body := range parts {
		w, _ := z.Create(name)
		_, _ = w.Write([]byte(body))
	}
	_ = z.Close()
	return b.Bytes()
}

func code(err error) string {
	var he *httpx.Error
	if errors.As(err, &he) {
		return he.Code
	}
	return fmt.Sprint(err)
}

func TestParseCSV(t *testing.T) {
	src := "\xef\xbb\xbfN° Apogée;Nom;Prénom;Email\n\n12345678;El  Amrani;Salma; s@uh2.ma \n;\"Bennani; Jr\";Amine;\n;;;\n"
	tb, err := Parse(strings.NewReader(src), "csv")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(tb.Headers, "|") != "N° Apogée|Nom|Prénom|Email" || len(tb.Rows) != 2 {
		t.Fatalf("%+v", tb)
	}
	if strings.Join(tb.Rows[0], "|") != "12345678|El Amrani|Salma|s@uh2.ma" || tb.Rows[1][1] != "Bennani; Jr" {
		t.Errorf("rows %q", tb.Rows)
	}
	if _, err := Parse(strings.NewReader("Nom,Email\nB\xe9atrice,b@x.ma\n"), "csv"); code(err) != "roster_encoding" {
		t.Errorf("latin-1: %v", err)
	}
	if _, err := Parse(strings.NewReader("Nom,Email\n"), "csv"); code(err) != "roster_empty" {
		t.Errorf("header only: %v", err)
	}
	if _, err := Parse(strings.NewReader("Nom\n"+strings.Repeat("x\n", MaxRows+1)), "csv"); code(err) != "roster_too_large" {
		t.Errorf("too many rows: %v", err)
	}
	if _, err := Parse(strings.NewReader("Nom\tEmail\tTD\nA\ta@x.ma\tTD1\n"), "csv"); err != nil {
		t.Errorf("tabs: %v", err)
	}
}

func TestParseXLSX(t *testing.T) {
	b := XLSX([][]string{{"Code", "Nom", "", "TD"}, {"#1.2345678E7", "Ali‮", "", "TD1"}, {}, {"#42", "Sara"}}, nil)
	tb, err := Parse(bytes.NewReader(b), "xlsx")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(tb.Headers, "|") != "Code|Nom||TD" || len(tb.Rows) != 2 {
		t.Fatalf("%+v", tb)
	}
	if strings.Join(tb.Rows[0], "|") != "12345678|Ali||TD1" || strings.Join(tb.Rows[1], "|") != "42|Sara" {
		t.Errorf("rows %q", tb.Rows)
	}
	if _, err := Parse(strings.NewReader("not a zip"), "xlsx"); code(err) != "roster_unreadable" {
		t.Errorf("garbage: %v", err)
	}
	// A sheet that expands past the part cap is refused, not read whole.
	bomb := XLSX(nil, map[string]string{"xl/worksheets/liste.xml": `<worksheet><sheetData>` + strings.Repeat(" ", maxPart+10) + `</sheetData></worksheet>`})
	if len(bomb) > 1<<20 {
		t.Fatalf("bomb is %d bytes", len(bomb))
	}
	if _, err := Parse(bytes.NewReader(bomb), "xlsx"); code(err) != "roster_unreadable" {
		t.Errorf("bomb: %v", err)
	}
	wide := XLSX([][]string{{"Nom"}, {"x"}}, map[string]string{"xl/worksheets/liste.xml": `<worksheet><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>Nom</t></is></c><c r="Z1" t="inlineStr"><is><t>x</t></is></c></row></sheetData></worksheet>`})
	if _, err := Parse(bytes.NewReader(wide), "xlsx"); code(err) != "roster_too_large" {
		t.Errorf("wide: %v", err)
	}
}

// M1-T08 accept: a 400-row XLSX imports within the memory cap. The parse
// allocates a bounded multiple of the file, far under the 16 MiB part cap.
func TestFourHundredRowsWithinMemoryCap(t *testing.T) {
	rows := [][]string{{"N° Apogée", "Nom", "Prénom", "Email", "Groupe TD", "TP"}}
	for i := range 400 {
		rows = append(rows, []string{fmt.Sprintf("#%d", 20000000+i), fmt.Sprintf("Nom%03d", i), "Prénom", fmt.Sprintf("e%03d@uh2.ma", i), fmt.Sprintf("TD%d", i%4+1), fmt.Sprintf("TP%d", i%8+1)})
	}
	b := XLSX(rows, nil)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	tb, err := Parse(bytes.NewReader(b), "xlsx")
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatal(err)
	}
	if len(tb.Rows) != 400 || tb.Rows[399][0] != "20000399" {
		t.Fatalf("%d rows, last %q", len(tb.Rows), tb.Rows[len(tb.Rows)-1])
	}
	if alloc := after.TotalAlloc - before.TotalAlloc; alloc > 8<<20 {
		t.Errorf("parsing %d bytes allocated %d bytes", len(b), alloc)
	}
}

func TestSuggest(t *testing.T) {
	m := Suggest([]string{"N° Apogée", "NOM", "Prénom", "Courriel", "Groupe TD", "TP", "Cours"}, nil)
	if m.InstitutionalID == nil || *m.InstitutionalID != 0 || fmt.Sprint(m.Name) != "[1 2]" || *m.Email != 3 || *m.TD != 4 || *m.TP != 5 || *m.Cours != 6 {
		t.Errorf("%+v", m)
	}
	m = Suggest([]string{"Nom complet", "CNE"}, nil)
	if fmt.Sprint(m.Name) != "[0]" || *m.InstitutionalID != 1 {
		t.Errorf("%+v", m)
	}
	// Whole words: "Candidat" holds no ID, "Économie" no name; a phone number is no ID.
	m = Suggest([]string{"Candidat", "Économie", "رقم الهاتف", "Nom et prénom", "Nom du groupe", "N° Apogée"}, nil)
	if fmt.Sprint(m.Name) != "[3]" || *m.InstitutionalID != 5 || *m.TD != 4 {
		t.Errorf("%+v", m)
	}
}

// The script of most of a name column's sample cells, not its header,
// decides the Latin or the Arabic name (NAMES.md decision 10).
func TestSuggestByScript(t *testing.T) {
	headers := []string{"الاسم العائلي", "الاسم الشخصي", "Nom", "Prénom", "CNE"}
	sample := [][]string{
		{"Alaoui", "Amina", "العلوي", "أمينة", "R1"},
		{"Bennani", "", "بناني", "Badr", "R2"},
		{"Chraibi", "Chama", "Chraibi", "", "R3"},
	}
	m := Suggest(headers, sample)
	// Column 3 has one Arabic cell and one Latin: no majority, so Latin, but
	// column 1 already holds the Latin first name.
	if fmt.Sprint(m.Name) != "[0 1]" || fmt.Sprint(m.NameAr) != "[2]" {
		t.Errorf("%+v", m)
	}
	// An Arabic-only list: its names are the (required) name, as before.
	m = Suggest([]string{"CNE", "النسب", "الاسم الشخصي"}, [][]string{{"R1", "العلوي", "أمينة"}, {"R2", "بناني", "بدر"}})
	if fmt.Sprint(m.Name) != "[1 2]" || m.NameAr != nil {
		t.Errorf("Arabic only: %+v", m)
	}
	// No sample: the headers' name columns are the Latin name, as before.
	if m := Suggest(headers, nil); fmt.Sprint(m.Name) != "[0 1]" || m.NameAr != nil {
		t.Errorf("%+v", m)
	}
}

func TestReadFlagsMalformedRows(t *testing.T) {
	id, email, td := 0, 2, 3
	m := Mapping{InstitutionalID: &id, Name: []int{1}, Email: &email, TD: &td}
	rows := read(Table{Headers: []string{"ID", "Nom", "Email", "TD"}, Rows: [][]string{
		{"A1", "Ali", "ali@uh2.ma", "TD1"},
		{"", "", "", ""},
		{"bad id!", "Sara", "not-an-email"},
		{"A1", "Ali bis", "ALI@uh2.ma"},
		{"", "Nora", "nora@uh2.ma", strings.Repeat("x", 51)},
	}}, m)
	want := [][]string{nil, {"missing_name", "missing_key"}, {"invalid_id", "invalid_email"}, {"duplicate_id", "duplicate_email"}, {"group_too_long"}}
	for i, r := range rows {
		if fmt.Sprint(r.Errors) != fmt.Sprint(want[i]) && !(len(want[i]) == 0 && len(r.Errors) == 0) {
			t.Errorf("row %d (line %d): %v, want %v", i, r.Line, r.Errors, want[i])
		}
	}
	if rows[0].Status != "" || rows[0].Groups["td"] != "TD1" || rows[0].Line != 2 {
		t.Errorf("%+v", rows[0])
	}
}

// Hostile workbooks fail fast, in bounded memory: a row of millions of
// empty cells, a shared string of a million runs.
func TestParseXLSXHostile(t *testing.T) {
	sheet := func(body string) map[string]string {
		return map[string]string{"xl/worksheets/liste.xml": `<worksheet><sheetData>` + body + `</sheetData></worksheet>`}
	}
	cases := map[string]map[string]string{
		"wide row":  sheet(`<row r="1">` + strings.Repeat("<c/>", 3_000_000) + `</row>`),
		"many runs": {"xl/sharedStrings.xml": `<sst><si>` + strings.Repeat("<r><t>x</t></r>", 1_000_000) + `</si></sst>`},
	}
	for name, parts := range cases {
		b := XLSX([][]string{{"Nom"}, {"x"}}, parts)
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		start := time.Now()
		_, err := Parse(bytes.NewReader(b), "xlsx")
		runtime.ReadMemStats(&after)
		if code(err) != "roster_too_large" {
			t.Errorf("%s: %v", name, err)
		}
		// Linear work takes well under a second (several on CI under -race);
		// the quadratic join this guards against took about a minute.
		if d := time.Since(start); d > 20*time.Second {
			t.Errorf("%s took %v", name, d)
		}
		if alloc := after.TotalAlloc - before.TotalAlloc; alloc > 400<<20 {
			t.Errorf("%s allocated %d MiB", name, alloc>>20)
		}
	}
}

// Rows of formatting only (Excel styles far below the data) are not rows.
func TestParseXLSXIgnoresStyledEmptyRows(t *testing.T) {
	var body strings.Builder
	body.WriteString(`<row r="1"><c r="A1" t="inlineStr"><is><t>Nom</t></is></c></row><row r="2"><c r="A2" t="inlineStr"><is><t>Ali</t></is></c></row>`)
	for r := 3; r <= 3000; r++ {
		fmt.Fprintf(&body, `<row r="%d"><c r="A%d" s="1"/></row>`, r, r)
	}
	b := XLSX(nil, map[string]string{"xl/worksheets/liste.xml": `<worksheet><sheetData>` + body.String() + `</sheetData></worksheet>`})
	tb, err := Parse(bytes.NewReader(b), "xlsx")
	if err != nil || len(tb.Rows) != 1 {
		t.Fatalf("%v %+v", err, tb)
	}
}
