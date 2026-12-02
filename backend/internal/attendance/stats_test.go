package attendance_test

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"mime"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/attendance"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/roster"
)

type statsResp struct {
	Students []attendance.StudentStats
	Groups   []attendance.GroupStats
	Class    struct{ Rate *float64 }
	Trend    []attendance.TrendPoint
}

// TestStatsAndExport (M1-T19): totals and rates (excused left out), group
// and class rates, the trend; the export's columns and cells match the grid,
// in CSV and XLSX, in French and Arabic; audited.
func TestStatsAndExport(t *testing.T) {
	f := newFixture(t)
	w := f.world
	class, td1, _ := f.class(t, 0, 0)
	a1, a1ID := f.namedStudent(t, class, td1, "active", "Amina Benali")
	_, b1ID := f.namedStudent(t, class, td1, "active", "Badr Alaoui")
	base := f.clock.now()
	closeIt := func(id uuid.UUID) {
		if rec := f.do("POST", sessionsPath(class)+"/"+id.String()+"/close", "", w.ProfA); rec.Code != http.StatusOK {
			t.Fatalf("close: %d", rec.Code)
		}
	}
	// Session 1: Amina present, Badr absent. Session 2: Amina late, Badr excused.
	s1 := f.start(t, class, fmt.Sprintf(`{"group_id":%q}`, td1))
	f.checkIn(a1, s1.ID, "code", f.code(t, class, s1.ID).Code.Code)
	closeIt(s1.ID)
	f.clock.set(base.Add(time.Hour))
	s2 := f.start(t, class, fmt.Sprintf(`{"group_id":%q,"late_after_minutes":0}`, td1))
	f.clock.set(base.Add(time.Hour + time.Minute))
	f.checkIn(a1, s2.ID, "code", f.code(t, class, s2.ID).Code.Code)
	f.correct(class, s2.ID, b1ID, `{"status":"excused","reason":"Certificat"}`, w.ProfA)
	closeIt(s2.ID)
	// A student who names themself as a formula; an open session (its
	// check-in counts at the close only).
	_, evilID := f.namedStudent(t, class, td1, "active", `=HYPERLINK("x")`)
	f.clock.set(base.Add(2 * time.Hour))
	s3 := f.start(t, class, fmt.Sprintf(`{"group_id":%q}`, td1))
	f.checkIn(a1, s3.ID, "code", f.code(t, class, s3.ID).Code.Code)

	st := decode[statsResp](t, f.do("GET", "/app/classes/"+class.String()+"/attendance/stats", "", w.ProfA))
	byID := map[uuid.UUID]attendance.StudentStats{}
	for _, x := range st.Students {
		byID[x.MemberID] = x
	}
	if a := byID[a1ID]; a.Present != 1 || a.Late != 1 || *a.Rate != 1 {
		t.Errorf("Amina: %+v", a)
	}
	if b := byID[b1ID]; b.Absent != 1 || b.Excused != 1 || *b.Rate != 0 {
		t.Errorf("Badr (excused left out): %+v", b)
	}
	if e := byID[evilID]; e.Rate != nil {
		t.Errorf("a newcomer with no closed session has no rate: %+v", e)
	}
	if st.Class.Rate == nil || *st.Class.Rate != 0.667 {
		t.Errorf("class rate: %v", st.Class.Rate)
	}
	if len(st.Groups) != 1 || st.Groups[0].Name != "TD1" || *st.Groups[0].Rate != 0.667 {
		t.Errorf("groups: %+v", st.Groups)
	}
	if len(st.Trend) != 2 || st.Trend[0].SessionID != s1.ID || st.Trend[0].Absent != 1 || st.Trend[1].Counted != 1 {
		t.Errorf("trend: %+v", st.Trend)
	}

	g := decode[gridResp](t, f.do("GET", "/app/classes/"+class.String()+"/attendance/grid", "", w.ProfA))
	// The file name: class, semester, prefix, the export time in the org's zone.
	if _, err := f.owner.Exec(context.Background(), `UPDATE orgs SET timezone = 'Asia/Tokyo' WHERE id = $1`, w.A.Org.ID); err != nil {
		t.Fatal(err)
	}
	tokyo, _ := time.LoadLocation("Asia/Tokyo")
	export := func(format, lang string) []byte {
		t.Helper()
		rec := f.do("GET", "/app/classes/"+class.String()+"/attendance/export?format="+format+"&lang="+lang, "", w.ProfA)
		if rec.Code != http.StatusOK {
			t.Fatalf("export %s: %d %s", format, rec.Code, rec.Body)
		}
		name := "L3_S1-2025-2026_presences_" + f.clock.now().In(tokyo).Format("2006-01-02_1504") + "." + format
		_, p, err := mime.ParseMediaType(rec.Header().Get("Content-Disposition"))
		if err != nil || p["filename"] != name || !strings.Contains(rec.Header().Get("Content-Disposition"), `filename="`+name+`"; filename*=UTF-8''`+name) {
			t.Errorf("export %s disposition: %q %v", format, rec.Header().Get("Content-Disposition"), err)
		}
		return rec.Body.Bytes()
	}
	check := func(name string, header []string, rows [][]string, letters map[byte]string, csvText bool) {
		t.Helper()
		// Both names, one column per grid session (same order), 5 totals.
		if len(header) != 2+len(g.Sessions)+5 {
			t.Fatalf("%s header: %v", name, header)
		}
		if len(rows) != len(g.Students) {
			t.Fatalf("%s rows: %d", name, len(rows))
		}
		for i, r := range g.Students {
			want := r.Name
			if csvText && strings.HasPrefix(want, "=") {
				want = "'" + want // never a formula in a CSV
			}
			if rows[i][0] != want || rows[i][1] != "" {
				t.Errorf("%s row %d: %v", name, i, rows[i])
			}
			for j := range g.Sessions {
				if rows[i][2+j] != letters[r.Cells[j]] {
					t.Errorf("%s cell %d,%d: %q for %c", name, i, j, rows[i][2+j], r.Cells[j])
				}
			}
		}
	}
	fr := map[byte]string{'P': "P", 'L': "R", 'A': "A", 'E': "E", '-': "-", '.': ""}
	b := export("csv", "fr")
	if !bytes.HasPrefix(b, []byte{0xEF, 0xBB, 0xBF}) {
		t.Error("no BOM")
	}
	cr := csv.NewReader(bytes.NewReader(b[3:]))
	cr.Comma = ';'
	all, err := cr.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	check("csv", all[0], all[1:], fr, true)
	if all[0][0] != "Nom" || all[0][1] != "Nom en arabe" || !strings.HasSuffix(all[0][2], "· TD1") || all[0][len(all[0])-1] != "Taux (%)" {
		t.Errorf("csv header: %v", all[0])
	}
	for _, row := range all[1:] {
		if row[0] == "Amina Benali" && row[len(row)-1] != "100,0" { // a decimal comma (M3-T22 review)
			t.Errorf("Amina's rate: %v", row)
		}
	}
	tbl, err := roster.Parse(bytes.NewReader(export("xlsx", "ar")), "xlsx")
	if err != nil {
		t.Fatalf("xlsx: %v", err)
	}
	ar := map[byte]string{'P': "ح", 'L': "م", 'A': "غ", 'E': "ع", '-': "-", '.': ""}
	check("xlsx", tbl.Headers, tbl.Rows, ar, false)
	if tbl.Headers[0] != "الاسم" || tbl.Headers[1] != "الاسم بالحروف اللاتينية" {
		t.Errorf("xlsx header: %v", tbl.Headers)
	}

	// Both versions of a name (docs/plans/NAMES.md decision 7): the
	// export's language's version first and the rows sorted by it, the other
	// one second (empty without an Arabic name), formula-escaped in a CSV.
	if _, err := f.owner.Exec(context.Background(), `UPDATE accounts SET display_name_ar = 'أمينة' WHERE id = (SELECT account_id FROM class_members WHERE id = $1)`, a1ID); err != nil {
		t.Fatal(err)
	}
	names := func(lang string) map[string]string {
		t.Helper()
		r := csv.NewReader(bytes.NewReader(export("csv", lang)[3:]))
		r.Comma = ';'
		rows, err := r.ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for i, row := range rows[1:] {
			out[row[0]] = row[1]
			if lang == "ar" && row[0] == "أمينة" && i != len(rows)-2 {
				t.Errorf("ar: the Arabic name sorts after the Latin ones: %q", rows)
			}
		}
		return out
	}
	if got := names("fr"); got["Amina Benali"] != "أمينة" || got[`'=HYPERLINK("x")`] != "" {
		t.Errorf("fr names: %q", got)
	}
	if got := names("ar"); got["أمينة"] != "Amina Benali" || got["Amina Benali"] != "" || got[`'=HYPERLINK("x")`] != "" {
		t.Errorf("ar names: %q", got)
	}
	if n := f.audits(t, "attendance.exported"); n != 4 {
		t.Errorf("export audits: %d", n)
	}

	// Refusals.
	path := "/app/classes/" + class.String() + "/attendance/export?format=csv"
	if rec := f.do("GET", "/app/classes/"+class.String()+"/attendance/export?format=pdf", "", w.ProfA); rec.Code != http.StatusBadRequest {
		t.Errorf("bad format: %d", rec.Code)
	}
	if rec := f.do("GET", path, "", w.ImpersonatingA); rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeReadOnlyImpersonation {
		t.Errorf("impersonation export: %d %s", rec.Code, rec.Body)
	}
	for name, c := range map[string]*http.Cookie{"other org": w.ProfB, "same-org professor": f.otherProfessor(t)} {
		if rec := f.do("GET", path, "", c); rec.Code != http.StatusNotFound {
			t.Errorf("%s export: %d", name, rec.Code)
		}
		if rec := f.do("GET", "/app/classes/"+class.String()+"/attendance/stats", "", c); rec.Code != http.StatusNotFound {
			t.Errorf("%s stats: %d", name, rec.Code)
		}
	}
	if rec := f.do("GET", path, "", w.StudentAC); rec.Code != http.StatusForbidden {
		t.Errorf("student export: %d", rec.Code)
	}
}

func TestRate(t *testing.T) {
	if attendance.Rate(0, 0, 0) != nil {
		t.Error("no sessions: no rate")
	}
	if r := attendance.Rate(2, 1, 1); *r != 0.75 {
		t.Errorf("rate: %v", *r)
	}
}
