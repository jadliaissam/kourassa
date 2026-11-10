package questions_test

import (
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/questions"
)

// TestNormalize is M3-T02's acceptance check: the table of what two answers
// may differ by and still be the same, in French and in Arabic.
func TestNormalize(t *testing.T) {
	same := map[string][][2]string{
		"fr": {
			{"Rabat", "rabat"},
			{"RABAT", "rabat"},
			{"  Tri   fusion ", "tri fusion"},
			{"tri fusion", "tri fusion"},
			{"tri\tfusion\n", "tri fusion"},
			{"Épée", "epee"},
			{"élève", "ELEVE"},
			{"Noël", "noel"},
			{"garçon", "garcon"},
			{"où", "ou"},
			{"élève", "élève"}, // combining accents
			{"l’algorithme", "l'algorithme"},
			{"l‘algorithme", "l'algorithme"},
			{"peut–être", "peut-être"},
			{"O(n log n)", "o(n  LOG n)"},
			{"ﬁle", "file"},   // ligature
			{"ＡＢＣ", "abc"},    // full-width letters
			{"pile​", "pile"}, // zero-width space
			{"‮pile", "pile"}, // bidi override
			{"Œuvre", "œuvre"},
		},
		"ar": {
			{"الرِّبَاطُ", "الرباط"}, // tashkeel
			{"مُحَمَّدٌ", "محمد"},
			{"الـــرباط", "الرباط"}, // tatweel
			{"أحمد", "احمد"},        // hamza on alef
			{"إسلام", "اسلام"},      // hamza under alef
			{"آمنة", "امنه"},        // alef madda, ta marbuta
			{"ٱلله", "الله"},        // alef wasla
			{"مدرسة", "مدرسه"},      // ta marbuta / ha
			{"مستشفى", "مستشفي"},    // alef maqsura / ya
			{"مسؤول", "مسوول"},      // hamza on waw
			{"قائمة", "قايمه"},      // hamza on ya
			{"رحمٰن", "رحمن"},       // dagger alef
			{"  خوارزمية   الفرز ", "خوارزميه الفرز"},
			{"کتاب", "كتاب"},      // Persian kaf
			{"علی", "علي"},        // Persian ya
			{"١٢٣", "123"},        // Arabic-Indic digits
			{"۴۵", "45"},          // extended digits
			{"ال‌رباط", "الرباط"}, // zero-width non-joiner
		},
	}
	for lang, rows := range same {
		for _, row := range rows {
			if a, b := questions.Normalize(row[0]), questions.Normalize(row[1]); a != b {
				t.Errorf("%s: %q and %q differ: %q, %q", lang, row[0], row[1], a, b)
			}
		}
	}
	different := map[string][][2]string{
		"fr": {{"pile", "file"}, {"tri fusion", "trifusion"}, {"a.b", "ab"}, {"12", "21"}, {"œuvre", "oeuvre"}, {"x+1", "x-1"}},
		"ar": {{"كتاب", "كتب"}, {"علم", "عمل"}, {"سماء", "سما"}, {"قرأ", "قرء"}, {"الرباط", "رباط"}},
	}
	for lang, rows := range different {
		for _, row := range rows {
			if a, b := questions.Normalize(row[0]), questions.Normalize(row[1]); a == b {
				t.Errorf("%s: %q and %q are the same: %q", lang, row[0], row[1], a)
			}
		}
	}
	for in, want := range map[string]string{"": "", "   ": "", "́": "", " A  b ": "a b", "ـ": ""} {
		if got := questions.Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseNumber(t *testing.T) {
	for in, want := range map[string]float64{
		"3.14": 3.14, "3,14": 3.14, " 3,14 ": 3.14, "-2": -2, "−2": -2, "+7": 7, "1 234,5": 1234.5, "1 234": 1234,
		"٣٫١٤": 3.14, "٣,١٤": 3.14, "۱۲": 12, ".5": 0.5, "5.": 5, "0": 0, "007": 7,
	} {
		if got, ok := questions.ParseNumber(in); !ok || got != want {
			t.Errorf("ParseNumber(%q) = %v %v, want %v", in, got, ok, want)
		}
	}
	for _, in := range []string{"", " ", ".", "-", "+.", "1,234.5", "1.2.3", "1e3", "0x10", "trois", "3 pommes", "1/2", "--1", "1-", "NaN", "Inf", "٣٫١٫٤"} {
		if got, ok := questions.ParseNumber(in); ok {
			t.Errorf("ParseNumber(%q) = %v, want a refusal", in, got)
		}
	}
}

func TestBuildAndGradeNumericShortText(t *testing.T) {
	_, k, err := questions.Build(questions.Numeric, questions.Input{Number: ptr(3.14), Tolerance: ptr(0.01)}, nil, ids())
	if err != nil || *k.Number != 3.14 || k.Tolerance != 0.01 {
		t.Fatalf("numeric: %+v %v", k, err)
	}
	for in, want := range map[string]float64{"3.14": 1, "3,15": 1, "3.13": 1, "٣٫١٤": 1, "3.16": 0, "3.12": 0, "3": 0, "": 0, "pi": 0, "-3.14": 0} {
		if got := questions.Grade(questions.Numeric, questions.Data{}, k, questions.Answer{Text: in}); got != want {
			t.Errorf("numeric %q: %v, want %v", in, got, want)
		}
	}
	// Exact: decimal fractions compare as written, not as their binary sums.
	_, exact, _ := questions.Build(questions.Numeric, questions.Input{Number: ptr(0.3)}, nil, ids())
	for in, want := range map[string]float64{"0,3": 1, "0.30": 1, ".3": 1, "0.3000001": 0, "0.31": 0} {
		if got := questions.Grade(questions.Numeric, questions.Data{}, exact, questions.Answer{Text: in}); got != want {
			t.Errorf("exact %q: %v, want %v", in, got, want)
		}
	}
	_, zero, _ := questions.Build(questions.Numeric, questions.Input{Number: ptr(0.0)}, nil, ids())
	if questions.Grade(questions.Numeric, questions.Data{}, zero, questions.Answer{Text: "0"}) != 1 || questions.Grade(questions.Numeric, questions.Data{}, zero, questions.Answer{Text: ""}) != 0 {
		t.Error("zero: 0 is right and no answer is not")
	}
	for name, in := range map[string]questions.Input{
		"no number":          {},
		"too large":          {Number: ptr(1e13)},
		"seven decimals":     {Number: ptr(0.1234567)},
		"negative tolerance": {Number: ptr(1.0), Tolerance: ptr(-0.1)},
	} {
		if _, _, err := questions.Build(questions.Numeric, in, nil, ids()); err == nil {
			t.Errorf("numeric, %s: accepted", name)
		}
	}

	_, st, err := questions.Build(questions.ShortText, questions.Input{Accepted: []string{" Tri  fusion ", "tri fusion", "", "Merge sort", "ترتيب الدمج"}}, nil, ids())
	if err != nil || len(st.Accepted) != 3 || st.Accepted[0] != "Tri fusion" {
		t.Fatalf("short text: %+v %v", st, err)
	}
	for in, want := range map[string]float64{"tri fusion": 1, "TRI  FUSION ": 1, "merge sort": 1, "ترتيبُ الدَّمج": 1, "ترتيب الدمج": 1, "tri rapide": 0, "": 0, "  ": 0, "trifusion": 0} {
		if got := questions.Grade(questions.ShortText, questions.Data{}, st, questions.Answer{Text: in}); got != want {
			t.Errorf("short text %q: %v, want %v", in, got, want)
		}
	}
	eleven := make([]string, 11)
	for i := range eleven {
		eleven[i] = string(rune('a' + i))
	}
	for name, in := range map[string][]string{"none": nil, "blank": {" ", ""}, "eleven": eleven, "only marks": {"́"}, "two lines": {"a\x00b"}} {
		if _, _, err := questions.Build(questions.ShortText, questions.Input{Accepted: in}, nil, ids()); code(err) != "invalid_answer" {
			t.Errorf("short text, %s: %v", name, err)
		}
	}
}
