package roster_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/roster"
)

// Official lists in two scripts (N-T05s, docs/plans/NAMES.md decision 10).

func (f fixture) nameAr(t *testing.T, entry uuid.UUID) *string {
	t.Helper()
	var ar *string
	if err := f.owner.QueryRow(context.Background(), `SELECT name_ar FROM roster_entries WHERE id = $1`, entry).Scan(&ar); err != nil {
		t.Fatal(err)
	}
	return ar
}

func (f fixture) entryByID(t *testing.T, id string) uuid.UUID {
	t.Helper()
	var e uuid.UUID
	if err := f.owner.QueryRow(context.Background(), `SELECT id FROM roster_entries WHERE class_id = $1 AND institutional_id = $2`, f.class, id).Scan(&e); err != nil {
		t.Fatal(err)
	}
	return e
}

func (f fixture) importCSV(t *testing.T, csv, mapping string) (int, string) {
	t.Helper()
	imp := f.start(t, f.world.ProfA, "l.csv", []byte(csv))
	rec := f.do("POST", f.base(f.class)+"/roster-imports/"+imp.ID.String()+"/commit", `{"mapping":`+mapping+`,"create_groups":true}`, f.world.ProfA)
	return rec.Code, errCode(rec)
}

func (f fixture) previewCSV(t *testing.T, csv, mapping string) roster.Preview {
	t.Helper()
	imp := f.start(t, f.world.ProfA, "l.csv", []byte(csv))
	rec := f.do("POST", f.base(f.class)+"/roster-imports/"+imp.ID.String()+"/preview", `{"mapping":`+mapping+`}`, f.world.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body)
	}
	return decode[previewView](t, rec).Preview
}

func str(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}

// The mapping takes the Arabic name (joined like the name), the import
// checks it as an account's, and the suggestion reads the cells' script.
func TestRosterArabicMapping(t *testing.T) {
	f := newFixture(t)
	// An Arabic header over Latin cells stays Latin; a French header over
	// Arabic cells is the Arabic name.
	csv := "Apogée,الاسم العائلي,Prénom,Nom ar,Prénom ar\n" +
		"A1,Alaoui,Amina,العلوي,أمينة\n" +
		"A2,Bennani,Badr,بناني,بدر\n" +
		"A3,Chraibi,Chama,Chraibi,شامة\n" +
		"A4,Daoudi,Driss,داودي,\n"
	imp := f.start(t, f.world.ProfA, "l.csv", []byte(csv))
	m := imp.Mapping
	if fmt.Sprint(m.Name) != "[1 2]" || fmt.Sprint(m.NameAr) != "[3 4]" || m.InstitutionalID == nil || *m.InstitutionalID != 0 {
		t.Fatalf("suggested %+v", m)
	}
	p := f.previewCSV(t, csv, mappingJSON(m))
	// Row 3 has a Latin cell in the Arabic name; row 4 an Arabic name of one part.
	if p.Rows[0].Status != "new" || str(p.Rows[0].NameAr) != "العلوي أمينة" || p.Rows[0].Name != "Alaoui Amina" {
		t.Errorf("row 1: %+v", p.Rows[0])
	}
	if p.Rows[2].Status != "error" || fmt.Sprint(p.Rows[2].Errors) != "[name_ar_not_arabic]" {
		t.Errorf("row 3: %+v", p.Rows[2])
	}
	if str(p.Rows[3].NameAr) != "داودي" {
		t.Errorf("row 4: %+v", p.Rows[3])
	}
	if code, e := f.importCSV(t, csv, mappingJSON(m)); code != http.StatusOK {
		t.Fatalf("commit: %d %s", code, e)
	}
	if ar := f.nameAr(t, f.entryByID(t, "A1")); str(ar) != "العلوي أمينة" {
		t.Errorf("stored %q", str(ar))
	}
	// More than 3 columns, a column in both names, or out of the sheet: refused.
	for _, bad := range []string{
		`{"name":[1],"name_ar":[0,2,3,4],"institutional_id":0}`,
		`{"name":[1],"name_ar":[1],"institutional_id":0}`,
		`{"name":[1],"name_ar":[9],"institutional_id":0}`,
	} {
		imp := f.start(t, f.world.ProfA, "l.csv", []byte(csv))
		rec := f.do("POST", f.base(f.class)+"/roster-imports/"+imp.ID.String()+"/preview", `{"mapping":`+bad+`}`, f.world.ProfA)
		if rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_mapping" {
			t.Errorf("%s: %d %s", bad, rec.Code, rec.Body)
		}
	}
}

