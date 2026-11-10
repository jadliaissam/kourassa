package questions

import (
	"math"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// arabicLetters folds the Arabic letter variants students mix freely when
// typing: the alef forms, ta marbuta / ha and alef maqsura / ya. Persian and
// Urdu keyboards' kaf and ya are folded to the Arabic ones. (The hamza of
// أ إ آ ؤ ئ is a combining mark once decomposed and goes with the diacritics:
// the seat letter stays.)
var arabicLetters = map[rune]rune{
	'ٱ': 'ا',
	'ى': 'ي', 'ی': 'ي',
	'ة': 'ه',
	'ک': 'ك',
}

// before runs ahead of the decomposition: characters NFKD would turn into
// something a later rule cannot recognize (the acute accent used as an
// apostrophe becomes a space and a combining accent), and the Latin
// ligatures it leaves alone but phone keyboards rarely offer.
var before = strings.NewReplacer(
	"´", "'", "′", "'",
	"œ", "oe", "Œ", "oe", "æ", "ae", "Æ", "ae", "ß", "ss", "ẞ", "ss",
)

// trailing is the punctuation a phone keyboard or habit adds after an answer
// ("Rabat." after a double space).
const trailing = " .!،؛;:"

// Normalize returns the form in which two short-text answers are compared.
// It ignores:
//   - case and accents ("Épée" = "epee"), ligatures and width forms
//     ("cœur" = "coeur", "ﬁ" = "fi");
//   - Arabic diacritics (tashkeel, the dagger alef, Quranic marks) and the
//     tatweel;
//   - Arabic letter variants (arabicLetters; the hamza on or under a letter);
//   - the kind of apostrophe and of dash, invisible format characters, and
//     any run of spaces (leading, trailing, repeated, no-break);
//   - punctuation closing the answer (a full stop, an exclamation mark, a
//     comma or a colon at the end).
//
// Digits are compared as Latin digits (Arabic-Indic ones are converted).
// Other punctuation is kept: "a.b" is not "ab". A mark on a symbol is kept
// too, since it changes the meaning: "≠" is not "=".
func Normalize(s string) string {
	var b strings.Builder
	space := false
	var base rune // the last character written, 0 after a space or at the start
	for _, r := range norm.NFKD.String(before.Replace(s)) {
		switch {
		case unicode.Is(unicode.Mn, r):
			// A mark on a letter is an accent, a vowel sign or a hamza: gone.
			// On anything else it is part of a symbol (the stroke of "≠").
			if base != 0 && !unicode.IsLetter(base) && !unicode.IsDigit(base) {
				b.WriteRune(r)
			}
			continue
		case unicode.Is(unicode.Cf, r), r == 'ـ':
			// Format characters (bidi marks, zero-width joiners) and tatweel.
			continue
		case unicode.IsSpace(r), unicode.IsControl(r):
			space = true
			base = 0
			continue
		}
		if space && b.Len() > 0 {
			b.WriteByte(' ')
		}
		space = false
		if to, ok := arabicLetters[r]; ok {
			r = to
		}
		switch {
		case r >= '٠' && r <= '٩':
			r = '0' + (r - '٠')
		case r >= '۰' && r <= '۹':
			r = '0' + (r - '۰')
		case r == '’' || r == '‘' || r == 'ʼ' || r == '`':
			r = '\''
		case r == '‐' || r == '‑' || r == '‒' || r == '–' || r == '—' || r == '−':
			r = '-'
		}
		r = unicode.ToLower(r)
		b.WriteRune(r)
		base = r
	}
	return strings.TrimRight(b.String(), trailing)
}

// ParseNumber reads a number as a student types it: Latin or Arabic-Indic
// digits; a decimal comma or point (Latin, the Arabic comma, or the Arabic
// decimal separator); a leading sign; spaces (or the Arabic thousands
// separator) around or between thousands. Nothing else: no exponent, no
// superscript or other digit-like character, and "1,234.5" is refused rather
// than guessed.
func ParseNumber(s string) (float64, bool) {
	var b strings.Builder
	dot, digits := false, 0
	for _, r := range s {
		switch {
		case unicode.IsSpace(r), unicode.Is(unicode.Cf, r), r == '٬':
			continue
		case r >= '٠' && r <= '٩':
			r = '0' + (r - '٠')
		case r >= '۰' && r <= '۹':
			r = '0' + (r - '۰')
		}
		switch {
		case r >= '0' && r <= '9':
			digits++
			b.WriteRune(r)
		case r == '.' || r == ',' || r == '٫' || r == '،':
			if dot {
				return 0, false
			}
			dot = true
			b.WriteByte('.')
		case (r == '-' || r == '−' || r == '+') && b.Len() == 0:
			if r != '+' {
				b.WriteByte('-')
			}
		default:
			return 0, false
		}
		if b.Len() > 40 {
			return 0, false
		}
	}
	if digits == 0 {
		return 0, false
	}
	f, err := strconv.ParseFloat(b.String(), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

// ulp is the gap between x and the next float64 above it.
func ulp(x float64) float64 {
	x = math.Abs(x)
	return math.Nextafter(x, math.Inf(1)) - x
}

// within reports whether got is within tolerance of want, the bounds
// included. The slack covers only the rounding of the decimal numbers
// involved (a few units in the last place), so 3.15 is within 0.01 of 3.14
// while 8000000007 is not 8000000000.
func within(got, want, tolerance float64) bool {
	slack := 4 * (ulp(math.Max(math.Abs(got), math.Abs(want))) + ulp(tolerance))
	return math.Abs(got-want) <= tolerance+slack
}
