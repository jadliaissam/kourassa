// Package questions holds the question types of the bank (M3-T01): what a
// question stores, the checks on a professor's input, and the grading of an
// answer. It is pure (no database, no HTTP routes): the bank's routes
// (internal/courses) and, later, the attempt engine share it. Spec:
// docs/specs/questions.md.
package questions

import (
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Bounds of one question.
const (
	MaxPrompt     = 20000 // characters of the Markdown prompt
	MinChoices    = 2
	MaxChoices    = 10
	MaxChoiceText = 500
	MaxTags       = 10
	MaxTagLen     = 40
	MaxPoints     = 100
	MaxAccepted   = 10  // accepted answers of a short-text question
	MaxAnswerText = 200 // characters of an accepted (or a student's) short answer
	MaxNumber     = 1e12
	// MaxWords bounds an essay's word limit, and an essay without one (owner,
	// 2026-11-13: one limit, 1,500 words); MaxGuidance the grading notes of
	// an essay or a code question (M5-T01a).
	MaxWords    = 1500
	MaxGuidance = 5000
)

// The question types.
const (
	Single    = "single"     // one right choice
	Multiple  = "multiple"   // one or more right choices
	TrueFalse = "true_false" // a statement, true or false
	Numeric   = "numeric"    // a number, exact or within a tolerance
	ShortText = "short_text" // a few words, compared once normalized
	WordBag   = "word_bag"   // a text with blanks, filled from a bag of words
	// Essay and Code are answered with a text typed in the editor and graded
	// by the professor (M5-T01): never auto-graded, and code never run.
	Essay = "essay" // a written answer
	Code  = "code"  // code, shown highlighted in its language
	// Matching and Ordering (M10-T02a): auto-graded, with partial credit.
	Matching = "matching" // premises, each matched to one response
	Ordering = "ordering" // items to put in the right order
	// Cloze (M10-T03a): blanks typed or picked from a list, written {{…}}.
	Cloze = "cloze"
)

// Kinds are the question types, in the order the form lists them.
var Kinds = []string{Single, Multiple, TrueFalse, Numeric, ShortText, WordBag, Essay, Code, Matching, Ordering, Cloze}

// Manual reports whether a kind is graded by the professor, not by Grade.
func Manual(kind string) bool { return kind == Essay || kind == Code }

// Languages are the languages a code question may be written in: the
// highlighting's (highlight.js names), never a runtime.
var Languages = []string{"python", "java", "c", "cpp", "csharp", "javascript", "typescript", "php", "sql", "bash", "go", "rust", "kotlin", "r", "matlab", "haskell", "ocaml", "prolog", "plaintext"}

// Choice is one choice of a single or multiple question. ID is given by the
// server once and never changes: answers and the key name choices by it.
type Choice struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// Data is the part of a question a student may see (the questions.data
// column).
type Data struct {
	Choices []Choice `json:"choices,omitempty"`
	// PartialCredit (multiple, matching, ordering): for multiple, right picks earn a share, wrong picks
	// take one away.
	PartialCredit bool `json:"partial_credit,omitempty"`
	// Blanks and Words are a word_bag question's: the number of blanks of
	// its prompt ([[1]] … [[n]]) and the bag, right words and distractors
	// together.
	Blanks int      `json:"blanks,omitempty"`
	Words  []Choice `json:"words,omitempty"`
	// MaxWords is an essay's word limit (0: none); Language a code
	// question's (one of Languages), for its highlighting.
	MaxWords int    `json:"max_words,omitempty"`
	Language string `json:"language,omitempty"`
	// Premises and Responses are a matching question's (Responses: the right
	// ones and the extra ones, stored ordered by text); Items an ordering
	// question's (stored in an order that says nothing). PartialCredit also
	// serves both (M10-T02a).
	Premises  []Choice `json:"premises,omitempty"`
	Responses []Choice `json:"responses,omitempty"`
	Items     []Choice `json:"items,omitempty"`
	// Cloze is a cloze question's blanks, in the order of the prompt's
	// markers ({{1}} … {{n}}); PartialCredit serves it too (M10-T03a).
	Cloze []ClozeBlank `json:"cloze,omitempty"`
}

// Key is the answer key (the questions.answer_key column): never sent to a
// student.
type Key struct {
	// Correct holds the right choices' IDs (single: exactly one).
	Correct []string `json:"correct,omitempty"`
	// Value is a true_false question's answer.
	Value *bool `json:"value,omitempty"`
	// Number and Tolerance are a numeric question's: an answer within
	// Tolerance of Number is right (0: exactly Number).
	Number    *float64 `json:"number,omitempty"`
	Tolerance float64  `json:"tolerance,omitempty"`
	// Accepted holds a short-text question's right answers, as typed.
	Accepted []string `json:"accepted,omitempty"`
	// Blanks holds a word_bag question's right word (its ID) for each blank.
	Blanks []string `json:"blanks,omitempty"`
	// Guidance is an essay or a code question's notes for grading (a model
	// answer, what to look for): the professor's only.
	Guidance string `json:"guidance,omitempty"`
	// Pairs is a matching question's key: premise ID to its response's ID.
	Pairs map[string]string `json:"pairs,omitempty"`
	// Order is an ordering question's key: the item IDs in the right order.
	Order []string `json:"order,omitempty"`
	// Cloze is a cloze question's key, one entry per blank (M10-T03a).
	Cloze []ClozeKey `json:"cloze,omitempty"`
}

// Answer is a student's answer to a question.
type Answer struct {
	// Choices holds the picked choices' IDs (single: one).
	Choices []string `json:"choices,omitempty"`
	// Value is the answer to a true_false question.
	Value *bool `json:"value,omitempty"`
	// Text is what the student typed for a numeric or a short_text question.
	Text string `json:"text,omitempty"`
	// Blanks holds, for a word_bag question, the ID of the word put in each
	// blank ("" for a blank left empty).
	Blanks []string `json:"blanks,omitempty"`
	// Pairs (matching): premise ID to the response ID chosen; Order
	// (ordering): every item's ID, in the student's order.
	Pairs map[string]string `json:"pairs,omitempty"`
	Order []string          `json:"order,omitempty"`
	// Cloze (cloze): one string per blank, the text typed or the option's
	// ID ("" for a blank left empty).
	Cloze []string `json:"cloze,omitempty"`
}

// ChoiceInput is a choice as the form sends it: ID is empty for a new choice
// and the stored one for a choice kept.
type ChoiceInput struct {
	ID      string `json:"id"`
	Text    string `json:"text"`
	Correct bool   `json:"correct"`
}

// Input is the type-specific part of a question as the form sends it.
type Input struct {
	Choices       []ChoiceInput `json:"choices"`
	PartialCredit bool          `json:"partial_credit"`
	Value         *bool         `json:"value"`
	Number        *float64      `json:"number"`
	Tolerance     *float64      `json:"tolerance"`
	Accepted      []string      `json:"accepted"`
	// Distractors are a word_bag question's wrong words; its right words
	// are in its prompt (BuildWordBag).
	Distractors []string `json:"distractors"`
	// MaxWords (essay), Language (code) and Guidance (both): M5-T01a.
	MaxWords *int   `json:"max_words"`
	Language string `json:"language"`
	Guidance string `json:"guidance"`
	// Pairs (matching) and Items (ordering, in the right order): M10-T02a.
	Pairs []PairInput `json:"pairs"`
	Items []ItemInput `json:"items"`
}

func bad(code, msg string) error { return httpx.BadRequest(code, msg) }

func invalidText(s string, multiline bool) bool {
	return !utf8.ValidString(s) || strings.ContainsFunc(s, func(r rune) bool {
		if multiline {
			return unicode.IsControl(r) && r != '\n' && r != '\t'
		}
		// One line shown in lists: no format characters either (bidi overrides).
		return unicode.IsControl(r) || unicode.Is(unicode.Cf, r)
	})
}

// Prompt returns the prompt as stored (line ends normalized, trailing space
// cut), or 400 invalid_prompt.
func Prompt(md string) (string, error) {
	md = strings.TrimRight(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(md), " \t\n")
	if strings.TrimSpace(md) == "" || utf8.RuneCountInString(md) > MaxPrompt || invalidText(md, true) {
		return "", bad("invalid_prompt", "a prompt of 1 to 20000 characters is required")
	}
	return md, nil
}

// Tags returns the tags as stored: trimmed, inner spaces collapsed, each
// once (whatever the case), in the given order; or 400 invalid_tags. A tag
// holds no comma, Latin or Arabic: the form separates tags with them.
func Tags(in []string) ([]string, error) {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, t := range in {
		t = strings.Join(strings.Fields(t), " ")
		if t == "" {
			continue
		}
		if utf8.RuneCountInString(t) > MaxTagLen || invalidText(t, false) || strings.ContainsAny(t, ",،") {
			return nil, bad("invalid_tags", "a tag has 1 to 40 characters and no comma")
		}
		k := strings.ToLower(t)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, t)
	}
	if len(out) > MaxTags {
		return nil, bad("invalid_tags", "a question has at most 10 tags")
	}
	return out, nil
}

