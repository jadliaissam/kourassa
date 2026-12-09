package names

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Arabic test names: first name, last name, a two-word first name.
const (
	arFirst = "أمينة"
	arLast  = "بنعلي"
	arTwo   = "عبد الله"
)

func sp(s string) *string { return &s }

func val(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}

func parts(t *testing.T, body string) Parts {
	t.Helper()
	var p Parts
	if err := json.Unmarshal([]byte(body), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

// body is a request body of the given keys and values (nil for null).
func body(kv ...any) string {
	m := map[string]any{}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1]
	}
	b, _ := json.Marshal(m)
	return string(b)
}

// TestNewParts: each part is checked by its script's rules (1 to 100 code
// points), the full names are composed, the Arabic pair is both or neither,
// and without parts the older single fields are used with no part stored.
func TestNewParts(t *testing.T) {
	long := strings.Repeat("a", 100)
	longAr := strings.Repeat(arLast, 20) // 100 code points
	latin := func(kv ...any) []any { return append([]any{"first_name", "Amina", "last_name", "Benali"}, kv...) }
	for _, c := range []struct {
		body, latin, arabic, want, code string
	}{
		{body("first_name", "  Amina ", "last_name", "Ben  Ali"), "", "", "Amina|Ben Ali|Amina Ben Ali|<nil>|<nil>|<nil>", ""},
		{body(latin("first_name_ar", arFirst, "last_name_ar", arLast)...), "", "", "Amina|Benali|Amina Benali|" + arFirst + "|" + arLast + "|" + arFirst + " " + arLast, ""},
		{body(latin("first_name_ar", arTwo, "last_name_ar", "")...), "", "", "", CodeInvalidLastAr},
		{body(latin("first_name_ar", nil, "last_name_ar", "")...), "", "", "Amina|Benali|Amina Benali|<nil>|<nil>|<nil>", ""},
		{body(latin("last_name_ar", arLast)...), "", "", "", CodeInvalidFirstAr},
		{body("first_name", "", "last_name", "Benali"), "", "", "", CodeInvalidFirst},
		{body("first_name", "Amina"), "", "", "", CodeInvalidLast},
		{body("first_name", "Amina 2", "last_name", "Benali"), "", "", "", CodeFirstNotLatin},
		{body("first_name", "Amina", "last_name", arLast), "", "", "", CodeLastNotLatin},
		{body("first_name", "Amina​", "last_name", "Benali"), "", "", "", CodeInvalidFirst},
		{body(latin("first_name_ar", "Amina", "last_name_ar", arLast)...), "", "", "", CodeFirstArNotArabic},
		{body(latin("first_name_ar", arFirst, "last_name_ar", arLast+" 2")...), "", "", "", CodeLastArNotArabic},
		{body(latin("first_name_ar", arFirst+"‮", "last_name_ar", arLast)...), "", "", "", CodeInvalidFirstAr},
		{body("first_name", long, "last_name", long[:99]), "", "", long + "|" + long[:99] + "|" + long + " " + long[:99] + "|<nil>|<nil>|<nil>", ""},
		{body("first_name", long+"a", "last_name", "B"), "", "", "", CodeInvalidFirst},
		{body("first_name", long, "last_name", long), "", "", "", CodeInvalid}, // 201 composed
		{body("first_name", "A", "last_name", "B", "first_name_ar", longAr, "last_name_ar", longAr), "", "", "", CodeInvalidAr},
		{body("first_name", "A", "last_name", "B", "first_name_ar", longAr+arLast, "last_name_ar", arLast), "", "", "", CodeInvalidFirstAr},
		// The older single fields: no part stored.
		{`{}`, " Amina  Benali ", arFirst, "<nil>|<nil>|Amina Benali|<nil>|<nil>|" + arFirst, ""},
		{`{}`, "Amina", "", "<nil>|<nil>|Amina|<nil>|<nil>|<nil>", ""},
		{`{}`, "", "", "", CodeInvalid},
		{`{}`, "Amina", "Amina", "", CodeArNotArabic},
		// Parts win over the single fields.
		{body(latin()...), "Ignored", "", "Amina|Benali|Amina Benali|<nil>|<nil>|<nil>", ""},
	} {
		got, err := New(parts(t, c.body), c.latin, c.arabic)
		if code(err) != c.code {
			t.Errorf("New(%s): code %q, want %q", c.body, code(err), c.code)
			continue
		}
		if err != nil {
			continue
		}
		s := strings.Join([]string{val(got.First), val(got.Last), got.Latin, val(got.FirstAr), val(got.LastAr), val(got.Arabic)}, "|")
		if s != c.want {
			t.Errorf("New(%s) = %s; want %s", c.body, s, c.want)
		}
	}
	// NFC, tatweel removed, inner spaces collapsed in a part.
	got, err := New(parts(t, body("first_name", "Hélène", "last_name", "N'Diaye",
		"first_name_ar", strings.Replace(arTwo, " ", "ـ   ", 1), "last_name_ar", arLast)), "", "")
	if err != nil || got.Latin != "Hélène N'Diaye" || val(got.FirstAr) != arTwo || val(got.Arabic) != arTwo+" "+arLast {
		t.Errorf("normalised: %+v %v", got, err)
	}
}

