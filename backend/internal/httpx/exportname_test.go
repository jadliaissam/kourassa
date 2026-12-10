package httpx

import (
	"mime"
	"strings"
	"testing"
	"time"
)

func parse(t *testing.T, cd string) (string, map[string]string) {
	t.Helper()
	kind, p, err := mime.ParseMediaType(cd)
	if err != nil || kind != "attachment" {
		t.Fatalf("not parseable: %q %v", cd, err)
	}
	return kind, p
}

func asciiOf(cd string) string {
	i := strings.Index(cd, `filename="`) + len(`filename="`)
	return cd[i : i+strings.Index(cd[i:], `"`)]
}

func TestExportDispositionExample(t *testing.T) {
	loc := time.FixedZone("+01", 3600)
	at := time.Date(2026, 11, 22, 15, 34, 5, 0, loc)
	cd := ExportDisposition("presences", "Algorithmique L3", "S1 2026-2027", "csv", at, loc)
	const want = "Algorithmique-L3_S1-2026-2027_presences_2026-11-22_1534.csv"
	_, p := parse(t, cd)
	if p["filename"] != want {
		t.Errorf("filename %q", p["filename"])
	}
	if asciiOf(cd) != want || !strings.Contains(cd, "filename*=UTF-8''"+want) {
		t.Errorf("both forms: %q", cd)
	}
}

func TestExportDispositionZone(t *testing.T) {
	// A fixed UTC+1 zone, not Africa/Casablanca: since tz 2026c Morocco is on
	// permanent UTC+0 from 2026-09-20 (see backend/Dockerfile), and a machine
	// with an older tzdata would disagree, so the real zone is not asserted
	// here. 23:30 UTC on the 21st is 00:30 on the 22nd.
	loc := time.FixedZone("+01", 3600)
	at := time.Date(2026, 11, 21, 23, 30, 0, 0, time.UTC)
	cd := ExportDisposition("notes", "A", "B", "xlsx", at, loc)
	if !strings.Contains(asciiOf(cd), "notes_2026-11-22_0030.xlsx") {
		t.Errorf("zone: %q", cd)
	}
	if cd := ExportDisposition("notes", "A", "B", "xlsx", at, nil); !strings.Contains(cd, "2026-11-21_2330") {
		t.Errorf("nil zone is UTC: %q", cd)
	}
}

func TestExportDispositionAccentsAndArabic(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)
	cd := ExportDisposition("notes", "Étude déjà-vu", "الفصل الأول 2026", "csv", at, time.UTC)
	_, p := parse(t, cd)
	if p["filename"] != "Étude-déjà-vu_الفصل-الأول-2026_notes_2026-01-02_0304.csv" {
		t.Errorf("utf8 name %q", p["filename"])
	}
	a := asciiOf(cd)
	if a != "Etude-deja-vu_2026_notes_2026-01-02_0304.csv" {
		t.Errorf("ascii fallback %q", a)
	}
	// Only Arabic: the fallback is never empty.
	cd = ExportDisposition("notes", "علوم", "الفصل", "csv", at, time.UTC)
	if a := asciiOf(cd); a != "class_semester_notes_2026-01-02_0304.csv" {
		t.Errorf("all-Arabic fallback %q", a)
	}
}

func TestExportDispositionInjection(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)
	bad := "Bio\"\r\nSet-Cookie: x=1\x00 ../..\\a<b>:c|d?e*f‮"
	cd := ExportDisposition("presences", bad, "S\r\n1", "csv", at, time.UTC)
	if strings.ContainsAny(cd, "\r\n\x00") {
		t.Fatalf("control characters in %q", cd)
	}
	_, p := parse(t, cd)
	if strings.ContainsAny(p["filename"], "<>:\"/\\|?*\r\n\x00‮ ") {
		t.Errorf("unsafe name %q", p["filename"])
	}
	if strings.Count(cd, `"`) != 2 {
		t.Errorf("quotes: %q", cd)
	}
	if !strings.HasPrefix(p["filename"], "Bio-Set-Cookie-x-1-a-b-c-d-e-f_S-1_presences_") {
		t.Errorf("name %q", p["filename"])
	}
}

