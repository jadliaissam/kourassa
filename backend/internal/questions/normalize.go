package questions

import (
	"math"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// arabicLetters folds the Arabic letter variants students mix freely when
// typing: the alef forms, the hamza seats, ta marbuta / ha and alef maqsura /
// ya. Persian and Urdu keyboards' kaf and ya are folded to the Arabic ones.
var arabicLetters = map[rune]rune{
	'أ': 'ا', 'إ': 'ا', 'آ': 'ا', 'ٱ': 'ا',
	'ؤ': 'و',
	'ئ': 'ي', 'ى': 'ي', 'ی': 'ي',
	'ة': 'ه',
	'ک': 'ك',
}

// Normalize returns the form in which two short-text answers are compared.
// It ignores:
//   - case and accents ("Épée" = "epee"; ligatures and width forms are
//     unfolded by NFKD, so "œuvre" stays itself but "ﬁ" = "fi");
//   - Arabic diacritics (tashkeel, the dagger alef, Quranic marks) and the
//     tatweel;
//   - Arabic letter variants (arabicLetters);
//   - the kind of apostrophe and of dash, invisible format characters, and
//     any run of spaces (leading, trailing, repeated, no-break).
//
// Digits are compared as Latin digits (Arabic-Indic ones are converted).
// Punctuation is kept: "a.b" is not "ab".
func Normalize(s string) string {
	var b strings.Builder
	space := false
	for _, r := range norm.NFKD.String(s) {
		switch {
		case unicode.Is(unicode.Mn, r), unicode.Is(unicode.Cf, r), r == 'ـ':
			// Combining marks (Latin accents after NFKD, Arabic tashkeel),
			// format characters (bidi marks, zero-width joiners) and tatweel.
			continue
		case unicode.IsSpace(r), unicode.IsControl(r):
			space = true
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
		case r == '’' || r == '‘' || r == 'ʼ' || r == '`' || r == '´':
			r = '\''
		case r == '‐' || r == '‑' || r == '‒' || r == '–' || r == '—' || r == '−':
			r = '-'
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// ParseNumber reads a number as a student types it: a decimal comma or point
// (Latin, or the Arabic decimal separator), Latin or Arabic-Indic digits, a
// leading sign, spaces around or as thousands separators. No exponent, no
// other separator: "1,234.5" is refused rather than guessed.
func ParseNumber(s string) (float64, bool) {
	var b strings.Builder
	dot := false
	for _, r := range Normalize(s) {
		switch {
		case r == ' ' || r == ' ':
			continue
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '.' || r == ',' || r == '٫':
			if dot {
				return 0, false
			}
			dot = true
			b.WriteByte('.')
		case (r == '-' || r == '+') && b.Len() == 0:
			b.WriteRune(r)
		default:
			return 0, false
		}
	}
	t := b.String()
	if t == "" || t == "." || strings.TrimLeft(t, "+-") == "" || strings.TrimLeft(t, "+-") == "." || len(t) > 40 {
		return 0, false
	}
	f, err := strconv.ParseFloat(t, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}
