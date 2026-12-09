package surveys

// The answer validation engine (docs/specs/surveys.md §4). The server is the
// authority: every answer is checked against its question's type and rules,
// hidden questions are dropped, and each refusal names the question key and
// a rule code. Patterns are RE2 (linear time) and bounded (form.go).

import (
	"bytes"
	"encoding/json"
	"math/big"
	"net/mail"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

// FieldError is one refused answer: the question's key, a grid's row (item)
// and the rule's code.
type FieldError struct {
	Key  string `json:"key"`
	Item string `json:"item,omitempty"`
	Code string `json:"code"`
}

// Value is one stored answer (a survey_answers row; a grid has one per row).
type Value struct {
	QuestionID uuid.UUID `json:"question_id"`
	Item       string    `json:"item"`
	Text       *string   `json:"value_text,omitempty"`
	Number     *string   `json:"value_number,omitempty"`
	Date       *string   `json:"value_date,omitempty"`
	Time       *string   `json:"value_time,omitempty"`
	DateTime   *string   `json:"value_datetime,omitempty"`
	Bool       *bool     `json:"value_bool,omitempty"`
	Choices    []string  `json:"value_choices,omitempty"`
	Other      *string   `json:"value_other,omitempty"`
}

// Result is a checked set of answers.
type Result struct {
	// Values are the rows to store (visible, non-empty answers).
	Values []Value
	// Answers are the normalized answers by key (a draft's stored form).
	Answers map[string]json.RawMessage
	Errors  []FieldError
}

// isEmpty reports an answer that says nothing: null, a blank string, an
// empty list or object.
func isEmpty(raw json.RawMessage) bool {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || string(t) == "null" || string(t) == "[]" || string(t) == "{}" {
		return true
	}
	var s string
	if json.Unmarshal(t, &s) == nil && strings.TrimSpace(s) == "" {
		return true
	}
	return false
}

// Check validates answers (by key) for a submit (required enforced) or a
// draft (only what is given is checked). now and loc place the date rules
// (the org's wall clock).
func (c *compiled) Check(answers map[string]json.RawMessage, submit bool, now time.Time, loc *time.Location) Result {
	res := Result{Answers: map[string]json.RawMessage{}}
	for k := range answers {
		q := c.byKey[k]
		switch {
		case q == nil:
			res.Errors = append(res.Errors, FieldError{Key: k, Code: "unknown_question"})
		case q.q.Type == Statement && !isEmpty(answers[k]):
			res.Errors = append(res.Errors, FieldError{Key: k, Code: "not_answerable"})
		}
	}
	pageShown := make([]bool, len(c.form.Pages))
	for i := range pageShown {
		pageShown[i] = true
	}
	evaluated := -1
	for _, q := range c.questions {
		if q.page != evaluated {
			evaluated = q.page
			if r := c.pageRules[q.page]; r != nil {
				pageShown[q.page] = r.holds(c, res.Answers)
			}
		}
		if q.q.Type == Statement || !pageShown[q.page] || (q.rule != nil && !q.rule.holds(c, res.Answers)) {
			continue // hidden: neither required, nor checked, nor stored
		}
		raw, given := answers[q.q.Key]
		if !given || isEmpty(raw) {
			if submit && q.q.Required {
				res.Errors = append(res.Errors, FieldError{Key: q.q.Key, Code: "required"})
			}
			continue
		}
		vals, errs := c.checkOne(q, raw, now, loc, submit)
		if len(errs) > 0 {
			res.Errors = append(res.Errors, errs...)
			continue
		}
		if len(vals) == 0 {
			if submit && q.q.Required {
				res.Errors = append(res.Errors, FieldError{Key: q.q.Key, Code: "required"})
			}
			continue
		}
		res.Values = append(res.Values, vals...)
		res.Answers[q.q.Key] = toJSON(q, vals)
	}
	slices.SortStableFunc(res.Errors, func(a, b FieldError) int {
		ia, ib := len(c.questions), len(c.questions)
		if q := c.byKey[a.Key]; q != nil {
			ia = q.index
		}
		if q := c.byKey[b.Key]; q != nil {
			ib = q.index
		}
		return ia - ib
	})
	return res
}

// checkOne validates one non-empty answer of q: its stored values, or the
// refusals. submit enforces a grid's completeness when required.
func (c *compiled) checkOne(q *cquestion, raw json.RawMessage, now time.Time, loc *time.Location, submit bool) ([]Value, []FieldError) {
	key := q.q.Key
	fail := func(code string) ([]Value, []FieldError) { return nil, []FieldError{{Key: key, Code: code}} }
	one := func(v Value) ([]Value, []FieldError) { v.QuestionID = q.id; return []Value{v}, nil }
	s := q.q.Settings
	switch q.q.Type {
	case ShortText, LongText:
		t, code := checkText(q, raw)
		if code != "" {
			return fail(code)
		}
		if t == "" {
			return nil, nil
		}
		return one(Value{Text: &t})
	case Email:
		t, ok := stringOf(raw)
		if !ok {
			return fail("not_a_string")
		}
		t = strings.TrimSpace(t)
		a, err := mail.ParseAddress(t)
		at := strings.LastIndexByte(t, '@')
		if len(t) > 254 || err != nil || a.Address != t || a.Name != "" || at < 1 || !strings.Contains(t[at+1:], ".") {
			return fail("invalid_email")
		}
		return one(Value{Text: &t})
	case URL:
		t, ok := stringOf(raw)
		if !ok {
			return fail("not_a_string")
		}
		t = strings.TrimSpace(t)
		u, err := url.Parse(t)
		if len(t) > 2048 || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
			strings.ContainsFunc(t, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
			return fail("invalid_url")
		}
		return one(Value{Text: &t})
	case Phone:
		t, ok := stringOf(raw)
		if !ok {
			return fail("not_a_string")
		}
		t = strings.TrimSpace(t)
		digits := strings.Count(t, "") - 1 - len(strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return -1
			}
			return r
		}, t))
		if !phoneRe.MatchString(t) || digits < 6 || digits > 15 {
			return fail("invalid_phone")
		}
		return one(Value{Text: &t})
	case Number, Slider, Rating:
		n, code := checkNumber(q, raw)
		if code != "" {
			return fail(code)
		}
		return one(Value{Number: &n})
	case Date, Time, DateTime:
		t, ok := stringOf(raw)
		if !ok {
			return fail("not_a_string")
		}
		layout := layouts[q.q.Type]
		v, err := time.ParseInLocation(layout, t, loc)
		if err != nil || len(t) != len(layout) || (q.q.Type != Time && (v.Year() < 1900 || v.Year() > 2200)) {
			return fail("invalid_" + q.q.Type)
		}
		if lo, _ := dateSetting(s.Min, layout); lo != "" && t < lo {
			return fail("too_early")
		}
		if hi, _ := dateSetting(s.Max, layout); hi != "" && t > hi {
			return fail("too_late")
		}
		if !now.IsZero() && (s.NoPast || s.NoFuture) {
			ref := now.In(loc).Format(layout)
			if s.NoPast && t < ref {
				return fail("in_the_past")
			}
			if s.NoFuture && t > ref {
				return fail("in_the_future")
			}
		}
		switch q.q.Type {
		case Date:
			return one(Value{Date: &t})
		case Time:
			return one(Value{Time: &t})
		}
		return one(Value{DateTime: &t})
	case YesNo:
		var b bool
		if json.Unmarshal(raw, &b) != nil {
			return fail("not_a_boolean")
		}
		return one(Value{Bool: &b})
	case SingleChoice:
		var v string
		if json.Unmarshal(raw, &v) == nil {
			if q.options[v].Value == "" {
				return fail("invalid_choice")
			}
			return one(Value{Choices: []string{v}})
		}
		other, code := otherOf(q, raw, nil)
		if code != "" {
			return fail(code)
		}
		return one(Value{Other: &other})
	case MultipleChoice:
		var vs []string
		var other *string
		if json.Unmarshal(raw, &vs) != nil {
			var obj struct {
				Values []string `json:"values"`
				Other  *string  `json:"other"`
			}
			if !strict(raw, &obj) || !s.AllowOther {
				return fail("invalid_choice")
			}
			vs = obj.Values
			if obj.Other != nil {
				t, code := otherText(*obj.Other)
				if code != "" {
					return fail(code)
				}
				other = &t
			}
		}
		if len(vs) > MaxOptions {
			return fail("invalid_choice")
		}
		seen := map[string]bool{}
		exclusive := false
		for _, v := range vs {
			o := q.options[v]
			if o.Value == "" || seen[v] {
				return fail("invalid_choice")
			}
			seen[v] = true
			exclusive = exclusive || o.Exclusive
		}
		n := len(vs)
		if other != nil {
			n++
		}
		if n == 0 {
			return nil, nil
		}
		if exclusive && n > 1 {
			return fail("exclusive_conflict")
		}
		if s.MinCount != nil && n < *s.MinCount {
			return fail("too_few_choices")
		}
		if s.MaxCount != nil && n > *s.MaxCount {
			return fail("too_many_choices")
		}
		// Stored in the form's order.
		ordered := make([]string, 0, len(vs))
		for _, o := range q.q.Options {
			if seen[o.Value] {
				ordered = append(ordered, o.Value)
			}
		}
		v := Value{Other: other}
		if len(ordered) > 0 {
			v.Choices = ordered
		}
		return one(v)
	case Likert:
		var m map[string]string
		if json.Unmarshal(raw, &m) != nil {
			return fail("invalid_choice")
		}
		var out []Value
		var errs []FieldError
		for _, r := range q.q.Rows {
			col, ok := m[r.Value]
			if !ok || col == "" {
				continue
			}
			if q.options[col].Value == "" {
				errs = append(errs, FieldError{Key: key, Item: r.Value, Code: "invalid_choice"})
				continue
			}
			out = append(out, Value{QuestionID: q.id, Item: r.Value, Choices: []string{col}})
		}
		for row := range m {
			if !q.rows[row] {
				errs = append(errs, FieldError{Key: key, Item: row, Code: "invalid_choice"})
			}
		}
		if len(errs) > 0 {
			slices.SortFunc(errs, func(a, b FieldError) int { return strings.Compare(a.Item, b.Item) })
			return nil, errs
		}
		if submit && q.q.Required && len(out) > 0 && len(out) < len(q.q.Rows) {
			return fail("incomplete")
		}
		return out, nil
	case Ranking:
		var vs []string
		if json.Unmarshal(raw, &vs) != nil || len(vs) != len(q.q.Options) {
			return fail("invalid_ranking")
		}
		seen := map[string]bool{}
		for _, v := range vs {
			if q.options[v].Value == "" || seen[v] {
				return fail("invalid_ranking")
			}
			seen[v] = true
		}
		return one(Value{Choices: vs})
	}
	return fail("not_answerable")
}

