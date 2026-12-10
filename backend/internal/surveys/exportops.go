package surveys

// The export engine's transformations (SV-T05s): a table of cells built
// from the stored responses (export.go) goes through each column's ordered
// pipeline, its output type, its missing-data rule and its one-hot
// encoding, then through the row operations (dedupe, filter, sort, first
// N). Pure code: no database, no request. Spec: docs/specs/surveys.md §9.

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"regexp/syntax"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"golang.org/x/text/unicode/norm"

	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// The natural kinds of a column (what its stored values are).
const (
	kindText     = "text"
	kindNumber   = "number"
	kindDate     = "date"
	kindTime     = "time"
	kindDateTime = "datetime"
	kindInstant  = "instant" // a response's times
	kindBool     = "boolean"
	kindList     = "list" // a multiple choice's or a ranking's values
)

// The output types of a column.
const (
	outText    = "text"
	outInteger = "integer"
	outDecimal = "decimal"
	outDate    = "date"
	outBoolean = "boolean"
)

// The engine's bounds.
const (
	maxCellRunes   = 32767 // a spreadsheet cell's limit: longer results are cut
	maxOpsPerCol   = 20
	maxRowOps      = 10
	maxConditions  = 20
	maxSortKeys    = 5
	maxRules       = 50
	maxPairs       = 1000
	maxParamRunes  = 1000
	maxTokens      = 20
	maxPadLength   = 1000
	maxBinEdges    = 101
	maxPatternDate = 50
)

// ---- The configuration (a recipe's body) ----

// ExportConfig is an export's whole configuration, as a recipe stores it.
type ExportConfig struct {
	// Layout: wide (default, one row per response) or long (one row per
	// response and question, a grid's row or an expanded value).
	Layout string `json:"layout,omitempty"`
	// Multi: joined (default, one cell, Separator between values) or
	// expanded (one column per option, grid row or ranked item).
	Multi     string `json:"multi,omitempty"`
	Separator string `json:"separator,omitempty"`
	// Columns, in output order; empty: every column but the identity ones,
	// in the form's order. Given: only the listed ones.
	Columns []ColumnConfig `json:"columns,omitempty"`
	// Rows are the row operations, in order, after the columns.
	Rows   []RowOp      `json:"rows,omitempty"`
	Format FormatConfig `json:"format"`
}

// ColumnConfig is one column's control.
type ColumnConfig struct {
	Source     string       `json:"source"`
	Include    *bool        `json:"include,omitempty"`
	Name       string       `json:"name,omitempty"`
	Type       string       `json:"type,omitempty"`
	DateFormat string       `json:"date_format,omitempty"`
	Zone       string       `json:"zone,omitempty"`
	Missing    *MissingRule `json:"missing,omitempty"`
	Pipeline   []Op         `json:"pipeline,omitempty"`
	OneHot     *OneHot      `json:"onehot,omitempty"`
}

// MissingRule says what is missing in a column and what to do with it.
type MissingRule struct {
	// Empty: spaces (default: empty or only spaces) or exact (only the
	// empty text). Tokens are more missing values (trimmed, any case).
	Empty  string   `json:"empty,omitempty"`
	Tokens []string `json:"tokens,omitempty"`
	// Action: blank (default), placeholder (Value), mean, median, mode,
	// min, max, ffill, bfill (in OrderBy's order, else the rows'),
	// drop_row.
	Action  string `json:"action,omitempty"`
	Value   string `json:"value,omitempty"`
	OrderBy string `json:"order_by,omitempty"`
	// Flag adds a {name}_is_missing column (1 or 0).
	Flag bool `json:"flag,omitempty"`
}

// OneHot expands a column into one 0/1 column per category, named
// {prefix}{separator}{value}.
type OneHot struct {
	Prefix    string  `json:"prefix,omitempty"`
	Separator *string `json:"separator,omitempty"`
	DropFirst bool    `json:"drop_first,omitempty"`
	// MinCount: categories seen fewer times go to one OtherLabel column.
	MinCount   int    `json:"min_count,omitempty"`
	OtherLabel string `json:"other_label,omitempty"`
	// MissingColumn adds a column for the missing values.
	MissingColumn bool `json:"missing_column,omitempty"`
}

// Op is one step of a column's pipeline; the fields its op uses are set.
type Op struct {
	Op         string        `json:"op"`
	Length     int           `json:"length,omitempty"`
	Char       string        `json:"char,omitempty"`
	Side       string        `json:"side,omitempty"`
	Pattern    string        `json:"pattern,omitempty"`
	Group      int           `json:"group,omitempty"`
	Rules      []ReplaceRule `json:"rules,omitempty"`
	Pairs      []Pair        `json:"pairs,omitempty"`
	CSV        string        `json:"csv,omitempty"`
	IgnoreCase bool          `json:"ignore_case,omitempty"`
	Default    string        `json:"default,omitempty"`
	Value      string        `json:"value,omitempty"`
	Decimals   int           `json:"decimals,omitempty"`
	Min        *float64      `json:"min,omitempty"`
	Max        *float64      `json:"max,omitempty"`
	Method     string        `json:"method,omitempty"`
	Multiply   *float64      `json:"multiply,omitempty"`
	Add        *float64      `json:"add,omitempty"`
	Edges      []float64     `json:"edges,omitempty"`
	Bins       int           `json:"bins,omitempty"`
	Labels     []string      `json:"labels,omitempty"`
	Decimal    string        `json:"decimal,omitempty"`
	MinCount   int           `json:"min_count,omitempty"`
	Label      string        `json:"label,omitempty"`
	Format     string        `json:"format,omitempty"`
	Part       string        `json:"part,omitempty"`
	Column     string        `json:"column,omitempty"`
	Date       string        `json:"date,omitempty"`
	Unit       string        `json:"unit,omitempty"`
	True       string        `json:"true,omitempty"`
	False      string        `json:"false,omitempty"`
	Mode       string        `json:"mode,omitempty"`
}

// ReplaceRule is one string replacement: literal or RE2, case sensitive or
// not, every occurrence or the first.
type ReplaceRule struct {
	From       string `json:"from"`
	To         string `json:"to"`
	Regex      bool   `json:"regex,omitempty"`
	IgnoreCase bool   `json:"ignore_case,omitempty"`
	First      bool   `json:"first,omitempty"`
}

// Pair is one "from -> to" of a table.
type Pair struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// RowOp is one row operation: dedupe (Columns, Keep first or last), filter
// (Conditions, Combine and or or), sort (By) or sample (the first N).
type RowOp struct {
	Op         string         `json:"op"`
	Columns    []string       `json:"columns,omitempty"`
	Keep       string         `json:"keep,omitempty"`
	Combine    string         `json:"combine,omitempty"`
	Conditions []RowCondition `json:"conditions,omitempty"`
	By         []SortKey      `json:"by,omitempty"`
	N          int            `json:"n,omitempty"`
}

// RowCondition compares a column: eq, ne, lt, lte, gt, gte (numbers when
// both sides are, else text), contains, not_contains (any case), empty,
// not_empty.
type RowCondition struct {
	Column string `json:"column"`
	Op     string `json:"op"`
	Value  string `json:"value,omitempty"`
}

// SortKey is one sort column.
type SortKey struct {
	Column string `json:"column"`
	Desc   bool   `json:"desc,omitempty"`
}

