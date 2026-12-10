package surveys

// The form: pages, questions, options and rules, as the professor writes
// them (FormInput) and as they are stored and served (Form). check turns an
// input into a compiled form, the one the answer engine (validate.go) runs.

import (
	"encoding/json"
	"fmt"
	"math/big"
	"regexp"
	"regexp/syntax"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

// The question types (docs/specs/surveys.md §3).
const (
	ShortText      = "short_text"
	LongText       = "long_text"
	Number         = "number"
	Email          = "email"
	URL            = "url"
	Phone          = "phone"
	Date           = "date"
	Time           = "time"
	DateTime       = "datetime"
	SingleChoice   = "single_choice"
	MultipleChoice = "multiple_choice"
	YesNo          = "yes_no"
	Rating         = "rating"
	Likert         = "likert"
	Ranking        = "ranking"
	Slider         = "slider"
	Statement      = "statement"
)

var types = []string{ShortText, LongText, Number, Email, URL, Phone, Date, Time, DateTime, SingleChoice, MultipleChoice, YesNo,
	Rating, Likert, Ranking, Slider, Statement}

// The form's bounds.
const (
	MaxPages     = 20
	MaxQuestions = 200
	MaxOptions   = 100  // per question (and rows per grid)
	MaxFormItems = 5000 // options and rows of a whole survey
	// MaxText is the hard cap of a text answer.
	MaxText       = 10000
	maxShortText  = 1000
	maxLabel      = 10000
	maxHelp       = 2000
	maxPlaceholer = 200
	maxDefault    = 1000
	maxOptionText = 500
	maxPageTitle  = 200
	maxPageDesc   = 5000
	maxPattern    = 200
	// maxProgram bounds a compiled pattern (RE2 runs in linear time; this
	// bounds the constant: counted repetitions blow a program up).
	maxProgram   = 2000
	maxOther     = 500
	maxRuleDepth = 3
	maxRuleLeafs = 20
)

var (
	keyRe    = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	valueRe  = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,100}$`)
	numberRe = regexp.MustCompile(`^-?(0|[1-9][0-9]{0,14})(\.[0-9]{1,10})?$`)
	phoneRe  = regexp.MustCompile(`^\+?[0-9 ().-]{6,29}$`)
	// looseNumberRe: a number literal beyond numberRe's bounds.
	looseNumberRe = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?$`)
)

// The allowed-character presets of a text question.
const (
	CharsetLetters      = "letters"      // letters, spaces, hyphens, apostrophes
	CharsetAlphanumeric = "alphanumeric" // and digits
	CharsetDigits       = "digits"       // 0-9 only
	CharsetNoEmoji      = "no_emoji"     // anything but emoji and pictographs
)

var charsets = []string{CharsetLetters, CharsetAlphanumeric, CharsetDigits, CharsetNoEmoji}

// Settings is a question's type-specific configuration, as written, stored
// (survey_questions.settings) and served. Each type uses some fields (§3 of
// the spec); check refuses the others.
type Settings struct {
	MinLength  *int            `json:"min_length,omitempty"`
	MaxLength  *int            `json:"max_length,omitempty"`
	Pattern    string          `json:"pattern,omitempty"`
	Trim       *bool           `json:"trim,omitempty"`
	Charset    string          `json:"charset,omitempty"`
	Min        json.RawMessage `json:"min,omitempty"`
	Max        json.RawMessage `json:"max,omitempty"`
	Step       json.RawMessage `json:"step,omitempty"`
	Integer    bool            `json:"integer,omitempty"`
	Decimals   *int            `json:"decimals,omitempty"`
	NoPast     bool            `json:"no_past,omitempty"`
	NoFuture   bool            `json:"no_future,omitempty"`
	Display    string          `json:"display,omitempty"`
	MinCount   *int            `json:"min_count,omitempty"`
	MaxCount   *int            `json:"max_count,omitempty"`
	AllowOther bool            `json:"allow_other,omitempty"`
	Shuffle    bool            `json:"shuffle,omitempty"`
	MinLabel   string          `json:"min_label,omitempty"`
	MaxLabel   string          `json:"max_label,omitempty"`
}

