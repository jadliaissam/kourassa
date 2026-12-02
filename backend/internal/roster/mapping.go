package roster

import (
	"net/mail"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"

	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/names"
)

// Mapping says which columns (zero-based) hold each field. Name may join
// several columns (Nom, Prénom), and so may NameAr, the Arabic-script name
// (NAMES.md decision 10: optional; none keeps the stored one on update); the
// groups are one column per kind.
type Mapping struct {
	InstitutionalID *int  `json:"institutional_id"`
	Name            []int `json:"name"`
	NameAr          []int `json:"name_ar"`
	Email           *int  `json:"email"`
	Cours           *int  `json:"cours"`
	TD              *int  `json:"td"`
	TP              *int  `json:"tp"`
}

func (m Mapping) groupCols() map[string]*int {
	return map[string]*int{"cours": m.Cours, "td": m.TD, "tp": m.TP}
}

// check refuses a mapping that names no name column, neither an ID nor an
// email column (a roster entry is matched by one of them, M1-T09), more
// than 3 columns for a name, a column in both names, or a column the sheet
// does not have.
func (m Mapping) check(cols int) error {
	bad := httpx.BadRequest("invalid_mapping", "map a name column and an ID or email column, within the sheet")
	in := func(p *int) bool { return p == nil || (*p >= 0 && *p < cols) }
	if len(m.Name) == 0 || len(m.Name) > 3 || len(m.NameAr) > 3 || (m.InstitutionalID == nil && m.Email == nil) {
		return bad
	}
	latin := map[int]bool{}
	for _, c := range m.Name {
		if c < 0 || c >= cols {
			return bad
		}
		latin[c] = true
	}
	for _, c := range m.NameAr {
		if c < 0 || c >= cols || latin[c] {
			return bad
		}
	}
	for _, p := range []*int{m.InstitutionalID, m.Email, m.Cours, m.TD, m.TP} {
		if !in(p) {
			return bad
		}
	}
	return nil
}

// fold lowercases a header and drops accents ("Prénom" → "prenom").
func fold(s string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	out, _, err := transform.String(t, strings.ToLower(strings.TrimSpace(s)))
	if err != nil {
		return strings.ToLower(s)
	}
	return out
}

// arabicVariants folds the Arabic letter variants one to one, as app_fold
// (00159): the alef forms to ا, ؤ to و, ئ ى ی to ي, ک to ك, ة to ه.
var arabicVariants = strings.NewReplacer("أ", "ا", "إ", "ا", "آ", "ا", "ٱ", "ا", "ؤ", "و", "ئ", "ي", "ى", "ي", "ی", "ي", "ک", "ك", "ة", "ه", "ـ", "")

// foldName is a name as the near match compares it (NAMES.md decision 10):
// Arabic letter variants and tatweel folded, then fold (lower case, marks
// such as accents and tashkeel dropped), spaces collapsed.
func foldName(s string) string {
	return strings.Join(strings.Fields(fold(arabicVariants.Replace(s))), " ")
}