// ---- The table ----

// cell is one value: null when there is none; list holds a multiple
// choice's or a ranking's values until a text step joins them.
type cell struct {
	v    string
	null bool
	list []string
}

var nullCell = cell{null: true}

func val(s string) cell { return cell{v: s} }

func (c cell) text(sep string) string {
	if c.list != nil {
		return strings.Join(c.list, sep)
	}
	return c.v
}

// xcol is a column of the table.
type xcol struct {
	id, name, label, kind string
	ident                 bool     // a student's identity (name, ID, groups)
	cats                  []string // the declared categories, in the form's order
	cells                 []cell
	typ                   string   // the output type
	steps                 []string // what was done (the dictionary)
	include               bool
}

// table is the export's table; members are the rows' members (nil for an
// anonymous response), for the pseudonyms.
type table struct {
	cols    []*xcol
	n       int
	members []*uuid.UUID
}

func (t *table) col(id string) *xcol {
	for _, c := range t.cols {
		if c.id == id {
			return c
		}
	}
	return nil
}

// keep keeps the rows whose flag is set.
func (t *table) keep(rows []bool) int {
	dropped := 0
	for _, c := range t.cols {
		out := c.cells[:0:0]
		for i, x := range c.cells {
			if rows[i] {
				out = append(out, x)
			}
		}
		c.cells = out
	}
	var ms []*uuid.UUID
	for i, m := range t.members {
		if rows[i] {
			ms = append(ms, m)
		} else {
			dropped++
		}
	}
	t.members = ms
	t.n = len(ms)
	return dropped
}

// order puts the rows in the order of idx.
func (t *table) order(idx []int) {
	for _, c := range t.cols {
		out := make([]cell, len(idx))
		for i, j := range idx {
			out[i] = c.cells[j]
		}
		c.cells = out
	}
	ms := make([]*uuid.UUID, len(idx))
	for i, j := range idx {
		ms[i] = t.members[j]
	}
	t.members = ms
}

// LogEntry counts what a step did to a column (never a value).
type LogEntry struct {
	Column string `json:"column"`
	Step   string `json:"step"`
	Count  int    `json:"count"`
}

// runner runs a plan within a time budget.
type runner struct {
	deadline time.Time
	now      func() time.Time
	salt     []byte // the pseudonyms' key, random per export
	sep      string
	loc      *time.Location
	log      []LogEntry
	base     map[string][]cell // the stored values of the columns a diff names
	// grown counts the bytes the steps added to the table; past
	// maxGrowth the export stops (export_too_large).
	grown int64
	// err stops a step midway (the budget, the growth); check returns it.
	err error
}

// maxGrowth bounds what the steps may add to the table, and checkEvery
// how often a step looks at the clock.
const (
	maxGrowth  = 64 << 20
	checkEvery = 1024
)

var errExportTimeout = &httpx.Error{Status: http.StatusServiceUnavailable, Code: "export_timeout",
	Message: "the export took too long: narrow it with the filters or use fewer steps"}

func (r *runner) check() error {
	if r.err != nil {
		return r.err
	}
	if r.now != nil && !r.deadline.IsZero() && r.now().After(r.deadline) {
		r.err = errExportTimeout
	}
	return r.err
}

// step reports whether a step may go on at cell i: it checks the clock
// every checkEvery cells and the growth.
func (r *runner) step(i int) bool {
	if r.err != nil {
		return false
	}
	if i%checkEvery == checkEvery-1 {
		return r.check() == nil
	}
	return true
}

// grow counts a cell's growth from old to v.
func (r *runner) grow(old, v string) {
	if d := len(v) - len(old); d > 0 {
		r.grown += int64(d)
		if r.grown > maxGrowth && r.err == nil {
			r.err = tooLarge()
		}
	}
}

func (r *runner) note(col, step string, n int) {
	if n > 0 {
		r.log = append(r.log, LogEntry{Column: col, Step: step, Count: n})
	}
}

// recipeError is a 400 invalid_recipe naming the path at fault.
func recipeError(path, format string, args ...any) error {
	return httpx.BadRequest("invalid_recipe", path+": "+fmt.Sprintf(format, args...))
}

// ---- Values ----

func parseNum(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

// formatNum writes a number without exponent, cleaned of float noise.
func formatNum(f float64) string {
	f = math.Round(f*1e10) / 1e10
	if f == 0 {
		f = 0 // no "-0"
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n])
}

func runes(s string) int { return utf8.RuneCountInString(s) }

// mapText applies f to each non-null cell's text (a list joined first); f
// gives the new text, or null. It returns the cells changed.
func mapText(r *runner, c *xcol, f func(string) (string, bool)) int {
	n := 0
	for i := range c.cells {
		if !r.step(i) {
			return n
		}
		x := &c.cells[i]
		if x.null {
			continue
		}
		old := x.text(r.sep)
		v, null := f(old)
		if null {
			*x = nullCell
			n++
			continue
		}
		v = cut(v, maxCellRunes)
		r.grow(old, v)
		*x = val(v)
		if v != old {
			n++
		}
	}
	return n
}

// mapNum applies f to each cell that reads as a number; the others are
// left as they are (skipped).
func mapNum(r *runner, c *xcol, f func(float64) (string, bool)) (changed, skipped int) {
	for i := range c.cells {
		if !r.step(i) {
			return changed, skipped
		}
		x := &c.cells[i]
		if x.null {
			continue
		}
		old := x.text(r.sep)
		v, ok := parseNum(old)
		if !ok {
			skipped++
			continue
		}
		s, null := f(v)
		if null {
			*x = nullCell
			changed++
			continue
		}
		r.grow(old, s)
		*x = val(s)
		if s != old {
			changed++
		}
	}
	return changed, skipped
}

// numbers lists a column's numeric values.
func numbers(r *runner, c *xcol) []float64 {
	var out []float64
	for _, x := range c.cells {
		if x.null {
			continue
		}
		if v, ok := parseNum(x.text(r.sep)); ok {
			out = append(out, v)
		}
	}
	return out
}

// ---- Dates ----

// datePattern is a date pattern: yyyy, yy, MM, dd, HH, mm, ss and
// punctuation (no other letter, no digit).
type datePattern struct {
	toks          []string
	hasDate, time bool
}

var dateTokens = []string{"yyyy", "yy", "MM", "dd", "HH", "mm", "ss"}

func compileDatePattern(p string) (*datePattern, error) {
	if p == "" || runes(p) > maxPatternDate {
		return nil, fmt.Errorf("a pattern of 1 to %d characters", maxPatternDate)
	}
	out := &datePattern{}
	for i := 0; i < len(p); {
		tok := ""
		for _, t := range dateTokens {
			if strings.HasPrefix(p[i:], t) {
				tok = t
				break
			}
		}
		if tok != "" {
			out.toks = append(out.toks, tok)
			switch tok {
			case "HH", "mm", "ss":
				out.time = true
			default:
				out.hasDate = true
			}
			i += len(tok)
			continue
		}
		r, size := utf8.DecodeRuneInString(p[i:])
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsControl(r) {
			return nil, fmt.Errorf("only yyyy, yy, MM, dd, HH, mm, ss and punctuation")
		}
		out.toks = append(out.toks, "'"+string(r))
		i += size
	}
	return out, nil
}

