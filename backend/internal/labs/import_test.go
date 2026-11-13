package labs_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/labs"
)

type importAnswer struct {
	Labs   []labs.Summary
	Copied labs.Imported
}

func (f fixture) countLabs(t *testing.T, class uuid.UUID) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM labs WHERE class_id = $1`, class).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestLabImport (M4-T08): labs of another of the professor's classes are
// copied as drafts (kind, title, instructions, exercises with their files,
// materials), the files shared, not duplicated; dates, released marks,
// submissions and the grade stay behind; a live lab takes a session of this
// class. The copy is independent. Another professor's lab cannot be
// imported; every refusal writes nothing.
func TestLabImport(t *testing.T) {
	f := filesFixture(t)
	w := f.w
	source, srcPlanned, _, _ := f.class(t, "LBQMPSRC")
	target, planned, open, closed := f.class(t, "LBQMPTGT")
	other, _, _, _ := f.class(t, "LBQMPXTH")
	srcBase := "/app/classes/" + source.String() + "/labs"
	base := "/app/classes/" + target.String() + "/labs"

	// The source: a normal lab with dates, instructions, a material, two
	// exercises (one given as a file), opened, answered, graded; a live
	// lab with a released exercise.
	normal := lab(t, f.do("POST", srcBase, `{"title":"TP Index","kind":"normal"}`, w.ProfA))
	nOne := srcBase + "/" + normal.ID.String()
	if rec := f.do("PUT", nOne, `{"title":"TP Index","body_md":"# Consignes","opens_at":"","closes_at":"2027-01-08T18:00"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("dates: %d %s", rec.Code, rec.Body)
	}
	annexe := f.upload(t, w.ProfA, "annexe.zip", true)
	sujet := f.upload(t, w.ProfA, "sujet.pdf", true)
	enonce := f.upload(t, w.ProfA, "enonce.pdf", true)
	if rec := f.do("POST", nOne+"/files", fmt.Sprintf(`{"file_id":%q}`, sujet), w.ProfA); rec.Code != http.StatusCreated {
		t.Fatalf("material: %d %s", rec.Code, rec.Body)
	}
	// A second material, added after it though uploaded before (its id sorts first): the copy keeps the order added.
	if rec := f.do("POST", nOne+"/files", fmt.Sprintf(`{"file_id":%q}`, annexe), w.ProfA); rec.Code != http.StatusCreated {
		t.Fatalf("material: %d %s", rec.Code, rec.Body)
	}
	lab(t, f.do("POST", nOne+"/exercises", `{"title":"Ex 1","body_md":"Créez un index."}`, w.ProfA))
	n2 := lab(t, f.do("POST", nOne+"/exercises", `{"title":"Ex 2","body_md":""}`, w.ProfA))
	if rec := f.do("PUT", nOne+"/exercises/"+n2.Items[1].ID.String()+"/file", fmt.Sprintf(`{"file_id":%q}`, enonce), w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("exercise file: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", nOne+"/grade", `{"category_id":null}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("grade: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", nOne+"/open", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("open: %d %s", rec.Code, rec.Body)
	}
	live := lab(t, f.do("POST", srcBase, fmt.Sprintf(`{"title":"TP Live","kind":"live","session_id":%q}`, srcPlanned), w.ProfA))
	lOne := srcBase + "/" + live.ID.String()
	lv := lab(t, f.do("POST", lOne+"/exercises", `{"title":"Live 1","body_md":""}`, w.ProfA))
	f.exec(t, `UPDATE lab_exercises SET released_at = now() WHERE id = $1`, lv.Items[0].ID)
	// Another class's lab, for the refusals.
	stranger := lab(t, f.do("POST", "/app/classes/"+other.String()+"/labs", `{"title":"Ailleurs","kind":"normal"}`, w.ProfA))
	if f.refs(t, sujet) != 1 || f.refs(t, enonce) != 1 {
		t.Fatal("refs before")
	}

	both := fmt.Sprintf(`{"source_class_id":%q,"labs":[{"id":%q},{"id":%q,"session_id":%q}]}`, source, normal.ID, live.ID, planned)
	many := make([]string, labs.MaxImport+1)
	for i := range many {
		many[i] = fmt.Sprintf(`{"id":%q}`, uuid.New())
	}
	for name, tc := range map[string]struct {
		body   string
		status int
		code   string
	}{
		"none":                {fmt.Sprintf(`{"source_class_id":%q,"labs":[]}`, source), 400, "invalid_items"},
		"too many":            {fmt.Sprintf(`{"source_class_id":%q,"labs":[%s]}`, source, strings.Join(many, ",")), 400, "invalid_items"},
		"twice":               {fmt.Sprintf(`{"source_class_id":%q,"labs":[{"id":%q},{"id":%q}]}`, source, normal.ID, normal.ID), 400, "invalid_items"},
		"the same class":      {fmt.Sprintf(`{"source_class_id":%q,"labs":[{"id":%q}]}`, target, normal.ID), 400, "invalid_source"},
		"another class's lab": {fmt.Sprintf(`{"source_class_id":%q,"labs":[{"id":%q}]}`, source, stranger.ID), 400, "invalid_items"},
		"an unknown source":   {fmt.Sprintf(`{"source_class_id":%q,"labs":[{"id":%q}]}`, uuid.New(), normal.ID), 404, "not_found"},
		"live, no session":    {fmt.Sprintf(`{"source_class_id":%q,"labs":[{"id":%q}]}`, source, live.ID), 400, "session_required"},
		"live, its own session (another class's)": {fmt.Sprintf(`{"source_class_id":%q,"labs":[{"id":%q,"session_id":%q}]}`, source, live.ID, srcPlanned), 400, "invalid_session"},
		"live, a closed session":                  {fmt.Sprintf(`{"source_class_id":%q,"labs":[{"id":%q,"session_id":%q}]}`, source, live.ID, closed), 409, "session_closed"},
		"normal with a session":                   {fmt.Sprintf(`{"source_class_id":%q,"labs":[{"id":%q,"session_id":%q}]}`, source, normal.ID, planned), 400, "invalid_session"},
	} {
		rec := f.do("POST", base+"/import", tc.body, w.ProfA)
		if rec.Code != tc.status || errCode(rec) != tc.code {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	for name, c := range map[string]*http.Cookie{"a colleague": f.colleague(t), "another org's professor": w.ProfB} {
		if rec := f.do("POST", base+"/import", both, c); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	for name, c := range map[string]*http.Cookie{"a student": w.StudentAC, "the admin": w.AdminC, "an impersonation": w.ImpersonatingA} {
		if rec := f.do("POST", base+"/import", both, c); rec.Code != http.StatusForbidden {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	// A file of the source that is not the caller's: nothing is copied.
	someone := uuid.New()
	f.exec(t, `INSERT INTO accounts (id, kind, email, display_name) VALUES ($1, 'professor', $2, 'X')`, someone, someone.String()+"@prof.test")
	f.exec(t, `UPDATE files SET owner_id = $1 WHERE id = $2`, someone, enonce)
	if rec := f.do("POST", base+"/import", both, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "file_gone" {
		t.Errorf("not the caller's file: %d %s", rec.Code, rec.Body)
	}
	f.exec(t, `UPDATE files SET owner_id = $1 WHERE id = $2`, w.A.Professor.ID, enonce)
	// The target's cap.
	f.exec(t, `INSERT INTO labs (id, org_id, class_id, kind, title) SELECT gen_random_uuid(), $1, $2, 'normal', 'x' FROM generate_series(1, $3)`, w.A.Org.ID, target, labs.MaxLabs-1)
	if rec := f.do("POST", base+"/import", both, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "too_many" {
		t.Errorf("too many: %d %s", rec.Code, rec.Body)
	}
	f.exec(t, `DELETE FROM labs WHERE class_id = $1`, target)
	if f.countLabs(t, target) != 0 || f.refs(t, sujet) != 1 || f.refs(t, enonce) != 1 || f.audits(t, "lab.imported") != 0 {
		t.Fatal("a refusal wrote something")
	}

	// Imported, the source archived (read only).
	f.exec(t, `UPDATE classes SET archived_at = now(), purge_at = now() + interval '1 year' WHERE id = $1`, source)
	rec := f.do("POST", base+"/import", fmt.Sprintf(`{"source_class_id":%q,"labs":[{"id":%q},{"id":%q,"session_id":%q}]}`, source, normal.ID, live.ID, open), w.ProfA)
	var v importAnswer
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
		t.Fatalf("import: %d %s", rec.Code, rec.Body)
	}
	if v.Copied != (labs.Imported{Labs: 2, Exercises: 3, Files: 3}) || len(v.Labs) != 2 {
		t.Fatalf("copied: %+v %+v", v.Copied, v.Labs)
	}
	// The source's order of creation: the list (newest first) shows the live one first.
	if v.Labs[0].Title != "TP Live" || v.Labs[1].Title != "TP Index" {
		t.Errorf("order: %+v", v.Labs)
	}
	if f.refs(t, sujet) != 2 || f.refs(t, enonce) != 2 || f.audits(t, "lab.imported") != 1 {
		t.Errorf("refs %d %d, audit %d", f.refs(t, sujet), f.refs(t, enonce), f.audits(t, "lab.imported"))
	}
	var nc, lc labs.Lab
	for _, s := range v.Labs {
		got := lab(t, f.do("GET", base+"/"+s.ID.String(), "", w.ProfA))
		if s.Kind == labs.Live {
			lc = got
		} else {
			nc = got
		}
	}
	if nc.ID == normal.ID || nc.State != labs.Draft || nc.OpensAt != nil || nc.ClosesAt != nil || nc.SessionID != nil || nc.BodyMD != "# Consignes" || nc.Grade != nil {
		t.Errorf("normal copy: %+v", nc)
	}
	if len(nc.Files) != 2 || nc.Files[0].ID != sujet || nc.Files[1].ID != annexe || len(nc.Items) != 2 || nc.Items[0].Title != "Ex 1" || nc.Items[0].BodyMD != "Créez un index." ||
		nc.Items[0].File != nil || nc.Items[1].File == nil || nc.Items[1].File.ID != enonce || nc.Items[1].ID == n2.Items[1].ID {
		t.Errorf("normal copy's content: %+v", nc)
	}
	if lc.State != labs.Draft || lc.SessionID == nil || *lc.SessionID != open || len(lc.Items) != 1 || lc.Items[0].ReleasedAt != nil {
		t.Errorf("live copy: %+v", lc)
	}
	var subs int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM lab_submissions s JOIN lab_exercises e ON e.id = s.exercise_id WHERE e.class_id = $1`, target).Scan(&subs); err != nil || subs != 0 {
		t.Errorf("submissions copied: %d %v", subs, err)
	}

	// Independent: the copy changed, the source not; the copy deleted, its files released.
	one := base + "/" + nc.ID.String()
	if rec := f.do("PUT", one, `{"title":"TP Index (L2)","body_md":"autre","opens_at":"","closes_at":""}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("edit copy: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", one+"/files/"+sujet.String(), "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("detach: %d %s", rec.Code, rec.Body)
	}
	var title, body string
	var mats int
	if err := f.owner.QueryRow(context.Background(), `SELECT title, body_md, (SELECT count(*) FROM lab_files WHERE lab_id = $1) FROM labs WHERE id = $1`, normal.ID).Scan(&title, &body, &mats); err != nil ||
		title != "TP Index" || body != "# Consignes" || mats != 2 {
		t.Errorf("the source changed: %q %q %d %v", title, body, mats, err)
	}
	if f.refs(t, sujet) != 1 {
		t.Errorf("sujet refs %d", f.refs(t, sujet))
	}
	// A student of the target reads the shared file through the copy once open.
	if rec := f.do("POST", base+"/"+lc.ID.String()+"/open", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("open copy: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", one+"/open", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("open copy: %d %s", rec.Code, rec.Body)
	}
	member := f.student(t, target, "active")
	if rec := f.do("GET", "/app/files/"+enonce.String(), "", member); rec.Code != http.StatusFound {
		t.Errorf("student download: %d", rec.Code)
	}
	// Imported again: new copies (an import is a copy, not a link).
	rec = f.do("POST", base+"/import", fmt.Sprintf(`{"source_class_id":%q,"labs":[{"id":%q}]}`, source, normal.ID), w.ProfA)
	if rec.Code != http.StatusCreated || f.countLabs(t, target) != 3 || f.refs(t, sujet) != 2 || f.refs(t, enonce) != 3 {
		t.Errorf("again: %d %d %d %d", rec.Code, f.countLabs(t, target), f.refs(t, sujet), f.refs(t, enonce))
	}
	// An archived target is read only.
	f.exec(t, `UPDATE classes SET archived_at = now(), purge_at = now() + interval '1 year' WHERE id = $1`, target)
	if rec := f.do("POST", base+"/import", fmt.Sprintf(`{"source_class_id":%q,"labs":[{"id":%q}]}`, source, normal.ID), w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("archived target: %d %s", rec.Code, rec.Body)
	}
}
