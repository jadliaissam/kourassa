// Package names checks and picks a person's names (docs/plans/NAMES.md): the
// Latin-script name (accounts.display_name, required) and the Arabic-script
// name (accounts.display_name_ar, optional). Every writer of an account's
// names goes through it; official-list cells keep their own cleaning.
package names

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// MaxLen is the longest name, in code points after normalisation.
const MaxLen = 200

// Error codes (400).
const (
	CodeInvalid     = "invalid_name"       // empty, too long, control or format characters
	CodeNotLatin    = "name_not_latin"     // another script, a digit or a symbol in the Latin name
	CodeInvalidAr   = "invalid_name_ar"    // as CodeInvalid, for the Arabic name
	CodeArNotArabic = "name_ar_not_arabic" // Latin letters, digits or symbols in the Arabic name
)

const (
	tatweel          = '\u0640'
	rightSingleQuote = '\u2019'
)

func invalid() *httpx.Error {
	return httpx.BadRequest(CodeInvalid, "a name of 1 to 200 characters is required")
}

func invalidAr() *httpx.Error {
	return httpx.BadRequest(CodeInvalidAr, "the Arabic name has 1 to 200 characters")
}

func notLatin() *httpx.Error {
	return httpx.BadRequest(CodeNotLatin, "the name is written in Latin letters (spaces, - ' and . allowed)")
}

func notArabic() *httpx.Error {
	return httpx.BadRequest(CodeArNotArabic, "the Arabic name is written in Arabic letters (spaces and - allowed)")
}

// hidden is a character that changes or hides what is shown: controls,
// bidi formats and zero-width characters (all of category Cc or Cf).
func hidden(r rune) bool { return unicode.Is(unicode.Cc, r) || unicode.Is(unicode.Cf, r) }

// normalize applies NFC, refuses hidden characters and invalid UTF-8
// (ok false), trims and collapses inner white space to one space.
func normalize(s string) (string, bool) {
	if !utf8.ValidString(s) || strings.ContainsFunc(s, hidden) {
		return "", false
	}
	return strings.Join(strings.Fields(norm.NFC.String(s)), " "), true
}

// arabicLetters are the code points the Arabic field accepts as letters:
// the ranges of the accounts_display_name_ar_check CHECK (migration 00157;
// TestArabicLettersMatchCheck compares them), without the presentation forms
// (U+FB50–U+FDFF, U+FE70–U+FEFF), which NFC keeps and the CHECK refuses.
var arabicLetters = &unicode.RangeTable{R16: []unicode.Range16{
	{Lo: 0x0620, Hi: 0x063F, Stride: 1}, {Lo: 0x0641, Hi: 0x064A, Stride: 1},
	{Lo: 0x066E, Hi: 0x066F, Stride: 1}, {Lo: 0x0671, Hi: 0x06D3, Stride: 1},
	{Lo: 0x06D5, Hi: 0x06D5, Stride: 1}, {Lo: 0x06EE, Hi: 0x06EF, Stride: 1},
	{Lo: 0x06FA, Hi: 0x06FC, Stride: 1}, {Lo: 0x06FF, Hi: 0x06FF, Stride: 1},
	{Lo: 0x0750, Hi: 0x077F, Stride: 1}, {Lo: 0x08A0, Hi: 0x08C9, Stride: 1},
}}

// arabicMarks are the marks the Arabic field accepts after a letter:
// tashkeel (U+064B–U+065F, U+0670) and the script's other combining marks.
// The backfill of migration 00157 uses the same ranges.
var arabicMarks = &unicode.RangeTable{R16: []unicode.Range16{
	{Lo: 0x0610, Hi: 0x061A, Stride: 1}, {Lo: 0x064B, Hi: 0x065F, Stride: 1},
	{Lo: 0x0670, Hi: 0x0670, Stride: 1}, {Lo: 0x06D6, Hi: 0x06DC, Stride: 1},
	{Lo: 0x06DF, Hi: 0x06E4, Stride: 1}, {Lo: 0x06E7, Hi: 0x06E8, Stride: 1},
	{Lo: 0x06EA, Hi: 0x06ED, Stride: 1}, {Lo: 0x08CA, Hi: 0x08E1, Stride: 1},
	{Lo: 0x08E3, Hi: 0x08FF, Stride: 1},
}}

// IsArabicLetter reports whether r is a letter the Arabic field accepts.
// Tatweel is not one.
func IsArabicLetter(r rune) bool { return unicode.Is(arabicLetters, r) && unicode.IsLetter(r) }

// isLatinLetter reports whether r is a letter of the Latin script, except
// the full-width forms and the ordinal indicators ª and º.
func isLatinLetter(r rune) bool {
	return unicode.Is(unicode.Latin, r) && unicode.IsLetter(r) && !(r >= 0xFF00 && r <= 0xFFEF) && r != 0x00AA && r != 0x00BA
}