func (p *datePattern) format(t time.Time) string {
	var b strings.Builder
	for _, tok := range p.toks {
		switch tok {
		case "yyyy":
			fmt.Fprintf(&b, "%04d", t.Year())
		case "yy":
			fmt.Fprintf(&b, "%02d", t.Year()%100)
		case "MM":
			fmt.Fprintf(&b, "%02d", int(t.Month()))
		case "dd":
			fmt.Fprintf(&b, "%02d", t.Day())
		case "HH":
			fmt.Fprintf(&b, "%02d", t.Hour())
		case "mm":
			fmt.Fprintf(&b, "%02d", t.Minute())
		case "ss":
			fmt.Fprintf(&b, "%02d", t.Second())
		default:
			b.WriteString(tok[1:])
		}
	}
	return b.String()
}

// parse reads s with the pattern (1 or 2 digits for the two-letter fields,
// 4 for yyyy), in loc; a day that does not exist is refused.
func (p *datePattern) parse(s string, loc *time.Location) (time.Time, bool) {
	s = strings.TrimSpace(s)
	y, mo, d, h, mi, se := 2000, 1, 1, 0, 0, 0
	i := 0
	digits := func(min, max int) (int, bool) {
		j := i
		for j < len(s) && j-i < max && s[j] >= '0' && s[j] <= '9' {
			j++
		}
		if j-i < min {
			return 0, false
		}
		n, _ := strconv.Atoi(s[i:j])
		i = j
		return n, true
	}
	for _, tok := range p.toks {
		var ok bool
		switch tok {
		case "yyyy":
			y, ok = digits(4, 4)
		case "yy":
			y, ok = digits(2, 2)
			y += 2000
		case "MM":
			mo, ok = digits(1, 2)
		case "dd":
			d, ok = digits(1, 2)
		case "HH":
			h, ok = digits(1, 2)
		case "mm":
			mi, ok = digits(1, 2)
		case "ss":
			se, ok = digits(1, 2)
		default:
			lit := tok[1:]
			ok = strings.HasPrefix(s[i:], lit)
			i += len(lit)
		}
		if !ok {
			return time.Time{}, false
		}
	}
	if i != len(s) || mo < 1 || mo > 12 || d < 1 || d > 31 || h > 23 || mi > 59 || se > 59 {
		return time.Time{}, false
	}
	t := time.Date(y, time.Month(mo), d, h, mi, se, 0, loc)
	if t.Day() != d {
		return time.Time{}, false
	}
	return t, true
}

// isoValue is a date read from its stored or ISO text.
type isoValue struct {
	t       time.Time
	hasTime bool
	instant bool // with an offset (a response's times)
}

func parseISO(s string, loc *time.Location) (isoValue, bool) {
	s = strings.TrimSpace(s)
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return isoValue{t.In(loc), true, true}, true
	}
	for _, l := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(l, s, loc); err == nil {
			return isoValue{t, true, false}, true
		}
	}
	if t, err := time.ParseInLocation("2006-01-02", s, loc); err == nil {
		return isoValue{t, false, false}, true
	}
	return isoValue{}, false
}

func (v isoValue) iso() string {
	switch {
	case v.instant:
		return v.t.Format(time.RFC3339)
	case v.hasTime:
		return v.t.Format("2006-01-02T15:04:05")
	default:
		return v.t.Format("2006-01-02")
	}
}

// ---- The pipeline's operations ----

// opFn runs one step on a column; it returns the cells it changed.
type opFn func(r *runner, t *table, c *xcol) (int, error)

type stepFn struct {
	name string
	fn   opFn
}

// textOp makes an op of a text function.
func textOp(f func(string) string) opFn {
	return func(r *runner, _ *table, c *xcol) (int, error) {
		return mapText(r, c, func(s string) (string, bool) { return f(s), false }), nil
	}
}

func titleCase(s string) string {
	var b strings.Builder
	start := true
	for _, r := range s {
		if unicode.IsLetter(r) {
			if start {
				b.WriteRune(unicode.ToUpper(r))
			} else {
				b.WriteRune(unicode.ToLower(r))
			}
			start = false
			continue
		}
		start = !unicode.IsMark(r) && r != '\'' && r != '’'
		b.WriteRune(r)
	}
	return b.String()
}

func removeAccents(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(s) {
		if !unicode.Is(unicode.Mn, r) {
			b.WriteRune(r)
		}
	}
	return norm.NFC.String(b.String())
}

func dropRunes(f func(rune) bool) func(string) string {
	return func(s string) string {
		return strings.Map(func(r rune) rune {
			if f(r) {
				return -1
			}
			return r
		}, s)
	}
}

// compileRegex compiles a rule's pattern: RE2, at most 200 characters and
// 2,000 instructions (the form's bounds).
func compileRegex(p string, ignoreCase bool) (*regexp.Regexp, error) {
	if p == "" || runes(p) > maxPattern {
		return nil, fmt.Errorf("a pattern of 1 to %d characters", maxPattern)
	}
	re, err := syntax.Parse(p, syntax.Perl)
	if err != nil {
		return nil, fmt.Errorf("not a valid pattern (RE2 syntax)")
	}
	prog, err := syntax.Compile(re.Simplify())
	if err != nil || len(prog.Inst) > maxProgram {
		return nil, fmt.Errorf("too complex")
	}
	if ignoreCase {
		p = "(?i)" + p
	}
	return regexp.Compile(p)
}

// replacer is one compiled replacement rule, or a lookup table (to by
// the matched text, in one pass).
type replacer struct {
	re      *regexp.Regexp
	to      string
	literal bool
	first   bool
	table   map[string]string
	fold    bool
}

// maxCellBytes stops a replacement as soon as its result is past what a
// cell keeps (it is then cut to maxCellRunes).
const maxCellBytes = 4 * maxCellRunes

// apply replaces the matches, building the result itself so it never
// grows past maxCellBytes (no pattern matches the empty text, so each
// match consumes at least one byte).
func (x replacer) apply(s string) string {
	n := -1
	if x.first {
		n = 1
	}
	ms := x.re.FindAllStringSubmatchIndex(s, n)
	if ms == nil {
		return s
	}
	var b []byte
	last := 0
	for _, m := range ms {
		b = append(b, s[last:m[0]]...)
		switch {
		case x.table != nil:
			k := s[m[0]:m[1]]
			if x.fold {
				k = strings.ToLower(k)
			}
			b = append(b, x.table[k]...)
		case x.literal:
			b = append(b, x.to...)
		default:
			b = x.re.ExpandString(b, x.to, s, m)
		}
		last = m[1]
		if len(b) > maxCellBytes {
			return cut(string(b), maxCellRunes)
		}
	}
	return string(append(b, s[last:]...))
}

// lookupReplacer replaces every "from" of a table with its "to" in one
// pass, the longest first: a result is never replaced again (a -> b,
// b -> c turns a into b).
func lookupReplacer(path string, ps []Pair, ignoreCase bool) (replacer, error) {
	table := map[string]string{}
	var froms []string
	for _, p := range ps {
		if p.From == "" {
			continue
		}
		k := p.From
		if ignoreCase {
			k = strings.ToLower(k)
		}
		if _, ok := table[k]; ok {
			continue // the first pair wins
		}
		table[k] = p.To
		froms = append(froms, regexp.QuoteMeta(p.From))
	}
	if len(froms) == 0 {
		return replacer{}, recipeError(path+".pairs", "1 to %d pairs with a from", maxPairs)
	}
	sort.SliceStable(froms, func(i, j int) bool { return len(froms[i]) > len(froms[j]) })
	pat := strings.Join(froms, "|")
	if ignoreCase {
		pat = "(?i)" + pat
	}
	re, err := regexp.Compile(pat)
	if err != nil {
		return replacer{}, recipeError(path+".pairs", "%v", err)
	}
	return replacer{re: re, table: table, fold: ignoreCase}, nil
}