// Points returns the points in hundredths (nil: 1 point), or 400
// invalid_points: more than 0, at most MaxPoints, two decimals at most.
func Points(p *float64) (int64, error) {
	if p == nil {
		return 100, nil
	}
	c := math.Round(*p * 100)
	if math.IsNaN(*p) || math.IsInf(*p, 0) || math.Abs(*p*100-c) > 1e-6 || c < 1 || c > MaxPoints*100 {
		return 0, bad("invalid_points", "points are more than 0 and at most 100, with two decimals at most")
	}
	return int64(c), nil
}

// Build checks in for kind and returns what to store (a word_bag question
// goes through BuildWordBag, which reads its prompt too). prev is the stored
// question's data on an update (nil on a create): a choice sent with one of
// its IDs keeps it; a choice sent without an ID gets a new one from newID.
// An ID prev does not hold is refused, so a client cannot choose IDs.
func Build(kind string, in Input, prev *Data, newID func() string) (Data, Key, error) {
	switch kind {
	case TrueFalse:
		if in.Value == nil {
			return Data{}, Key{}, bad("invalid_answer", "a true/false question says which one is right")
		}
		v := *in.Value
		return Data{}, Key{Value: &v}, nil
	case Numeric:
		return buildNumeric(in)
	case ShortText:
		return buildShortText(in)
	case Essay, Code:
		return buildManual(kind, in)
	case Matching:
		return buildMatching(in, prev, newID)
	case Ordering:
		return buildOrdering(in, prev, newID)
	case Single, Multiple:
	default:
		return Data{}, Key{}, bad("invalid_kind", "kind is single, multiple, true_false, numeric, short_text, word_bag, essay, code, matching, ordering or cloze")
	}
	if n := len(in.Choices); n < MinChoices || n > MaxChoices {
		return Data{}, Key{}, bad("invalid_choices", "a question has 2 to 10 choices")
	}
	known := map[string]bool{}
	if prev != nil {
		for _, c := range prev.Choices {
			known[c.ID] = true
		}
	}
	d := Data{Choices: make([]Choice, 0, len(in.Choices)), PartialCredit: kind == Multiple && in.PartialCredit}
	k := Key{Correct: []string{}}
	usedID, usedText := map[string]bool{}, map[string]bool{}
	for _, c := range in.Choices {
		text := strings.TrimSpace(c.Text)
		if text == "" || utf8.RuneCountInString(text) > MaxChoiceText || invalidText(text, false) {
			return Data{}, Key{}, bad("invalid_choices", "a choice has 1 to 500 characters on one line")
		}
		if usedText[text] {
			return Data{}, Key{}, bad("duplicate_choices", "two choices have the same text")
		}
		usedText[text] = true
		id := c.ID
		if id == "" {
			id = newID()
		} else if !known[id] {
			return Data{}, Key{}, bad("invalid_choices", "unknown choice id")
		}
		if usedID[id] {
			return Data{}, Key{}, bad("invalid_choices", "a choice id is given twice")
		}
		usedID[id] = true
		d.Choices = append(d.Choices, Choice{ID: id, Text: text})
		if c.Correct {
			k.Correct = append(k.Correct, id)
		}
	}
	if kind == Single && len(k.Correct) != 1 {
		return Data{}, Key{}, bad("invalid_answer", "a single-choice question has exactly one right choice")
	}
	if len(k.Correct) == 0 {
		return Data{}, Key{}, bad("invalid_answer", "at least one choice is right")
	}
	return d, k, nil
}