// On update, a mapped Arabic column overwrites the stored Arabic name and an
// empty cell clears it; without an Arabic column the stored one stays.
func TestRosterArabicUpdate(t *testing.T) {
	f := newFixture(t)
	withAr := `{"name":[1],"name_ar":[2],"institutional_id":0}`
	latinOnly := `{"name":[1],"institutional_id":0}`
	steps := []struct {
		csv, mapping string
		a1, a2       string
	}{
		{"ID,Nom,الاسم\nA1,Alaoui,العلوي\nA2,Bennani,بناني\n", withAr, "العلوي", "بناني"},
		// No Arabic column: both kept, the Latin name replaced.
		{"ID,Nom\nA1,Alaoui Amina\nA2,Bennani\n", latinOnly, "العلوي", "بناني"},
		// A new value overwrites; an empty cell clears.
		{"ID,Nom,الاسم\nA1,Alaoui,العلوي أمينة\nA2,Bennani,\n", withAr, "العلوي أمينة", "<nil>"},
	}
	for i, s := range steps {
		if code, e := f.importCSV(t, s.csv, s.mapping); code != http.StatusOK {
			t.Fatalf("step %d: %d %s", i, code, e)
		}
		if a1, a2 := str(f.nameAr(t, f.entryByID(t, "A1"))), str(f.nameAr(t, f.entryByID(t, "A2"))); a1 != s.a1 || a2 != s.a2 {
			t.Errorf("step %d: %q %q, want %q %q", i, a1, a2, s.a1, s.a2)
		}
	}
	var name string
	if err := f.owner.QueryRow(context.Background(), `SELECT name FROM roster_entries WHERE id = $1`, f.entryByID(t, "A1")).Scan(&name); err != nil || name != "Alaoui" {
		t.Errorf("name %q %v", name, err)
	}
}

