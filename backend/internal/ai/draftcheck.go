package ai

// Drafts quality (UX7-T05s; docs/specs/ai.md "Drafts quality"). When a
// generation's drafts are stored, each gets a status and the list of the
// automatic checks behind it. The checks are deterministic and local: no
// extra model call, and nothing of the material leaves the server.

import (
	"crypto/sha256"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/questions"
)

// The drafts' statuses, by precedence: duplicate, off_source, review, ready.
const (
	StatusReady     = "ready"
	StatusReview    = "review"
	StatusDuplicate = "duplicate"
	StatusOffSource = "off_source"

	levelOK   = "ok"
	levelWarn = "warn"

	// maxChecks and maxDetail bound what a draft keeps (the table's CHECK).
	maxChecks = 12
	maxDetail = 200
	// pendingMax is how many live drafts of the course are read for the
	// duplicate check between drafts.
	pendingMax = 1000
)

// The checks' codes.
const (
	CheckRightAnswer      = "right_answer"
	CheckDistractors      = "distractors"
	CheckAnswersInChoices = "answers_in_choices"
	CheckBankDuplicate    = "bank_duplicate"
	CheckDraftDuplicate   = "draft_duplicate"
	CheckLanguage         = "language"
	CheckGuidance         = "guidance"          // essay, code: notes for grading present
	CheckBlankNumbers     = "blank_numbers"     // cloze: a typed blank's only answer is its own number
	CheckSourceQuote      = "source_quote"      // ok: the quote is in the material
	CheckSourceNotFound   = "source_not_found"  // warn, off_source: the quote is not in it
	CheckSourceMissing    = "source_missing"    // warn: asked, none came back
	CheckSourceUnverified = "source_unverified" // warn: only a topic, nothing to check against
)

// Check is one automatic check of a draft.
type Check struct {
	Code   string `json:"code"`
	Level  string `json:"level"`
	Detail string `json:"detail,omitempty"`
}

// material is one text the generation read, normalised for the quote check;
// item is the course page it came from (nil for the pasted text).
type material struct {
	item *uuid.UUID
	key  string
	bare string
}

var quoteFold = strings.NewReplacer("’", "'", "‘", "'", " ", " ", "“", `"`, "”", `"`, "«", `"`, "»", `"`)
var mdStrip = strings.NewReplacer("*", "", "_", "", "`", "", "#", "", ">", "", "~", "")

// quoteKey is a text in the form quotes are compared in: the duplicate key's
// folding (accents, case, whitespace) plus typographic quotes and spaces.
// Control and format characters (soft hyphen, zero width, bidi marks, BOM) are
// dropped, as cleanQuote drops them from the quote, so both sides fold alike.
func quoteKey(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) || (unicode.IsControl(r) && !unicode.IsSpace(r)) {
			return -1
		}
		return r
	}, quoteFold.Replace(s))
	return dupKey(s)
}

// Below this a quote proves nothing (a word found anywhere): it counts as
// unverified, never as found.
const (
	minQuoteWords = 5
	minQuoteChars = 25
)

func quoteLongEnough(q string) bool {
	k := quoteKey(q)
	return len(strings.Fields(k)) >= minQuoteWords || len([]rune(k)) >= minQuoteChars
}

// promptHash is a prompt's duplicate key as held in memory: a hash of its
// normalised form, so the sets do not keep the prompts' text.
func promptHash(s string) [16]byte {
	h := sha256.Sum256([]byte(dupKey(s)))
	return [16]byte(h[:16])
}

// bareKey is quoteKey without the Markdown marks a quote copied from the
// rendered text lacks.
func bareKey(s string) string { return strings.Join(strings.Fields(mdStrip.Replace(quoteKey(s))), " ") }

func newMaterial(item *uuid.UUID, text string) material {
	return material{item: item, key: quoteKey(text), bare: bareKey(text)}
}

// findQuote says whether quote is in one of the materials, and the page it was
// found in (nil for the pasted text).
func findQuote(ms []material, quote string) (found bool, item *uuid.UUID) {
	qk, qb := quoteKey(quote), bareKey(quote)
	if qk == "" {
		return false, nil
	}
	for _, m := range ms {
		if strings.Contains(m.key, qk) || (qb != "" && strings.Contains(m.bare, qb)) {
			return true, m.item
		}
	}
	return false, nil
}

// checkEnv is what the checks compare a draft to.
type checkEnv struct {
	language string
	cite     bool
	// materials: the pasted text and the pages as sent to the model.
	materials []material
	// bank and pending hold the promptHash of the active bank's prompts and of the
	// course's live drafts' (this run's too: the caller adds each stored one).
	bank, pending map[[16]byte]bool
}

