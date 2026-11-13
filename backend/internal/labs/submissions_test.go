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

func answerOf(t *testing.T, body []byte) labs.Answer {
	t.Helper()
	var v struct{ Answer labs.Answer }
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	return v.Answer
}

func ids(xs ...uuid.UUID) string {
	parts := make([]string, len(xs))
	for i, x := range xs {
		parts[i] = fmt.Sprintf("%q", x)
	}
	return "[" + strings.Join(parts, ",") + "]"
}

// TestLabSubmissions (M4-T02b): a member answers an exercise of an open lab
// with text and files; each change is a revision, nothing changed none; a
// save from an older revision is refused with the stored answer; the files
// are the student's own answer files, at most five, in the bucket; nobody
// else saves; a closed or past-due lab takes nothing; the professor reads
// every answer and its revisions, and the files; nobody else reads them.
func TestLabSubmissions(t *testing.T) {
	f := filesFixture(t)
	w := f.w
	ctx := context.Background()
	class, _, _, _ := f.class(t, "LBSUBMTA")
	base := "/app/classes/" + class.String() + "/labs"
	l := lab(t, f.do("POST", base, `{"title":"TP","kind":"normal"}`, w.ProfA))
	one := base + "/" + l.ID.String()
	f.do("POST", one+"/exercises", `{"title":"Ex 1","body_md":""}`, w.ProfA)
	ex := lab(t, f.do("POST", one+"/exercises", `{"title":"Ex 2","body_md":""}`, w.ProfA)).Items[1].ID
	if rec := f.do("POST", one+"/open", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("open: %d", rec.Code)
	}
	amina, badr := f.student(t, class, "active"), f.student(t, class, "active")
	pending := f.student(t, class, "pending")
	path := "/app/me/classes/" + class.String() + "/labs/" + l.ID.String() + "/exercises/" + ex.String() + "/submission"
	put := func(cookie *http.Cookie, rev int, text, files string) (int, []byte, string) {
		t.Helper()
		rec := f.do("PUT", path, fmt.Sprintf(`{"rev":%d,"text_md":%q,"file_ids":%s}`, rev, text, files), cookie)
		return rec.Code, rec.Body.Bytes(), errCode(rec)
	}

	// The first answer, then the same again (no revision), then with two files.
	code, body, _ := put(amina, 0, "SELECT * FROM t;", "[]")
	if a := answerOf(t, body); code != http.StatusOK || a.Rev != 1 || a.TextMD != "SELECT * FROM t;" {
		t.Fatalf("first answer: %d %s", code, body)
	}
	if code, body, _ := put(amina, 1, "SELECT * FROM t;", "[]"); code != http.StatusOK || answerOf(t, body).Rev != 1 {
		t.Errorf("the same again: %d %s", code, body)
	}
	shot := f.uploadAs(t, amina, "lab_submission", "capture.png", true)
	script := f.uploadAs(t, amina, "lab_submission", "requete.sql", true)
	code, body, _ = put(amina, 1, "SELECT id FROM t;", ids(shot, script))
	a := answerOf(t, body)
	if code != http.StatusOK || a.Rev != 2 || len(a.Files) != 2 || a.Files[0].ID != shot || a.Files[1].Name != "requete.sql" {
		t.Fatalf("with files: %d %s", code, body)
	}
	// Another device saved meanwhile: the stored answer comes back with the 409.
	code, body, ecode := put(amina, 1, "autre", "[]")
	var conflict struct{ Answer labs.Answer }
	_ = json.Unmarshal(body, &conflict)
	if code != http.StatusConflict || ecode != "submission_changed" || conflict.Answer.Rev != 2 {
		t.Errorf("a stale save: %d %s", code, body)
	}
	// The lab view carries the answer.
	var v struct{ Lab labs.MyLab }
	_ = json.Unmarshal(f.do("GET", "/app/me/classes/"+class.String()+"/labs/"+l.ID.String(), "", amina).Body.Bytes(), &v)
	if len(v.Lab.Exercises) != 2 || v.Lab.Exercises[0].Answer != nil || v.Lab.Exercises[1].Answer == nil || v.Lab.Exercises[1].Answer.Rev != 2 {
		t.Errorf("the lab view's answers: %+v", v.Lab.Exercises)
	}

	// The files' rules.
	theirs := f.uploadAs(t, badr, "lab_submission", "badr.png", true)
	material := f.upload(t, w.ProfA, "sujet.pdf", true)
	unsent := f.uploadAs(t, amina, "lab_submission", "jamais.png", false)
	six := make([]uuid.UUID, 6)
	for i := range six {
		six[i] = uuid.New()
	}
	for name, tc := range map[string]struct {
		files, code string
		status      int
	}{
		"another student's file": {ids(theirs), "invalid_file_id", 400},
		"a lab file":             {ids(material), "invalid_file_id", 400},
		"a file twice":           {ids(shot, shot), "invalid_file_id", 400},
		"six files":              {ids(six...), "too_many_files", 400},
		"never sent":             {ids(unsent), "upload_missing", 409},
	} {
		if code, body, ecode := put(amina, 2, "x", tc.files); code != tc.status || ecode != tc.code {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
	if code, _, ecode := put(badr, 0, "", "[]"); code != http.StatusBadRequest || ecode != "invalid_answer" {
		t.Errorf("an empty first answer: %d %s", code, ecode)
	}
	if code, _, ecode := put(amina, 2, strings.Repeat("é", 50001), "[]"); code != http.StatusBadRequest || ecode != "invalid_answer" {
		t.Errorf("a too long answer: %d %s", code, ecode)
	}
	// 50,000 characters of Arabic (two bytes each, over the default 64 kB body) are taken.
	if code, body, _ := put(amina, 2, strings.Repeat("ع", 50000), ids(shot, script)); code != http.StatusOK || answerOf(t, body).Rev != 3 {
		t.Fatalf("a long Arabic answer: %d %.200s", code, body)
	}
	// Any type: a file without a known type is taken.
	odd := f.uploadAs(t, amina, "lab_submission", "binaire.xyz", true)
	if code, body, _ := put(amina, 3, "SELECT id FROM t;", ids(odd)); code != http.StatusOK || answerOf(t, body).Rev != 4 {
		t.Errorf("a file of any type: %d %s", code, body)
	}
	// Badr answers too.
	if code, _, _ := put(badr, 0, "ma réponse", ids(theirs)); code != http.StatusOK {
		t.Fatalf("Badr: %d", code)
	}

	// Nobody else saves: a pending member, a professor, an impersonation.
	if code, _, _ := put(pending, 0, "x", "[]"); code != http.StatusNotFound {
		t.Errorf("a pending member: %d", code)
	}
	if code, _, _ := put(w.ProfA, 0, "x", "[]"); code != http.StatusForbidden {
		t.Errorf("a professor: %d", code)
	}
	if code, _, _ := put(w.ImpersonatingA, 0, "x", "[]"); code != http.StatusForbidden {
		t.Errorf("an impersonation: %d", code)
	}
	removed := f.student(t, class, "removed")
	if code, _, _ := put(removed, 0, "x", "[]"); code != http.StatusNotFound {
		t.Errorf("a removed member: %d", code)
	}
	// A student reads only their own answer: Badr's view holds his, and
	// the professor's routes are not his.
	var bv struct{ Lab labs.MyLab }
	_ = json.Unmarshal(f.do("GET", "/app/me/classes/"+class.String()+"/labs/"+l.ID.String(), "", badr).Body.Bytes(), &bv)
	if x := bv.Lab.Exercises[1].Answer; x == nil || x.TextMD != "ma réponse" || x.Rev != 1 || len(x.Files) != 1 || x.Files[0].ID != theirs {
		t.Errorf("Badr's view: %+v", x)
	}
	if rec := f.do("GET", one+"/submissions", "", badr); rec.Code != http.StatusForbidden {
		t.Errorf("a student lists the answers: %d", rec.Code)
	}
	// Labs the student does not see, and paths that do not match: 404.
	draft := lab(t, f.do("POST", base, `{"title":"Brouillon","kind":"normal"}`, w.ProfA))
	draftEx := lab(t, f.do("POST", base+"/"+draft.ID.String()+"/exercises", `{"title":"Ex","body_md":""}`, w.ProfA)).Items[0].ID
	later := lab(t, f.do("POST", base, `{"title":"Plus tard","kind":"normal"}`, w.ProfA))
	laterEx := lab(t, f.do("POST", base+"/"+later.ID.String()+"/exercises", `{"title":"Ex","body_md":""}`, w.ProfA)).Items[0].ID
	f.exec(t, `UPDATE labs SET state = 'open', opens_at = now() + interval '1 day' WHERE id = $1`, later.ID)
	other, _, _, _ := f.class(t, "LBSUBMTB")
	otherLab := lab(t, f.do("POST", "/app/classes/"+other.String()+"/labs", `{"title":"Autre","kind":"normal"}`, w.ProfA))
	me := "/app/me/classes/" + class.String() + "/labs/"
	for name, p := range map[string]string{
		"a draft lab":                 me + draft.ID.String() + "/exercises/" + draftEx.String() + "/submission",
		"a lab not open yet":          me + later.ID.String() + "/exercises/" + laterEx.String() + "/submission",
		"another lab's exercise":      me + l.ID.String() + "/exercises/" + laterEx.String() + "/submission",
		"another class's lab":         me + otherLab.ID.String() + "/exercises/" + ex.String() + "/submission",
		"the lab under another class": "/app/me/classes/" + other.String() + "/labs/" + l.ID.String() + "/exercises/" + ex.String() + "/submission",
	} {
		if rec := f.do("PUT", p, `{"rev":0,"text_md":"x","file_ids":[]}`, amina); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// An archived class is read only.
	f.exec(t, `UPDATE classes SET archived_at = now(), purge_at = now() + interval '1 year' WHERE id = $1`, class)
	if code, _, ecode := put(amina, 4, "archivée", "[]"); code != http.StatusConflict || ecode != "class_read_only" {
		t.Errorf("an archived class: %d %s", code, ecode)
	}
	f.exec(t, `UPDATE classes SET archived_at = NULL, purge_at = NULL WHERE id = $1`, class)
	// Past its due date (the sweeper has not run yet), then closed: nothing taken.
	f.exec(t, `UPDATE labs SET closes_at = now() - interval '1 second' WHERE id = $1`, l.ID)
	if code, _, ecode := put(amina, 4, "tard", "[]"); code != http.StatusConflict || ecode != "lab_closed" {
		t.Errorf("past its due date: %d %s", code, ecode)
	}
	f.exec(t, `UPDATE labs SET closes_at = NULL, state = 'closed', closed_at = now() WHERE id = $1`, l.ID)
	if code, _, ecode := put(amina, 4, "tard", "[]"); code != http.StatusConflict || ecode != "lab_closed" {
		t.Errorf("closed: %d %s", code, ecode)
	}

	// The professor reads every answer and its revisions, and the files.
	var list struct{ Submissions []labs.SubmissionSummary }
	_ = json.Unmarshal(f.do("GET", one+"/submissions", "", w.ProfA).Body.Bytes(), &list)
	if len(list.Submissions) != 2 {
		t.Fatalf("submissions: %+v", list.Submissions)
	}
	var mine labs.SubmissionSummary
	for _, s := range list.Submissions {
		if s.Rev == 4 {
			mine = s
		}
	}
	rec := f.do("GET", one+"/submissions/"+mine.ID.String(), "", w.ProfA)
	var d struct{ Submission labs.SubmissionDetail }
	_ = json.Unmarshal(rec.Body.Bytes(), &d)
	if rec.Code != http.StatusOK || len(d.Submission.Revisions) != 4 || d.Submission.Revisions[0].Rev != 4 || d.Submission.Revisions[2].Rev != 2 ||
		len(d.Submission.Revisions[2].Files) != 2 || d.Submission.Revisions[3].TextMD != "SELECT * FROM t;" {
		t.Errorf("the revisions: %d %s", rec.Code, rec.Body)
	}
	for name, c := range map[string]*http.Cookie{"the student": amina, "the professor": w.ProfA} {
		if rec := f.do("GET", "/app/files/"+shot.String(), "", c); rec.Code != http.StatusFound {
			t.Errorf("%s reads the answer's file: %d", name, rec.Code)
		}
	}
	for name, c := range map[string]*http.Cookie{"a classmate": badr, "a colleague": f.colleague(t), "another org's professor": w.ProfB} {
		if rec := f.do("GET", "/app/files/"+shot.String(), "", c); rec.Code != http.StatusNotFound {
			t.Errorf("%s reads the answer's file: %d", name, rec.Code)
		}
	}
	for name, c := range map[string]*http.Cookie{"a student": amina, "a colleague": f.colleague(t)} {
		want := http.StatusForbidden
		if name == "a colleague" {
			want = http.StatusNotFound
		}
		if rec := f.do("GET", one+"/submissions", "", c); rec.Code != want {
			t.Errorf("%s lists the answers: %d", name, rec.Code)
		}
	}
	// Two first saves of the same student at once (two devices): one is
	// taken, the other 409 submission_changed, never a 500.
	f.exec(t, `UPDATE labs SET state = 'open', closed_at = NULL WHERE id = $1`, l.ID)
	first := "/app/me/classes/" + class.String() + "/labs/" + l.ID.String() + "/exercises/" + v.Lab.Exercises[0].ID.String() + "/submission"
	codes := make(chan int, 2)
	for _, text := range []string{"appareil A", "appareil B"} {
		go func() {
			codes <- f.do("PUT", first, fmt.Sprintf(`{"rev":0,"text_md":%q,"file_ids":[]}`, text), amina).Code
		}()
	}
	if a, b := <-codes, <-codes; a+b != http.StatusOK+http.StatusConflict {
		t.Errorf("two first saves at once: %d and %d", a, b)
	}
	f.exec(t, `UPDATE labs SET state = 'closed', closed_at = now() WHERE id = $1`, l.ID)
	var revisions int
	_ = f.owner.QueryRow(ctx, `SELECT count(*) FROM lab_revisions r JOIN lab_submissions s ON s.id = r.submission_id WHERE s.lab_id = $1`, l.ID).Scan(&revisions)
	if revisions != 6 { // Amina 4 + 1, Badr 1
		t.Errorf("%d revisions", revisions)
	}
	if n := f.audits(t, "lab.answer_saved"); n != 6 {
		t.Errorf("%d answer audits", n)
	}
}