func TestExportDispositionLimitsAndEmpty(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)
	cd := ExportDisposition("notes", strings.Repeat("é", 500), strings.Repeat("ع", 500), "csv", at, time.UTC)
	_, p := parse(t, cd)
	want := strings.Repeat("é", maxClassBytes/2) + "_" + strings.Repeat("ع", maxSemesterBytes/2) + "_notes_2026-01-02_0304.csv"
	if p["filename"] != want {
		t.Errorf("capped %q", p["filename"])
	}
	if a := asciiOf(cd); a != strings.Repeat("e", maxClassBytes/2)+"_semester_notes_2026-01-02_0304.csv" {
		t.Errorf("fallback %q", a)
	}
	for _, part := range []string{"", "  ", "...", "///", "\r\n", "_", "\u0301"} {
		cd := ExportDisposition("notes", part, part, "csv", at, time.UTC)
		_, p := parse(t, cd)
		if p["filename"] != "class_semester_notes_2026-01-02_0304.csv" {
			t.Errorf("empty %q -> %q", part, p["filename"])
		}
	}
	// Dots and spaces at the ends go, "_" is only the field separator.
	cd = ExportDisposition("notes", " ..Maths.. ", ". S_1 .", "csv", at, time.UTC)
	if _, p := parse(t, cd); p["filename"] != "Maths_S-1_notes_2026-01-02_0304.csv" {
		t.Errorf("trim %q", p["filename"])
	}
}

func TestCleanPartMarks(t *testing.T) {
	nfd := "e\u0301" // é, decomposed
	for in, want := range map[string]string{
		"cafe\u0301":            "café",                  // NFD input is composed
		"\u0301abc":             "abc",                   // a leading mark
		"a \u0301b":             "a-b",                   // a mark after a separator
		"a\u0301 \u0301\u0301b": "á-b",                   // marks after a separator are dropped
		strings.Repeat(nfd, 60): strings.Repeat("é", 30), // 60 NFD é, 2 bytes each, cap 60 bytes
		"ab\u0301":              "ab\u0301",              // no precomposed form, kept
	} {
		if got := cleanPart(in, 60, "x"); got != want {
			t.Errorf("cleanPart(%q) = %q, want %q", in, got, want)
		}
	}
	// A cut never leaves a base letter whose mark was cut, nor splits a rune.
	if got := cutChars("ab\u0301c", 3); got != "a" {
		t.Errorf("cutChars %q", got)
	}
	if got := cutChars("éé", 3); got != "é" {
		t.Errorf("cutChars %q", got)
	}
}

func TestAsciiPart(t *testing.T) {
	for in, want := range map[string]string{
		"abcالفصلdef":    "abc-def",
		"Œuvre Æon ß łø": "OEuvre-AEon-ss-lo",
		"Éléphant":       "Elephant",
		"ﬁn":             "fin",
		"الفصل":          "x",
		"  ":             "x",
	} {
		if got := asciiPart(in, "x"); got != want {
			t.Errorf("asciiPart(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTitledExportDisposition(t *testing.T) {
	loc := time.FixedZone("+01", 3600)
	at := time.Date(2026, 11, 22, 15, 34, 5, 0, loc)
	cd := TitledExportDisposition("enquete", "Étude : sommeil", "csv", at, loc)
	_, p := parse(t, cd)
	if p["filename"] != "Étude-sommeil_enquete_2026-11-22_1534.csv" {
		t.Errorf("filename %q", p["filename"])
	}
	if asciiOf(cd) != "Etude-sommeil_enquete_2026-11-22_1534.csv" {
		t.Errorf("ascii %q", cd)
	}
	if a := asciiOf(TitledExportDisposition("enquete", "دراسة", "csv", at, loc)); a != "titre_enquete_2026-11-22_1534.csv" {
		t.Errorf("arabic ascii %q", a)
	}
}