func compileRules(path string, rules []ReplaceRule) ([]replacer, error) {
	if len(rules) == 0 || len(rules) > maxRules {
		return nil, recipeError(path+".rules", "1 to %d rules", maxRules)
	}
	out := make([]replacer, 0, len(rules))
	for i, x := range rules {
		p := fmt.Sprintf("%s.rules[%d]", path, i)
		if x.From == "" || runes(x.From) > maxParamRunes || runes(x.To) > maxParamRunes {
			return nil, recipeError(p, "from: 1 to %d characters, to: at most %d", maxParamRunes, maxParamRunes)
		}
		pat := x.From
		if !x.Regex {
			pat = regexp.QuoteMeta(x.From)
		}
		var re *regexp.Regexp
		var err error
		if x.Regex {
			re, err = compileRegex(pat, x.IgnoreCase)
			if err == nil && re.MatchString("") {
				err = fmt.Errorf("a pattern that matches the empty text")
			}
		} else {
			if x.IgnoreCase {
				pat = "(?i)" + pat
			}
			re, err = regexp.Compile(pat)
		}
		if err != nil {
			return nil, recipeError(p+".from", "%v", err)
		}
		out = append(out, replacer{re: re, to: x.To, literal: !x.Regex, first: x.First})
	}
	return out, nil
}

// pairsOf reads a table's pairs and its pasted CSV (two columns, comma or
// semicolon separated; a "from,to" header is skipped).
func pairsOf(path string, o Op) ([]Pair, error) {
	out := slices.Clone(o.Pairs)
	if o.CSV != "" {
		rd := csv.NewReader(strings.NewReader(o.CSV))
		first, _, _ := strings.Cut(o.CSV, "\n")
		if strings.Contains(first, ";") && !strings.Contains(first, ",") {
			rd.Comma = ';'
		}
		rd.FieldsPerRecord = 2
		recs, err := rd.ReadAll()
		if err != nil {
			return nil, recipeError(path+".csv", "two columns per line (from, to)")
		}
		for i, rec := range recs {
			if i == 0 && strings.EqualFold(strings.TrimSpace(rec[0]), "from") && strings.EqualFold(strings.TrimSpace(rec[1]), "to") {
				continue
			}
			out = append(out, Pair{From: rec[0], To: rec[1]})
		}
	}
	if len(out) == 0 || len(out) > maxPairs {
		return nil, recipeError(path+".pairs", "1 to %d pairs", maxPairs)
	}
	for i, p := range out {
		if runes(p.From) > maxParamRunes || runes(p.To) > maxParamRunes {
			return nil, recipeError(fmt.Sprintf("%s.pairs[%d]", path, i), "at most %d characters", maxParamRunes)
		}
	}
	return out, nil
}

func foldKey(ignoreCase bool, s string) string {
	s = strings.TrimSpace(s)
	if ignoreCase {
		return strings.ToLower(s)
	}
	return s
}

var trueTokens = []string{"true", "yes", "y", "1", "oui", "vrai", "نعم"}
var falseTokens = []string{"false", "no", "n", "0", "non", "faux", "لا"}

// boolOf reads a yes/no value.
func boolOf(s string) (bool, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if slices.Contains(trueTokens, s) {
		return true, true
	}
	if slices.Contains(falseTokens, s) {
		return false, true
	}
	return false, false
}

// colInfo is what compiling an op knows of its column and the table.
type colInfo struct {
	id    string
	ident bool
	has   func(id string) bool
}

