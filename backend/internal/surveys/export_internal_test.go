package surveys

// Unit tests of the export engine (SV-T05s): each pipeline operation with
// its edge cases, the missing-data rules, the output types, one-hot, the
// row operations, the date patterns, the formats, formula injection, the
// time budget and the plan's checks.

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

const null = "<null>"

func cellsOf(vals ...string) []cell {
	out := make([]cell, len(vals))
	for i, v := range vals {
		if v == null {
			out[i] = nullCell
		} else {
			out[i] = val(v)
		}
	}
	return out
}

func textsOf(r *runner, c *xcol) []string {
	out := make([]string, len(c.cells))
	for i, x := range c.cells {
		if x.null {
			out[i] = null
		} else {
			out[i] = x.text(r.sep)
		}
	}
	return out
}

func newRunner() *runner {
	paris, _ := time.LoadLocation("Europe/Paris")
	return &runner{sep: "; ", loc: paris, salt: []byte("salt"), now: time.Now, deadline: time.Now().Add(time.Minute)}
}

func newTable(cols ...*xcol) *table {
	t := &table{cols: cols}
	if len(cols) > 0 {
		t.n = len(cols[0].cells)
	}
	t.members = make([]*uuid.UUID, t.n)
	return t
}

// apply runs one op on a column of vals.
func apply(t *testing.T, o Op, vals ...string) []string {
	t.Helper()
	fn, err := compileOp("op", o, colInfo{id: "c"})
	if err != nil {
		t.Fatalf("%s: %v", o.Op, err)
	}
	r := newRunner()
	c := &xcol{id: "c", cells: cellsOf(vals...)}
	if _, err := fn(r, newTable(c), c); err != nil {
		t.Fatal(err)
	}
	return textsOf(r, c)
}

func eq(t *testing.T, name string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s: got %q, want %q", name, got, want)
	}
}

func refused(t *testing.T, o Op, code string) {
	t.Helper()
	_, err := compileOp("op", o, colInfo{id: "c"})
	var he *httpx.Error
	if !errors.As(err, &he) || he.Code != code {
		t.Errorf("%+v: want %s, got %v", o, code, err)
	}
}

func f64(v float64) *float64 { return &v }

func TestExportTextOps(t *testing.T) {
	eq(t, "trim", apply(t, Op{Op: "trim"}, "  a b ", "", null, "\tx\n"), "a b", "", null, "x")
	eq(t, "collapse", apply(t, Op{Op: "collapse_whitespace"}, " a   b\t\nc ", "   "), "a b c", "")
	eq(t, "upper", apply(t, Op{Op: "upper"}, "élève", "ABC"), "ÉLÈVE", "ABC")
	eq(t, "lower", apply(t, Op{Op: "lower"}, "ÉLÈVE"), "élève")
	eq(t, "title", apply(t, Op{Op: "title"}, "jean-paul o'neil", "ÉCOLE normale"), "Jean-Paul O'neil", "École Normale")
	eq(t, "accents", apply(t, Op{Op: "remove_accents"}, "Éléonore ça", "Noël", "abc"), "Eleonore ca", "Noel", "abc")
	eq(t, "punctuation", apply(t, Op{Op: "remove_punctuation"}, "a, b! (c)?", "«x»"), "a b c", "x")
	eq(t, "digits", apply(t, Op{Op: "remove_digits"}, "a1b22c", "٣x"), "abc", "x")
	eq(t, "truncate", apply(t, Op{Op: "truncate", Length: 3}, "abcdef", "ab", "éèêë"), "abc", "ab", "éèê")
	eq(t, "truncate 0", apply(t, Op{Op: "truncate"}, "abc"), "")
	eq(t, "pad left", apply(t, Op{Op: "pad", Length: 4, Char: "0"}, "7", "12345"), "0007", "12345")
	eq(t, "pad right", apply(t, Op{Op: "pad", Length: 3, Side: "right"}, "a"), "a  ")
	refused(t, Op{Op: "pad", Length: 3, Char: "ab"}, "invalid_recipe")
	refused(t, Op{Op: "pad", Length: 0}, "invalid_recipe")
	refused(t, Op{Op: "truncate", Length: -1}, "invalid_recipe")
	// A list (a multiple choice) is joined by the first text step.
	r := newRunner()
	c := &xcol{id: "c", cells: []cell{{list: []string{"a", "b"}}}}
	fn, _ := compileOp("op", Op{Op: "upper"}, colInfo{})
	_, _ = fn(r, newTable(c), c)
	eq(t, "list", textsOf(r, c), "A; B")
}

func TestExportRegexOps(t *testing.T) {
	eq(t, "extract group", apply(t, Op{Op: "regex_extract", Pattern: `(\d{4})-(\d\d)`, Group: 2}, "le 2026-12 ok", "rien"), "12", null)
	eq(t, "extract whole", apply(t, Op{Op: "regex_extract", Pattern: `[a-z]+`}, "12abc34"), "abc")
	eq(t, "extract any case", apply(t, Op{Op: "regex_extract", Pattern: `abc`, IgnoreCase: true}, "xABCx"), "ABC")
	refused(t, Op{Op: "regex_extract", Pattern: `(a)`, Group: 2}, "invalid_recipe")
	refused(t, Op{Op: "regex_extract", Pattern: `(a`}, "invalid_recipe")
	refused(t, Op{Op: "regex_extract", Pattern: `(a)\1`}, "invalid_recipe") // no backreference in RE2
	refused(t, Op{Op: "regex_extract", Pattern: strings.Repeat("a", 201)}, "invalid_recipe")
	refused(t, Op{Op: "regex_extract", Pattern: `(a{1,100}){1,100}`}, "invalid_recipe") // too complex
	refused(t, Op{Op: "regex_extract", Pattern: ""}, "invalid_recipe")
}

