package names

import (
	"os"
	"regexp"
	"strconv"
	"testing"
	"unicode"
)

// TestArabicPartsMatchCheck: the ranges of app_arabic_name_ok (migration
// 00170, the Arabic name parts' CHECK, given as decimal code points) are the
// letters the Arabic field accepts.
func TestArabicPartsMatchCheck(t *testing.T) {
	sql, err := os.ReadFile("../db/migrations/00170_name_parts.sql")
	if err != nil {
		t.Fatal(err)
	}
	var got []unicode.Range16
	for _, x := range regexp.MustCompile(`\((\d{4}), (\d{4})\)`).FindAllStringSubmatch(string(sql), -1) {
		lo, _ := strconv.ParseUint(x[1], 10, 16)
		hi, _ := strconv.ParseUint(x[2], 10, 16)
		got = append(got, unicode.Range16{Lo: uint16(lo), Hi: uint16(hi), Stride: 1})
	}
	want := arabicLetters.R16
	if len(got) != len(want) {
		t.Fatalf("CHECK %v, Go %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("range %d: CHECK %v, Go %v", i, got[i], want[i])
		}
	}
}

// TestArabicLettersMatchCheck: the letters the Arabic field accepts are the
// ranges of the database CHECK (migration 00157), so a name the server
// accepts is never refused at save.
func TestArabicLettersMatchCheck(t *testing.T) {
	sql, err := os.ReadFile("../db/migrations/00157_arabic_names.sql")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`display_name_ar ~ '\[([^\]]+)\]'`).FindSubmatch(sql)
	if m == nil {
		t.Fatal("no CHECK class in the migration")
	}
	var got []unicode.Range16
	for _, x := range regexp.MustCompile(`\\u([0-9A-Fa-f]{4})(?:-\\u([0-9A-Fa-f]{4}))?`).FindAllStringSubmatch(string(m[1]), -1) {
		lo, _ := strconv.ParseUint(x[1], 16, 16)
		hi := lo
		if x[2] != "" {
			hi, _ = strconv.ParseUint(x[2], 16, 16)
		}
		got = append(got, unicode.Range16{Lo: uint16(lo), Hi: uint16(hi), Stride: 1})
	}
	want := arabicLetters.R16
	if len(got) != len(want) || len(arabicLetters.R32) != 0 {
		t.Fatalf("CHECK %v, Go %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("range %d: CHECK %v, Go %v", i, got[i], want[i])
		}
	}
	// Nothing the Go rule accepts lies outside the CHECK.
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if IsArabicLetter(r) && !unicode.Is(&unicode.RangeTable{R16: got}, r) {
			t.Fatalf("U+%04X accepted by Go, refused by the CHECK", r)
		}
	}
}
