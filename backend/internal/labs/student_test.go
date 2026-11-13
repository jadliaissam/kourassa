package labs_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/labs"
)

// student signs up a student of org A and makes them a member of class with
// status; it returns their cookie.
func (f fixture) student(t *testing.T, class uuid.UUID, status string) *http.Cookie {
	t.Helper()
	id, token := uuid.New(), "student-session-token-"+uuid.NewString()
	f.exec(t, `INSERT INTO accounts (id, kind, org_id, email, display_name) VALUES ($1, 'student', $2, $3, 'Étudiant')`, id, f.w.A.Org.ID, id.String()+"@etu.test")
	f.exec(t, `INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id) VALUES (gen_random_uuid(), $1, sha256($2::bytea), now() + interval '1 hour', $3)`, id, token, f.w.A.Org.ID)
	if status != "" {
		f.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES (gen_random_uuid(), $1, $2, $3, $4)`, f.w.A.Org.ID, class, id, status)
	}
	return &http.Cookie{Name: auth.CookieName, Value: token}
}

func myLabs(t *testing.T, f fixture, class uuid.UUID, c *http.Cookie) []labs.MyLabSummary {
	t.Helper()
	rec := f.do("GET", "/app/me/classes/"+class.String()+"/labs", "", c)
	if rec.Code != http.StatusOK {
		t.Fatalf("my labs: %d %s", rec.Code, rec.Body)
	}
	var v struct{ Labs []labs.MyLabSummary }
	_ = json.Unmarshal(rec.Body.Bytes(), &v)
	return v.Labs
}

// TestStudentLabs (M4-T02a): an active member sees the class's normal labs
// once open and past their opening, closed ones too, with the instructions,
// materials and exercises; never a draft, a live lab or one not yet open;
// the lab's files are readable through it only; anyone else sees nothing.
// A normal lab closes at its due date.
func TestStudentLabs(t *testing.T) {
	f := filesFixture(t)
	w := f.w
	ctx := context.Background()
	class, planned, _, _ := f.class(t, "LBSTUDNT")
	base := "/app/classes/" + class.String() + "/labs"
	create := func(body string) labs.Lab {
		t.Helper()
		rec := f.do("POST", base, body, w.ProfA)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create: %d %s", rec.Code, rec.Body)
		}
		return lab(t, rec)
	}
	open := create(`{"title":"TP Index","kind":"normal"}`)
	oneOpen := base + "/" + open.ID.String()
	f.do("PUT", oneOpen, `{"title":"TP Index","body_md":"# Consignes","opens_at":"","closes_at":""}`, w.ProfA)
	ex := lab(t, f.do("POST", oneOpen+"/exercises", `{"title":"Ex 1","body_md":"Créez l’index."}`, w.ProfA)).Items[0].ID
	material, enonce := f.upload(t, w.ProfA, "sujet.pdf", true), f.upload(t, w.ProfA, "enonce.pdf", true)
	f.do("POST", oneOpen+"/files", fmt.Sprintf(`{"file_id":%q}`, material), w.ProfA)
	f.do("PUT", oneOpen+"/exercises/"+ex.String()+"/file", fmt.Sprintf(`{"file_id":%q}`, enonce), w.ProfA)
	if rec := f.do("POST", oneOpen+"/open", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("open: %d %s", rec.Code, rec.Body)
	}
	draft := create(`{"title":"Brouillon","kind":"normal"}`)
	draftFile := f.upload(t, w.ProfA, "brouillon.pdf", true)
	f.do("POST", base+"/"+draft.ID.String()+"/files", fmt.Sprintf(`{"file_id":%q}`, draftFile), w.ProfA)
	live := create(fmt.Sprintf(`{"title":"En direct","kind":"live","session_id":%q}`, planned))
	f.do("POST", base+"/"+live.ID.String()+"/open", "", w.ProfA)
	later := create(`{"title":"Plus tard","kind":"normal"}`)
	f.exec(t, `UPDATE labs SET state = 'open', opens_at = now() + interval '1 day' WHERE id = $1`, later.ID)
	due := create(`{"title":"Échu","kind":"normal"}`)
	f.exec(t, `UPDATE labs SET state = 'open', closes_at = now() - interval '1 minute' WHERE id = $1`, due.ID)

	member := f.student(t, class, "active")
	pending := f.student(t, class, "pending")
	removed := f.student(t, class, "removed")
	outsider := f.student(t, class, "")
	// Files of labs the member does not see: one not yet open, a live one.
	laterFile, liveFile := f.upload(t, w.ProfA, "plus-tard.pdf", true), f.upload(t, w.ProfA, "direct.pdf", true)
	f.exec(t, `INSERT INTO lab_files (lab_id, file_id, org_id, class_id) VALUES ($1, $2, $3, $4), ($5, $6, $3, $4)`, later.ID, laterFile, w.A.Org.ID, class, live.ID, liveFile)
	// Another class of the professor, with an open lab: not reachable through this class's path.
	other, _, _, _ := f.class(t, "LBSTUDNU")
	otherLab := lab(t, f.do("POST", "/app/classes/"+other.String()+"/labs", `{"title":"Autre","kind":"normal"}`, w.ProfA))
	f.do("POST", "/app/classes/"+other.String()+"/labs/"+otherLab.ID.String()+"/open", "", w.ProfA)

	// The member: the open lab and the due one (still open until the sweeper runs).
	got := myLabs(t, f, class, member)
	titles := map[string]bool{}
	for _, l := range got {
		titles[l.Title] = true
	}
	if len(got) != 2 || !titles["TP Index"] || !titles["Échu"] {
		t.Errorf("a member's labs: %+v", got)
	}
	mine := "/app/me/classes/" + class.String() + "/labs/"
	rec := f.do("GET", mine+open.ID.String(), "", member)
	var v struct{ Lab labs.MyLab }
	_ = json.Unmarshal(rec.Body.Bytes(), &v)
	if rec.Code != http.StatusOK || v.Lab.BodyMD != "# Consignes" || len(v.Lab.Files) != 1 || v.Lab.Files[0].ID != material || len(v.Lab.Exercises) != 1 ||
		v.Lab.Exercises[0].File == nil || v.Lab.Exercises[0].File.ID != enonce {
		t.Errorf("the lab: %d %s", rec.Code, rec.Body)
	}
	for name, id := range map[string]uuid.UUID{"a draft": draft.ID, "a live lab": live.ID, "not yet open": later.ID, "unknown": uuid.New()} {
		if rec := f.do("GET", mine+id.String(), "", member); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	// Files: through the lab only.
	for name, id := range map[string]uuid.UUID{"a material": material, "an exercise's file": enonce} {
		if rec := f.do("GET", "/app/files/"+id.String(), "", member); rec.Code != http.StatusFound {
			t.Errorf("the member reads %s: %d", name, rec.Code)
		}
	}
	for name, id := range map[string]uuid.UUID{"a draft lab's": draftFile, "a not yet open lab's": laterFile, "a live lab's": liveFile} {
		if rec := f.do("GET", "/app/files/"+id.String(), "", member); rec.Code != http.StatusNotFound {
			t.Errorf("%s file: %d", name, rec.Code)
		}
	}
	if rec := f.do("GET", mine+otherLab.ID.String(), "", member); rec.Code != http.StatusNotFound {
		t.Errorf("another class's lab through this class: %d", rec.Code)
	}
	// The uploader still downloads (the student path changes nothing for them).
	if rec := f.do("GET", "/app/files/"+material.String(), "", w.ProfA); rec.Code != http.StatusFound {
		t.Errorf("the uploader's download: %d", rec.Code)
	}
	// A pending member, a removed one and a student outside the class: nothing.
	for name, c := range map[string]*http.Cookie{"pending": pending, "removed": removed, "outsider": outsider} {
		if l := myLabs(t, f, class, c); len(l) != 0 {
			t.Errorf("%s sees %d labs", name, len(l))
		}
		if rec := f.do("GET", mine+open.ID.String(), "", c); rec.Code != http.StatusNotFound {
			t.Errorf("%s reads the lab: %d", name, rec.Code)
		}
		if rec := f.do("GET", "/app/files/"+material.String(), "", c); rec.Code != http.StatusNotFound {
			t.Errorf("%s reads a material: %d", name, rec.Code)
		}
	}
	// Professors and the admin: not a student route.
	for name, c := range map[string]*http.Cookie{"professor": w.ProfA, "admin": w.AdminC} {
		if rec := f.do("GET", "/app/me/classes/"+class.String()+"/labs", "", c); rec.Code != http.StatusForbidden {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}

	// A lab the professor closed before its due date: the sweeper leaves it (no second audit).
	early := create(`{"title":"Clos tôt","kind":"normal"}`)
	f.exec(t, `UPDATE labs SET state = 'closed', closed_at = now(), closes_at = now() - interval '1 minute' WHERE id = $1`, early.ID)
	// The sweeper closes the due lab, once; it stays readable, closed.
	for range 2 {
		if err := f.svc.CloseDue(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var state string
	_ = f.owner.QueryRow(ctx, `SELECT state FROM labs WHERE id = $1`, due.ID).Scan(&state)
	if state != "closed" || f.audits(t, "lab.closed") != 1 {
		t.Errorf("the due lab: %s, %d audits", state, f.audits(t, "lab.closed"))
	}
	if rec := f.do("GET", mine+due.ID.String(), "", member); rec.Code != http.StatusOK {
		t.Errorf("a closed lab stays readable: %d", rec.Code)
	}
	var openState string
	_ = f.owner.QueryRow(ctx, `SELECT state FROM labs WHERE id = $1`, open.ID).Scan(&openState)
	if openState != "open" {
		t.Errorf("the lab without a due date was closed: %s", openState)
	}
}