// compileOp checks one step and returns its function. path names it in a
// 400 invalid_recipe.
func compileOp(path string, o Op, ci colInfo) (opFn, error) {
	if runes(o.Char) > maxParamRunes || runes(o.Value) > maxParamRunes || runes(o.Label) > maxParamRunes ||
		runes(o.True) > maxParamRunes || runes(o.False) > maxParamRunes || len(o.Labels) > maxBinEdges {
		return nil, recipeError(path, "a parameter is too long")
	}
	switch o.Op {
	case "trim":
		return textOp(strings.TrimSpace), nil
	case "collapse_whitespace":
		return textOp(func(s string) string { return strings.Join(strings.Fields(s), " ") }), nil
	case "upper":
		return textOp(strings.ToUpper), nil
	case "lower":
		return textOp(strings.ToLower), nil
	case "title":
		return textOp(titleCase), nil
	case "remove_accents":
		return textOp(removeAccents), nil
	case "remove_punctuation":
		return textOp(dropRunes(unicode.IsPunct)), nil
	case "remove_digits":
		return textOp(dropRunes(unicode.IsDigit)), nil
	case "truncate":
		if o.Length < 0 || o.Length > maxCellRunes {
			return nil, recipeError(path+".length", "0 to %d", maxCellRunes)
		}
		return textOp(func(s string) string { return cut(s, o.Length) }), nil
	case "pad":
		ch := o.Char
		if ch == "" {
			ch = " "
		}
		if o.Length < 1 || o.Length > maxPadLength || runes(ch) != 1 || (o.Side != "" && o.Side != "left" && o.Side != "right") {
			return nil, recipeError(path, "length 1 to %d, one char, side left or right", maxPadLength)
		}
		return textOp(func(s string) string {
			n := o.Length - runes(s)
			if n <= 0 {
				return s
			}
			if o.Side == "right" {
				return s + strings.Repeat(ch, n)
			}
			return strings.Repeat(ch, n) + s
		}), nil
	case "regex_extract":
		re, err := compileRegex(o.Pattern, o.IgnoreCase)
		if err != nil {
			return nil, recipeError(path+".pattern", "%v", err)
		}
		if o.Group < 0 || o.Group > re.NumSubexp() {
			return nil, recipeError(path+".group", "0 to %d", re.NumSubexp())
		}
		return func(r *runner, _ *table, c *xcol) (int, error) {
			return mapText(r, c, func(s string) (string, bool) {
				m := re.FindStringSubmatchIndex(s)
				if m == nil || m[2*o.Group] < 0 {
					return "", true
				}
				return s[m[2*o.Group]:m[2*o.Group+1]], false
			}), nil
		}, nil
	case "replace":
		rs, err := compileRules(path, o.Rules)
		if err != nil {
			return nil, err
		}
		return replaceOp(rs), nil
	case "lookup":
		ps, err := pairsOf(path, o)
		if err != nil {
			return nil, err
		}
		x, err := lookupReplacer(path, ps, o.IgnoreCase)
		if err != nil {
			return nil, err
		}
		return replaceOp([]replacer{x}), nil

	case "round":
		if o.Decimals < 0 || o.Decimals > 10 {
			return nil, recipeError(path+".decimals", "0 to 10")
		}
		p := math.Pow(10, float64(o.Decimals))
		return numOp(func(v float64) (string, bool) {
			return strconv.FormatFloat(math.Round(v*p)/p, 'f', o.Decimals, 64), false
		}), nil
	case "floor":
		return numOp(func(v float64) (string, bool) { return formatNum(math.Floor(v)), false }), nil
	case "ceil":
		return numOp(func(v float64) (string, bool) { return formatNum(math.Ceil(v)), false }), nil
	case "abs":
		return numOp(func(v float64) (string, bool) { return formatNum(math.Abs(v)), false }), nil
	case "clamp":
		if (o.Min == nil && o.Max == nil) || (o.Min != nil && o.Max != nil && *o.Min > *o.Max) {
			return nil, recipeError(path, "min or max, min at most max")
		}
		return numOp(func(v float64) (string, bool) {
			if o.Min != nil && v < *o.Min {
				v = *o.Min
			}
			if o.Max != nil && v > *o.Max {
				v = *o.Max
			}
			return formatNum(v), false
		}), nil
	case "unit":
		m, a := 1.0, 0.0
		if o.Multiply != nil {
			m = *o.Multiply
		}
		if o.Add != nil {
			a = *o.Add
		}
		return numOp(func(v float64) (string, bool) { return formatNum(v*m + a), false }), nil
	case "scale":
		if o.Method != "minmax" && o.Method != "zscore" {
			return nil, recipeError(path+".method", "minmax or zscore")
		}
		return scaleOp(o.Method), nil
	case "bin":
		return compileBin(path, o)
	case "to_number":
		if o.Decimal != "" && o.Decimal != "dot" && o.Decimal != "comma" {
			return nil, recipeError(path+".decimal", "dot or comma")
		}
		comma := o.Decimal == "comma"
		return func(r *runner, _ *table, c *xcol) (int, error) {
			return mapText(r, c, func(s string) (string, bool) {
				s = strings.Map(func(r rune) rune {
					if unicode.IsSpace(r) || r == ' ' || r == ' ' || r == '\'' {
						return -1
					}
					return r
				}, s)
				if comma {
					s = strings.ReplaceAll(s, ".", "")
					s = strings.Replace(s, ",", ".", 1)
				} else {
					s = strings.ReplaceAll(s, ",", "")
				}
				v, ok := parseNum(s)
				if !ok {
					return "", true
				}
				return formatNum(v), false
			}), nil
		}, nil

	case "label_encode":
		return func(r *runner, _ *table, c *xcol) (int, error) {
			// A list (a multiple choice, a ranking) is encoded as its joined
			// text: one code per combination, not per option.
			lists := false
			for i, x := range c.cells {
				if x.list != nil {
					c.cells[i], lists = val(x.text(r.sep)), true
				}
			}
			cats := c.cats
			if lists {
				c.cats = nil
			}
			codes := map[string]int{}
			for _, k := range categories(r, c) {
				codes[k] = len(codes)
			}
			c.cats = cats
			return mapText(r, c, func(s string) (string, bool) { return strconv.Itoa(codes[s]), false }), nil
		}, nil
	case "ordinal":
		ps, err := pairsOf(path, o)
		if err != nil {
			return nil, err
		}
		m := map[string]string{}
		for i, p := range ps {
			v, ok := parseNum(p.To)
			if !ok {
				return nil, recipeError(fmt.Sprintf("%s.pairs[%d].to", path, i), "a number")
			}
			m[foldKey(o.IgnoreCase, p.From)] = formatNum(v)
		}
		return func(r *runner, _ *table, c *xcol) (int, error) {
			return mapText(r, c, func(s string) (string, bool) {
				v, ok := m[foldKey(o.IgnoreCase, s)]
				return v, !ok
			}), nil
		}, nil
	case "map":
		ps, err := pairsOf(path, o)
		if err != nil {
			return nil, err
		}
		if o.Default != "" && o.Default != "keep" && o.Default != "blank" && o.Default != "value" {
			return nil, recipeError(path+".default", "keep, blank or value")
		}
		m := map[string]string{}
		for _, p := range ps {
			m[foldKey(o.IgnoreCase, p.From)] = p.To
		}
		return func(r *runner, _ *table, c *xcol) (int, error) {
			return mapText(r, c, func(s string) (string, bool) {
				if v, ok := m[foldKey(o.IgnoreCase, s)]; ok {
					return v, false
				}
				switch o.Default {
				case "blank":
					return "", true
				case "value":
					return o.Value, false
				}
				return s, false
			}), nil
		}, nil
	case "group_rare":
		if o.MinCount < 2 || o.MinCount > MaxClassResponses+MaxPublicCap {
			return nil, recipeError(path+".min_count", "at least 2")
		}
		label := o.Label
		if label == "" {
			label = "other"
		}
		return func(r *runner, _ *table, c *xcol) (int, error) {
			n := map[string]int{}
			for _, x := range c.cells {
				if !x.null {
					n[x.text(r.sep)]++
				}
			}
			return mapText(r, c, func(s string) (string, bool) {
				if n[s] < o.MinCount {
					return label, false
				}
				return s, false
			}), nil
		}, nil

	case "parse_date":
		p, err := compileDatePattern(o.Format)
		if err != nil {
			return nil, recipeError(path+".format", "%v", err)
		}
		return func(r *runner, _ *table, c *xcol) (int, error) {
			return mapText(r, c, func(s string) (string, bool) {
				t, ok := p.parse(s, r.loc)
				if !ok {
					return "", true
				}
				return isoValue{t, p.time, false}.iso(), false
			}), nil
		}, nil
	case "format_date":
		p, err := compileDatePattern(o.Format)
		if err != nil {
			return nil, recipeError(path+".format", "%v", err)
		}
		return func(r *runner, _ *table, c *xcol) (int, error) {
			return mapText(r, c, func(s string) (string, bool) {
				v, ok := parseISO(s, r.loc)
				if !ok {
					return s, false
				}
				return p.format(v.t), false
			}), nil
		}, nil
	case "extract":
		parts := []string{"year", "month", "day", "weekday", "hour", "minute"}
		if !slices.Contains(parts, o.Part) {
			return nil, recipeError(path+".part", "one of %s", strings.Join(parts, ", "))
		}
		return func(r *runner, _ *table, c *xcol) (int, error) {
			return mapText(r, c, func(s string) (string, bool) {
				v, ok := parseISO(s, r.loc)
				if !ok {
					return "", true
				}
				t := v.t
				n := map[string]int{"year": t.Year(), "month": int(t.Month()), "day": t.Day(), "hour": t.Hour(), "minute": t.Minute(),
					"weekday": (int(t.Weekday())+6)%7 + 1}[o.Part]
				return strconv.Itoa(n), false
			}), nil
		}, nil
	case "diff":
		return compileDiff(path, o, ci)

	case "bool_map":
		if o.True == "" && o.False == "" {
			return nil, recipeError(path, "true or false")
		}
		return func(r *runner, _ *table, c *xcol) (int, error) {
			return mapText(r, c, func(s string) (string, bool) {
				b, ok := boolOf(s)
				switch {
				case !ok:
					return s, false
				case b:
					return o.True, false
				default:
					return o.False, false
				}
			}), nil
		}, nil

	case "anonymize":
		if !ci.ident {
			return nil, recipeError(path, "anonymize applies to the identity columns only")
		}
		if o.Mode != "pseudonym" && o.Mode != "drop" {
			return nil, recipeError(path+".mode", "pseudonym or drop")
		}
		return func(r *runner, t *table, c *xcol) (int, error) {
			n := 0
			for i := range c.cells {
				m := t.members[i]
				if o.Mode == "drop" || m == nil {
					if !c.cells[i].null {
						n++
					}
					c.cells[i] = nullCell
					continue
				}
				c.cells[i] = val(pseudonym(r.salt, *m))
				n++
			}
			return n, nil
		}, nil
	}
	return nil, recipeError(path+".op", "unknown operation %q", cut(o.Op, 40))
}