func TestExportReplace(t *testing.T) {
	// Literal, case sensitive, every occurrence (default).
	eq(t, "literal all", apply(t, Op{Op: "replace", Rules: []ReplaceRule{{From: "a.", To: "X"}}}, "a.a.ab", "A."), "XXab", "A.")
	// The first occurrence only, any case.
	eq(t, "first any case", apply(t, Op{Op: "replace", Rules: []ReplaceRule{{From: "a", To: "_", IgnoreCase: true, First: true}}}, "bAa"), "b_a")
	// A regular expression with a group in the replacement.
	eq(t, "regex", apply(t, Op{Op: "replace", Rules: []ReplaceRule{{From: `(\d+)h`, To: "${1}:00", Regex: true}}}, "8h et 10h"), "8:00 et 10:00")
	eq(t, "regex first", apply(t, Op{Op: "replace", Rules: []ReplaceRule{{From: `\d`, To: "#", Regex: true, First: true}}}, "a1b2"), "a#b2")
	// A literal "$1" stays literal.
	eq(t, "literal dollar", apply(t, Op{Op: "replace", Rules: []ReplaceRule{{From: "x", To: "$1"}}}, "axb"), "a$1b")
	// Several rules in order: the second sees the first's result.
	eq(t, "ordered", apply(t, Op{Op: "replace", Rules: []ReplaceRule{{From: "a", To: "b"}, {From: "b", To: "c"}}}, "ab"), "cc")
	// Replacing with nothing; nulls stay null.
	eq(t, "delete", apply(t, Op{Op: "replace", Rules: []ReplaceRule{{From: " ", To: ""}}}, "a b c", null), "abc", null)
	// A growing replacement is capped.
	long := apply(t, Op{Op: "replace", Rules: []ReplaceRule{{From: "a", To: strings.Repeat("b", 1000)}}}, strings.Repeat("a", 1000))
	if runes(long[0]) != maxCellRunes {
		t.Errorf("capped: %d", runes(long[0]))
	}
	refused(t, Op{Op: "replace"}, "invalid_recipe")
	refused(t, Op{Op: "replace", Rules: []ReplaceRule{{From: ""}}}, "invalid_recipe")
	refused(t, Op{Op: "replace", Rules: []ReplaceRule{{From: "(", Regex: true}}}, "invalid_recipe")
	refused(t, Op{Op: "replace", Rules: make([]ReplaceRule, maxRules+1)}, "invalid_recipe")
	// A lookup table, pasted as CSV (header skipped, semicolons) or as pairs.
	eq(t, "lookup csv", apply(t, Op{Op: "lookup", CSV: "from;to\nTD;Travaux dirigés\nTP;Travaux pratiques\n"}, "TD 1", "TP", "CM"),
		"Travaux dirigés 1", "Travaux pratiques", "CM")
	eq(t, "lookup pairs", apply(t, Op{Op: "lookup", Pairs: []Pair{{"oui", "1"}}, IgnoreCase: true}, "OUI", "non"), "1", "non")
	refused(t, Op{Op: "lookup", CSV: "a,b,c\n"}, "invalid_recipe")
	refused(t, Op{Op: "lookup"}, "invalid_recipe")
	// One pass, the longest first: a replacement is never replaced again.
	eq(t, "lookup one pass", apply(t, Op{Op: "lookup", Pairs: []Pair{{"a", "b"}, {"b", "c"}, {"ab", "X"}}}, "a b ab"), "b c X")
	// Up to maxPairs pairs (more than the rules' bound).
	many := make([]Pair, maxPairs)
	for i := range many {
		many[i] = Pair{From: fmt.Sprintf("k%04d", i), To: fmt.Sprintf("v%d", i)}
	}
	eq(t, "lookup many", apply(t, Op{Op: "lookup", Pairs: many}, "k0999", "k0000-k0500"), "v999", "v0-v500")
	refused(t, Op{Op: "lookup", Pairs: append(many, Pair{"x", "y"})}, "invalid_recipe")
	// A pattern matching the empty text is refused (it would grow every cell).
	refused(t, Op{Op: "replace", Rules: []ReplaceRule{{From: "x*", To: "y", Regex: true}}}, "invalid_recipe")
}

func TestExportNumberOps(t *testing.T) {
	eq(t, "round", apply(t, Op{Op: "round", Decimals: 1}, "2.25", "-1.04", "x", null, "3"), "2.3", "-1.0", "x", null, "3.0")
	eq(t, "round 0", apply(t, Op{Op: "round"}, "2.5", "-2.5"), "3", "-3")
	refused(t, Op{Op: "round", Decimals: 11}, "invalid_recipe")
	eq(t, "floor", apply(t, Op{Op: "floor"}, "2.7", "-2.1"), "2", "-3")
	eq(t, "ceil", apply(t, Op{Op: "ceil"}, "2.1", "-2.7"), "3", "-2")
	eq(t, "abs", apply(t, Op{Op: "abs"}, "-3.5", "0", "-0"), "3.5", "0", "0")
	eq(t, "clamp", apply(t, Op{Op: "clamp", Min: f64(0), Max: f64(20)}, "-1", "25", "12"), "0", "20", "12")
	eq(t, "clamp min", apply(t, Op{Op: "clamp", Min: f64(10)}, "5", "50"), "10", "50")
	refused(t, Op{Op: "clamp"}, "invalid_recipe")
	refused(t, Op{Op: "clamp", Min: f64(2), Max: f64(1)}, "invalid_recipe")
	eq(t, "unit", apply(t, Op{Op: "unit", Multiply: f64(100), Add: f64(-1)}, "0.5", "x"), "49", "x")
	eq(t, "unit add", apply(t, Op{Op: "unit", Add: f64(273.15)}, "0"), "273.15")
	eq(t, "minmax", apply(t, Op{Op: "scale", Method: "minmax"}, "10", "20", "15", null, "n/a"), "0", "1", "0.5", null, "n/a")
	eq(t, "minmax flat", apply(t, Op{Op: "scale", Method: "minmax"}, "4", "4"), "0", "0")
	eq(t, "zscore", apply(t, Op{Op: "scale", Method: "zscore"}, "2", "4", "4", "4", "5", "5", "7", "9"), "-1.5", "-0.5", "-0.5", "-0.5", "0", "0", "1", "2")
	eq(t, "zscore flat", apply(t, Op{Op: "scale", Method: "zscore"}, "3"), "0")
	eq(t, "scale empty", apply(t, Op{Op: "scale", Method: "minmax"}, null), null)
	refused(t, Op{Op: "scale", Method: "log"}, "invalid_recipe")
	eq(t, "bin edges", apply(t, Op{Op: "bin", Edges: []float64{0, 10, 12, 20}}, "0", "9.99", "10", "12", "20", "21", "-1", "x"),
		"[0, 10)", "[0, 10)", "[10, 12)", "[12, 20]", "[12, 20]", null, null, "x")
	eq(t, "bin labels", apply(t, Op{Op: "bin", Edges: []float64{0, 10, 20}, Labels: []string{"faible", "bon"}}, "5", "15"), "faible", "bon")
	eq(t, "bin width", apply(t, Op{Op: "bin", Bins: 2}, "0", "4", "5", "10"), "[0, 5)", "[0, 5)", "[5, 10]", "[5, 10]")
	eq(t, "bin flat", apply(t, Op{Op: "bin", Bins: 2}, "3", "3"), "[3, 3.5)", "[3, 3.5)")
	refused(t, Op{Op: "bin"}, "invalid_recipe")
	refused(t, Op{Op: "bin", Edges: []float64{1, 1}}, "invalid_recipe")
	refused(t, Op{Op: "bin", Edges: []float64{0, 1, 2}, Labels: []string{"a"}}, "invalid_recipe")
	refused(t, Op{Op: "bin", Bins: 2, Edges: []float64{0, 1}}, "invalid_recipe")
	eq(t, "to_number comma", apply(t, Op{Op: "to_number", Decimal: "comma"}, "1.234,5", "12,5", " 3 ", "abc", "1 000,25"), "1234.5", "12.5", "3", null, "1000.25")
	eq(t, "to_number dot", apply(t, Op{Op: "to_number"}, "1,234.5", "1e3", "-"), "1234.5", "1000", null)
	refused(t, Op{Op: "to_number", Decimal: "x"}, "invalid_recipe")
}

