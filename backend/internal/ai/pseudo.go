package ai

// The pseudonymizer of grading suggestions (M9-T05a, M9 decision 8): the
// student's own name, email and student number found in their text are
// replaced by [étudiant] before it is sent. The prompt builder never
// receives an id (account, member, attempt) or the student's identity
// beyond this replacement. Spec: docs/specs/ai.md ("Grading suggestions").

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Pseudonym stands for the student wherever they named themselves.
const Pseudonym = "[étudiant]"

// identity is what identifies a student in their own text.
type identity struct {
	name, email, studentNumber, institutionalEmail string
}

// minNamePart: name parts shorter than this ("El", "de") are left alone:
// alone they are common words, not the student; the full name still goes.
const minNamePart = 3

// terms are the strings to replace, longest first so a full name goes
// before its parts.
func (id identity) terms() []string {
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if utf8.RuneCountInString(s) >= minNamePart && !slices.ContainsFunc(out, func(t string) bool { return strings.EqualFold(t, s) }) {
			out = append(out, s)
		}
	}
	for _, e := range []string{id.email, id.institutionalEmail} {
		add(e)
		if at := strings.LastIndexByte(e, '@'); at > 0 {
			// The address's local part alone ("badr.alami"), often a signature.
			add(e[:at])
		}
	}
	add(id.studentNumber)
	name := strings.Join(strings.Fields(id.name), " ")
	add(name)
	for _, part := range strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) && r != '\'' && r != '’' }) {
		add(part)
	}
	slices.SortStableFunc(out, func(a, b string) int { return utf8.RuneCountInString(b) - utf8.RuneCountInString(a) })
	return out
}

// wordChar is a letter, a digit or an underscore: a term is replaced only
// where it is not part of a longer word ("Ali" in "Alignement" stays).
func wordChar(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.Is(unicode.Mn, r) || r == '_'
}

// pseudonymize replaces each of the student's terms found in text, as a
// whole word and whatever its case, by Pseudonym. Spaces inside a name may
// be any run of spaces.
func pseudonymize(text string, id identity) string {
	for _, t := range id.terms() {
		parts := strings.Fields(t)
		for i, p := range parts {
			parts[i] = regexp.QuoteMeta(p)
		}
		re := regexp.MustCompile(`(?i)` + strings.Join(parts, `\s+`))
		text = replaceWhole(text, re)
	}
	return text
}

// replaceWhole replaces re's matches that stand as whole words.
func replaceWhole(text string, re *regexp.Regexp) string {
	var b strings.Builder
	last := 0
	for _, m := range re.FindAllStringIndex(text, -1) {
		before, _ := utf8.DecodeLastRuneInString(text[:m[0]])
		after, _ := utf8.DecodeRuneInString(text[m[1]:])
		if (m[0] > 0 && wordChar(before)) || (m[1] < len(text) && wordChar(after)) {
			continue
		}
		b.WriteString(text[last:m[0]])
		b.WriteString(Pseudonym)
		last = m[1]
	}
	if last == 0 {
		return text
	}
	b.WriteString(text[last:])
	return b.String()
}