// pseudonym is a stable name for a member within one export: the salt is
// random per export, so two exports cannot be joined by it.
func pseudonym(salt []byte, m uuid.UUID) string {
	h := hmac.New(sha256.New, salt)
	h.Write(m[:])
	return "P-" + hex.EncodeToString(h.Sum(nil))[:10]
}

func replaceOp(rs []replacer) opFn {
	return func(r *runner, _ *table, c *xcol) (int, error) {
		return mapText(r, c, func(s string) (string, bool) {
			for _, x := range rs {
				s = x.apply(s)
			}
			return s, false
		}), nil
	}
}

// numOp makes an op of a number function; a cell that is not a number is
// left as it is and counted as skipped.
func numOp(f func(float64) (string, bool)) opFn {
	return func(r *runner, _ *table, c *xcol) (int, error) {
		n, skipped := mapNum(r, c, f)
		r.note(c.id, "skipped", skipped)
		return n, nil
	}
}

func scaleOp(method string) opFn {
	return func(r *runner, t *table, c *xcol) (int, error) {
		vs := numbers(r, c)
		if len(vs) == 0 {
			return 0, nil
		}
		lo, hi, sum := vs[0], vs[0], 0.0
		for _, v := range vs {
			lo, hi, sum = min(lo, v), max(hi, v), sum+v
		}
		mean := sum / float64(len(vs))
		sd := 0.0
		for _, v := range vs {
			sd += (v - mean) * (v - mean)
		}
		sd = math.Sqrt(sd / float64(len(vs)))
		return numOp(func(v float64) (string, bool) {
			switch {
			case method == "minmax" && hi > lo:
				return formatNum((v - lo) / (hi - lo)), false
			case method == "zscore" && sd > 0:
				return formatNum((v - mean) / sd), false
			}
			return "0", false
		})(r, t, c)
	}
}

func compileBin(path string, o Op) (opFn, error) {
	if (len(o.Edges) == 0) == (o.Bins == 0) {
		return nil, recipeError(path, "edges or bins")
	}
	if len(o.Edges) > 0 {
		if len(o.Edges) < 2 || len(o.Edges) > maxBinEdges {
			return nil, recipeError(path+".edges", "2 to %d edges", maxBinEdges)
		}
		for i := 1; i < len(o.Edges); i++ {
			if o.Edges[i] <= o.Edges[i-1] {
				return nil, recipeError(path+".edges", "strictly increasing")
			}
		}
		if len(o.Labels) > 0 && len(o.Labels) != len(o.Edges)-1 {
			return nil, recipeError(path+".labels", "one label per range (%d)", len(o.Edges)-1)
		}
	} else if o.Bins < 1 || o.Bins > maxBinEdges-1 {
		return nil, recipeError(path+".bins", "1 to %d", maxBinEdges-1)
	} else if len(o.Labels) > 0 && len(o.Labels) != o.Bins {
		return nil, recipeError(path+".labels", "one label per range (%d)", o.Bins)
	}
	return func(r *runner, t *table, c *xcol) (int, error) {
		edges := o.Edges
		if o.Bins > 0 {
			vs := numbers(r, c)
			if len(vs) == 0 {
				return 0, nil
			}
			lo, hi := slices.Min(vs), slices.Max(vs)
			if hi == lo {
				hi = lo + 1
			}
			edges = make([]float64, o.Bins+1)
			for i := range edges {
				edges[i] = lo + (hi-lo)*float64(i)/float64(o.Bins)
			}
			edges[o.Bins] = hi
		}
		last := len(edges) - 1
		return numOp(func(v float64) (string, bool) {
			if v < edges[0] || v > edges[last] {
				return "", true
			}
			i := sort.SearchFloat64s(edges, v)
			if i < len(edges) && edges[i] == v {
				i++ // [a, b): an edge opens the next range
			}
			i = min(max(i-1, 0), last-1)
			if len(o.Labels) > 0 {
				return o.Labels[i], false
			}
			closing := ")"
			if i == last-1 {
				closing = "]"
			}
			return "[" + formatNum(edges[i]) + ", " + formatNum(edges[i+1]) + closing, false
		})(r, t, c)
	}, nil
}

func compileDiff(path string, o Op, ci colInfo) (opFn, error) {
	units := map[string]float64{"days": 24, "hours": 1, "minutes": 1.0 / 60}
	per, ok := units[o.Unit]
	if !ok {
		return nil, recipeError(path+".unit", "days, hours or minutes")
	}
	if (o.Column == "") == (o.Date == "") {
		return nil, recipeError(path, "column or date")
	}
	if o.Column != "" && (ci.has == nil || !ci.has(o.Column)) {
		return nil, httpx.BadRequest("unknown_column", path+".column: no column "+cut(o.Column, 100))
	}
	if o.Date != "" {
		if _, ok := parseISO(o.Date, time.UTC); !ok {
			return nil, recipeError(path+".date", "an ISO date (YYYY-MM-DD) or date-time")
		}
	}
	return func(r *runner, _ *table, c *xcol) (int, error) {
		var fixed *isoValue
		if o.Date != "" {
			v, _ := parseISO(o.Date, r.loc)
			fixed = &v
		}
		other := r.base[o.Column]
		n := 0
		for i := range c.cells {
			x := &c.cells[i]
			if x.null {
				continue
			}
			a, ok := parseISO(x.text(r.sep), r.loc)
			var b isoValue
			switch {
			case !ok:
			case fixed != nil:
				b = *fixed
			case i < len(other) && !other[i].null:
				b, ok = parseISO(other[i].text(r.sep), r.loc)
			default:
				ok = false
			}
			n++
			if !ok {
				*x = nullCell
				continue
			}
			*x = val(formatNum(math.Round(a.t.Sub(b.t).Hours()/per*1e6) / 1e6))
		}
		return n, nil
	}, nil
}

