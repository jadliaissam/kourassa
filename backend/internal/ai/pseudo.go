package ai

// The pseudonymizer of grading suggestions (M9-T05a, M9 decision 8): the
// student's own names (Latin and Arabic script, docs/plans/NAMES.md decision
// 12), email and student number found in their text are replaced by
// [étudiant] before it is sent. The prompt builder never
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
	// nameAr is the Arabic-script name, "" when unset.
	nameAr string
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
	for _, n := range []string{id.name, id.nameAr} {
		// Marks and tatweel go: the pattern accepts them after any
		// character, and a mark would split an Arabic name into bits.
		name := strings.Join(strings.Fields(strings.Map(func(r rune) rune {
			if ignorable(r) {
				return -1
			}
			return r
		}, n)), " ")
		add(name)
		for _, part := range strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) && r != '\'' && r != '’' }) {
			add(part)
		}
	}
	slices.SortStableFunc(out, func(a, b string) int { return utf8.RuneCountInString(b) - utf8.RuneCountInString(a) })
	return out
}

// wordChar is a letter, a digit or an underscore: a term is replaced only
// where it is not part of a longer word ("Ali" in "Alignement" stays).
func wordChar(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.Is(unicode.Mn, r) || r == '_'
}

// ignorable is a character a writer may add to or leave out of a name
// without changing it: a combining mark (Arabic tashkeel, a Latin accent
// typed apart) or the Arabic tatweel.
func ignorable(r rune) bool { return unicode.Is(unicode.Mn, r) || r == 0x0640 }

// arabicVariants are the Arabic letters a writer swaps for one another in a
// name: the alef forms, ta marbuta and ha, alef maqsura, ya and ya with
// hamza, waw and waw with hamza. Each stands for its whole class.
var arabicVariants = map[rune]string{}

func init() {
	for _, class := range []string{"أإآاٱ", "ةه", "ىيئ", "ؤو"} {
		for _, r := range class {
			arabicVariants[r] = "[" + class + "]"
		}
	}
}

// arabicPrefix is the one-letter prefix written on an Arabic word: and,
// then, with, for, as (و ف ب ل ك).
const arabicPrefix = `[وفبلك][\p{Mn}\x{0640}]*`

// pattern matches t whatever its case, with any run of spaces where t has
// one, with or without marks and tatweel after each character, and with the
// Arabic letter variants as one. Its group 1 is a one-letter Arabic prefix
// (kept by replaceWhole), allowed before a term that starts with an Arabic
// letter, empty otherwise.
func pattern(t string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString(`(?i)(`)
	if first, _ := utf8.DecodeRuneInString(t); unicode.Is(unicode.Arabic, first) && unicode.IsLetter(first) {
		b.WriteString(`(?:` + arabicPrefix + `)?`)
	}
	b.WriteString(`)`)
	for i, p := range strings.Fields(t) {
		if i > 0 {
			b.WriteString(`\s+`)
		}
		for _, r := range p {
			if class, ok := arabicVariants[r]; ok {
				b.WriteString(class)
			} else {
				b.WriteString(regexp.QuoteMeta(string(r)))
			}
			b.WriteString(`[\p{Mn}\x{0640}]*`)
		}
	}
	return regexp.MustCompile(b.String())
}

// pseudonymize replaces each of the student's terms found in text, as a
// whole word and whatever its case, by Pseudonym.
func pseudonymize(text string, id identity) string {
	for _, t := range id.terms() {
		text = replaceWhole(text, pattern(t))
	}
	return text
}

// replaceWhole replaces re's matches that stand as whole words, keeping the
// prefix of group 1 ("و" in "وأمينة").
func replaceWhole(text string, re *regexp.Regexp) string {
	var b strings.Builder
	last := 0
	for _, m := range re.FindAllStringSubmatchIndex(text, -1) {
		before, _ := utf8.DecodeLastRuneInString(text[:m[0]])
		after, _ := utf8.DecodeRuneInString(text[m[1]:])
		if (m[0] > 0 && wordChar(before)) || (m[1] < len(text) && wordChar(after)) {
			continue
		}
		b.WriteString(text[last:m[0]])
		b.WriteString(text[m[2]:m[3]])
		b.WriteString(Pseudonym)
		last = m[1]
	}
	if last == 0 {
		return text
	}
	b.WriteString(text[last:])
	return b.String()
}
