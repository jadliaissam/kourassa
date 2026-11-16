package calendar

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

func TestICSText(t *testing.T) {
	for in, want := range map[string]string{
		`a\b`:              `a\\b`,
		"a;b,c":            `a\;b\,c`,
		"l1\nl2\r\nl3":     `l1\nl2\nl3`,
		"tab\there":        "tab here",
		"bell\x07":         "bell",
		"سلام: \"quoted\"": "سلام: \"quoted\"",
	} {
		if got := icsText(in); got != want {
			t.Errorf("icsText(%q) = %q, want %q", in, got, want)
		}
	}
}

// Every physical line is at most 75 octets, ends in CRLF, valid UTF-8 on its
// own (no character split), and unfolding gives the line back.
func TestFold(t *testing.T) {
	for _, line := range []string{
		"SHORT:x",
		"SUMMARY:" + strings.Repeat("a", 200),
		"SUMMARY:" + strings.Repeat("é", 100),
		"SUMMARY:" + strings.Repeat("اختبار ", 40),
		"SUMMARY:a" + strings.Repeat("😀", 50),
	} {
		var b strings.Builder
		fold(&b, line)
		out := b.String()
		if !strings.HasSuffix(out, "\r\n") {
			t.Fatalf("no CRLF: %q", out)
		}
		phys := strings.Split(strings.TrimSuffix(out, "\r\n"), "\r\n")
		for i, p := range phys {
			if len(p) > 75 {
				t.Errorf("line %d is %d octets", i, len(p))
			}
			if !utf8.ValidString(p) {
				t.Errorf("line %d splits a character: %q", i, p)
			}
			if i > 0 && !strings.HasPrefix(p, " ") {
				t.Errorf("continuation %d does not start with a space", i)
			}
			if strings.ContainsAny(p, "\r\n") {
				t.Errorf("bare line break in %q", p)
			}
		}
		if got := strings.ReplaceAll(strings.TrimSuffix(out, "\r\n"), "\r\n ", ""); got != line {
			t.Errorf("unfolded %q, want %q", got, line)
		}
	}
}

func TestWriteICS(t *testing.T) {
	start := time.Date(2026, 11, 20, 8, 30, 0, 0, time.FixedZone("x", 3600))
	end := start.Add(2 * time.Hour)
	stamp := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	id := uuid.MustParse("01900000-0000-7000-8000-000000000001")
	l := feedLabels("fr")
	window := l.event(Item{Kind: Quiz, ID: id, ClassTitle: "L3, BD; Groupe A", Title: "Quiz 1", Start: start, End: &end, Extended: true}, "https://k.test/home/classes/x")
	point := l.event(Item{Kind: Assignment, ID: id, ClassTitle: "L3", Title: "Rendu", Start: start}, "")
	var b strings.Builder
	if err := WriteICS(&b, l.name, stamp, []Event{window, point}); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	if strings.Contains(strings.ReplaceAll(out, "\r\n", ""), "\n") {
		t.Fatal("a line ends without CR")
	}
	for _, want := range []string{
		"BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//Kourassa//Calendar//FR\r\nCALSCALE:GREGORIAN\r\nMETHOD:PUBLISH\r\n",
		"X-WR-CALNAME:Kourassa · Calendrier\r\n", "REFRESH-INTERVAL;VALUE=DURATION:PT1H\r\n", "X-PUBLISHED-TTL:PT1H\r\n",
		"UID:quiz-" + id.String() + "@kourassa\r\n", "UID:assignment-" + id.String() + "@kourassa\r\n",
		"DTSTAMP:20261116T120000Z\r\n",
		// In UTC, whatever the item's zone.
		"DTSTART:20261120T073000Z\r\nDTEND:20261120T093000Z\r\n",
		// A point: DTEND equal to DTSTART.
		"DTSTART:20261120T073000Z\r\nDTEND:20261120T073000Z\r\n",
		`SUMMARY:Quiz · Quiz 1 — L3\, BD\; Groupe A` + "\r\n",
		`DESCRIPTION:L3\, BD\; Groupe A\nProlongé pour vous` + "\r\n",
		"URL:https://k.test/home/classes/x\r\n",
		"SUMMARY:Devoir · Rendu — L3\r\n",
		"END:VCALENDAR\r\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if strings.Count(out, "BEGIN:VEVENT") != 2 || strings.Count(out, "END:VEVENT") != 2 {
		t.Errorf("events:\n%s", out)
	}
	// The UID is stable: the same item gives the same UID.
	if again := l.event(Item{Kind: Quiz, ID: id, Title: "renamed"}, ""); again.UID != window.UID {
		t.Errorf("UID changed: %s %s", again.UID, window.UID)
	}
	// Arabic labels for an Arabic account; a session's group as its title.
	ar := feedLabels("ar").event(Item{Kind: Session, ID: id, ClassTitle: "قسم", Group: &Group{Name: "TD 1"}, Start: start, End: &end}, "")
	if ar.Summary != "حصة · TD 1 — قسم" || !ar.Busy {
		t.Errorf("ar session: %+v", ar)
	}
	if feedLabels("xx").name != l.name {
		t.Error("unknown locale is not French")
	}
}

func TestWellFormed(t *testing.T) {
	tok, hash, err := newFeedToken()
	if err != nil || !wellFormed(tok) || len(hash) != 32 {
		t.Fatalf("%q %d %v", tok, len(hash), err)
	}
	for _, bad := range []string{"", "abc", tok[:42], tok + "A", strings.Repeat("!", 43), strings.Repeat("A", 42) + "="} {
		if wellFormed(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
}