// strict decodes raw into v with no unknown field.
func strict(raw json.RawMessage, v any) bool {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(v) == nil
}

func stringOf(raw json.RawMessage) (string, bool) {
	var s string
	if json.Unmarshal(raw, &s) != nil || !utf8.ValidString(s) {
		return "", false
	}
	return s, true
}

// otherOf reads a single choice's {"other": "..."} answer.
func otherOf(q *cquestion, raw json.RawMessage, _ any) (string, string) {
	var obj struct {
		Other *string `json:"other"`
	}
	if !q.q.Settings.AllowOther || !strict(raw, &obj) || obj.Other == nil {
		return "", "invalid_choice"
	}
	return otherText(*obj.Other)
}

func otherText(s string) (string, string) {
	t, ok := line(s, maxOther, false)
	switch {
	case !ok && utf8.RuneCountInString(strings.TrimSpace(s)) > maxOther:
		return "", "too_long"
	case !ok:
		return "", "invalid_characters"
	case t == "":
		return "", "other_required"
	}
	return t, ""
}

// checkText validates a text answer: its code, or "" and the stored text.
func checkText(q *cquestion, raw json.RawMessage) (string, string) {
	t, ok := stringOf(raw)
	if !ok {
		return "", "not_a_string"
	}
	t = strings.ReplaceAll(t, "\r\n", "\n")
	if q.trim {
		t = strings.TrimSpace(t)
	}
	if t == "" {
		return "", ""
	}
	n := utf8.RuneCountInString(t)
	s := q.q.Settings
	if n > MaxText || (s.MaxLength != nil && n > *s.MaxLength) {
		return "", "too_long"
	}
	if s.MinLength != nil && n < *s.MinLength {
		return "", "too_short"
	}
	if q.q.Type == ShortText && strings.ContainsAny(t, "\n\t") {
		return "", "not_single_line"
	}
	if strings.ContainsFunc(t, func(r rune) bool { return (r < 0x20 && r != '\n' && r != '\t') || r == 0x7f || r == utf8.RuneError }) {
		return "", "invalid_characters"
	}
	if !charsetOK(s.Charset, t) {
		return "", "invalid_characters"
	}
	if q.re != nil && !q.re.MatchString(t) {
		return "", "pattern_mismatch"
	}
	return t, ""
}