// TestApply: the own-name save keeps a pair none of whose keys is sent,
// replaces a sent pair, clears the Arabic pair with "" or null for both.
func TestApply(t *testing.T) {
	before := Stored{Latin: "Amina Benali", First: sp("Amina"), Last: sp("Benali"),
		Arabic: sp(arFirst + " " + arLast), FirstAr: sp(arFirst), LastAr: sp(arLast)}
	got, err := parts(t, body("first_name", "Nadia", "last_name", "Bennani")).Apply(before)
	if err != nil || got.Latin != "Nadia Bennani" || val(got.Arabic) != arFirst+" "+arLast || val(got.FirstAr) != arFirst {
		t.Errorf("latin only: %+v %v", got, err)
	}
	if c := strings.Join(Changed(before, got), ","); c != "display_name,first_name,last_name" {
		t.Errorf("changed: %s", c)
	}
	got, err = parts(t, body("first_name_ar", nil, "last_name_ar", "")).Apply(before)
	if err != nil || got.Latin != "Amina Benali" || got.Arabic != nil || got.FirstAr != nil || got.LastAr != nil {
		t.Errorf("clear arabic: %+v %v", got, err)
	}
	if _, err := parts(t, body("first_name", "Nadia")).Apply(before); code(err) != CodeInvalidLast {
		t.Errorf("half latin: %v", err)
	}
	if _, err := parts(t, body("first_name_ar", arFirst)).Apply(before); code(err) != CodeInvalidLastAr {
		t.Errorf("half arabic: %v", err)
	}
	// An older account (no parts) gains them.
	older := Stored{Latin: "Amina Benali"}
	got, err = parts(t, body("first_name", "Amina", "last_name", "Benali")).Apply(older)
	if err != nil || val(got.First) != "Amina" || strings.Join(Changed(older, got), ",") != "first_name,last_name" {
		t.Errorf("older account: %+v %v", got, err)
	}
}

// TestSaveLegacy: without parts the single fields behave as before; a full
// name they change drops its parts, an unchanged one keeps them.
func TestSaveLegacy(t *testing.T) {
	before := Stored{Latin: "Amina Benali", First: sp("Amina"), Last: sp("Benali"),
		Arabic: sp(arFirst + " " + arLast), FirstAr: sp(arFirst), LastAr: sp(arLast)}
	got, err := Save(Parts{}, "Amina Benali", nil, before)
	if err != nil || len(Changed(before, got)) != 0 || val(got.First) != "Amina" {
		t.Errorf("unchanged: %+v %v", got, err)
	}
	got, err = Save(Parts{}, "Amina B. Benali", json.RawMessage(`null`), before)
	if err != nil || got.Latin != "Amina B. Benali" || got.First != nil || got.Last != nil || got.Arabic != nil || got.FirstAr != nil {
		t.Errorf("changed: %+v %v", got, err)
	}
	if c := strings.Join(Changed(before, got), ","); c != "display_name,display_name_ar,first_name,last_name,first_name_ar,last_name_ar" {
		t.Errorf("changed fields: %s", c)
	}
	if _, err := Save(Parts{}, "Amina", json.RawMessage(`3`), before); code(err) != CodeInvalidAr {
		t.Errorf("number: %v", err)
	}
	// An older Latin name with Arabic letters is not checked when unchanged.
	if got, err := Save(Parts{}, arFirst, nil, Stored{Latin: arFirst}); err != nil || got.Latin != arFirst {
		t.Errorf("older name: %+v %v", got, err)
	}
}

// TestSaveStaleParts: a stored pair that no longer composes its full name
// (an older binary changed it) is cleared by the next save, and the audit's
// column list names it.
func TestSaveStaleParts(t *testing.T) {
	raw := Stored{Latin: "Other Name", First: sp("Amina"), Last: sp("Benali")}
	got, err := Save(Parts{}, "Other Name", json.RawMessage(`null`), raw)
	if err != nil || got.First != nil || got.Last != nil || strings.Join(Changed(raw, got), ",") != "first_name,last_name" {
		t.Errorf("legacy save: %+v %v %v", got, err, Changed(raw, got))
	}
	got, err = parts(t, body("first_name_ar", "", "last_name_ar", "")).Apply(raw)
	if err != nil || got.First != nil || strings.Join(Changed(raw, got), ",") != "first_name,last_name" {
		t.Errorf("parts save: %+v %v %v", got, err, Changed(raw, got))
	}
}

// TestChecked: parts that no longer compose their full name (an older
// binary changed it) are dropped.
func TestChecked(t *testing.T) {
	s := Stored{Latin: "Other Name", First: sp("Amina"), Last: sp("Benali"),
		Arabic: sp(arFirst + " " + arLast), FirstAr: sp(arFirst), LastAr: sp(arLast)}.Checked()
	if s.First != nil || s.Last != nil || val(s.FirstAr) != arFirst {
		t.Errorf("latin stale: %+v", s)
	}
	s = Stored{Latin: "A B", First: sp("A"), Last: sp("B"), FirstAr: sp(arFirst), LastAr: sp(arLast)}.Checked()
	if val(s.First) != "A" || s.FirstAr != nil {
		t.Errorf("arabic without a full name: %+v", s)
	}
}

func code(err *httpx.Error) string {
	if err == nil {
		return ""
	}
	return err.Code
}
