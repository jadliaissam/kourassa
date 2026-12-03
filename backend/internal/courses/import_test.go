package courses_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/courses"
)

type importResp struct {
	Sections []courses.ImportNode `json:"sections"`
	Counts   courses.ImportCounts `json:"counts"`
}

func importBody(text string, parent *uuid.UUID, dry bool) string {
	b := map[string]any{"text": text, "dry_run": dry}
	if parent != nil {
		b["parent_id"] = *parent
	}
	js, _ := json.Marshal(b)
	return string(js)
}

func errLine(t *testing.T, body []byte) int {
	t.Helper()
	var b struct {
		Error struct{ Line int } `json:"error"`
	}
	_ = json.Unmarshal(body, &b)
	return b.Error.Line
}

// TestImportSections (UX6-T06s): POST /app/courses/{id}/sections/import
// appends the text's sections and chapters (with their pages) after the
// existing rows in the text's order and changes nothing existing; dry_run
// writes nothing; a failing line and too_many write nothing; invalid_parent;
// access as for the outline's owner routes; the audit row has no text.
func TestImportSections(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	newCourse := func(title string) string {
		return decode[one](t, f.do("POST", "/app/courses", fmt.Sprintf(`{"title":%q,"language":"fr"}`, title), w.ProfA)).Course.ID.String()
	}
	course := newCourse("Algo")
	path := "/app/courses/" + course + "/sections"
	mk := func(title string, parent *uuid.UUID) courses.Section {
		body := fmt.Sprintf(`{"title":%q}`, title)
		if parent != nil {
			body = fmt.Sprintf(`{"title":%q,"parent_id":%q}`, title, *parent)
		}
		return decode[struct{ Section courses.Section }](t, f.do("POST", path, body, w.ProfA)).Section
	}
	a := mk("Existant A", nil)
	a1 := mk("Existant A1", &a.ID)
	mk("Existant B", nil)
	if rec := f.do("POST", "/app/courses/"+course+"/sections/"+a1.ID.String()+"/items", `{"kind":"page","title":"P","body_md":"x"}`, w.ProfA); rec.Code != http.StatusCreated {
		t.Fatalf("item: %d %s", rec.Code, rec.Body)
	}
	snapshot := func() string {
		var s string
		if err := f.owner.QueryRow(ctx, `SELECT coalesce(string_agg(x::text, '|' ORDER BY x.id), '') FROM (
			SELECT id, parent_id, title, position, updated_at FROM course_sections WHERE course_id = $1 AND title LIKE 'Existant%'
			UNION ALL SELECT id, section_id, title || body_md, position, updated_at FROM course_items WHERE course_id = $1 AND title = 'P') x`, course).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	rows := func() (n int) {
		_ = f.owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM course_sections WHERE course_id = $1) + (SELECT count(*) FROM course_items WHERE course_id = $1)`, course).Scan(&n)
		return n
	}
	before, n0 := snapshot(), rows()
	text := "# Importé 1\nCorps secret 1\n## Chapitre 1.1\n## Chapitre 1.2\nCorps 1.2\n# Importé 2\n"

	// Dry run: the outline and counts, nothing written, no audit.
	rec := f.do("POST", path+"/import", importBody(text, nil, true), w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("dry run: %d %s", rec.Code, rec.Body)
	}
	dry := decode[importResp](t, rec)
	if dry.Counts != (courses.ImportCounts{Sections: 2, Chapters: 2, Items: 2}) || len(dry.Sections) != 2 || dry.Sections[0].ID != nil ||
		!dry.Sections[0].HasBody || dry.Sections[0].Line != 1 || len(*dry.Sections[0].Chapters) != 2 || strings.Contains(rec.Body.String(), "Corps secret") {
		t.Errorf("dry run: %s", rec.Body)
	}
	if rows() != n0 || len(f.audits(t, "course.sections_imported")) != 0 {
		t.Error("the dry run wrote")
	}

	// Course level: appended after the existing sections, in order.
	rec = f.do("POST", path+"/import", importBody(text, nil, false), w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("import: %d %s", rec.Code, rec.Body)
	}
	got := decode[importResp](t, rec)
	if got.Counts != dry.Counts || got.Sections[0].ID == nil || got.Sections[0].ItemID == nil || got.Sections[1].ItemID != nil ||
		(*got.Sections[0].Chapters)[1].ItemID == nil || (*got.Sections[0].Chapters)[0].ItemID != nil {
		t.Fatalf("import: %s", rec.Body)
	}
	names := func(xs []courses.Section) string {
		out := []string{}
		for _, x := range xs {
			out = append(out, fmt.Sprintf("%s@%d/%d", x.Title, x.Position, x.Items))
		}
		return strings.Join(out, ",")
	}
	outline := decode[outlineResp](t, f.do("GET", path, "", w.ProfA)).Sections
	if names(outline) != "Existant A@0/0,Existant B@1/0,Importé 1@2/1,Importé 2@3/0" ||
		names(*outline[2].Chapters) != "Chapitre 1.1@0/0,Chapitre 1.2@1/1" || outline[2].ID != *got.Sections[0].ID {
		t.Errorf("outline: %s / %s", names(outline), names(*outline[2].Chapters))
	}
	page := decode[itemResp](t, f.do("GET", "/app/courses/"+course+"/items/"+got.Sections[0].ItemID.String(), "", w.ProfA)).Item
	if page.Kind != "page" || page.Title != "Importé 1" || page.BodyMD == nil || *page.BodyMD != "Corps secret 1" || page.Position != 0 {
		t.Errorf("page: %+v", page)
	}

	// Section level: chapters after A's existing chapter.
	rec = f.do("POST", path+"/import", importBody("# Nouveau\n## Aussi\ncorps\n", &a.ID, false), w.ProfA)
	if rec.Code != http.StatusCreated || decode[importResp](t, rec).Counts != (courses.ImportCounts{Chapters: 2, Items: 1}) {
		t.Fatalf("section level: %d %s", rec.Code, rec.Body)
	}
	outline = decode[outlineResp](t, f.do("GET", path, "", w.ProfA)).Sections
	if names(*outline[0].Chapters) != "Existant A1@0/1,Nouveau@1/0,Aussi@2/1" || len(outline) != 4 {
		t.Errorf("section level outline: %s", names(*outline[0].Chapters))
	}
	if snapshot() != before {
		t.Error("an existing row changed")
	}

	// The audit rows: the parent and the counts, never the text.
	audits := f.audits(t, "course.sections_imported")
	if len(audits) != 2 || !strings.Contains(audits[0], `"sections": 2`) || !strings.Contains(audits[1], a.ID.String()) ||
		strings.Contains(strings.Join(audits, ""), "Corps") || strings.Contains(strings.Join(audits, ""), "Importé") {
		t.Errorf("audits: %v", audits)
	}

	// All or nothing: a failing line, too_many, invalid_parent, too_long.
	n1 := rows()
	rec = f.do("POST", path+"/import", importBody("# Bon\n## Bon aussi\ntexte\n\n#  \n", nil, false), w.ProfA)
	if rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_title" || errLine(t, rec.Body.Bytes()) != 5 {
		t.Errorf("bad line: %d %s", rec.Code, rec.Body)
	}
	rec = f.do("POST", path+"/import", importBody("## Orphelin\n", nil, true), w.ProfA)
	if rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_structure" || errLine(t, rec.Body.Bytes()) != 1 {
		t.Errorf("structure: %d %s", rec.Code, rec.Body)
	}
	// 4 sections exist: 97 more pass the bound of 100.
	many := strings.Repeat("# S\n", courses.MaxSections-4+1)
	if rec := f.do("POST", path+"/import", importBody(many, nil, false), w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "too_many" {
		t.Errorf("too many sections: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", path+"/import", importBody(strings.Repeat("# S\n", courses.MaxSections-4), nil, true), w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("up to the bound: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", path+"/import", importBody("# S\n"+strings.Repeat("## C\n", courses.MaxChapters+1), nil, false), w.ProfA); rec.Code != http.StatusConflict {
		t.Errorf("too many chapters in a new section: %d %s", rec.Code, rec.Body)
	}
	// A holds 3 chapters.
	if rec := f.do("POST", path+"/import", importBody(strings.Repeat("# C\n", courses.MaxChapters-3+1), &a.ID, false), w.ProfA); rec.Code != http.StatusConflict {
		t.Errorf("too many chapters in a section: %d %s", rec.Code, rec.Body)
	}
	other := newCourse("Réseaux")
	otherSec := decode[struct{ Section courses.Section }](t, f.do("POST", "/app/courses/"+other+"/sections", `{"title":"X"}`, w.ProfA)).Section
	chapter := (*outline[0].Chapters)[0].ID
	for name, parent := range map[string]uuid.UUID{"a chapter": chapter, "another course's": otherSec.ID, "unknown": uuid.New()} {
		if rec := f.do("POST", path+"/import", importBody("# C\n", &parent, false), w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_parent" {
			t.Errorf("parent %s: %d %s", name, rec.Code, rec.Body)
		}
	}
	long := strings.Repeat("# T\n"+strings.Repeat("x", 95)+"\n", courses.MaxImportChars/100) + "y"
	if rec := f.do("POST", path+"/import", importBody(long, nil, true), w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "too_long" {
		t.Errorf("too long text: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", path+"/import", importBody(strings.Repeat("x", 3<<20), nil, true), w.ProfA); rec.Code != http.StatusRequestEntityTooLarge || errCode(rec) != "too_long" {
		t.Errorf("too large body: %d %s", rec.Code, rec.Body)
	}
	if rows() != n1 || len(f.audits(t, "course.sections_imported")) != 2 {
		t.Error("a refused import wrote")
	}

	// Access: another professor 404, a student and the admin 403, an
	// impersonation refused (even a dry run: the route writes).
	w.EnsureImpersonation(t)
	for name, req := range map[string]struct {
		c    *http.Cookie
		code int
		err  string
	}{
		"another professor": {w.ProfB, http.StatusNotFound, "not_found"},
		"a student":         {w.StudentAC, http.StatusForbidden, ""},
		"the admin":         {w.AdminC, http.StatusForbidden, ""},
		"an impersonation":  {w.ImpersonatingA, http.StatusForbidden, authz.CodeReadOnlyImpersonation},
	} {
		for _, dry := range []bool{false, true} {
			rec := f.do("POST", path+"/import", importBody("# X\n", nil, dry), req.c)
			if rec.Code != req.code || (req.err != "" && errCode(rec) != req.err) {
				t.Errorf("%s (dry %v): %d %s", name, dry, rec.Code, rec.Body)
			}
		}
	}
	if rows() != n1 {
		t.Error("a refused caller wrote")
	}
}