// charsetOK checks t against an allowed-character preset.
func charsetOK(set, t string) bool {
	switch set {
	case CharsetLetters:
		return !strings.ContainsFunc(t, func(r rune) bool { return !isLetter(r) })
	case CharsetAlphanumeric:
		return !strings.ContainsFunc(t, func(r rune) bool { return !isLetter(r) && !unicode.IsDigit(r) })
	case CharsetDigits:
		return !strings.ContainsFunc(t, func(r rune) bool { return r < '0' || r > '9' })
	case CharsetNoEmoji:
		return !strings.ContainsFunc(t, isEmoji)
	}
	return true
}

// isEmoji reports pictographs, emoji and their joiners and selectors.
func isEmoji(r rune) bool {
	return unicode.Is(unicode.So, r) || unicode.Is(unicode.Cs, r) || (r >= 0x1F000 && r <= 0x1FAFF) ||
		(r >= 0x2600 && r <= 0x27BF) || r == 0x200D || (r >= 0xFE00 && r <= 0xFE0F) || (r >= 0xE0020 && r <= 0xE007F)
}

// checkNumber validates a number answer (a JSON number literal, no
// exponent): its code, or "" and the normalized literal.
func checkNumber(q *cquestion, raw json.RawMessage) (string, string) {
	lit := string(bytes.TrimSpace(raw))
	if lit == "" || (lit[0] != '-' && (lit[0] < '0' || lit[0] > '9')) {
		return "", "not_a_number"
	}
	v, ok := ratOf(lit)
	if !ok {
		if looseNumberRe.MatchString(lit) {
			return "", "out_of_range"
		}
		return "", "not_a_number"
	}
	s := q.q.Settings
	dec := 0
	if i := strings.IndexByte(lit, '.'); i >= 0 {
		dec = len(strings.TrimRight(lit[i+1:], "0"))
	}
	integer := s.Integer || q.q.Type == Rating
	if integer && !v.IsInt() {
		return "", "not_an_integer"
	}
	if s.Decimals != nil && dec > *s.Decimals {
		return "", "too_many_decimals"
	}
	if q.q.Type == Rating {
		if v.Cmp(q.min) < 0 || v.Cmp(q.max) > 0 {
			return "", "out_of_range"
		}
	} else {
		if q.min != nil && v.Cmp(q.min) < 0 {
			return "", "too_small"
		}
		if q.max != nil && v.Cmp(q.max) > 0 {
			return "", "too_large"
		}
	}
	if q.step != nil {
		base := new(big.Rat)
		if q.min != nil {
			base = q.min
		}
		k := new(big.Rat).Quo(new(big.Rat).Sub(v, base), q.step)
		if !k.IsInt() {
			return "", "step_mismatch"
		}
	}
	return normalize(v, dec), ""
}

