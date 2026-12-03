package calendar

// The iCalendar writer of the feed (M7-T05b, RFC 5545): CRLF line ends,
// content lines folded at 75 octets without splitting a UTF-8 character,
// TEXT values escaped, every instant in UTC.

import (
	"io"
	"strings"
	"time"
	"unicode/utf8"
)

// Event is one VEVENT. End nil (or not after Start): a point, written with
// no DTEND (RFC 5545 3.8.2.2 wants DTEND after DTSTART; a DATE-TIME start
// alone is an event at that instant, which Google and Apple Calendar show).
type Event struct {
	UID         string
	Summary     string
	Description string
	// Location is written as LOCATION when set (an office hour's room).
	Location string
	URL      string
	Start    time.Time
	End      *time.Time
	// Busy marks the time as taken (a session); other items are
	// transparent (a quiz open for a week does not fill the week).
	Busy bool
}

// icsTime is an instant in UTC, "20261116T083000Z".
func icsTime(t time.Time) string { return t.UTC().Format("20060102T150405Z") }

// icsText escapes a TEXT value (RFC 5545 3.3.11): backslash, semicolon and
// comma get a backslash, a line break becomes \n; other control characters
// are dropped (they are not allowed in a content line).
func icsText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	s = strings.ReplaceAll(s, "\r\n", "\n")
	for _, r := range s {
		switch {
		case r == '\\':
			b.WriteString(`\\`)
		case r == ';':
			b.WriteString(`\;`)
		case r == ',':
			b.WriteString(`\,`)
		case r == '\n' || r == '\r':
			b.WriteString(`\n`)
		case r == '\t':
			b.WriteByte(' ')
		case r < 0x20 || r == 0x7f:
			// dropped
		case r == utf8.RuneError:
			// invalid UTF-8 dropped
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// fold writes one content line: at most 75 octets per physical line, each
// continuation starting with a space (which counts in its 75), never inside
// a UTF-8 character, each ending in CRLF.
func fold(w *strings.Builder, line string) {
	limit := 75
	for len(line) > limit {
		cut := limit
		for cut > 0 && !utf8.RuneStart(line[cut]) {
			cut--
		}
		w.WriteString(line[:cut])
		w.WriteString("\r\n ")
		line = line[cut:]
		limit = 74 // the leading space takes one octet
	}
	w.WriteString(line)
	w.WriteString("\r\n")
}

// WriteICS writes a VCALENDAR named name holding events, stamped at stamp.
func WriteICS(out io.Writer, name string, stamp time.Time, events []Event) error {
	var w strings.Builder
	line := func(s string) { fold(&w, s) }
	line("BEGIN:VCALENDAR")
	line("VERSION:2.0")
	line("PRODID:-//Kourassa//Calendar//FR")
	line("CALSCALE:GREGORIAN")
	line("METHOD:PUBLISH")
	line("X-WR-CALNAME:" + icsText(name))
	line("REFRESH-INTERVAL;VALUE=DURATION:PT1H")
	line("X-PUBLISHED-TTL:PT1H")
	dtstamp := icsTime(stamp)
	for _, e := range events {
		line("BEGIN:VEVENT")
		line("UID:" + icsText(e.UID))
		line("DTSTAMP:" + dtstamp)
		line("DTSTART:" + icsTime(e.Start))
		if e.End != nil && e.End.After(e.Start) {
			line("DTEND:" + icsTime(*e.End))
		}
		line("SUMMARY:" + icsText(e.Summary))
		if e.Description != "" {
			line("DESCRIPTION:" + icsText(e.Description))
		}
		if e.Location != "" {
			line("LOCATION:" + icsText(e.Location))
		}
		if e.URL != "" {
			// URL is a URI value, not TEXT: written as is (ours are plain).
			line("URL:" + e.URL)
		}
		if e.Busy {
			line("TRANSP:OPAQUE")
		} else {
			line("TRANSP:TRANSPARENT")
		}
		line("END:VEVENT")
	}
	line("END:VCALENDAR")
	_, err := io.WriteString(out, w.String())
	return err
}