// buildManual checks an essay's word limit or a code question's language,
// and the grading notes of both (multiline text, kept as typed but trimmed).
func buildManual(kind string, in Input) (Data, Key, error) {
	var d Data
	if kind == Essay {
		if in.Language != "" {
			return Data{}, Key{}, bad("invalid_language", "an essay has no language")
		}
		if in.MaxWords != nil {
			if *in.MaxWords < 0 || *in.MaxWords > MaxWords {
				return Data{}, Key{}, bad("invalid_max_words", "the word limit is 0 (1,500 at most) to 1,500")
			}
			d.MaxWords = *in.MaxWords
		}
	} else {
		if in.MaxWords != nil && *in.MaxWords != 0 {
			return Data{}, Key{}, bad("invalid_max_words", "a code question has no word limit")
		}
		if !slices.Contains(Languages, in.Language) {
			return Data{}, Key{}, bad("invalid_language", "pick one of the languages")
		}
		d.Language = in.Language
	}
	g := strings.TrimSpace(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(in.Guidance))
	if utf8.RuneCountInString(g) > MaxGuidance || invalidText(g, true) {
		return Data{}, Key{}, bad("invalid_guidance", "the grading notes have at most 5,000 characters")
	}
	return d, Key{Guidance: g}, nil
}

// decimals reports whether f has at most n decimals.
func decimals(f float64, n int) bool {
	// The slack is the rounding of f itself: a number too large to hold n
	// decimals as a float64 passes, having none to check.
	scaled := f * math.Pow10(n)
	return math.Abs(scaled-math.Round(scaled)) <= math.Max(1e-6, math.Abs(scaled)*1e-15)
}