// Option is a choice (a grid's column, a ranking's item) or a grid's row.
type Option struct {
	ID        *uuid.UUID `json:"id"`
	Value     string     `json:"value"`
	Label     string     `json:"label"`
	Exclusive bool       `json:"exclusive,omitempty"`
}

// Condition is a rule's test: a group (all or any) or a comparison of an
// earlier question's answer (by key in the API, by id when stored).
type Condition struct {
	All      []Condition     `json:"all,omitempty"`
	Any      []Condition     `json:"any,omitempty"`
	Question string          `json:"question,omitempty"`
	Op       string          `json:"op,omitempty"`
	Value    json.RawMessage `json:"value,omitempty"`
}

// Rule shows (or hides) a question or a page when its condition holds.
type Rule struct {
	Action string    `json:"action"`
	When   Condition `json:"when"`
}

// Question is a question as written and served.
type Question struct {
	ID              *uuid.UUID `json:"id"`
	Key             string     `json:"key"`
	Type            string     `json:"type"`
	Label           string     `json:"label"`
	Help            string     `json:"help"`
	Placeholder     string     `json:"placeholder"`
	Required        bool       `json:"required"`
	DefaultValue    *string    `json:"default_value"`
	InstitutionalID bool       `json:"institutional_id"`
	Settings        Settings   `json:"settings"`
	Options         []Option   `json:"options"`
	Rows            []Option   `json:"rows"`
	Logic           *Rule      `json:"logic"`
}

