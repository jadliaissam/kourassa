package names

import (
	"encoding/json"
	"unicode/utf8"

	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// MaxPartLen is the longest first or last name, in code points after
// normalisation. The composed full name keeps MaxLen.
const MaxPartLen = 100

// Error codes of the four name parts (400), owner request 2026-12-07
// (docs/plans/NAMES.md decision 1). A full name composed over MaxLen is
// invalid_name or invalid_name_ar.
const (
	CodeInvalidFirst     = "invalid_first_name"       // empty, over 100, control or format characters
	CodeInvalidLast      = "invalid_last_name"        //
	CodeFirstNotLatin    = "first_name_not_latin"     // another script, a digit or a symbol
	CodeLastNotLatin     = "last_name_not_latin"      //
	CodeInvalidFirstAr   = "invalid_first_name_ar"    // as CodeInvalidFirst; also missing while the Arabic last name is given
	CodeInvalidLastAr    = "invalid_last_name_ar"     // as CodeInvalidLast; also missing while the Arabic first name is given
	CodeFirstArNotArabic = "first_name_ar_not_arabic" // Latin letters, digits or symbols
	CodeLastArNotArabic  = "last_name_ar_not_arabic"  //
)

// Field is one optional name field of a request body: Set when the key is
// present (null included), Value nil for null.
type Field struct {
	Set   bool
	Value *string
}

// UnmarshalJSON records the key as present; encoding/json calls it for null too.
func (f *Field) UnmarshalJSON(b []byte) error {
	f.Set = true
	return json.Unmarshal(b, &f.Value)
}

func (f Field) text() string {
	if f.Value == nil {
		return ""
	}
	return *f.Value
}

// Parts are the four name fields a request may send. A request that sends
// none of them uses its older single fields (display_name, display_name_ar
// or name, name_ar): the parts are then not stored.
type Parts struct {
	FirstName   Field `json:"first_name"`
	LastName    Field `json:"last_name"`
	FirstNameAr Field `json:"first_name_ar"`
	LastNameAr  Field `json:"last_name_ar"`
}

// Given reports whether the request sends any part.
func (p Parts) Given() bool { return p.latinGiven() || p.arabicGiven() }

func (p Parts) latinGiven() bool  { return p.FirstName.Set || p.LastName.Set }
func (p Parts) arabicGiven() bool { return p.FirstNameAr.Set || p.LastNameAr.Set }

// Stored are an account's names as the accounts row holds them: the full
// names (display_name, display_name_ar) and their parts, nil when unset.
// When the parts are set the full name is "{first} {last}".
type Stored struct {
	Latin           string
	First, Last     *string
	Arabic          *string
	FirstAr, LastAr *string
}

// Compose joins a first and a last name into the full name.
func Compose(first, last string) string { return first + " " + last }

// latinParts checks the Latin first and last names (both required) and
// composes the full name.
func latinParts(first, last string) (f, l, full string, err *httpx.Error) {
	var flt fault
	if f, flt = latin(first, MaxPartLen); flt == faultInvalid {
		return "", "", "", httpx.BadRequest(CodeInvalidFirst, "a first name of 1 to 100 characters is required")
	} else if flt == faultScript {
		return "", "", "", httpx.BadRequest(CodeFirstNotLatin, "the first name is written in Latin letters (spaces, - ' and . allowed)")
	}
	if l, flt = latin(last, MaxPartLen); flt == faultInvalid {
		return "", "", "", httpx.BadRequest(CodeInvalidLast, "a last name of 1 to 100 characters is required")
	} else if flt == faultScript {
		return "", "", "", httpx.BadRequest(CodeLastNotLatin, "the last name is written in Latin letters (spaces, - ' and . allowed)")
	}
	full = Compose(f, l)
	if utf8.RuneCountInString(full) > MaxLen {
		return "", "", "", invalid()
	}
	return f, l, full, nil
}

// arabicParts checks the Arabic first and last names: both empty means no
// Arabic name (all nil); one without the other is refused on the missing one.
func arabicParts(first, last string) (f, l, full *string, err *httpx.Error) {
	fv, flt := arabic(first, MaxPartLen)
	if flt == faultInvalid {
		return nil, nil, nil, httpx.BadRequest(CodeInvalidFirstAr, "the Arabic first name has 1 to 100 characters")
	} else if flt == faultScript {
		return nil, nil, nil, httpx.BadRequest(CodeFirstArNotArabic, "the Arabic first name is written in Arabic letters (spaces and - allowed)")
	}
	lv, flt := arabic(last, MaxPartLen)
	if flt == faultInvalid {
		return nil, nil, nil, httpx.BadRequest(CodeInvalidLastAr, "the Arabic last name has 1 to 100 characters")
	} else if flt == faultScript {
		return nil, nil, nil, httpx.BadRequest(CodeLastArNotArabic, "the Arabic last name is written in Arabic letters (spaces and - allowed)")
	}
	switch {
	case fv == "" && lv == "":
		return nil, nil, nil, nil
	case fv == "":
		return nil, nil, nil, httpx.BadRequest(CodeInvalidFirstAr, "the Arabic first name is required with the Arabic last name")
	case lv == "":
		return nil, nil, nil, httpx.BadRequest(CodeInvalidLastAr, "the Arabic last name is required with the Arabic first name")
	}
	c := Compose(fv, lv)
	if utf8.RuneCountInString(c) > MaxLen {
		return nil, nil, nil, invalidAr()
	}
	return &fv, &lv, &c, nil
}

// New are the names of a new account (sign-up, invite acceptance). With
// parts: the Latin first and last names are required, the Arabic pair is
// optional (both or neither). Without parts: latin and arabic, the older
// single fields, are checked as before and no part is stored.
func New(p Parts, latinName, arabicName string) (Stored, *httpx.Error) {
	if !p.Given() {
		l, err := Latin(latinName)
		if err != nil {
			return Stored{}, err
		}
		a, err := Arabic(arabicName)
		if err != nil {
			return Stored{}, err
		}
		return Stored{Latin: l, Arabic: a}, nil
	}
	f, l, full, err := latinParts(p.FirstName.text(), p.LastName.text())
	if err != nil {
		return Stored{}, err
	}
	fa, la, fullAr, err := arabicParts(p.FirstNameAr.text(), p.LastNameAr.text())
	if err != nil {
		return Stored{}, err
	}
	return Stored{Latin: full, First: &f, Last: &l, Arabic: fullAr, FirstAr: fa, LastAr: la}, nil
}

// Apply returns before changed by the parts p (the own-name save): a pair
// none of whose keys is sent is kept; the Latin pair, when sent, needs both
// names; the Arabic pair, when sent, is both names or neither ("" or null
// for both clears the Arabic name). Apply needs p.Given(). before is the
// row as stored: parts that no longer compose their full name are dropped
// (Checked), so Changed(before, result) names them.
func (p Parts) Apply(before Stored) (Stored, *httpx.Error) {
	out := before.Checked()
	if p.latinGiven() {
		f, l, full, err := latinParts(p.FirstName.text(), p.LastName.text())
		if err != nil {
			return Stored{}, err
		}
		out.Latin, out.First, out.Last = full, &f, &l
	}
	if p.arabicGiven() {
		fa, la, fullAr, err := arabicParts(p.FirstNameAr.text(), p.LastNameAr.text())
		if err != nil {
			return Stored{}, err
		}
		out.Arabic, out.FirstAr, out.LastAr = fullAr, fa, la
	}
	return out, nil
}

// Legacy returns before with its full names set to latin and arabic by an
// older client (single fields): a full name that changes drops its parts,
// which no longer compose it.
func Legacy(before Stored, latinName string, arabicName *string) Stored {
	out := before.Checked()
	if latinName != before.Latin {
		out.Latin, out.First, out.Last = latinName, nil, nil
	}
	if !Same(arabicName, before.Arabic) {
		out.Arabic, out.FirstAr, out.LastAr = arabicName, nil, nil
	}
	return out
}

// Same reports whether two optional names are equal.
func Same(a, b *string) bool { return (a == nil && b == nil) || (a != nil && b != nil && *a == *b) }

// Changed lists the columns whose value differs between before and after,
// for the audit (names only, never values).
func Changed(before, after Stored) []string {
	out := []string{}
	add := func(col string, same bool) {
		if !same {
			out = append(out, col)
		}
	}
	add("display_name", before.Latin == after.Latin)
	add("display_name_ar", Same(before.Arabic, after.Arabic))
	add("first_name", Same(before.First, after.First))
	add("last_name", Same(before.Last, after.Last))
	add("first_name_ar", Same(before.FirstAr, after.FirstAr))
	add("last_name_ar", Same(before.LastAr, after.LastAr))
	return out
}

// Checked returns s with each pair of parts that does not compose its full
// name dropped (a row an older binary changed after a rollback): answers
// and the "before" of a save read the parts through it.
func (s Stored) Checked() Stored {
	if s.First == nil || s.Last == nil || Compose(*s.First, *s.Last) != s.Latin {
		s.First, s.Last = nil, nil
	}
	if s.FirstAr == nil || s.LastAr == nil || s.Arabic == nil || Compose(*s.FirstAr, *s.LastAr) != *s.Arabic {
		s.FirstAr, s.LastAr = nil, nil
	}
	return s
}

// Save are before changed by an own-name save: the parts when the body sends
// any (Parts.Apply), else the older single fields: latin is checked only when
// it differs from the stored full name (an older name does not block another
// change); rawAr absent keeps the Arabic name, "" or null clears it. A full
// name changed by them drops its parts (Legacy). before is the row as stored
// (see Apply).
func Save(p Parts, latinName string, rawAr json.RawMessage, before Stored) (Stored, *httpx.Error) {
	if p.Given() {
		return p.Apply(before)
	}
	name := before.Latin
	if latinName != before.Latin {
		var err *httpx.Error
		if name, err = Latin(latinName); err != nil {
			return Stored{}, err
		}
	}
	nameAr := before.Arabic
	if len(rawAr) > 0 {
		var raw *string
		if err := json.Unmarshal(rawAr, &raw); err != nil {
			return Stored{}, httpx.BadRequest(CodeInvalidAr, "display_name_ar is a string or null")
		}
		nameAr = nil
		if raw != nil {
			var err *httpx.Error
			if nameAr, err = Arabic(*raw); err != nil {
				return Stored{}, err
			}
		}
	}
	return Legacy(before, name, nameAr), nil
}