func buildNumeric(in Input) (Data, Key, error) {
	if in.Number == nil || math.IsNaN(*in.Number) || math.Abs(*in.Number) > MaxNumber || !decimals(*in.Number, 6) {
		return Data{}, Key{}, bad("invalid_answer", "a numeric question has its number: at most 1e12, six decimals at most")
	}
	n, tol := *in.Number, 0.0
	if in.Tolerance != nil {
		tol = *in.Tolerance
	}
	if math.IsNaN(tol) || tol < 0 || tol > MaxNumber || !decimals(tol, 6) {
		return Data{}, Key{}, bad("invalid_tolerance", "the tolerance is 0 or more, six decimals at most")
	}
	return Data{}, Key{Number: &n, Tolerance: tol}, nil
}

func buildShortText(in Input) (Data, Key, error) {
	k := Key{Accepted: make([]string, 0, len(in.Accepted))}
	seen := map[string]bool{}
	for _, a := range in.Accepted {
		a = strings.Join(strings.Fields(a), " ")
		if a == "" {
			continue
		}
		n := Normalize(a)
		if utf8.RuneCountInString(a) > MaxAnswerText || invalidText(a, false) || n == "" {
			return Data{}, Key{}, bad("invalid_answer", "an accepted answer has 1 to 200 characters on one line")
		}
		// Two spellings that compare equal are one answer: the first is kept.
		if seen[n] {
			continue
		}
		seen[n] = true
		k.Accepted = append(k.Accepted, a)
	}
	if len(k.Accepted) == 0 || len(k.Accepted) > MaxAccepted {
		return Data{}, Key{}, bad("invalid_answer", "a short-text question has 1 to 10 accepted answers")
	}
	return Data{}, k, nil
}

// Grade returns the share of a question's points an answer earns, from 0 to
// 1. Choices are compared by ID only: their order in d (and any shuffle shown
// to the student) plays no part.
//
//   - single: 1 for exactly the right choice.
//   - multiple: 1 for exactly the right set. With partial credit:
//     (right picks − wrong picks) / right choices, never under 0.
//   - true_false: 1 for the right value.
//   - numeric: 1 for a number (ParseNumber) within the tolerance of the key's.
//   - short_text: 1 for a text equal to an accepted answer once both are
//     normalized (Normalize).
//   - word_bag: the share of the blanks holding their word (gradeWordBag).
//   - matching: the share of the premises given their response (all or
//     nothing without partial credit).
//   - cloze: the share of the blanks right (all or nothing without partial
//     credit): a typed blank by Normalize, a list blank by option ID.
//   - ordering: the share of the right order's neighbouring pairs that are
//     still neighbours, in order, in the answer (the exact order without
//     partial credit).
//
// A pick that is not one of the question's choices counts as a wrong pick.
//
// An essay or a code answer earns 0 here: the professor grades it (Manual).
func Grade(kind string, d Data, k Key, a Answer) float64 {
	switch kind {
	case TrueFalse:
		if k.Value != nil && a.Value != nil && *a.Value == *k.Value {
			return 1
		}
		return 0
	case WordBag:
		return gradeWordBag(d, k, a)
	case Matching:
		return gradeMatching(d, k, a)
	case Ordering:
		return gradeOrdering(d, k, a)
	case Cloze:
		return gradeCloze(d, k, a)
	case Numeric:
		got, ok := ParseNumber(a.Text)
		if !ok || k.Number == nil {
			return 0
		}
		if within(got, *k.Number, k.Tolerance) {
			return 1
		}
		return 0
	case ShortText:
		got := Normalize(a.Text)
		if got == "" {
			return 0
		}
		for _, acc := range k.Accepted {
			if Normalize(acc) == got {
				return 1
			}
		}
		return 0
	case Single:
		if len(a.Choices) == 1 && len(k.Correct) == 1 && a.Choices[0] == k.Correct[0] {
			return 1
		}
		return 0
	case Multiple:
		if len(k.Correct) == 0 {
			return 0
		}
		picked := map[string]bool{}
		for _, id := range a.Choices {
			picked[id] = true
		}
		right, wrong := 0, 0
		for id := range picked {
			if slices.Contains(k.Correct, id) {
				right++
			} else {
				wrong++
			}
		}
		if !d.PartialCredit {
			if wrong == 0 && right == len(k.Correct) {
				return 1
			}
			return 0
		}
		return math.Max(0, float64(right-wrong)/float64(len(k.Correct)))
	}
	return 0
}