// words splits a folded header into words (letters and digits).
func words(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// arabicColumn reports whether most of the sample's non-empty cells of
// column c hold an Arabic letter (an empty column is Latin).
func arabicColumn(sample [][]string, c int) bool {
	ar, other := 0, 0
	for _, row := range sample {
		switch v := at(row, &c); {
		case v == "":
		case names.HasArabicLetter(v):
			ar++
		default:
			other++
		}
	}
	return ar > other
}

// nameCols are the name columns Suggest found in one script.
type nameCols struct{ last, first, full *int }

func (n nameCols) cols() []int {
	switch {
	case n.full != nil:
		return []int{*n.full}
	case n.last != nil && n.first != nil:
		return []int{*n.last, *n.first}
	case n.last != nil:
		return []int{*n.last}
	case n.first != nil:
		return []int{*n.first}
	}
	return nil
}

// Suggest guesses a mapping from the headers (fr, ar and en names), word by
// word: "id" is a word, not part of "Candidat"; a phone column is never an ID.
// A column the headers name as a name goes to Name or NameAr by the script
// of most of its cells in the sample, not by its header (NAMES.md decision
// 10): "الاسم العائلي" over Latin cells is the Latin name.
func Suggest(headers []string, sample [][]string) Mapping {
	var m Mapping
	var latin, arabic nameCols
	for i, h := range headers {
		ws := words(fold(h))
		has := func(any ...string) bool {
			for _, w := range ws {
				for _, a := range any {
					if w == a {
						return true
					}
				}
			}
			return false
		}
		set := func(p **int) {
			if *p == nil {
				*p = &i
			}
		}
		nc := &latin
		if arabicColumn(sample, i) {
			nc = &arabic
		}
		switch {
		case has("tel", "telephone", "phone", "mobile", "gsm", "portable", "هاتف", "الهاتف"):
			// Never the ID, even when it says "numéro" or "رقم".
		case has("mail", "email", "courriel", "البريد", "الإلكتروني"):
			set(&m.Email)
		case has("tp"):
			set(&m.TP)
		case has("td", "groupe", "group", "المجموعة"):
			set(&m.TD)
		case has("cours", "section", "amphi", "المحاضرة"):
			set(&m.Cours)
		case has("apogee", "cne", "matricule", "massar", "id", "رقم", "الرقم") || (has("code") && !has("postal")):
			set(&m.InstitutionalID)
		case has("complet", "fullname", "etudiant", "student", "الكامل") || (has("nom") && has("prenom")):
			set(&nc.full)
		case has("prenom", "first", "firstname", "الشخصي"):
			set(&nc.first)
		case has("nom", "name", "last", "lastname", "surname", "النسب", "الاسم", "العائلي"):
			set(&nc.last)
		}
	}
	m.Name, m.NameAr = latin.cols(), arabic.cols()
	// An Arabic-only list: its names are the required name (the only one
	// it has), as before N-T05s.
	if m.Name == nil {
		m.Name, m.NameAr = m.NameAr, nil
	}
	return m
}

// Row is one data row read through a mapping.
type Row struct {
	Line            int               `json:"line"` // in the file, the header being line 1
	InstitutionalID string            `json:"institutional_id"`
	Name            string            `json:"name"`
	NameAr          *string           `json:"name_ar"` // nil: empty or no Arabic column
	Email           string            `json:"email"`
	Groups          map[string]string `json:"groups"` // kind → group name
	Status          string            `json:"status"` // new, update, error
	Errors          []string          `json:"errors"`
	// NearMatch: a new row whose ID (up to punctuation and case), name or
	// Arabic name (each folded, compared with the same version) is an
	// existing entry's; to check before importing (UX4-T03s, N-T05s).
	NearMatch bool `json:"near_match"`
	// Enrolled: the row is someone already in the class (an entry claimed by
	// an active member, or a member whose profile ID or verified institutional
	// email matches); never invited.
	Enrolled bool `json:"enrolled"`
}

var idPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,31}$`)

func at(row []string, p *int) string {
	if p == nil || *p >= len(row) {
		return ""
	}
	return row[*p]
}

// read applies the mapping to every row and flags the malformed ones;
// duplicates inside the file are errors on the later rows.
func read(t Table, m Mapping) []Row {
	out := make([]Row, 0, len(t.Rows))
	seenID, seenEmail := map[string]int{}, map[string]int{}
	for i, raw := range t.Rows {
		r := Row{Line: i + 2, Groups: map[string]string{}, Errors: []string{}}
		var parts []string
		for _, c := range m.Name {
			if v := at(raw, &c); v != "" {
				parts = append(parts, v)
			}
		}
		r.Name = strings.Join(parts, " ")
		// The Arabic name is checked as an account's (package names): an
		// empty cell is no name (it clears the stored one on update).
		var arErr *httpx.Error
		if len(m.NameAr) > 0 {
			parts = parts[:0]
			for _, c := range m.NameAr {
				if v := at(raw, &c); v != "" {
					parts = append(parts, v)
				}
			}
			r.NameAr, arErr = names.Arabic(strings.Join(parts, " "))
		}
		// IDs compare without case (ab12 is AB12).
		r.InstitutionalID = strings.ToUpper(at(raw, m.InstitutionalID))
		r.Email = strings.ToLower(at(raw, m.Email))
		for kind, p := range m.groupCols() {
			if v := at(raw, p); v != "" {
				r.Groups[kind] = v
			}
		}
		switch {
		case r.Name == "":
			r.Errors = append(r.Errors, "missing_name")
		case utf8.RuneCountInString(r.Name) > 200:
			r.Errors = append(r.Errors, "name_too_long")
		}
		if arErr != nil {
			r.Errors = append(r.Errors, arErr.Code)
		}
		if r.InstitutionalID == "" && r.Email == "" {
			r.Errors = append(r.Errors, "missing_key")
		}
		if r.InstitutionalID != "" && !idPattern.MatchString(r.InstitutionalID) {
			r.Errors = append(r.Errors, "invalid_id")
		}
		if r.Email != "" {
			if a, err := mail.ParseAddress(r.Email); err != nil || a.Address != r.Email || len(r.Email) > 254 || !strings.Contains(r.Email[strings.LastIndex(r.Email, "@")+1:], ".") {
				r.Errors = append(r.Errors, "invalid_email")
			}
		}
		for _, g := range r.Groups {
			if utf8.RuneCountInString(g) > 50 {
				r.Errors = append(r.Errors, "group_too_long")
				break
			}
		}
		if r.InstitutionalID != "" {
			if _, dup := seenID[r.InstitutionalID]; dup {
				r.Errors = append(r.Errors, "duplicate_id")
			} else {
				seenID[r.InstitutionalID] = i
			}
		}
		if r.Email != "" {
			if _, dup := seenEmail[r.Email]; dup {
				r.Errors = append(r.Errors, "duplicate_email")
			} else {
				seenEmail[r.Email] = i
			}
		}
		if len(r.Errors) > 0 {
			r.Status = "error"
		}
		out = append(out, r)
	}
	return out
}