// normalize writes v with dec decimals (the answer's own, trailing zeros
// dropped).
func normalize(v *big.Rat, dec int) string {
	s := v.FloatString(dec)
	if s == "-0" {
		return "0"
	}
	return s
}

// toJSON is the answer of q as the API writes it, from its stored values.
func toJSON(q *cquestion, vals []Value) json.RawMessage {
	var v any
	switch q.q.Type {
	case Number, Slider, Rating:
		return json.RawMessage(*vals[0].Number)
	case YesNo:
		v = *vals[0].Bool
	case Date:
		v = *vals[0].Date
	case Time:
		v = *vals[0].Time
	case DateTime:
		v = *vals[0].DateTime
	case SingleChoice:
		if vals[0].Other != nil {
			v = map[string]string{"other": *vals[0].Other}
		} else {
			v = vals[0].Choices[0]
		}
	case MultipleChoice:
		vs := vals[0].Choices
		if vs == nil {
			vs = []string{}
		}
		if vals[0].Other != nil {
			v = map[string]any{"values": vs, "other": *vals[0].Other}
		} else {
			v = vs
		}
	case Likert:
		m := map[string]string{}
		for _, x := range vals {
			m[x.Item] = x.Choices[0]
		}
		v = m
	case Ranking:
		v = vals[0].Choices
	default:
		v = *vals[0].Text
	}
	b, _ := json.Marshal(v)
	return b
}