func TestExportCategoryOps(t *testing.T) {
	// A list is encoded as its joined text.
	{
		r := newRunner()
		c := &xcol{id: "c", cats: []string{"x", "y"}, cells: []cell{{list: []string{"x", "y"}}, {list: []string{"y"}}, {list: []string{"x", "y"}}}}
		fn, _ := compileOp("op", Op{Op: "label_encode"}, colInfo{})
		_, _ = fn(r, newTable(c), c)
		eq(t, "label list", textsOf(r, c), "0", "1", "0")
	}
	eq(t, "label", apply(t, Op{Op: "label_encode"}, "b", "a", "c", "a", null), "1", "0", "2", "0", null)
	// Declared categories keep the form's order.
	r := newRunner()
	c := &xcol{id: "c", cats: []string{"z", "y"}, cells: cellsOf("y", "x", "z")}
	fn, _ := compileOp("op", Op{Op: "label_encode"}, colInfo{})
	_, _ = fn(r, newTable(c), c)
	eq(t, "label declared", textsOf(r, c), "1", "2", "0")
	eq(t, "ordinal", apply(t, Op{Op: "ordinal", Pairs: []Pair{{"low", "1"}, {"high", "3"}}, IgnoreCase: true}, "LOW", "high", "mid"), "1", "3", null)
	refused(t, Op{Op: "ordinal", Pairs: []Pair{{"a", "x"}}}, "invalid_recipe")
	eq(t, "map keep", apply(t, Op{Op: "map", Pairs: []Pair{{"a", "A"}}}, "a", "b"), "A", "b")
	eq(t, "map blank", apply(t, Op{Op: "map", Pairs: []Pair{{"a", "A"}}, Default: "blank"}, "a", "b"), "A", null)
	eq(t, "map value", apply(t, Op{Op: "map", CSV: "a,A", Default: "value", Value: "?"}, "a", "b"), "A", "?")
	refused(t, Op{Op: "map", Pairs: []Pair{{"a", "A"}}, Default: "x"}, "invalid_recipe")
	eq(t, "rare", apply(t, Op{Op: "group_rare", MinCount: 2}, "a", "a", "b", "c", null), "a", "a", "other", "other", null)
	eq(t, "rare label", apply(t, Op{Op: "group_rare", MinCount: 3, Label: "autre"}, "a", "a"), "autre", "autre")
	refused(t, Op{Op: "group_rare", MinCount: 1}, "invalid_recipe")
}

func TestExportDateOps(t *testing.T) {
	eq(t, "parse", apply(t, Op{Op: "parse_date", Format: "dd/MM/yyyy"}, "07/12/2026", "7/1/2026", "31/02/2026", "2026-12-07", null),
		"2026-12-07", "2026-01-07", null, null, null)
	eq(t, "parse time", apply(t, Op{Op: "parse_date", Format: "dd.MM.yy HH:mm"}, "07.12.26 09:05"), "2026-12-07T09:05:00")
	eq(t, "format", apply(t, Op{Op: "format_date", Format: "dd/MM/yyyy"}, "2026-12-07", "2026-12-07T10:30", "x"), "07/12/2026", "07/12/2026", "x")
	// An instant shows in the org's zone (Paris, +01:00 in December).
	eq(t, "format instant", apply(t, Op{Op: "format_date", Format: "yyyy-MM-dd HH:mm"}, "2026-12-07T23:30:00Z"), "2026-12-08 00:30")
	refused(t, Op{Op: "format_date", Format: "DD/MM"}, "invalid_recipe")
	refused(t, Op{Op: "format_date", Format: "yyyy1"}, "invalid_recipe")
	refused(t, Op{Op: "parse_date"}, "invalid_recipe")
	for part, want := range map[string]string{"year": "2026", "month": "12", "day": "7", "weekday": "1", "hour": "10", "minute": "30"} {
		eq(t, "extract "+part, apply(t, Op{Op: "extract", Part: part}, "2026-12-07T10:30"), want)
	}
	eq(t, "extract sunday", apply(t, Op{Op: "extract", Part: "weekday"}, "2026-12-06", "x"), "7", null)
	refused(t, Op{Op: "extract", Part: "week"}, "invalid_recipe")
	eq(t, "diff date", apply(t, Op{Op: "diff", Date: "2026-12-01", Unit: "days"}, "2026-12-07", "2026-11-30", "x"), "6", "-1", null)
	eq(t, "diff hours", apply(t, Op{Op: "diff", Date: "2026-12-07T08:00", Unit: "hours"}, "2026-12-07T09:30"), "1.5")
	refused(t, Op{Op: "diff", Unit: "days"}, "invalid_recipe")
	refused(t, Op{Op: "diff", Date: "x", Unit: "days"}, "invalid_recipe")
	refused(t, Op{Op: "diff", Date: "2026-01-01", Unit: "weeks"}, "invalid_recipe")
	refused(t, Op{Op: "diff", Column: "nope", Unit: "days"}, "unknown_column")
	// Against another column's stored values.
	fn, err := compileOp("op", Op{Op: "diff", Column: "b", Unit: "minutes"}, colInfo{has: func(id string) bool { return id == "b" }})
	if err != nil {
		t.Fatal(err)
	}
	r := newRunner()
	r.base = map[string][]cell{"b": cellsOf("2026-12-07T10:00", null)}
	c := &xcol{id: "a", cells: cellsOf("2026-12-07T10:45", "2026-12-07T10:45")}
	_, _ = fn(r, newTable(c), c)
	eq(t, "diff column", textsOf(r, c), "45", null)
}