// categories lists a column's values: the declared ones in the form's
// order, then the others sorted.
func categories(r *runner, c *xcol) []string {
	seen := map[string]bool{}
	var out, extra []string
	for _, k := range c.cats {
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	for _, x := range c.cells {
		if x.null {
			continue
		}
		vs := x.list
		if vs == nil {
			vs = []string{x.v}
		}
		for _, v := range vs {
			if !seen[v] {
				seen[v] = true
				extra = append(extra, v)
			}
		}
	}
	slices.Sort(extra)
	return append(out, extra...)
}

// ---- Missing data, output type, one-hot ----

// missingMask marks a column's missing cells.
func missingMask(r *runner, c *xcol, m *MissingRule) []bool {
	mask := make([]bool, len(c.cells))
	exact := m != nil && m.Empty == "exact"
	var tokens []string
	if m != nil {
		for _, t := range m.Tokens {
			tokens = append(tokens, strings.ToLower(strings.TrimSpace(t)))
		}
	}
	for i, x := range c.cells {
		switch {
		case x.null, x.list != nil && len(x.list) == 0:
			mask[i] = true
		case x.list != nil:
		default:
			s := x.v
			if s == "" || (!exact && strings.TrimSpace(s) == "") {
				mask[i] = true
			} else if len(tokens) > 0 && slices.Contains(tokens, strings.ToLower(strings.TrimSpace(s))) {
				mask[i] = true
			}
		}
	}
	return mask
}

// convert writes a column's non-missing cells in its output type; a value
// that does not convert becomes missing (counted).
func convert(r *runner, c *xcol, mask []bool, pat *datePattern, zone *time.Location) {
	invalid := 0
	for i := range c.cells {
		if mask[i] {
			continue
		}
		x := &c.cells[i]
		s := x.text(r.sep)
		ok := true
		switch c.typ {
		case outText:
			*x = val(s)
		case outInteger, outDecimal:
			v, good := parseNum(s)
			switch {
			case !good, c.typ == outInteger && v != math.Trunc(v):
				ok = false
			case c.typ == outInteger:
				*x = val(strconv.FormatFloat(v, 'f', 0, 64))
			default:
				*x = val(formatNum(v))
			}
		case outBoolean:
			b, good := boolOf(s)
			ok = good
			*x = val(strconv.FormatBool(b))
		case outDate:
			v, good := parseISO(s, r.loc)
			ok = good
			if good {
				if v.instant && zone != nil {
					v.t = v.t.In(zone)
				}
				if pat != nil {
					*x = val(pat.format(v.t))
				} else {
					*x = val(v.iso())
				}
			}
		}
		if !ok {
			*x = nullCell
			mask[i] = true
			invalid++
		}
	}
	r.note(c.id, "invalid_"+c.typ, invalid)
}

// fillMissing applies a missing rule to the masked cells; drop marks the
// rows to drop. It returns the flag column, if asked.
func fillMissing(r *runner, t *table, c *xcol, m *MissingRule, mask []bool, drop []bool) (*xcol, error) {
	missing := 0
	for _, b := range mask {
		if b {
			missing++
		}
	}
	r.note(c.id, "missing", missing)
	var flag *xcol
	if m != nil && m.Flag {
		flag = &xcol{id: c.id + "_is_missing", name: c.name + "_is_missing", label: c.label, kind: kindNumber, typ: outInteger,
			include: c.include, steps: []string{"missing_flag"}, cells: make([]cell, len(mask))}
		for i, b := range mask {
			flag.cells[i] = val(map[bool]string{true: "1", false: "0"}[b])
		}
	}
	action := ""
	if m != nil {
		action = m.Action
	}
	set := func(v string) int {
		n := 0
		for i, b := range mask {
			if b {
				c.cells[i] = val(v)
				n++
			}
		}
		return n
	}
	filled := 0
	switch action {
	case "", "blank":
		for i, b := range mask {
			if b {
				c.cells[i] = nullCell
			}
		}
	case "placeholder":
		filled = set(m.Value)
	case "mean", "median", "min", "max":
		var vs []float64
		for i, x := range c.cells {
			if !mask[i] {
				if v, ok := parseNum(x.text(r.sep)); ok {
					vs = append(vs, v)
				}
			}
		}
		if len(vs) > 0 {
			var v float64
			switch action {
			case "mean":
				for _, x := range vs {
					v += x
				}
				v /= float64(len(vs))
			case "median":
				slices.Sort(vs)
				h := len(vs) / 2
				v = vs[h]
				if len(vs)%2 == 0 {
					v = (vs[h-1] + vs[h]) / 2
				}
			case "min":
				v = slices.Min(vs)
			case "max":
				v = slices.Max(vs)
			}
			if c.typ == outInteger {
				v = math.Round(v)
			}
			filled = set(formatNum(v))
		}
	case "mode":
		n := map[string]int{}
		best, bestN := "", 0
		for i, x := range c.cells {
			if !mask[i] {
				n[x.text(r.sep)]++
			}
		}
		for k, v := range n {
			if v > bestN || (v == bestN && k < best) {
				best, bestN = k, v
			}
		}
		if bestN > 0 {
			filled = set(best)
		}
	case "ffill", "bfill":
		idx := make([]int, len(mask))
		for i := range idx {
			idx[i] = i
		}
		if m.OrderBy != "" {
			oc := t.col(m.OrderBy)
			if oc == nil {
				return nil, httpx.BadRequest("unknown_column", "missing.order_by: no column "+cut(m.OrderBy, 100))
			}
			sort.SliceStable(idx, func(a, b int) bool { return compareCells(r, oc.cells[idx[a]], oc.cells[idx[b]]) < 0 })
		}
		if action == "bfill" {
			slices.Reverse(idx)
		}
		var last *cell
		for _, i := range idx {
			if !mask[i] {
				x := c.cells[i]
				last = &x
				continue
			}
			if last != nil {
				c.cells[i] = *last
				filled++
			} else {
				c.cells[i] = nullCell
			}
		}
	case "drop_row":
		for i, b := range mask {
			if b {
				drop[i] = true
				c.cells[i] = nullCell
			}
		}
	}
	r.note(c.id, "filled", filled)
	return flag, nil
}

// The default names of one-hot's "other" bucket and missing column: a
// leading "_" keeps them apart from a choice's "other" value.
const (
	oneHotOther   = "_other"
	oneHotMissing = "_missing"
)

// oneHot expands a column into its categories' 0/1 columns. budget is
// asked for the new columns before any is made.
func oneHot(r *runner, c *xcol, o *OneHot, budget func(n int) error) ([]*xcol, error) {
	sep := "_"
	if o.Separator != nil {
		sep = *o.Separator
	}
	prefix := o.Prefix
	if prefix == "" {
		prefix = c.name
	}
	other := o.OtherLabel
	if other == "" {
		other = oneHotOther
	}
	valuesOf := func(x cell) []string {
		if x.null {
			return nil
		}
		if x.list != nil {
			return x.list
		}
		return []string{x.v}
	}
	count := map[string]int{}
	for _, x := range c.cells {
		for _, v := range valuesOf(x) {
			count[v]++
		}
	}
	cats := categories(r, c)
	bucket := map[string]string{} // a category to its column's category
	var kept []string
	rare := false
	for _, k := range cats {
		if o.MinCount > 0 && count[k] < o.MinCount {
			bucket[k] = "\x00other"
			rare = true
			continue
		}
		bucket[k] = k
		kept = append(kept, k)
	}
	if rare {
		kept = append(kept, "\x00other")
	}
	if o.DropFirst && len(kept) > 0 {
		kept = kept[1:]
	}
	for _, k := range kept {
		if (rare && k == other) || (o.MissingColumn && k == oneHotMissing) {
			return nil, recipeError("columns."+cut(c.id, 100)+".onehot", "the category %q has the name of the other or missing column: set other_label", cut(k, 100))
		}
	}
	n := len(kept)
	if o.MissingColumn {
		n++
	}
	if err := budget(n); err != nil {
		return nil, err
	}
	out := make([]*xcol, 0, n)
	at := map[string]*xcol{}
	for _, k := range kept {
		name := k
		if k == "\x00other" {
			name = other
		}
		nc := &xcol{id: c.id + "=" + name, name: prefix + sep + name, label: c.label, kind: kindNumber, typ: outInteger, include: c.include,
			steps: append(slices.Clone(c.steps), "onehot"), cells: make([]cell, len(c.cells))}
		at[k] = nc
		out = append(out, nc)
	}
	var miss *xcol
	if o.MissingColumn {
		miss = &xcol{id: c.id + "=" + oneHotMissing, name: prefix + sep + oneHotMissing, label: c.label, kind: kindNumber, typ: outInteger, include: c.include,
			steps: append(slices.Clone(c.steps), "onehot"), cells: make([]cell, len(c.cells))}
		out = append(out, miss)
	}
	for i, x := range c.cells {
		for _, nc := range out {
			nc.cells[i] = val("0")
		}
		vs := valuesOf(x)
		if len(vs) == 0 && miss != nil {
			miss.cells[i] = val("1")
		}
		for _, v := range vs {
			if nc := at[bucket[v]]; nc != nil {
				nc.cells[i] = val("1")
			}
		}
	}
	return out, nil
}

// ---- Rows ----

// compareCells orders two cells: numbers as numbers when both are, else
// texts; nulls last.
func compareCells(r *runner, a, b cell) int {
	switch {
	case a.null && b.null:
		return 0
	case a.null:
		return 1
	case b.null:
		return -1
	}
	as, bs := a.text(r.sep), b.text(r.sep)
	if x, ok := parseNum(as); ok {
		if y, ok := parseNum(bs); ok {
			switch {
			case x < y:
				return -1
			case x > y:
				return 1
			}
			return 0
		}
	}
	return strings.Compare(as, bs)
}

func checkRowOps(ops []RowOp) error {
	if len(ops) > maxRowOps {
		return recipeError("rows", "at most %d operations", maxRowOps)
	}
	for i, o := range ops {
		p := fmt.Sprintf("rows[%d]", i)
		switch o.Op {
		case "dedupe":
			if o.Keep != "" && o.Keep != "first" && o.Keep != "last" {
				return recipeError(p+".keep", "first or last")
			}
		case "filter":
			if len(o.Conditions) == 0 || len(o.Conditions) > maxConditions {
				return recipeError(p+".conditions", "1 to %d conditions", maxConditions)
			}
			if o.Combine != "" && o.Combine != "and" && o.Combine != "or" {
				return recipeError(p+".combine", "and or or")
			}
			for j, c := range o.Conditions {
				if !slices.Contains([]string{"eq", "ne", "lt", "lte", "gt", "gte", "contains", "not_contains", "empty", "not_empty"}, c.Op) {
					return recipeError(fmt.Sprintf("%s.conditions[%d].op", p, j), "eq, ne, lt, lte, gt, gte, contains, not_contains, empty or not_empty")
				}
				if runes(c.Value) > maxParamRunes {
					return recipeError(fmt.Sprintf("%s.conditions[%d].value", p, j), "at most %d characters", maxParamRunes)
				}
			}
		case "sort":
			if len(o.By) == 0 || len(o.By) > maxSortKeys {
				return recipeError(p+".by", "1 to %d columns", maxSortKeys)
			}
		case "sample":
			if o.N < 1 || o.N > MaxClassResponses+MaxPublicCap {
				return recipeError(p+".n", "at least 1")
			}
		default:
			return recipeError(p+".op", "dedupe, filter, sort or sample")
		}
	}
	return nil
}

// runRowOps runs the row operations on the table.
func runRowOps(r *runner, t *table, ops []RowOp) error {
	col := func(path, id string) (*xcol, error) {
		c := t.col(id)
		if c == nil {
			return nil, httpx.BadRequest("unknown_column", path+": no column "+cut(id, 100))
		}
		return c, nil
	}
	for i, o := range ops {
		if err := r.check(); err != nil {
			return err
		}
		p := fmt.Sprintf("rows[%d]", i)
		before := t.n
		switch o.Op {
		case "dedupe":
			cols := t.cols
			if len(o.Columns) > 0 {
				cols = nil
				for j, id := range o.Columns {
					c, err := col(fmt.Sprintf("%s.columns[%d]", p, j), id)
					if err != nil {
						return err
					}
					cols = append(cols, c)
				}
			}
			key := func(i int) string {
				var b strings.Builder
				for _, c := range cols {
					x := c.cells[i]
					if x.null {
						b.WriteString("\x00n")
					} else {
						b.WriteString("\x00v" + x.text(r.sep))
					}
				}
				return b.String()
			}
			keep := make([]bool, t.n)
			seen := map[string]bool{}
			if o.Keep == "last" {
				for i := t.n - 1; i >= 0; i-- {
					k := key(i)
					keep[i] = !seen[k]
					seen[k] = true
				}
			} else {
				for i := range t.n {
					k := key(i)
					keep[i] = !seen[k]
					seen[k] = true
				}
			}
			t.keep(keep)
		case "filter":
			type cond struct {
				c *xcol
				RowCondition
			}
			var cs []cond
			for j, x := range o.Conditions {
				c, err := col(fmt.Sprintf("%s.conditions[%d].column", p, j), x.Column)
				if err != nil {
					return err
				}
				cs = append(cs, cond{c, x})
			}
			keep := make([]bool, t.n)
			for i := range t.n {
				any, all := false, true
				for _, x := range cs {
					ok := rowCondition(r, x.c.cells[i], x.RowCondition)
					any, all = any || ok, all && ok
				}
				keep[i] = all
				if o.Combine == "or" {
					keep[i] = any
				}
			}
			t.keep(keep)
		case "sort":
			var keys []*xcol
			for j, k := range o.By {
				c, err := col(fmt.Sprintf("%s.by[%d].column", p, j), k.Column)
				if err != nil {
					return err
				}
				keys = append(keys, c)
			}
			idx := make([]int, t.n)
			for i := range idx {
				idx[i] = i
			}
			sort.SliceStable(idx, func(a, b int) bool {
				for j, c := range keys {
					x, y := c.cells[idx[a]], c.cells[idx[b]]
					cmp := compareCells(r, x, y)
					if o.By[j].Desc && !x.null && !y.null {
						cmp = -cmp
					}
					if cmp != 0 {
						return cmp < 0
					}
				}
				return false
			})
			t.order(idx)
		case "sample":
			keep := make([]bool, t.n)
			for i := range min(o.N, t.n) {
				keep[i] = true
			}
			t.keep(keep)
		}
		r.note("", p+":"+o.Op, before-t.n)
	}
	return nil
}

func rowCondition(r *runner, x cell, c RowCondition) bool {
	empty := x.null || (x.list != nil && len(x.list) == 0) || strings.TrimSpace(x.text(r.sep)) == ""
	switch c.Op {
	case "empty":
		return empty
	case "not_empty":
		return !empty
	}
	if x.null {
		return false
	}
	s := x.text(r.sep)
	switch c.Op {
	case "contains", "not_contains":
		has := strings.Contains(strings.ToLower(s), strings.ToLower(c.Value))
		return has == (c.Op == "contains")
	}
	cmp := compareCells(r, x, val(c.Value))
	switch c.Op {
	case "eq":
		return cmp == 0
	case "ne":
		return cmp != 0
	case "lt":
		return cmp < 0
	case "lte":
		return cmp <= 0
	case "gt":
		return cmp > 0
	case "gte":
		return cmp >= 0
	}
	return false
}