// Page is a section of the form.
type Page struct {
	ID          *uuid.UUID `json:"id"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Logic       *Rule      `json:"logic"`
	Questions   []Question `json:"questions"`
}

// Form is a survey's form: its pages in order. It is the body of PUT
// …/form and the form of every survey answer.
type Form struct {
	Pages []Page `json:"pages"`
}

// ---- The compiled form ----

// cquestion is a checked question with what the engine needs.
type cquestion struct {
	q        *Question
	id       uuid.UUID
	page     int
	index    int // the position in the whole form
	trim     bool
	re       *regexp.Regexp
	min, max *big.Rat // number, slider, rating
	step     *big.Rat
	options  map[string]Option
	rows     map[string]bool
	rule     *crule
}

// crule is a checked rule: the condition names questions by id.
type crule struct {
	show bool
	when Condition
}

// compiled is a checked form.
type compiled struct {
	form      *Form
	pageRules []*crule
	questions []*cquestion // in order
	byKey     map[string]*cquestion
	byID      map[uuid.UUID]*cquestion
}

// formError is a 400 invalid_form naming the path at fault.
type formError struct{ path, msg string }

func (e *formError) Error() string { return e.path + ": " + e.msg }

func bad(path, format string, args ...any) error {
	return &formError{path: path, msg: fmt.Sprintf(format, args...)}
}

// line trims s and checks at most max characters on one line (min 1 when
// required).
func line(s string, max int, required bool) (string, bool) {
	s = strings.TrimSpace(s)
	n := utf8.RuneCountInString(s)
	return s, utf8.ValidString(s) && n <= max && (!required || n >= 1) &&
		!strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f })
}

// text checks a multi-line text of at most max characters (CR LF made LF;
// no control character but newlines and tabs).
func text(s string, max int, required bool) (string, bool) {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	n := utf8.RuneCountInString(s)
	return s, utf8.ValidString(s) && n <= max && (!required || n >= 1) &&
		!strings.ContainsFunc(s, func(r rune) bool { return (r < 0x20 && r != '\n' && r != '\t') || r == 0x7f })
}

// deriveKey makes a key from a label: ASCII letters and digits, the rest
// an underscore; q when nothing is left (an Arabic label).
func deriveKey(label string) string {
	var b strings.Builder
	under := false
	for _, r := range strings.ToLower(fold(label)) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
			under = false
		case !under && b.Len() > 0:
			b.WriteByte('_')
			under = true
		}
		if b.Len() >= 40 {
			break
		}
	}
	k := strings.Trim(b.String(), "_")
	if k == "" || k[0] < 'a' || k[0] > 'z' {
		k = "q_" + k
	}
	return strings.TrimRight(k, "_")
}

// fold drops the accents of the Latin letters French labels use.
func fold(s string) string {
	r := strings.NewReplacer("à", "a", "â", "a", "ä", "a", "á", "a", "ç", "c", "é", "e", "è", "e", "ê", "e", "ë", "e",
		"î", "i", "ï", "i", "í", "i", "ô", "o", "ö", "o", "ó", "o", "ù", "u", "û", "u", "ü", "u", "ú", "u", "ÿ", "y",
		"À", "a", "Â", "a", "Ç", "c", "É", "e", "È", "e", "Ê", "e", "Î", "i", "Ô", "o", "Û", "u", "œ", "oe", "æ", "ae")
	return r.Replace(s)
}

// ratOf parses a number literal (no exponent, at most 15 integer digits
// and 10 decimals).
func ratOf(raw string) (*big.Rat, bool) {
	if !numberRe.MatchString(raw) {
		return nil, false
	}
	r, ok := new(big.Rat).SetString(raw)
	return r, ok
}

// numberSetting reads a number setting (a JSON number).
func numberSetting(raw json.RawMessage) (*big.Rat, bool) {
	if len(raw) == 0 {
		return nil, true
	}
	return ratOf(string(raw))
}

// dateSetting reads a date, time or date-time setting (a JSON string in
// layout).
func dateSetting(raw json.RawMessage, layout string) (string, bool) {
	if len(raw) == 0 {
		return "", true
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", false
	}
	if _, err := time.Parse(layout, s); err != nil {
		return "", false
	}
	return s, true
}

// layouts of the date types.
var layouts = map[string]string{Date: "2006-01-02", Time: "15:04", DateTime: "2006-01-02T15:04"}

// compilePattern checks a pattern: RE2, at most 200 characters, a bounded
// program; anchored on the whole answer.
func compilePattern(p string) (*regexp.Regexp, error) {
	if utf8.RuneCountInString(p) > maxPattern {
		return nil, fmt.Errorf("at most %d characters", maxPattern)
	}
	re, err := syntax.Parse(p, syntax.Perl)
	if err != nil {
		return nil, fmt.Errorf("not a valid pattern (RE2 syntax)")
	}
	prog, err := syntax.Compile(re.Simplify())
	if err != nil || len(prog.Inst) > maxProgram {
		return nil, fmt.Errorf("too complex")
	}
	return regexp.Compile(`^(?:` + p + `)$`)
}

// used lists the settings fields set, by JSON name.
func (s Settings) used() []string {
	var out []string
	add := func(name string, set bool) {
		if set {
			out = append(out, name)
		}
	}
	add("min_length", s.MinLength != nil)
	add("max_length", s.MaxLength != nil)
	add("pattern", s.Pattern != "")
	add("trim", s.Trim != nil)
	add("charset", s.Charset != "")
	add("min", len(s.Min) > 0)
	add("max", len(s.Max) > 0)
	add("step", len(s.Step) > 0)
	add("integer", s.Integer)
	add("decimals", s.Decimals != nil)
	add("no_past", s.NoPast)
	add("no_future", s.NoFuture)
	add("display", s.Display != "")
	add("min_count", s.MinCount != nil)
	add("max_count", s.MaxCount != nil)
	add("allow_other", s.AllowOther)
	add("shuffle", s.Shuffle)
	add("min_label", s.MinLabel != "")
	add("max_label", s.MaxLabel != "")
	return out
}

// allowed are the settings each type takes.
var allowed = map[string][]string{
	ShortText:      {"min_length", "max_length", "pattern", "trim", "charset"},
	LongText:       {"min_length", "max_length", "pattern", "trim", "charset"},
	Number:         {"min", "max", "step", "integer", "decimals"},
	Email:          {},
	URL:            {},
	Phone:          {},
	Date:           {"min", "max", "no_past", "no_future"},
	Time:           {"min", "max"},
	DateTime:       {"min", "max", "no_past", "no_future"},
	SingleChoice:   {"display", "allow_other", "shuffle"},
	MultipleChoice: {"min_count", "max_count", "allow_other", "shuffle"},
	YesNo:          {},
	Rating:         {"min", "max", "display", "min_label", "max_label"},
	Likert:         {"shuffle"},
	Ranking:        {"shuffle"},
	Slider:         {"min", "max", "step", "min_label", "max_label"},
	Statement:      {},
}

func ptr[T any](v T) *T { return &v }

// checkSettings validates and completes q's settings in place.
func checkSettings(path string, c *cquestion) error {
	q := c.q
	s := &q.Settings
	for _, f := range s.used() {
		if !slices.Contains(allowed[q.Type], f) {
			return bad(path+".settings."+f, "not a setting of a %s question", q.Type)
		}
	}
	label := func(name string, v *string) error {
		t, ok := line(*v, 100, false)
		if !ok {
			return bad(path+".settings."+name, "at most 100 characters on one line")
		}
		*v = t
		return nil
	}
	switch q.Type {
	case ShortText, LongText:
		hard := maxShortText
		if q.Type == LongText {
			hard = MaxText
		}
		if s.MaxLength == nil {
			s.MaxLength = ptr(min(hard, 5000))
			if q.Type == ShortText {
				s.MaxLength = ptr(200)
			}
		}
		if *s.MaxLength < 1 || *s.MaxLength > hard {
			return bad(path+".settings.max_length", "1 to %d", hard)
		}
		if s.MinLength != nil && (*s.MinLength < 0 || *s.MinLength > *s.MaxLength) {
			return bad(path+".settings.min_length", "0 to max_length")
		}
		if s.Trim == nil {
			s.Trim = ptr(true)
		}
		c.trim = *s.Trim
		if s.Charset != "" && !slices.Contains(charsets, s.Charset) {
			return bad(path+".settings.charset", "letters, alphanumeric, digits or no_emoji")
		}
		if s.Pattern != "" {
			re, err := compilePattern(s.Pattern)
			if err != nil {
				return bad(path+".settings.pattern", "%s", err.Error())
			}
			c.re = re
		}
	case Number, Slider:
		var ok bool
		if c.min, ok = numberSetting(s.Min); !ok {
			return bad(path+".settings.min", "a number (at most 15 digits and 10 decimals)")
		}
		if c.max, ok = numberSetting(s.Max); !ok {
			return bad(path+".settings.max", "a number (at most 15 digits and 10 decimals)")
		}
		if c.step, ok = numberSetting(s.Step); !ok || (c.step != nil && c.step.Sign() <= 0) {
			return bad(path+".settings.step", "a number above 0")
		}
		if q.Type == Slider {
			if c.min == nil {
				c.min, s.Min = new(big.Rat), json.RawMessage("0")
			}
			if c.max == nil {
				c.max, s.Max = big.NewRat(100, 1), json.RawMessage("100")
			}
			if c.step == nil {
				c.step, s.Step = big.NewRat(1, 1), json.RawMessage("1")
			}
			if err := label("min_label", &s.MinLabel); err != nil {
				return err
			}
			if err := label("max_label", &s.MaxLabel); err != nil {
				return err
			}
		}
		if c.min != nil && c.max != nil && c.min.Cmp(c.max) >= 0 {
			return bad(path+".settings.max", "above min")
		}
		if s.Decimals != nil && (*s.Decimals < 0 || *s.Decimals > 10 || s.Integer) {
			return bad(path+".settings.decimals", "0 to 10, not with integer")
		}
	case Date, Time, DateTime:
		lo, ok := dateSetting(s.Min, layouts[q.Type])
		if !ok {
			return bad(path+".settings.min", "a %s (%s)", q.Type, layouts[q.Type])
		}
		hi, ok := dateSetting(s.Max, layouts[q.Type])
		if !ok {
			return bad(path+".settings.max", "a %s (%s)", q.Type, layouts[q.Type])
		}
		if lo != "" && hi != "" && lo >= hi {
			return bad(path+".settings.max", "after min")
		}
		if s.NoPast && s.NoFuture {
			return bad(path+".settings.no_future", "not with no_past")
		}
	case SingleChoice:
		if s.Display == "" {
			s.Display = "radio"
		}
		if s.Display != "radio" && s.Display != "dropdown" {
			return bad(path+".settings.display", "radio or dropdown")
		}
	case MultipleChoice:
		n := len(q.Options)
		if q.Settings.AllowOther {
			n++
		}
		if s.MinCount != nil && (*s.MinCount < 0 || *s.MinCount > n) {
			return bad(path+".settings.min_count", "0 to the number of options")
		}
		if s.MaxCount != nil && (*s.MaxCount < 1 || *s.MaxCount > n || (s.MinCount != nil && *s.MaxCount < *s.MinCount)) {
			return bad(path+".settings.max_count", "min_count to the number of options")
		}
	case Rating:
		lo, hi := 1, 5
		if len(s.Min) > 0 {
			v, err := strconv.Atoi(string(s.Min))
			if err != nil || (v != 0 && v != 1) {
				return bad(path+".settings.min", "0 or 1")
			}
			lo = v
		}
		if len(s.Max) > 0 {
			v, err := strconv.Atoi(string(s.Max))
			if err != nil || v < 2 || v > 10 {
				return bad(path+".settings.max", "2 to 10")
			}
			hi = v
		}
		s.Min, s.Max = json.RawMessage(strconv.Itoa(lo)), json.RawMessage(strconv.Itoa(hi))
		c.min, c.max = big.NewRat(int64(lo), 1), big.NewRat(int64(hi), 1)
		if s.Display == "" {
			s.Display = "stars"
		}
		if s.Display != "stars" && s.Display != "numbers" {
			return bad(path+".settings.display", "stars or numbers")
		}
		if err := label("min_label", &s.MinLabel); err != nil {
			return err
		}
		if err := label("max_label", &s.MaxLabel); err != nil {
			return err
		}
	}
	return nil
}

// checkOptions validates a question's options (and a grid's rows).
func checkOptions(path string, c *cquestion) error {
	q := c.q
	needs := map[string]int{SingleChoice: 1, MultipleChoice: 1, Likert: 2, Ranking: 2}
	least, takes := needs[q.Type]
	if !takes {
		if len(q.Options) > 0 {
			return bad(path+".options", "a %s question has no options", q.Type)
		}
	} else if len(q.Options) < least || len(q.Options) > MaxOptions {
		return bad(path+".options", "%d to %d options", least, MaxOptions)
	}
	if q.Type != Likert && len(q.Rows) > 0 {
		return bad(path+".rows", "only a likert question has rows")
	}
	if q.Type == Likert && (len(q.Rows) < 1 || len(q.Rows) > MaxOptions) {
		return bad(path+".rows", "1 to %d rows", MaxOptions)
	}
	norm := func(p string, os []Option, exclusiveOK bool) (map[string]Option, error) {
		seen := map[string]Option{}
		for i := range os {
			o := &os[i]
			op := fmt.Sprintf("%s[%d]", p, i)
			var ok bool
			if o.Label, ok = line(o.Label, maxOptionText, true); !ok {
				return nil, bad(op+".label", "1 to %d characters on one line", maxOptionText)
			}
			if o.Value == "" {
				o.Value = strconv.Itoa(i + 1)
			}
			if !valueRe.MatchString(o.Value) {
				return nil, bad(op+".value", "1 to 100 of A-Z a-z 0-9 _ . -")
			}
			if _, dup := seen[o.Value]; dup {
				return nil, bad(op+".value", "%q is used twice", o.Value)
			}
			if o.Exclusive && !exclusiveOK {
				return nil, bad(op+".exclusive", "only for a multiple_choice option")
			}
			seen[o.Value] = *o
		}
		return seen, nil
	}
	var err error
	if c.options, err = norm(path+".options", q.Options, q.Type == MultipleChoice); err != nil {
		return err
	}
	if q.Type == Likert {
		rows, err := norm(path+".rows", q.Rows, false)
		if err != nil {
			return err
		}
		c.rows = map[string]bool{}
		for v := range rows {
			c.rows[v] = true
		}
	}
	return nil
}

// ops each type's answers can be tested with in a rule.
var ops = map[string][]string{
	ShortText:      {"equals", "not_equals", "in", "not_in", "is_empty", "is_not_empty"},
	LongText:       {"is_empty", "is_not_empty"},
	Email:          {"equals", "not_equals", "is_empty", "is_not_empty"},
	URL:            {"is_empty", "is_not_empty"},
	Phone:          {"is_empty", "is_not_empty"},
	Number:         {"equals", "not_equals", "gt", "gte", "lt", "lte", "is_empty", "is_not_empty"},
	Rating:         {"equals", "not_equals", "gt", "gte", "lt", "lte", "is_empty", "is_not_empty"},
	Slider:         {"equals", "not_equals", "gt", "gte", "lt", "lte", "is_empty", "is_not_empty"},
	Date:           {"equals", "not_equals", "gt", "gte", "lt", "lte", "is_empty", "is_not_empty"},
	Time:           {"equals", "not_equals", "gt", "gte", "lt", "lte", "is_empty", "is_not_empty"},
	DateTime:       {"equals", "not_equals", "gt", "gte", "lt", "lte", "is_empty", "is_not_empty"},
	SingleChoice:   {"equals", "not_equals", "in", "not_in", "is_empty", "is_not_empty"},
	MultipleChoice: {"contains", "not_contains", "is_empty", "is_not_empty"},
	YesNo:          {"equals", "not_equals", "is_empty", "is_not_empty"},
	Likert:         {"is_empty", "is_not_empty"},
	Ranking:        {"is_empty", "is_not_empty"},
}

// resolve finds a rule's question: by key (an input) or by id (stored).
type resolve func(ref string) *cquestion

// checkCondition validates a condition against the questions before
// limit (index in the form), normalizes it to name questions by id, and
// counts its leaves.
func checkCondition(path string, cond *Condition, find resolve, limit, depth int, leaves *int) error {
	if depth > maxRuleDepth {
		return bad(path, "at most %d levels", maxRuleDepth)
	}
	group := len(cond.All) + len(cond.Any)
	if group > 0 {
		if (len(cond.All) > 0) == (len(cond.Any) > 0) || cond.Question != "" || cond.Op != "" || len(cond.Value) > 0 {
			return bad(path, "a group holds all or any, nothing else")
		}
		items, name := cond.All, "all"
		if len(cond.Any) > 0 {
			items, name = cond.Any, "any"
		}
		for i := range items {
			if err := checkCondition(fmt.Sprintf("%s.%s[%d]", path, name, i), &items[i], find, limit, depth+1, leaves); err != nil {
				return err
			}
		}
		return nil
	}
	*leaves++
	if *leaves > maxRuleLeafs {
		return bad(path, "at most %d comparisons per rule", maxRuleLeafs)
	}
	q := find(cond.Question)
	if q == nil || q.index >= limit {
		return bad(path+".question", "an earlier question of the form")
	}
	if !slices.Contains(ops[q.q.Type], cond.Op) {
		return bad(path+".op", "not an operator for a %s question", q.q.Type)
	}
	cond.Question = q.id.String()
	if cond.Op == "is_empty" || cond.Op == "is_not_empty" {
		if len(cond.Value) > 0 {
			return bad(path+".value", "no value for %s", cond.Op)
		}
		return nil
	}
	ok := false
	switch cond.Op {
	case "in", "not_in":
		var vs []string
		ok = json.Unmarshal(cond.Value, &vs) == nil && len(vs) >= 1 && len(vs) <= MaxOptions
		for _, v := range vs {
			ok = ok && utf8.RuneCountInString(v) <= maxOptionText && (q.q.Type != SingleChoice || q.options[v].Value != "")
		}
	default:
		ok = validOperand(q, cond.Value)
	}
	if !ok {
		return bad(path+".value", "a value a %s answer can take", q.q.Type)
	}
	return nil
}

// validOperand reports whether v can be compared with q's answers.
func validOperand(q *cquestion, v json.RawMessage) bool {
	switch q.q.Type {
	case Number, Rating, Slider:
		_, ok := ratOf(string(v))
		return ok
	case Date, Time, DateTime:
		_, ok := dateSetting(v, layouts[q.q.Type])
		return ok && len(v) > 0
	case YesNo:
		var b bool
		return json.Unmarshal(v, &b) == nil
	case SingleChoice, MultipleChoice:
		var s string
		return json.Unmarshal(v, &s) == nil && q.options[s].Value != ""
	default:
		var s string
		return json.Unmarshal(v, &s) == nil && utf8.RuneCountInString(s) <= maxOptionText
	}
}

func checkRule(path string, r *Rule, find resolve, limit int) (*crule, error) {
	if r == nil {
		return nil, nil
	}
	if r.Action != "show" && r.Action != "hide" {
		return nil, bad(path+".action", "show or hide")
	}
	leaves := 0
	if err := checkCondition(path+".when", &r.When, find, limit, 1, &leaves); err != nil {
		return nil, err
	}
	return &crule{show: r.Action == "show", when: r.When}, nil
}

// checkForm validates f in place (trimmed texts, completed settings, keys
// derived when empty) and compiles it. byKey resolves rules: true for an
// input (rules name keys), false for a stored form (rules name ids, kept).
func checkForm(f *Form, byKey bool) (*compiled, error) {
	if len(f.Pages) < 1 || len(f.Pages) > MaxPages {
		return nil, bad("pages", "1 to %d pages", MaxPages)
	}
	c := &compiled{form: f, byKey: map[string]*cquestion{}, byID: map[uuid.UUID]*cquestion{}}
	items := 0
	keys := map[string]bool{}
	for pi := range f.Pages {
		for qi := range f.Pages[pi].Questions {
			if k := f.Pages[pi].Questions[qi].Key; k != "" {
				keys[k] = true
			}
		}
	}
	for pi := range f.Pages {
		p := &f.Pages[pi]
		pp := fmt.Sprintf("pages[%d]", pi)
		var ok bool
		if p.Title, ok = line(p.Title, maxPageTitle, false); !ok {
			return nil, bad(pp+".title", "at most %d characters on one line", maxPageTitle)
		}
		if p.Description, ok = text(p.Description, maxPageDesc, false); !ok {
			return nil, bad(pp+".description", "at most %d characters", maxPageDesc)
		}
		for qi := range p.Questions {
			q := &p.Questions[qi]
			path := fmt.Sprintf("%s.questions[%d]", pp, qi)
			if len(c.questions) >= MaxQuestions {
				return nil, bad(path, "at most %d questions per survey", MaxQuestions)
			}
			if !slices.Contains(types, q.Type) {
				return nil, bad(path+".type", "one of %s", strings.Join(types, ", "))
			}
			if q.Label, ok = text(q.Label, maxLabel, true); !ok {
				return nil, bad(path+".label", "1 to %d characters", maxLabel)
			}
			if q.Help, ok = text(q.Help, maxHelp, false); !ok {
				return nil, bad(path+".help", "at most %d characters", maxHelp)
			}
			if q.Placeholder, ok = line(q.Placeholder, maxPlaceholer, false); !ok {
				return nil, bad(path+".placeholder", "at most %d characters on one line", maxPlaceholer)
			}
			if q.Key == "" {
				base := deriveKey(q.Label)
				q.Key = base
				for n := 2; keys[q.Key]; n++ {
					q.Key = fmt.Sprintf("%s_%d", base, n)
				}
				keys[q.Key] = true
			}
			if !keyRe.MatchString(q.Key) {
				return nil, bad(path+".key", "a-z first, then a-z 0-9 _ (at most 64)")
			}
			if c.byKey[q.Key] != nil {
				return nil, bad(path+".key", "%q is used twice", q.Key)
			}
			if q.Type == Statement && (q.Required || q.DefaultValue != nil || q.Placeholder != "") {
				return nil, bad(path, "a statement takes no answer")
			}
			if q.InstitutionalID && q.Type != ShortText {
				return nil, bad(path+".institutional_id", "only a short_text question asks for the institutional ID")
			}
			if q.Options == nil {
				q.Options = []Option{}
			}
			if q.Rows == nil {
				q.Rows = []Option{}
			}
			cq := &cquestion{q: q, page: pi, index: len(c.questions)}
			if q.ID != nil {
				cq.id = *q.ID
			}
			if err := checkOptions(path, cq); err != nil {
				return nil, err
			}
			if err := checkSettings(path, cq); err != nil {
				return nil, err
			}
			items += len(q.Options) + len(q.Rows)
			if items > MaxFormItems {
				return nil, bad(path+".options", "at most %d options and rows per survey", MaxFormItems)
			}
			c.questions = append(c.questions, cq)
			c.byKey[q.Key] = cq
		}
	}
	return c, nil
}

// checkLogic validates the rules once every question has its id.
func (c *compiled) checkLogic(byKey bool) error {
	for _, q := range c.questions {
		c.byID[q.id] = q
	}
	find := func(ref string) *cquestion {
		if byKey {
			return c.byKey[ref]
		}
		id, err := uuid.Parse(ref)
		if err != nil {
			return nil
		}
		return c.byID[id]
	}
	c.pageRules = make([]*crule, len(c.form.Pages))
	first := 0 // index of the page's first question
	for pi := range c.form.Pages {
		p := &c.form.Pages[pi]
		r, err := checkRule(fmt.Sprintf("pages[%d].logic", pi), p.Logic, find, first)
		if err != nil {
			return err
		}
		c.pageRules[pi] = r
		for qi := range p.Questions {
			q := c.questions[first+qi]
			if q.rule, err = checkRule(fmt.Sprintf("pages[%d].questions[%d].logic", pi, qi), q.q.Logic, find, q.index); err != nil {
				return err
			}
		}
		first += len(p.Questions)
	}
	// Defaults are answers: checked by the engine (not required).
	for _, q := range c.questions {
		if q.q.DefaultValue == nil {
			continue
		}
		raw, ok := defaultJSON(q)
		if !ok {
			return bad("questions."+q.q.Key+".default_value", "no default for a %s question", q.q.Type)
		}
		if _, errs := c.checkOne(q, raw, time.Time{}, time.UTC, false); len(errs) > 0 {
			return bad("questions."+q.q.Key+".default_value", "not a valid answer (%s)", errs[0].Code)
		}
	}
	return nil
}

// defaultJSON is a default value as an answer.
func defaultJSON(q *cquestion) (json.RawMessage, bool) {
	d := *q.q.DefaultValue
	if utf8.RuneCountInString(d) > maxDefault {
		return nil, false
	}
	switch q.q.Type {
	case ShortText, LongText, Email, URL, Phone, Date, Time, DateTime, SingleChoice:
		b, _ := json.Marshal(d)
		return b, true
	case Number, Rating, Slider:
		if _, ok := ratOf(d); !ok {
			return json.RawMessage(`"x"`), true
		}
		return json.RawMessage(d), true
	case YesNo:
		switch d {
		case "yes":
			return json.RawMessage("true"), true
		case "no":
			return json.RawMessage("false"), true
		}
		return json.RawMessage(`"x"`), true
	}
	return nil, false
}

// conditionKeys rewrites a stored condition (ids) to name keys (the API).
func (c *compiled) conditionKeys(cond Condition) Condition {
	out := cond
	if len(cond.All) > 0 {
		out.All = make([]Condition, len(cond.All))
		for i := range cond.All {
			out.All[i] = c.conditionKeys(cond.All[i])
		}
	}
	if len(cond.Any) > 0 {
		out.Any = make([]Condition, len(cond.Any))
		for i := range cond.Any {
			out.Any[i] = c.conditionKeys(cond.Any[i])
		}
	}
	if cond.Question != "" {
		if id, err := uuid.Parse(cond.Question); err == nil && c.byID[id] != nil {
			out.Question = c.byID[id].q.Key
		}
	}
	return out
}

// hasInstitutionalID reports a question a public or anonymous survey may
// not hold.
func (f *Form) hasInstitutionalID() bool {
	for _, p := range f.Pages {
		for _, q := range p.Questions {
			if q.InstitutionalID {
				return true
			}
		}
	}
	return false
}

// answerable counts the questions that take an answer.
func (f *Form) answerable() int {
	n := 0
	for _, p := range f.Pages {
		for _, q := range p.Questions {
			if q.Type != Statement {
				n++
			}
		}
	}
	return n
}

// isLetter is the letters preset's alphabet.
func isLetter(r rune) bool {
	return unicode.IsLetter(r) || unicode.Is(unicode.Mn, r) || r == ' ' || r == '-' || r == '\'' || r == '’'
}
