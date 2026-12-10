package httpx

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Export file names. A downloaded export is named
//
//	<class>_<semester>_<prefix>_<YYYY-MM-DD>_<HHmm>.<ext>
//
// for example "Algorithmique-L3_S1-2026-2027_presences_2026-11-22_1534.csv":
// the class title, the semester label, a Latin prefix word naming the export
// ("presences", "notes"; the same in every language, so a folder sorts the
// same for a French and an Arabic professor), then the export time in the
// org's time zone. The parts are free text set by users, so each is
// sanitised (see cleanPart) and the header can never be split.

const (
	// maxClassBytes and maxSemesterBytes cap the two free parts, cut on a
	// rune boundary. With the prefix (9), the stamp (15), the three separators
	// and the extension, a name is at most 80+60+9+15+3+5 = 172 bytes.
	maxClassBytes    = 80
	maxSemesterBytes = 60
)

// ExportDisposition returns the Content-Disposition value of an exported file:
// an attachment with an ASCII fallback (filename=) and the UTF-8 name
// (filename*=, RFC 6266 / RFC 5987). ext is without the dot ("csv"); loc is
// the org's zone (nil means UTC); at is the export time (inject the clock).
// No student data goes in the name: only the class, semester and time.
func ExportDisposition(prefix, class, semester, ext string, at time.Time, loc *time.Location) string {
	if loc == nil {
		loc = time.UTC
	}
	stamp := at.In(loc).Format("2006-01-02_1504")
	utf8Name := join(prefix, stamp, cleanPart(class, maxClassBytes, "class"), cleanPart(semester, maxSemesterBytes, "semester"))
	asciiName := join(prefix, stamp, asciiPart(cleanPart(class, maxClassBytes, ""), "class"), asciiPart(cleanPart(semester, maxSemesterBytes, ""), "semester"))
	return `attachment; filename="` + asciiName + "." + ext + `"; filename*=UTF-8''` + percentEncode(utf8Name+"."+ext)
}

// TitledExportDisposition is ExportDisposition for an export with no class
// (a global survey): <title>_<prefix>_<YYYY-MM-DD>_<HHmm>.<ext>, the title
// sanitised and capped like a class title.
func TitledExportDisposition(prefix, title, ext string, at time.Time, loc *time.Location) string {
	if loc == nil {
		loc = time.UTC
	}
	stamp := at.In(loc).Format("2006-01-02_1504")
	utf8Name := cleanPart(title, maxClassBytes, "titre") + "_" + prefix + "_" + stamp
	asciiName := asciiPart(cleanPart(title, maxClassBytes, ""), "titre") + "_" + prefix + "_" + stamp
	return `attachment; filename="` + asciiName + "." + ext + `"; filename*=UTF-8''` + percentEncode(utf8Name+"."+ext)
}

// join orders the parts: class, semester, prefix, date and time.
func join(prefix, stamp, class, semester string) string {
	return class + "_" + semester + "_" + prefix + "_" + stamp
}

// cleanPart (NFC first, so an accent is one rune) keeps letters (Arabic and
// accents included), digits and combining marks that follow a written
// character, and turns every run of anything else into one dash: spaces, "_"
// (the field separator, never inside a part), path separators, quotes, control
// characters, CR/LF, NUL, bidi controls, the Windows-reserved <>:"/\|?*. A mark
// with nothing before it (at the start, or after a separator) is dropped. Ends
// are trimmed and the length is capped on a character boundary. An empty
// result becomes def.
func cleanPart(s string, max int, def string) string {
	var b strings.Builder
	dash := false
	for _, r := range norm.NFC.String(s) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(r)
		case unicode.IsMark(r):
			if b.Len() > 0 && !dash {
				b.WriteRune(r)
			}
		default:
			dash = true
		}
	}
	out := strings.Trim(cutChars(b.String(), max), "-")
	if out == "" {
		return def
	}
	return out
}

// asciiFold maps the letters NFKD does not decompose.
var asciiFold = strings.NewReplacer("œ", "oe", "Œ", "OE", "æ", "ae", "Æ", "AE", "ß", "ss", "ł", "l", "Ł", "L", "ø", "o", "Ø", "O", "đ", "d", "Đ", "D")

// asciiPart transliterates accents (é becomes e, œ becomes oe) and turns each
// run of non-ASCII letters (Arabic) into a dash ("abcالفصلdef" gives
// "abc-def"); an empty result becomes def.
func asciiPart(s, def string) string {
	var b strings.Builder
	dash := false
	for _, r := range norm.NFKD.String(asciiFold.Replace(s)) {
		switch {
		case r < 0x80 && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(r)
		case unicode.IsMark(r):
			// a combining mark vanishes with no gap
		default:
			dash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return def
	}
	return out
}

// cutChars cuts s to at most n bytes on a character boundary: a rune
// boundary, and never between a base letter and the combining mark that
// follows it (the base goes too, so no half-accented letter is left).
func cutChars(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	for n > 0 {
		r, _ := utf8.DecodeRuneInString(s[n:])
		if !unicode.IsMark(r) {
			break
		}
		_, size := utf8.DecodeLastRuneInString(s[:n])
		n -= size
	}
	return s[:n]
}

// percentEncode encodes every byte but ASCII letters, digits and "-_." (RFC 5987
// attr-char is wider; the narrower set is always valid).
func percentEncode(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.' {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&15])
	}
	return b.String()
}