// evaluate runs the checks of one draft: its status, the checks (12 at most,
// details cut to 200 characters) and the page its quote was found in.
func evaluate(d draft, env *checkEnv) (status string, checks []Check, item *uuid.UUID) {
	add := func(code string, ok bool, detail string) {
		c := Check{Code: code, Level: levelOK}
		if !ok {
			c.Level, c.Detail = levelWarn, firstRunes(detail, maxDetail)
		}
		if len(checks) < maxChecks {
			checks = append(checks, c)
		}
	}
	var data questions.Data
	var key questions.Key
	_ = json.Unmarshal(d.data, &data)
	_ = json.Unmarshal(d.key, &key)

	switch d.kind {
	case questions.Single, questions.Multiple:
		ids := map[string]bool{}
		for _, c := range data.Choices {
			ids[c.ID] = true
		}
		add(CheckRightAnswer, len(key.Correct) >= 1, "no right answer")
		add(CheckDistractors, len(data.Choices)-len(key.Correct) >= 1, "every choice is right: no distractor")
		add(CheckAnswersInChoices, !slices.ContainsFunc(key.Correct, func(id string) bool { return !ids[id] }), "a right answer is not among the choices")
	case questions.TrueFalse:
		add(CheckRightAnswer, key.Value != nil, "no answer")
	case questions.Numeric:
		add(CheckRightAnswer, key.Number != nil, "no answer")
	case questions.ShortText:
		add(CheckRightAnswer, len(key.Accepted) >= 1, "no accepted answer")
	case questions.Cloze:
		// Every blank has its answer (BuildCloze guarantees it for a generated
		// draft; the check is the same one the other kinds have).
		add(CheckRightAnswer, len(data.Cloze) >= 1 && len(key.Cloze) == len(data.Cloze), "a blank has no answer")
		// A typed blank whose only accepted answer is its position (1, 2, ...)
		// is the numbered marker written back as an answer, not a question.
		numbered := false
		for i, kb := range key.Cloze {
			if len(kb.Accepted) == 1 && strings.TrimSpace(kb.Accepted[0]) == strconv.Itoa(i+1) {
				numbered = true
			}
		}
		add(CheckBlankNumbers, !numbered, "a blank's only answer is its own number")
	case questions.Essay, questions.Code:
		// An essay or a code question is graded by the professor: without
		// notes there is nothing to grade against, so the draft is for review.
		add(CheckGuidance, strings.TrimSpace(key.Guidance) != "", "no grading notes: write what to look for")
	}

	pk := promptHash(firstRunes(d.prompt, activeCut))
	bankDup, draftDup := env.bank[pk], env.pending[pk]
	add(CheckBankDuplicate, !bankDup, "same prompt as an active question of the bank")
	add(CheckDraftDuplicate, !draftDup, "same prompt as another pending draft")

	text := d.prompt
	for _, c := range data.Choices {
		text += " " + c.Text
	}
	for _, b := range data.Cloze {
		for _, o := range b.Options {
			text += " " + o.Text
		}
	}
	// An essay's notes are prose; a code question's hold solution code that
	// the language heuristic would misread, so they are left out.
	if d.kind == questions.Essay {
		text += " " + key.Guidance
	}
	add(CheckLanguage, languageFits(env.language, text), "the text does not look like the requested language")

	offSource := false
	if env.cite {
		switch {
		case d.quote == nil:
			add(CheckSourceMissing, false, "no source passage came back")
		case len(env.materials) == 0:
			add(CheckSourceUnverified, false, "only a topic was given: the passage cannot be verified")
		case !quoteLongEnough(*d.quote):
			add(CheckSourceUnverified, false, "the passage is too short to verify")
		default:
			found, it := findQuote(env.materials, *d.quote)
			if found {
				item = it
				add(CheckSourceQuote, true, "")
			} else {
				offSource = true
				add(CheckSourceNotFound, false, "the cited passage is not in the material given")
			}
		}
	}
	status = StatusReady
	switch {
	case bankDup || draftDup:
		status = StatusDuplicate
	case offSource:
		status = StatusOffSource
	case slices.ContainsFunc(checks, func(c Check) bool { return c.Level == levelWarn }):
		status = StatusReview
	}
	return status, checks, item
}

// ---- language heuristic ------------------------------------------------------

var frWords = wordSet("le la les des du une est sont que qui dans pour avec ce cette ne pas quel quelle quels quelles comment combien et au aux sur par ou donc elle ils")
var enWords = wordSet("the of and is are to in that for with which what how does do an or be from it not this by at was were has have can")

// codeRe matches fenced code blocks and inline code: their words are not prose.
var codeRe = regexp.MustCompile("(?s)```.*?```|`[^`\n]*`")

func wordSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

// languageFits is a cheap check that text is in lang (fr, ar, en): the script
// for Arabic, then stopword counts for French against English. It only warns
// on a clear mismatch; a short text always fits.
func languageFits(lang, text string) bool {
	text = codeRe.ReplaceAllString(text, " ")
	letters, arabic := 0, 0
	for _, r := range text {
		if unicode.IsLetter(r) {
			letters++
			if unicode.Is(unicode.Arabic, r) {
				arabic++
			}
		}
	}
	if letters < 12 {
		return true
	}
	ratio := float64(arabic) / float64(letters)
	if lang == "ar" {
		return ratio >= 0.5
	}
	if ratio > 0.3 {
		return false
	}
	fr, en := 0, 0
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if frWords[w] {
			fr++
		}
		if enWords[w] {
			en++
		}
	}
	switch lang {
	case "fr":
		return !(en >= 3 && en > 2*fr)
	case "en":
		return !(fr >= 3 && fr > 2*en)
	}
	return true
}