// holds evaluates a rule against the answers given so far (normalized, by
// key): show holds when the condition is true, hide when it is false.
func (r *crule) holds(c *compiled, answers map[string]json.RawMessage) bool {
	return r.show == c.eval(r.when, answers)
}

func (c *compiled) eval(cond Condition, answers map[string]json.RawMessage) bool {
	if len(cond.All) > 0 {
		for _, x := range cond.All {
			if !c.eval(x, answers) {
				return false
			}
		}
		return true
	}
	if len(cond.Any) > 0 {
		for _, x := range cond.Any {
			if c.eval(x, answers) {
				return true
			}
		}
		return false
	}
	id, err := uuid.Parse(cond.Question)
	q := c.byID[id]
	if err != nil || q == nil {
		return false
	}
	a, given := answers[q.q.Key]
	empty := !given || isEmpty(a)
	switch cond.Op {
	case "is_empty":
		return empty
	case "is_not_empty":
		return !empty
	}
	if empty {
		return cond.Op == "not_equals" || cond.Op == "not_in" || cond.Op == "not_contains"
	}
	switch cond.Op {
	case "in", "not_in":
		var vs []string
		_ = json.Unmarshal(cond.Value, &vs)
		s, _ := stringOf(a)
		return slices.Contains(vs, s) == (cond.Op == "in")
	case "contains", "not_contains":
		var want string
		_ = json.Unmarshal(cond.Value, &want)
		var vs []string
		if json.Unmarshal(a, &vs) != nil {
			var obj struct {
				Values []string `json:"values"`
			}
			_ = json.Unmarshal(a, &obj)
			vs = obj.Values
		}
		return slices.Contains(vs, want) == (cond.Op == "contains")
	}
	cmp, ok := compare(q, a, cond.Value)
	if !ok {
		return cond.Op == "not_equals"
	}
	switch cond.Op {
	case "equals":
		return cmp == 0
	case "not_equals":
		return cmp != 0
	case "gt":
		return cmp > 0
	case "gte":
		return cmp >= 0
	case "lt":
		return cmp < 0
	case "lte":
		return cmp <= 0
	}
	return false
}

// compare orders an answer and an operand of the same type.
func compare(q *cquestion, a, b json.RawMessage) (int, bool) {
	switch q.q.Type {
	case Number, Rating, Slider:
		x, ok1 := ratOf(string(a))
		y, ok2 := ratOf(string(b))
		if !ok1 || !ok2 {
			return 0, false
		}
		return x.Cmp(y), true
	case YesNo:
		var x, y bool
		if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
			return 0, false
		}
		if x == y {
			return 0, true
		}
		return 1, true
	default:
		x, ok1 := stringOf(a)
		y, ok2 := stringOf(b)
		if !ok1 || !ok2 {
			return 0, false
		}
		return strings.Compare(x, y), true
	}
}