// The near match compares each version with the same one, folded; an entry
// is never matched (updated) by a name.
func TestRosterArabicNearMatch(t *testing.T) {
	f := newFixture(t)
	f.entry(t, "Hélène Martin", "H1", "")
	e2 := f.entry(t, "Karim Idrissi", "K1", "")
	if _, err := f.owner.Exec(context.Background(), `UPDATE roster_entries SET name_ar = 'كريم الإدريسي' WHERE id = $1`, e2); err != nil {
		t.Fatal(err)
	}
	mapping := `{"name":[1],"name_ar":[2],"institutional_id":0}`
	csv := "ID,Nom,الاسم\n" +
		"N1,helene martin,\n" + // the Latin name, folded: near
		"N2,Someone Else,كريم الادريسي\n" + // the Arabic name, hamza folded: near
		"N3,Other,هيلين\n" + // no match
		"N4,كريم الإدريسي,\n" // an Arabic name in the Latin column is not compared with name_ar
	p := f.previewCSV(t, csv, mapping)
	want := []bool{true, true, false, false}
	for i, r := range p.Rows {
		if r.Status != "new" || r.NearMatch != want[i] {
			t.Errorf("row %d: %+v, near %v", i+1, r, want[i])
		}
	}
	// No name matching: the commit creates the four rows and leaves both entries.
	if code, e := f.importCSV(t, csv, mapping); code != http.StatusOK {
		t.Fatalf("commit: %d %s", code, e)
	}
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM roster_entries WHERE class_id = $1 AND state = 'active'`, f.class).Scan(&n); err != nil || n != 6 {
		t.Errorf("entries %d %v", n, err)
	}
	if ar := f.nameAr(t, e2); str(ar) != "كريم الإدريسي" {
		t.Errorf("entry 2's Arabic name %q", str(ar))
	}
}

// The list shows the version of the request's language and the other one,
// sorted by the shown one; a cursor from another language is refused.
func TestRosterListBothNames(t *testing.T) {
	f := newFixture(t)
	a := f.entry(t, "Alaoui", "A1", "")
	f.entry(t, "Bennani", "B1", "")
	z := f.entry(t, "Zniber", "Z1", "")
	ctx := context.Background()
	// In Arabic, by code point: Bennani (no Arabic name, shown in Latin)
	// before زنيبر (U+0632) before علوي (U+0639).
	for e, ar := range map[uuid.UUID]string{a: "علوي", z: "زنيبر"} {
		if _, err := f.owner.Exec(ctx, `UPDATE roster_entries SET name_ar = $2 WHERE id = $1`, e, ar); err != nil {
			t.Fatal(err)
		}
	}
	type page struct {
		Entries []roster.Entry
		Next    string
	}
	get := func(locale, q string) (int, page) {
		rec := authztest.RequestIn(f.h, locale, "GET", f.base(f.class)+"/roster?limit=2"+q, "", f.world.ProfA)
		var p page
		_ = json.Unmarshal(rec.Body.Bytes(), &p)
		return rec.Code, p
	}
	names := func(p page) string {
		s := ""
		for _, e := range p.Entries {
			s += e.Name + "/" + str(e.AltName) + " "
		}
		return s
	}
	code, fr := get("fr", "")
	if code != http.StatusOK || names(fr) != "Alaoui/علوي Bennani/<nil> " || fr.Next == "" {
		t.Fatalf("fr: %d %q", code, names(fr))
	}
	if _, fr2 := get("fr", "&cursor="+fr.Next); names(fr2) != "Zniber/زنيبر " {
		t.Errorf("fr page 2: %q", names(fr2))
	}
	code, ar := get("ar", "")
	if code != http.StatusOK || names(ar) != "Bennani/<nil> زنيبر/Zniber " {
		t.Fatalf("ar: %d %q", code, names(ar))
	}
	if _, ar2 := get("ar", "&cursor="+ar.Next); names(ar2) != "علوي/Alaoui " {
		t.Errorf("ar page 2: %q", names(ar2))
	}
	if code, _ := get("ar", "&cursor="+fr.Next); code != http.StatusBadRequest {
		t.Errorf("other-locale cursor: %d", code)
	}
}

// The matches and the preview's absent list show each name in the
// request's language with the other version (decision 9); matches sort the
// entries of a member by the shown name.
func TestRosterMatchesAndAbsentBothNames(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	m, acct := f.member(t, "Sami S", "M1", "")
	if _, err := f.owner.Exec(ctx, `UPDATE accounts SET display_name_ar = 'سامي' WHERE id = $1`, acct); err != nil {
		t.Fatal(err)
	}
	x := f.entry(t, "Amal", "M-1", "")
	y := f.entry(t, "Zahra", "M1", "")
	for e, ar := range map[uuid.UUID]string{x: "زهرة", y: "أمل"} {
		if _, err := f.owner.Exec(ctx, `UPDATE roster_entries SET name_ar = $2 WHERE id = $1`, e, ar); err != nil {
			t.Fatal(err)
		}
	}
	matches := func(locale string) string {
		rec := authztest.RequestIn(f.h, locale, "GET", f.base(f.class)+"/matches", "", f.world.ProfA)
		if rec.Code != http.StatusOK {
			t.Fatalf("matches: %d %s", rec.Code, rec.Body)
		}
		s := ""
		for _, x := range decode[matchList](t, rec).Matches {
			if x.Member.ID != m {
				t.Errorf("member %v", x.Member.ID)
			}
			s += x.Entry.Name + "/" + str(x.Entry.AltName) + " "
		}
		return s
	}
	if got := matches("fr"); got != "Amal/زهرة Zahra/أمل " {
		t.Errorf("fr: %q", got)
	}
	if got := matches("ar"); got != "أمل/Zahra زهرة/Amal " {
		t.Errorf("ar: %q", got)
	}
	// A file naming nobody here: both entries and the member are absent.
	imp := f.start(t, f.world.ProfA, "l.csv", []byte("ID,Nom\nQ9,Other\n"))
	rec := authztest.RequestIn(f.h, "ar", "POST", f.base(f.class)+"/roster-imports/"+imp.ID.String()+"/preview", `{"mapping":{"name":[1],"institutional_id":0}}`, f.world.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body)
	}
	got := map[string]string{}
	for _, a := range decode[previewView](t, rec).Preview.Absent {
		got[a.Name] = str(a.AltName)
	}
	if got["زهرة"] != "Amal" || got["أمل"] != "Zahra" || got["سامي"] != "Sami S" || len(got) != 3 {
		t.Errorf("absent in ar: %v", got)
	}
}