// latinMarks are the combining diacritics of the Latin script (U+034F, the
// invisible combining grapheme joiner, aside).
var latinMarks = &unicode.RangeTable{R16: []unicode.Range16{
	{Lo: 0x0300, Hi: 0x034E, Stride: 1}, {Lo: 0x0350, Hi: 0x036F, Stride: 1}, {Lo: 0x1AB0, Hi: 0x1AFF, Stride: 1},
	{Lo: 0x1DC0, Hi: 0x1DFF, Stride: 1}, {Lo: 0xFE20, Hi: 0xFE2F, Stride: 1},
}}

// isArabicMark reports whether r is a mark the Arabic field accepts.
func isArabicMark(r rune) bool { return unicode.Is(unicode.Mn, r) && unicode.Is(arabicMarks, r) }

// HasArabicLetter reports whether s holds a letter of the Arabic script.
func HasArabicLetter(s string) bool { return strings.ContainsFunc(s, IsArabicLetter) }

// fault is why a name is refused.
type fault int

const (
	faultNone    fault = iota
	faultInvalid       // empty, too long, a control, bidi or zero-width character
	faultScript        // a character the field's script rules refuse
)

// latin normalises s and checks it as a Latin-script name of at most max
// code points.
func latin(s string, max int) (string, fault) {
	name, ok := normalize(s)
	if !ok || name == "" || utf8.RuneCountInString(name) > max {
		return "", faultInvalid
	}
	letters, prevLetter := 0, false
	for _, r := range name {
		switch {
		case isLatinLetter(r):
			letters++
			prevLetter = true
		case prevLetter && unicode.Is(latinMarks, r):
			// A combining mark the NFC form keeps apart, on a Latin letter.
		case r == ' ' || r == '-' || r == '\'' || r == rightSingleQuote || r == '.':
			prevLetter = false
		default:
			return "", faultScript
		}
	}
	if letters == 0 {
		return "", faultScript
	}
	return name, faultNone
}

// arabic normalises s, removes tatweel and checks it as an Arabic-script
// name of at most max code points; "" with faultNone when s is empty or
// white space.
func arabic(s string, max int) (string, fault) {
	name, ok := normalize(s)
	if !ok {
		return "", faultInvalid
	}
	if name == "" {
		return "", faultNone
	}
	name = strings.Join(strings.Fields(strings.ReplaceAll(name, string(tatweel), "")), " ")
	if utf8.RuneCountInString(name) > max {
		return "", faultInvalid
	}
	letters, prevLetter := 0, false
	for _, r := range name {
		switch {
		case IsArabicLetter(r):
			letters++
			prevLetter = true
		case prevLetter && isArabicMark(r):
			// Tashkeel and other marks on an Arabic letter.
		case r == ' ' || r == '-':
			prevLetter = false
		default:
			return "", faultScript
		}
	}
	if letters == 0 {
		return "", faultScript
	}
	return name, faultNone
}

// Latin returns the Latin-script name, normalised, or a 400: invalid_name
// (empty, over MaxLen, a control, bidi or zero-width character) or
// name_not_latin (no letter, or a character other than a Latin letter, its
// combining marks, a space, - ' ’ or .).
func Latin(s string) (string, *httpx.Error) {
	name, f := latin(s, MaxLen)
	switch f {
	case faultInvalid:
		return "", invalid()
	case faultScript:
		return "", notLatin()
	}
	return name, nil
}

// Arabic returns the Arabic-script name, normalised with tatweel removed, or
// nil when s is empty or white space (the name is cleared), or a 400:
// invalid_name_ar (over MaxLen, a control, bidi or zero-width character) or
// name_ar_not_arabic (no Arabic letter, or a character other than an Arabic
// letter, its marks, a space or -).
func Arabic(s string) (*string, *httpx.Error) {
	name, f := arabic(s, MaxLen)
	switch f {
	case faultInvalid:
		return nil, invalidAr()
	case faultScript:
		return nil, notArabic()
	}
	if name == "" {
		return nil, nil
	}
	return &name, nil
}

// Pick is the name shown in locale: the Arabic one in "ar" when there is
// one, else the Latin one.
func Pick(latin string, arabic *string, locale string) string {
	if locale == "ar" && arabic != nil && *arabic != "" {
		return *arabic
	}
	return latin
}

// Other is the version of a name that Pick does not choose (the Go side of
// app_alt_name, 00159): nil when there is no Arabic name.
func Other(latin string, arabic *string, locale string) *string {
	if arabic == nil || *arabic == "" {
		return nil
	}
	if locale == "ar" {
		return &latin
	}
	return arabic
}

// ArabicIfValid is s as an Arabic-script name when it is a valid one, else
// nil: a name from elsewhere (Google's profile) fills the Arabic field only
// when it fits it.
func ArabicIfValid(s string) *string {
	ar, err := Arabic(s)
	if err != nil {
		return nil
	}
	return ar
}

// Shown is a shown name read through an outer join, which the query
// coalesces to the empty text because the generated code cannot tell a
// function's null: nil when no account was joined. A stored name is never
// empty (1 to 200 code points).
func Shown(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// Alt is the version of a name that is not shown (app_alt_name, 00159),
// which the query coalesces to the empty text for the same reason as Shown:
// nil when the account has no Arabic name (docs/plans/NAMES.md decision 9).
func Alt(s string) *string { return Shown(s) }