func TestExportBoolAndIdentity(t *testing.T) {
	eq(t, "bool_map", apply(t, Op{Op: "bool_map", True: "Oui", False: "Non"}, "true", "0", "YES", "peut-être", null), "Oui", "Non", "Oui", "peut-être", null)
	refused(t, Op{Op: "bool_map"}, "invalid_recipe")
	// anonymize: identity columns only; a pseudonym stable within one export,
	// different with another salt; drop blanks.
	refused(t, Op{Op: "anonymize", Mode: "pseudonym"}, "invalid_recipe")
	fn, err := compileOp("op", Op{Op: "anonymize", Mode: "pseudonym"}, colInfo{ident: true})
	if err != nil {
		t.Fatal(err)
	}
	m1, m2 := uuid.New(), uuid.New()
	run := func(salt string) []string {
		r := newRunner()
		r.salt = []byte(salt)
		c := &xcol{id: "_student_name", ident: true, cells: cellsOf("Amina", "Badr", "Amina", null)}
		tb := newTable(c)
		tb.members = []*uuid.UUID{&m1, &m2, &m1, nil}
		_, _ = fn(r, tb, c)
		return textsOf(r, c)
	}
	a, b := run("one"), run("two")
	if a[0] != a[2] || a[0] == a[1] || a[3] != null || !strings.HasPrefix(a[0], "P-") || strings.Contains(strings.Join(a, ""), "Amina") {
		t.Errorf("pseudonyms: %q", a)
	}
	if a[0] == b[0] {
		t.Errorf("the salt is per export: %q %q", a, b)
	}
	fn, _ = compileOp("op", Op{Op: "anonymize", Mode: "drop"}, colInfo{ident: true})
	r := newRunner()
	c := &xcol{id: "_student_id", ident: true, cells: cellsOf("123", "456")}
	tb := newTable(c)
	tb.members = []*uuid.UUID{&m1, &m2}
	_, _ = fn(r, tb, c)
	eq(t, "drop", textsOf(r, c), null, null)
	refused(t, Op{Op: "nope"}, "invalid_recipe")
}

// pipe runs one column through the plan steps after the pipeline.
func pipe(t *testing.T, cc ColumnConfig, kind string, vals ...string) (*runner, []*xcol, []bool) {
	t.Helper()
	r := newRunner()
	c := &xcol{id: "c", name: "c", kind: kind, include: true, cells: cellsOf(vals...)}
	tb := newTable(c)
	mask := missingMask(r, c, cc.Missing)
	c.typ = cc.Type
	if c.typ == "" {
		c.typ = naturalType(r, c, mask)
	}
	convert(r, c, mask, nil, nil)
	drop := make([]bool, len(vals))
	flag, err := fillMissing(r, tb, c, cc.Missing, mask, drop)
	if err != nil {
		t.Fatal(err)
	}
	cols := []*xcol{c}
	if flag != nil {
		cols = append(cols, flag)
	}
	return r, cols, drop
}

func TestExportMissing(t *testing.T) {
	m := func(action, value string) ColumnConfig {
		return ColumnConfig{Missing: &MissingRule{Action: action, Value: value, Tokens: []string{"n/a", "-"}}}
	}
	r, cols, _ := pipe(t, m("", ""), kindText, "a", "  ", "", "N/A", " - ", null)
	eq(t, "blank", textsOf(r, cols[0]), "a", null, null, null, null, null)
	r, cols, _ = pipe(t, ColumnConfig{Missing: &MissingRule{Empty: "exact"}}, kindText, "  ", "")
	eq(t, "exact", textsOf(r, cols[0]), "  ", null)
	r, cols, _ = pipe(t, m("placeholder", "N/A"), kindText, "a", null)
	eq(t, "placeholder", textsOf(r, cols[0]), "a", "N/A")
	r, cols, _ = pipe(t, m("mean", ""), kindNumber, "1", "2", null, "6")
	eq(t, "mean", textsOf(r, cols[0]), "1", "2", "3", "6")
	r, cols, _ = pipe(t, m("median", ""), kindNumber, "1", "2", null, "6", "10")
	eq(t, "median even", textsOf(r, cols[0]), "1", "2", "4", "6", "10")
	r, cols, _ = pipe(t, ColumnConfig{Type: outInteger, Missing: &MissingRule{Action: "mean"}}, kindNumber, "1", "2", null)
	eq(t, "mean integer", textsOf(r, cols[0]), "1", "2", "2")
	r, cols, _ = pipe(t, m("min", ""), kindNumber, "5", null, "3")
	eq(t, "min", textsOf(r, cols[0]), "5", "3", "3")
	r, cols, _ = pipe(t, m("max", ""), kindNumber, "5", null, "3")
	eq(t, "max", textsOf(r, cols[0]), "5", "5", "3")
	r, cols, _ = pipe(t, m("mean", ""), kindNumber, null, null)
	eq(t, "mean of nothing", textsOf(r, cols[0]), null, null)
	r, cols, _ = pipe(t, m("mode", ""), kindText, "b", "a", "b", null, "a")
	eq(t, "mode tie", textsOf(r, cols[0]), "b", "a", "b", "a", "a")
	r, cols, _ = pipe(t, m("ffill", ""), kindText, null, "a", null, "b", null)
	eq(t, "ffill", textsOf(r, cols[0]), null, "a", "a", "b", "b")
	r, cols, _ = pipe(t, m("bfill", ""), kindText, null, "a", null, "b", null)
	eq(t, "bfill", textsOf(r, cols[0]), "a", "a", "b", "b", null)
	r, cols, drop := pipe(t, m("drop_row", ""), kindText, "a", null, "b")
	eq(t, "drop", textsOf(r, cols[0]), "a", null, "b")
	if !slices.Equal(drop, []bool{false, true, false}) {
		t.Errorf("drop: %v", drop)
	}
	r, cols, _ = pipe(t, ColumnConfig{Missing: &MissingRule{Flag: true, Action: "placeholder", Value: "-1"}}, kindNumber, "4", null)
	if len(cols) != 2 || cols[1].name != "c_is_missing" {
		t.Fatalf("flag: %+v", cols)
	}
	eq(t, "flag", textsOf(r, cols[1]), "0", "1")
	eq(t, "flagged", textsOf(r, cols[0]), "4", "-1")

	// ffill in another column's order.
	r = newRunner()
	c := &xcol{id: "c", cells: cellsOf("x", null, "y")}
	o := &xcol{id: "o", cells: cellsOf("3", "1", "2")}
	tb := newTable(c, o)
	mask := missingMask(r, c, nil)
	if _, err := fillMissing(r, tb, c, &MissingRule{Action: "ffill", OrderBy: "o"}, mask, make([]bool, 3)); err != nil {
		t.Fatal(err)
	}
	eq(t, "ffill ordered", textsOf(r, c), "x", null, "y")
	mask = []bool{false, true, false}
	c.cells = cellsOf("x", null, "y")
	_, _ = fillMissing(r, tb, c, &MissingRule{Action: "bfill", OrderBy: "o"}, mask, make([]bool, 3))
	eq(t, "bfill ordered", textsOf(r, c), "x", "y", "y")
	if _, err := fillMissing(r, tb, c, &MissingRule{Action: "ffill", OrderBy: "zz"}, mask, make([]bool, 3)); err == nil {
		t.Error("an unknown order column")
	}
}

