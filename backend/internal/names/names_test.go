package names

import (
	"strings"
	"testing"
)

func TestLatin(t *testing.T) {
	for _, c := range []struct {
		in, want, code string
	}{
		{"  Amina   Benali ", "Amina Benali", ""},
		{"Hélène Lefèvre", "Hélène Lefèvre", ""},
		{"N'Diaye", "N'Diaye", ""},
		{"N’Diaye", "N’Diaye", ""},
		{"Aït-Ben Ali", "Aït-Ben Ali", ""},
		{"J. Martin", "J. Martin", ""},
		{"Çağla Øster", "Çağla Øster", ""},
		{"He\u0301le\u0300ne", "Hélène", ""}, // NFD input stored as NFC
		{"Amina\u00a0Benali", "Amina Benali", ""},
		{strings.Repeat("a", 200), strings.Repeat("a", 200), ""},
		{strings.Repeat("é", 200), strings.Repeat("é", 200), ""},
		{"", "", CodeInvalid},
		{"   ", "", CodeInvalid},
		{strings.Repeat("a", 201), "", CodeInvalid},
		{"Amina\u200fBenali", "", CodeInvalid}, // right-to-left mark
		{"Amina\u202eBenali", "", CodeInvalid}, // bidi override
		{"Amina\u200bBenali", "", CodeInvalid}, // zero-width space
		{"Amina\tBenali", "", CodeInvalid},     // control
		{"Amina\xffBenali", "", CodeInvalid},   // invalid UTF-8
		{"Amina 2", "", CodeNotLatin},          // digit
		{"أمينة", "", CodeNotLatin},            // Arabic
		{"Amina أمينة", "", CodeNotLatin},      // mixed scripts
		{"Анна", "", CodeNotLatin},             // Cyrillic
		{"Amina@", "", CodeNotLatin},           // symbol
		{"- . '", "", CodeNotLatin},            // no letter
		{"Amina\u064e", "", CodeNotLatin},      // an Arabic mark on a Latin letter
		{"\uff21mina", "", CodeNotLatin},       // full-width Latin letter
		{"Maria ª", "", CodeNotLatin},          // ordinal indicator
		{"1º Ana", "", CodeNotLatin},
		{"Ana\u034fbel", "", CodeNotLatin}, // combining grapheme joiner
	} {
		got, err := Latin(c.in)
		code := ""
		if err != nil {
			code = err.Code
		}
		if got != c.want || code != c.code {
			t.Errorf("Latin(%q) = %q, %q; want %q, %q", c.in, got, code, c.want, c.code)
		}
	}
}

func TestArabic(t *testing.T) {
	for _, c := range []struct {
		in   string
		want *string
		code string
	}{
		{"", nil, ""},
		{"   ", nil, ""},
		{"  أمينة   بنعلي ", ptr("أمينة بنعلي"), ""},
		{"مُحَمَّد", ptr("مُحَمَّد"), ""},     // tashkeel kept
		{"محـــمد", ptr("محمد"), ""},          // tatweel dropped
		{"آيت-بن علي", ptr("آيت-بن علي"), ""}, // hyphen
		{"ا\u0654مينة", ptr("أمينة"), ""},     // NFD input composed
		{strings.Repeat("ب", 200), ptr(strings.Repeat("ب", 200)), ""},
		{strings.Repeat("ب", 200) + "ـ", ptr(strings.Repeat("ب", 200)), ""},
		{strings.Repeat("ب", 201), nil, CodeInvalidAr},
		{"أمينة\u200fبنعلي", nil, CodeInvalidAr},           // right-to-left mark
		{"أمينة\u061c", nil, CodeInvalidAr},                // Arabic letter mark
		{"أمينة\u200c", nil, CodeInvalidAr},                // zero-width non-joiner
		{"أمينة Amina", nil, CodeArNotArabic},              // mixed scripts
		{"أمينة 2", nil, CodeArNotArabic},                  // digit
		{"أمينة ٢", nil, CodeArNotArabic},                  // Arabic-Indic digit
		{"أمينة،", nil, CodeArNotArabic},                   // Arabic comma
		{"ـــ", nil, CodeArNotArabic},                      // tatweel only
		{"\u064e", nil, CodeArNotArabic},                   // a mark alone
		{"\ufee3\ufea4\ufee4\ufeaa", nil, CodeArNotArabic}, // presentation forms
		{"محمد\ufdf2", nil, CodeArNotArabic},               // a ligature
		{"محمد\u06e5", nil, CodeArNotArabic},               // small waw, outside the CHECK
		{"محمد\u0870", nil, CodeArNotArabic},               // extended-B letter, outside the CHECK
		{"\U0001ee00", nil, CodeArNotArabic},               // mathematical alphabetic symbol
		{"مُحَمَّدٌ\u0657", ptr("مُحَمَّدٌ\u0657"), ""},    // marks kept
	} {
		got, err := Arabic(c.in)
		code := ""
		if err != nil {
			code = err.Code
		}
		if code != c.code || (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
			t.Errorf("Arabic(%q) = %v, %q; want %v, %q", c.in, deref(got), code, deref(c.want), c.code)
		}
	}
}

func TestPick(t *testing.T) {
	ar := "أمينة"
	empty := ""
	for _, c := range []struct {
		ar     *string
		locale string
		want   string
	}{
		{&ar, "ar", ar}, {&ar, "fr", "Amina"}, {nil, "ar", "Amina"}, {&empty, "ar", "Amina"}, {&ar, "", "Amina"},
	} {
		if got := Pick("Amina", c.ar, c.locale); got != c.want {
			t.Errorf("Pick(%v, %q) = %q", deref(c.ar), c.locale, got)
		}
	}
}

func TestHasArabicLetter(t *testing.T) {
	if !HasArabicLetter("Amina أمينة") || HasArabicLetter("Amina") || HasArabicLetter("ـ") {
		t.Error("HasArabicLetter")
	}
}

func ptr(s string) *string { return &s }

func deref(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}

func TestOther(t *testing.T) {
	ar := "أمينة"
	empty := ""
	for _, c := range []struct {
		ar     *string
		locale string
		want   string
	}{
		{&ar, "ar", "Amina"}, {&ar, "fr", ar}, {nil, "ar", "<nil>"}, {nil, "fr", "<nil>"}, {&empty, "fr", "<nil>"}, {&ar, "", ar},
	} {
		if got := deref(Other("Amina", c.ar, c.locale)); got != c.want {
			t.Errorf("Other(%v, %q) = %q", deref(c.ar), c.locale, got)
		}
	}
	if Alt("") != nil || deref(Alt("x")) != "x" {
		t.Error("Alt")
	}
}