func TestExportTypes(t *testing.T) {
	r, cols, _ := pipe(t, ColumnConfig{Type: outInteger}, kindText, "12", "12.5", "x", "-3")
	eq(t, "integer", textsOf(r, cols[0]), "12", null, null, "-3")
	if !slices.ContainsFunc(r.log, func(l LogEntry) bool { return l.Step == "invalid_integer" && l.Count == 2 }) {
		t.Errorf("log: %+v", r.log)
	}
	r, cols, _ = pipe(t, ColumnConfig{Type: outDecimal}, kindText, "1.50", "abc")
	eq(t, "decimal", textsOf(r, cols[0]), "1.5", null)
	r, cols, _ = pipe(t, ColumnConfig{Type: outBoolean}, kindText, "oui", "0", "x")
	eq(t, "boolean", textsOf(r, cols[0]), "true", "false", null)
	r, cols, _ = pipe(t, ColumnConfig{Type: outDate}, kindText, "2026-12-07", "2026-12-07T10:00", "x")
	eq(t, "date iso", textsOf(r, cols[0]), "2026-12-07", "2026-12-07T10:00:00", null)
	// A placeholder is written as is, even in a typed column.
	r, cols, _ = pipe(t, ColumnConfig{Type: outInteger, Missing: &MissingRule{Action: "placeholder", Value: "N/A"}}, kindNumber, "2", null)
	eq(t, "typed placeholder", textsOf(r, cols[0]), "2", "N/A")
	// The natural type: a number column stays a number only while every value is one.
	r, cols, _ = pipe(t, ColumnConfig{}, kindNumber, "1", "2")
	if cols[0].typ != outDecimal {
		t.Errorf("natural number: %s", cols[0].typ)
	}
	r, cols, _ = pipe(t, ColumnConfig{}, kindNumber, "1", "low")
	if cols[0].typ != outText || textsOf(r, cols[0])[1] != "low" {
		t.Errorf("natural mixed: %s", cols[0].typ)
	}
	_, cols, _ = pipe(t, ColumnConfig{}, kindText, "01234")
	if cols[0].typ != outText {
		t.Errorf("a text of digits stays text: %s", cols[0].typ)
	}
	// A date pattern and a zone for an instant.
	pat, _ := compileDatePattern("dd/MM/yyyy HH:mm")
	ny, _ := time.LoadLocation("America/New_York")
	r = newRunner()
	c := &xcol{id: "c", typ: outDate, cells: cellsOf("2026-12-07T15:00:00Z", "2026-12-07")}
	convert(r, c, make([]bool, 2), pat, ny)
	eq(t, "date pattern", textsOf(r, c), "07/12/2026 10:00", "07/12/2026 00:00")
}

// hot runs oneHot with no budget.
func hot(t *testing.T, r *runner, c *xcol, o *OneHot) []*xcol {
	t.Helper()
	cols, err := oneHot(r, c, o, func(int) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	return cols
}

func TestExportOneHot(t *testing.T) {
	r := newRunner()
	c := &xcol{id: "fav", name: "fav", cats: []string{"a", "b", "c"}, include: true, cells: cellsOf("a", "b", null, "a")}
	cols := hot(t, r, c, &OneHot{MissingColumn: true})
	var names []string
	for _, x := range cols {
		names = append(names, x.name)
	}
	eq(t, "names", names, "fav_a", "fav_b", "fav_c", "fav__missing")
	eq(t, "a", textsOf(r, cols[0]), "1", "0", "0", "1")
	eq(t, "c (declared, unseen)", textsOf(r, cols[2]), "0", "0", "0", "0")
	eq(t, "missing", textsOf(r, cols[3]), "0", "0", "1", "0")
	if cols[0].typ != outInteger {
		t.Errorf("type: %s", cols[0].typ)
	}
	// Prefix, separator, drop first, other bucket under a count.
	sep := "-"
	c = &xcol{id: "x", name: "x", include: true, cells: cellsOf("u", "u", "v", "w", "u")}
	cols = hot(t, r, c, &OneHot{Prefix: "q", Separator: &sep, MinCount: 2, OtherLabel: "rare", DropFirst: false})
	names = nil
	for _, x := range cols {
		names = append(names, x.name)
	}
	eq(t, "bucket names", names, "q-u", "q-rare")
	eq(t, "rare", textsOf(r, cols[1]), "0", "0", "1", "1", "0")
	cols = hot(t, r, c, &OneHot{DropFirst: true})
	if len(cols) != 2 || cols[0].name != "x_v" {
		t.Errorf("drop first: %d %s", len(cols), cols[0].name)
	}
	// A list (a multiple choice): one 1 per chosen value.
	c = &xcol{id: "m", name: "m", include: true, cells: []cell{{list: []string{"a", "b"}}, {list: []string{}}}}
	cols = hot(t, r, c, &OneHot{})
	eq(t, "list a", textsOf(r, cols[0]), "1", "0")
	eq(t, "list b", textsOf(r, cols[1]), "1", "0")
	// A category named as the other bucket or the missing column: refused.
	c = &xcol{id: "o", name: "o", include: true, cells: cellsOf("other", "other", "x")}
	if _, err := oneHot(r, c, &OneHot{MinCount: 2, OtherLabel: "other"}, func(int) error { return nil }); err == nil {
		t.Error("a category named other_label")
	}
	c = &xcol{id: "o", name: "o", include: true, cells: cellsOf("other", "_missing")}
	cols = hot(t, r, c, &OneHot{MissingColumn: false})
	if len(cols) != 2 || cols[0].name != "o__missing" || cols[1].name != "o_other" {
		t.Errorf("a choice's other is a category: %s %s", cols[0].name, cols[1].name)
	}
	if _, err := oneHot(r, c, &OneHot{MissingColumn: true}, func(int) error { return nil }); err == nil {
		t.Error("a category named as the missing column")
	}
	// The budget is asked before any column is made.
	asked := 0
	c = &xcol{id: "o", name: "o", include: true, cells: cellsOf("a", "b", "c")}
	if _, err := oneHot(r, c, &OneHot{MissingColumn: true}, func(n int) error { asked = n; return errExportTimeout }); err == nil || asked != 4 {
		t.Errorf("budget: %d %v", asked, err)
	}
}

func TestExportRowOps(t *testing.T) {
	mk := func() *table {
		return newTable(&xcol{id: "n", cells: cellsOf("2", "10", "2", null, "1")}, &xcol{id: "s", cells: cellsOf("b", "a", "b", "c", "a")})
	}
	run := func(ops ...RowOp) (*table, error) {
		tb := mk()
		if err := checkRowOps(ops); err != nil {
			return nil, err
		}
		return tb, runRowOps(newRunner(), tb, ops)
	}
	r := newRunner()
	tb, _ := run(RowOp{Op: "dedupe"})
	eq(t, "dedupe all", textsOf(r, tb.cols[0]), "2", "10", null, "1")
	tb, _ = run(RowOp{Op: "dedupe", Columns: []string{"s"}, Keep: "last"})
	eq(t, "dedupe last", textsOf(r, tb.cols[0]), "2", null, "1")
	tb, _ = run(RowOp{Op: "filter", Conditions: []RowCondition{{Column: "n", Op: "gte", Value: "2"}}})
	eq(t, "filter numeric", textsOf(r, tb.cols[0]), "2", "10", "2")
	tb, _ = run(RowOp{Op: "filter", Combine: "or", Conditions: []RowCondition{{Column: "n", Op: "empty"}, {Column: "s", Op: "contains", Value: "A"}}})
	eq(t, "filter or", textsOf(r, tb.cols[0]), "10", null, "1")
	tb, _ = run(RowOp{Op: "filter", Conditions: []RowCondition{{Column: "s", Op: "ne", Value: "b"}, {Column: "n", Op: "not_empty"}}})
	eq(t, "filter and", textsOf(r, tb.cols[0]), "10", "1")
	tb, _ = run(RowOp{Op: "sort", By: []SortKey{{Column: "n"}}})
	eq(t, "sort numeric", textsOf(r, tb.cols[0]), "1", "2", "2", "10", null)
	tb, _ = run(RowOp{Op: "sort", By: []SortKey{{Column: "n", Desc: true}}})
	eq(t, "sort desc, nulls last", textsOf(r, tb.cols[0]), "10", "2", "2", "1", null)
	tb, _ = run(RowOp{Op: "sort", By: []SortKey{{Column: "s"}, {Column: "n", Desc: true}}})
	eq(t, "sort two keys", textsOf(r, tb.cols[0]), "10", "1", "2", "2", null)
	tb, _ = run(RowOp{Op: "sample", N: 2})
	eq(t, "sample", textsOf(r, tb.cols[1]), "b", "a")
	tb, _ = run(RowOp{Op: "sample", N: 99})
	if tb.n != 5 {
		t.Errorf("sample over: %d", tb.n)
	}
	if _, err := run(RowOp{Op: "filter", Conditions: []RowCondition{{Column: "zz", Op: "eq"}}}); err == nil {
		t.Error("unknown column")
	}
	for _, bad := range []RowOp{{Op: "x"}, {Op: "sample"}, {Op: "filter"}, {Op: "sort"}, {Op: "dedupe", Keep: "x"},
		{Op: "filter", Conditions: []RowCondition{{Column: "n", Op: "like"}}}} {
		if err := checkRowOps([]RowOp{bad}); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}

func TestExportDatePattern(t *testing.T) {
	p, err := compileDatePattern("yyyy-MM-dd'T'HH")
	if err == nil {
		t.Errorf("a letter is refused: %+v", p)
	}
	p, _ = compileDatePattern("dd/MM/yy")
	paris, _ := time.LoadLocation("Europe/Paris")
	if got, ok := p.parse("29/02/24", paris); !ok || got.Year() != 2024 || got.Day() != 29 {
		t.Errorf("leap day: %v %v", got, ok)
	}
	if _, ok := p.parse("29/02/25", paris); ok {
		t.Error("29/02/2025 does not exist")
	}
	if _, ok := p.parse("01/13/25", paris); ok {
		t.Error("month 13")
	}
	if _, ok := p.parse("01/01/25x", paris); ok {
		t.Error("trailing text")
	}
}

func TestExportNeutralise(t *testing.T) {
	for in, want := range map[string]string{
		"=1+1": "'=1+1", "+33 6": "'+33 6", "-2": "'-2", "@SUM(A1)": "'@SUM(A1)", "\t=x": "'\t=x", "\rx": "'\rx",
		"  =cmd|' /C calc'!A0": "'  =cmd|' /C calc'!A0", "＝1": "'＝1", "a=b": "a=b", "": "", "texte": "texte", "  ": "  ",
	} {
		if got := neutralise(in); got != want {
			t.Errorf("neutralise(%q) = %q, want %q", in, got, want)
		}
	}
}

func testOutput() *output {
	n := &xcol{id: "n", name: "note", typ: outDecimal, cells: cellsOf("12.5", null, "-3")}
	s := &xcol{id: "s", name: "=nom", typ: outText, cells: cellsOf("=HYPERLINK(\"x\")", "a;b", "say \"hi\"\nok")}
	b := &xcol{id: "b", name: "ok", typ: outBoolean, cells: cellsOf("true", "false", null)}
	return &output{cols: []*xcol{n, s, b}, rows: 3, sep: "; ",
		dictionary: []DictionaryEntry{{Name: "=nom", Source: "s", Label: "@x", Type: "text"}}, log: []LogEntry{{Column: "s", Step: "trim", Count: 2}}}
}

func TestExportFormats(t *testing.T) {
	o := testOutput()
	var b bytes.Buffer
	if err := o.write(&b, FormatConfig{Type: FormatCSV}); err != nil {
		t.Fatal(err)
	}
	want := "note,'=nom,ok\r\n12.5,\"'=HYPERLINK(\"\"x\"\")\",true\r\n,a;b,false\r\n-3,\"say \"\"hi\"\"\nok\",\r\n"
	if b.String() != want {
		t.Errorf("csv:\n%q\nwant\n%q", b.String(), want)
	}
	b.Reset()
	_ = o.write(&b, FormatConfig{Type: FormatCSV, Delimiter: ";", Quote: "'", QuoteAll: true, BOM: true, LineEnding: "lf", DecimalComma: true})
	if !bytes.HasPrefix(b.Bytes(), []byte{0xEF, 0xBB, 0xBF}) || !strings.Contains(b.String(), "'12,5';") || !strings.Contains(b.String(), "'a;b'") ||
		strings.Contains(b.String(), "\r") {
		t.Errorf("csv options: %q", b.String())
	}
	// JSON: typed values, names as keys, null for missing, no prefix.
	b.Reset()
	_ = o.write(&b, FormatConfig{Type: FormatJSON})
	var recs []map[string]any
	if err := json.Unmarshal(b.Bytes(), &recs); err != nil {
		t.Fatalf("json: %v %s", err, b.String())
	}
	if len(recs) != 3 || recs[0]["note"] != 12.5 || recs[0]["=nom"] != `=HYPERLINK("x")` || recs[0]["ok"] != true || recs[1]["note"] != nil {
		t.Errorf("json: %+v", recs)
	}
	b.Reset()
	_ = o.write(&b, FormatConfig{Type: FormatJSON, Lines: true})
	if lines := strings.Split(strings.TrimSpace(b.String()), "\n"); len(lines) != 3 || !strings.HasPrefix(lines[0], `{"note":12.5,`) {
		t.Errorf("json lines: %q", b.String())
	}
	b.Reset()
	o.rows = 0
	_ = o.write(&b, FormatConfig{Type: FormatJSON})
	if b.String() != "[]" {
		t.Errorf("empty json: %q", b.String())
	}
}

func TestExportXLSX(t *testing.T) {
	o := testOutput()
	var b bytes.Buffer
	if err := o.write(&b, FormatConfig{Type: FormatXLSX, Dictionary: true, Log: true}); err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil {
		t.Fatal(err)
	}
	parts := map[string]string{}
	for _, f := range z.File {
		rc, _ := f.Open()
		body, _ := io.ReadAll(rc)
		parts[f.Name] = string(body)
	}
	for _, name := range []string{"[Content_Types].xml", "xl/workbook.xml", "xl/_rels/workbook.xml.rels", "xl/worksheets/sheet1.xml",
		"xl/worksheets/sheet2.xml", "xl/worksheets/sheet3.xml"} {
		if _, ok := parts[name]; !ok {
			t.Errorf("missing part %s", name)
		}
	}
	wb := parts["xl/workbook.xml"]
	if !strings.Contains(wb, `name="responses"`) || !strings.Contains(wb, `name="dictionary"`) || !strings.Contains(wb, `name="log"`) {
		t.Errorf("workbook: %s", wb)
	}
	s1 := parts["xl/worksheets/sheet1.xml"]
	if !strings.Contains(s1, "<v>12.5</v>") || !strings.Contains(s1, "<v>-3</v>") || !strings.Contains(s1, "&#39;=HYPERLINK") ||
		!strings.Contains(s1, "&#39;=nom") || strings.Contains(s1, "<f>") {
		t.Errorf("sheet1: %s", s1)
	}
	if !strings.Contains(parts["xl/worksheets/sheet2.xml"], "&#39;@x") {
		t.Errorf("dictionary: %s", parts["xl/worksheets/sheet2.xml"])
	}
	// The size cap.
	c := &capped{max: 10}
	if err := o.write(c, FormatConfig{Type: FormatCSV}); !errors.Is(err, errTooLarge) {
		t.Errorf("cap: %v", err)
	}
}

func TestExportTimeBudget(t *testing.T) {
	// Inside a step: the clock is read every checkEvery cells.
	vals := make([]string, 3*checkEvery)
	for i := range vals {
		vals[i] = "a"
	}
	r := newRunner()
	r.deadline = time.Now().Add(-time.Second)
	c := &xcol{id: "c", cells: cellsOf(vals...)}
	fn, _ := compileOp("op", Op{Op: "upper"}, colInfo{})
	if n, _ := fn(r, newTable(c), c); n != checkEvery-1 || !errors.Is(r.check(), error(errExportTimeout)) {
		t.Errorf("stopped midway: %d %v", n, r.check())
	}
	// The growth budget.
	r = newRunner()
	r.grown = maxGrowth - 10
	c = &xcol{id: "c", cells: cellsOf("a", "b")}
	fn, _ = compileOp("op", Op{Op: "pad", Length: 20}, colInfo{})
	_, _ = fn(r, newTable(c), c)
	var he *httpx.Error
	if !errors.As(r.check(), &he) || he.Code != "export_too_large" {
		t.Errorf("growth: %v", r.check())
	}

	r = newRunner()
	r.deadline = time.Now().Add(-time.Second)
	tb := newTable(&xcol{id: "a", cells: cellsOf("x")})
	if err := runRowOps(r, tb, []RowOp{{Op: "sample", N: 1}}); !errors.Is(err, error(errExportTimeout)) {
		t.Errorf("budget: %v", err)
	}
}

// testCompiled is a small form for the plan's checks.
func testCompiled(t *testing.T) *compiled {
	t.Helper()
	f := &Form{}
	if err := json.Unmarshal([]byte(`{"pages":[{"title":"P","questions":[
		{"key":"name","type":"short_text","label":"Nom"},
		{"key":"fav","type":"single_choice","label":"F","settings":{"allow_other":true},"options":[{"value":"a","label":"A"},{"value":"b","label":"B"}]},
		{"key":"multi","type":"multiple_choice","label":"M","options":[{"value":"x","label":"X"},{"value":"y","label":"Y"}]},
		{"key":"grid","type":"likert","label":"G","rows":[{"value":"r1","label":"R1"}],"options":[{"value":"1","label":"1"},{"value":"2","label":"2"}]},
		{"key":"rank","type":"ranking","label":"R","options":[{"value":"p","label":"P"},{"value":"q","label":"Q"}]},
		{"key":"s","type":"statement","label":"Info"}]}]}`), f); err != nil {
		t.Fatal(err)
	}
	c, err := checkForm(f, true)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestExportPlan(t *testing.T) {
	cf := testCompiled(t)
	ids := func(cat *catalog) []string {
		var out []string
		for _, s := range cat.list {
			out = append(out, s.ID)
		}
		return out
	}
	wide := buildCatalog(cf, false, false, false)
	eq(t, "wide", ids(wide), "_response_id", "_source", "_submitted_at", "_updated_at", "_student_name", "_student_id", "_groups",
		"name", "fav", "fav.other", "multi", "grid", "rank")
	exp := buildCatalog(cf, true, false, true)
	eq(t, "expanded, anonymous", ids(exp), "_response_id", "_source", "_submitted_at", "_updated_at",
		"name", "fav", "fav.other", "multi.x", "multi.y", "grid.r1", "rank.p", "rank.q")
	long := buildCatalog(cf, false, true, false)
	if !long.has("value") || long.has("name") {
		t.Errorf("long: %v", ids(long))
	}
	plan := func(cat *catalog, cfg string) error {
		var c ExportConfig
		dec := json.NewDecoder(strings.NewReader(cfg))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&c); err != nil {
			t.Fatalf("%s: %v", cfg, err)
		}
		_, err := compilePlan(&c, cat)
		return err
	}
	code := func(err error) string {
		var he *httpx.Error
		if errors.As(err, &he) {
			return he.Code
		}
		return ""
	}
	if err := plan(wide, `{"format":{}}`); err != nil {
		t.Errorf("default: %v", err)
	}
	for cfg, want := range map[string]string{
		`{"columns":[{"source":"nope"}],"format":{}}`:                                                                 "unknown_column",
		`{"columns":[{"source":"_student_name"}],"format":{}}`:                                                        "identity_on_anonymous",
		`{"columns":[{"source":"name"},{"source":"name"}],"format":{}}`:                                               "invalid_recipe",
		`{"columns":[{"source":"name","type":"money"}],"format":{}}`:                                                  "invalid_recipe",
		`{"columns":[{"source":"name","date_format":"dd"}],"format":{}}`:                                              "invalid_recipe",
		`{"columns":[{"source":"name","type":"date","zone":"Mars/Base"}],"format":{}}`:                                "invalid_recipe",
		`{"columns":[{"source":"name","missing":{"action":"guess"}}],"format":{}}`:                                    "invalid_recipe",
		`{"columns":[{"source":"name","missing":{"action":"placeholder"}}],"format":{}}`:                              "invalid_recipe",
		`{"columns":[{"source":"name","missing":{"action":"ffill","order_by":"zz"}}],"format":{}}`:                    "unknown_column",
		`{"columns":[{"source":"name","pipeline":[{"op":"anonymize","mode":"drop"}]}],"format":{}}`:                   "invalid_recipe",
		`{"columns":[{"source":"name","pipeline":[{"op":"diff","column":"_student_id","unit":"days"}]}],"format":{}}`: "identity_on_anonymous",
		`{"layout":"tall","format":{}}`:                                                                               "invalid_recipe",
		`{"format":{"type":"pdf"}}`:                                                                                   "invalid_recipe",
		`{"format":{"type":"csv","delimiter":"\t"}}`:                                                                  "invalid_recipe",
		`{"rows":[{"op":"filter","conditions":[{"column":"_groups","op":"empty"}]}],"format":{}}`:                     "identity_on_anonymous",
	} {
		if got := code(plan(exp, cfg)); got != want {
			t.Errorf("%s: got %q, want %s", cfg, got, want)
		}
	}
	if err := plan(wide, `{"columns":[{"source":"_student_name","pipeline":[{"op":"anonymize","mode":"pseudonym"}]}],"format":{}}`); err != nil {
		t.Errorf("anonymize identity: %v", err)
	}
	many := `{"columns":[` + strings.Repeat(`{"source":"name"},`, maxConfigColumns) + `{"source":"fav"}],"format":{}}`
	if got := code(plan(wide, many)); got != "invalid_recipe" {
		t.Errorf("too many entries: %s", got)
	}
}

// TestExportTooManyColumns: the file's columns are bounded after one-hot.
func TestExportTooManyColumns(t *testing.T) {
	cat := buildCatalog(testCompiled(t), false, false, false)
	cfg := &ExportConfig{Columns: []ColumnConfig{{Source: "name", OneHot: &OneHot{}}}}
	p, err := compilePlan(cfg, cat)
	if err != nil {
		t.Fatal(err)
	}
	vals := make([]string, MaxExportColumns+1)
	for i := range vals {
		vals[i] = strings.Repeat("v", i+1)
	}
	tb := newTable(&xcol{id: "name", kind: kindText, cells: cellsOf(vals...)})
	_, err = runPlan(newRunner(), p, tb)
	var he *httpx.Error
	if !errors.As(err, &he) || he.Code != "too_many_columns" {
		t.Errorf("too many columns: %v", err)
	}
	tb = newTable(&xcol{id: "name", kind: kindText, cells: cellsOf(vals[:MaxExportColumns]...)})
	if out, err := runPlan(newRunner(), p, tb); err != nil || len(out.cols) != MaxExportColumns {
		t.Errorf("at the bound: %v", err)
	}
	// A flag past the bound.
	tb = newTable(&xcol{id: "name", kind: kindText, cells: cellsOf(vals[:MaxExportColumns]...)}, &xcol{id: "fav", kind: kindText, cells: cellsOf(vals[:MaxExportColumns]...)})
	cfg = &ExportConfig{Columns: []ColumnConfig{{Source: "name", OneHot: &OneHot{}}, {Source: "fav", Missing: &MissingRule{Flag: true}}}}
	if p, err = compilePlan(cfg, cat); err != nil {
		t.Fatal(err)
	}
	if _, err := runPlan(newRunner(), p, tb); !errors.As(err, &he) || he.Code != "too_many_columns" {
		t.Errorf("flag past the bound: %v", err)
	}
	// An excluded one-hot still counts in the table's cells.
	big := make([]string, 1500)
	for i := range big {
		big[i] = fmt.Sprint(i)
	}
	f := false
	cfg = &ExportConfig{Columns: []ColumnConfig{{Source: "name", Include: &f, OneHot: &OneHot{}}, {Source: "fav"}}}
	if p, err = compilePlan(cfg, cat); err != nil {
		t.Fatal(err)
	}
	tb = newTable(&xcol{id: "name", kind: kindText, cells: cellsOf(big...)}, &xcol{id: "fav", kind: kindText, cells: cellsOf(big...)})
	if _, err := runPlan(newRunner(), p, tb); !errors.As(err, &he) || he.Code != "export_too_large" {
		t.Errorf("cells: %v", err)
	}
}
