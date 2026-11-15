package attempts_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/attempts"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/quizzes"
)

type reviewBody struct {
	Review attempts.StudentReview `json:"review"`
}

// TestReviewModes (M5-T06, the task's acceptance): a quiz's review opens
// only once the mode is not "score", the quiz is closed for everyone (its
// close plus the longest extension), no attempt is in progress and its
// grades are published; a withdrawal closes it again. Before, nothing
// beyond the score is sent (results review:false, the route 404). In
// "answers" mode the student reads their answers, the points earned and the
// professor's comment, never a key nor the grading notes; in "key" mode the
// key too. The rubric's detail only with "Montrer la grille". Only the
// student's own attempts; another class, a removed member 404; the admin
// and a professor 403; an impersonation reads.
func TestReviewModes(t *testing.T) {
	f := newFixture(t)
	w := f.w
	srv := httptest.NewServer(f.h)
	t.Cleanup(srv.Close)
	ctx := context.Background()
	// Points: single 1, multiple 2, true/false 3, word bag 4, essay 5.
	// And a short text (6), its accepted answer set below.
	x := f.world(t, true, [3]string{"essay", "Comparez les tris.", `{"max_words":50}`}, [3]string{"short_text", "Le tri en place ?", `{}`})
	essay := x.questions[4]
	if _, err := f.owner.Exec(ctx, `UPDATE questions SET answer_key = '{"accepted":["CLE-SECRETE"]}' WHERE id = $1`, x.questions[5]); err != nil {
		t.Fatal(err)
	}
	quiz := "/app/classes/" + x.class.String() + "/quizzes/" + x.quiz.String()
	review := "/app/me/classes/" + x.class.String() + "/quizzes/" + x.quiz.String() + "/review"
	resultsURL := "/app/me/classes/" + x.class.String() + "/quiz-results"
	setReview := func(body string) *httptest.ResponseRecorder { return f.do("PUT", quiz+"/review", body, w.ProfA) }
	mode := func(m string) {
		t.Helper()
		if rec := setReview(`{"review_mode":"` + m + `"}`); rec.Code != http.StatusOK {
			t.Fatalf("mode %s: %d %s", m, rec.Code, rec.Body)
		}
	}
	reviewOf := func(c *http.Cookie) (int, string, attempts.StudentReview) {
		rec := f.do("GET", review, "", c)
		var v reviewBody
		_ = json.Unmarshal(rec.Body.Bytes(), &v)
		return rec.Code, rec.Body.String(), v.Review
	}
	reviewFlag := func(c *http.Cookie) bool {
		t.Helper()
		var res results
		_ = json.Unmarshal(f.do("GET", resultsURL, "", c).Body.Bytes(), &res)
		return len(res.Results) == 1 && res.Results[0].Review
	}
	closed := func(name string) {
		t.Helper()
		if code, body, _ := reviewOf(w.StudentAC); code != http.StatusNotFound {
			t.Errorf("%s: the review answers %d %s", name, code, body)
		}
		if reviewFlag(w.StudentAC) {
			t.Errorf("%s: results say review", name)
		}
	}

	// The professor's setting: the quiz is scheduled (08:00 UTC, opening 09:00).
	var qz struct{ Quiz quizzes.Quiz }
	_ = json.Unmarshal(f.do("GET", quiz, "", w.ProfA).Body.Bytes(), &qz)
	if qz.Quiz.State != quizzes.Scheduled || qz.Quiz.ReviewMode != "score" || qz.Quiz.ShowRubric {
		t.Fatalf("defaults: %+v", qz.Quiz)
	}
	mode("key")
	if rec := setReview(`{"review_mode":"all"}`); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_review_mode" {
		t.Errorf("an unknown mode: %d %s", rec.Code, rec.Body)
	}
	if rec := setReview(`{}`); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_review" {
		t.Errorf("nothing: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", quiz+"/review", `{"review_mode":"answers"}`, w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("another professor: %d", rec.Code)
	}
	for name, c := range map[string]*http.Cookie{"a student": w.StudentAC, "the admin": w.AdminC, "an impersonation": w.ImpersonatingA} {
		if rec := f.do("PUT", quiz+"/review", `{"review_mode":"answers"}`, c); rec.Code != http.StatusForbidden {
			t.Errorf("%s sets the mode: %d", name, rec.Code)
		}
	}
	mode("key") // the same again: not audited
	// A draft takes it too.
	var draft struct{ Quiz quizzes.Quiz }
	_ = json.Unmarshal(f.do("POST", "/app/classes/"+x.class.String()+"/quizzes", `{"title":"Brouillon"}`, w.ProfA).Body.Bytes(), &draft)
	if rec := f.do("PUT", "/app/classes/"+x.class.String()+"/quizzes/"+draft.Quiz.ID.String()+"/review", `{"review_mode":"answers","show_rubric":true}`, w.ProfA); rec.Code != http.StatusOK ||
		!strings.Contains(rec.Body.String(), `"review_mode":"answers"`) || !strings.Contains(rec.Body.String(), `"show_rubric":true`) {
		t.Errorf("a draft: %d %s", rec.Code, rec.Body)
	}

	// The rubric on the essay (8 points on 5: capped).
	r := f.newRubric(t, w.ProfA)
	rec := f.do("PUT", "/app/courses/"+x.course.String()+"/questions/"+essay.String()+"/rubric", `{"rubric_id":"`+r.ID.String()+`"}`, w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("attach: %d %s", rec.Code, rec.Body)
	}
	snap := decodeRubric(t, rec).Rubric.Snapshot
	// The builder knows which question has one (the "Montrer la grille" control).
	_ = json.Unmarshal(f.do("GET", quiz, "", w.ProfA).Body.Bytes(), &qz)
	for _, it := range qz.Quiz.Items {
		if it.HasRubric != (it.QuestionID == essay) {
			t.Errorf("has_rubric: %+v", it)
		}
	}

	// Student A: attempt 1 (the single and the true/false left unanswered).
	*f.now = at(9, 30)
	a1 := attempt(t, f.do("POST", x.start, "", w.StudentAC))
	s := f.socket(t, srv, w.StudentAC)
	var multi attempts.Question
	for _, q := range a1.Questions {
		if q.Kind == "multiple" {
			multi = q
		}
	}
	s.save(a1.ID, multi.QuestionID, 1, []string{multi.Choices[0].ID})
	s.save(a1.ID, essay, 1, "Le tri fusion est stable.")
	f.do("POST", "/app/attempts/"+a1.ID.String()+"/submit", `{"revs":{}}`, w.StudentAC)
	// While open: the mode changes too.
	mode("key")
	// A classmate starts at 09:35 and has 30 more minutes; their attempt
	// stays in progress until the sweeper.
	mateMember := db.NewID()
	mate := f.newStudentMember(t, x.class, mateMember, "voisine@etu.test")
	*f.now = at(9, 35)
	b1 := attempt(t, f.do("POST", x.start, "", mate))
	if rec := f.do("PUT", quiz+"/extensions/"+mateMember.String(), `{"minutes":30}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("extension: %d %s", rec.Code, rec.Body)
	}
	// Graded: the essay with the rubric (each criterion's comment) and an overall comment.
	grade := fmt.Sprintf(`{"rubric_scores":%s,"comment":"BRAVO-COMMENT"}`, scoresOf(snap, []int{1, 1}, nil))
	if rec := f.do("PUT", quiz+"/attempts/"+a1.ID.String()+"/grades/"+essay.String(), grade, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("grade: %d %s", rec.Code, rec.Body)
	}
	// The key of attempt 1, as the professor reads it.
	var prof reviewResp
	_ = json.Unmarshal(f.do("GET", quiz+"/attempts/"+a1.ID.String(), "", w.ProfA).Body.Bytes(), &prof)
	var rightSingle string
	for _, q := range prof.Attempt.Questions {
		if q.Kind == "single" {
			rightSingle = q.Key.Correct[0]
		}
	}
	if rightSingle == "" {
		t.Fatal("no key read")
	}
	publish := func(on bool) {
		t.Helper()
		v := "now()"
		if !on {
			v = "NULL"
		}
		if _, err := f.owner.Exec(ctx, `UPDATE assessments SET grades_published_at = `+v+` WHERE id = $1`, x.quiz); err != nil {
			t.Fatal(err)
		}
	}
	publish(true)

	// (a) Open, published: nothing but the score.
	*f.now = at(10, 0)
	closed("open")
	// Closed (11:00 UTC), no attempt in progress (the sweeper submits the
	// classmate's), but their extension still runs (11:30): they may start.
	*f.now = at(11, 10)
	sweep := func() {
		t.Helper()
		if err := f.att.SubmitDue(ctx); err != nil {
			t.Fatal(err)
		}
	}
	sweep()
	var n int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM attempts WHERE state = 'in_progress'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("in progress: %d %v", n, err)
	}
	closed("before the last extension ends")
	// They start again at 11:20 (until 11:30); at 11:40 it is past every
	// extension, but their attempt is still in progress (not swept yet).
	*f.now = at(11, 20)
	b2 := attempt(t, f.do("POST", x.start, "", mate))
	*f.now = at(11, 40)
	closed("an attempt in progress")
	sweep()
	var state string
	if err := f.owner.QueryRow(ctx, `SELECT state FROM attempts WHERE id = $1`, b2.ID).Scan(&state); err != nil || state == attempts.InProgress {
		t.Fatalf("the classmate's attempt: %s %v", state, err)
	}

	// (e) Open now: the key mode sends the key.
	code, body, v := reviewOf(w.StudentAC)
	if code != http.StatusOK || !reviewFlag(w.StudentAC) {
		t.Fatalf("open: %d %s", code, body)
	}
	if v.Mode != "key" || v.QuizID != x.quiz || v.Title != "Quiz 1" || len(v.Attempts) != 1 || v.Attempts[0].ID != a1.ID || len(v.Attempts[0].Questions) != 6 {
		t.Fatalf("review: %+v", v)
	}
	for _, leak := range []string{"NOTES-PROF", "guidance", "partial_credit", "answer_key", snap.Criteria[0].ID.String(), snap.Criteria[0].Levels[0].ID.String(), snap.SourceID.String()} {
		if strings.Contains(body, leak) {
			t.Errorf("key mode sends %s: %s", leak, body)
		}
	}
	got := map[string]attempts.ReviewItem{}
	for i, q := range v.Attempts[0].Questions {
		if q.Position != int32(i) || q.QuestionID != a1.Questions[i].QuestionID {
			t.Errorf("order: %d %+v", i, q)
		}
		got[q.Kind] = q
	}
	if q := got["single"]; q.Key == nil || len(q.Key.Correct) != 1 || q.Key.Correct[0] != rightSingle || string(q.Answer) != "null" || q.Earned == nil || *q.Earned != 0 || len(q.Choices) != 4 {
		t.Errorf("single: %+v", q)
	}
	if q := got["short_text"]; q.Key == nil || len(q.Key.Accepted) != 1 || q.Key.Accepted[0] != "CLE-SECRETE" || string(q.Answer) != "null" {
		t.Errorf("short text: %+v", q)
	}
	if n := strings.Count(body, rightSingle); n != 2 {
		t.Errorf("key mode: the right choice %d times", n)
	}
	if q := got["true_false"]; q.Key == nil || q.Key.Value == nil || !*q.Key.Value {
		t.Errorf("true/false: %+v", q)
	}
	if q := got["word_bag"]; q.Key == nil || len(q.Key.Blanks) != 2 || q.Blanks != 2 || len(q.Words) != 3 {
		t.Errorf("word bag: %+v", q)
	}
	if q := got["multiple"]; q.Key == nil || len(q.Key.Correct) != 2 || string(q.Answer) != mustJSON([]string{multi.Choices[0].ID}) || q.Earned == nil {
		t.Errorf("multiple: %+v", q)
	}
	// The essay: its grade (capped at 5), the comment; no rubric while "Montrer la grille" is off; no key.
	if q := got["essay"]; q.Key != nil || q.Earned == nil || *q.Earned != 5 || q.Comment != "BRAVO-COMMENT" || q.Rubric != nil || q.MaxWords != 50 ||
		string(q.Answer) != mustJSON("Le tri fusion est stable.") || strings.Contains(body, "CRIT-SECRET") {
		t.Errorf("essay: %+v", q)
	}
	if a := v.Attempts[0]; a.State != attempts.Scored || a.Score == nil || a.SubmittedAt == nil {
		t.Errorf("attempt: %+v", a)
	}

	// "Montrer la grille": each criterion's level, points and comment; no ids.
	if rec := setReview(`{"show_rubric":true}`); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"review_mode":"key"`) {
		t.Fatalf("show rubric: %d %s", rec.Code, rec.Body)
	}
	code, body, v = reviewOf(w.StudentAC)
	var rq attempts.ReviewItem
	for _, q := range v.Attempts[0].Questions {
		if q.Kind == "essay" {
			rq = q
		}
	}
	if code != http.StatusOK || rq.Rubric == nil || len(rq.Rubric.Criteria) != 2 || rq.Rubric.Criteria[1].Level != "Oui" || rq.Rubric.Criteria[1].Points != 6 ||
		rq.Rubric.Criteria[0].Comment != "CRIT-SECRET" || rq.Rubric.Total != 8 || !rq.Rubric.Capped {
		t.Errorf("rubric: %d %+v", code, rq.Rubric)
	}
	for _, leak := range []string{snap.Criteria[0].ID.String(), snap.Criteria[0].Levels[1].ID.String(), snap.SourceID.String(), "NOTES-PROF"} {
		if strings.Contains(body, leak) {
			t.Errorf("rubric detail sends %s", leak)
		}
	}

	// (d) "answers": no key at all (the right choice of the unanswered single neither).
	mode("answers")
	code, body, v = reviewOf(w.StudentAC)
	if code != http.StatusOK || v.Mode != "answers" {
		t.Fatalf("answers: %d %s", code, body)
	}
	// The right choice's id is once in the body (the choice itself), never as a key.
	if n := strings.Count(body, rightSingle); n != 1 {
		t.Errorf("the right choice is sent %d times", n)
	}
	for _, leak := range []string{"CLE-SECRETE", `"key"`, `"correct"`, `"accepted"`, `"tolerance"`, `"value"`, "NOTES-PROF", "guidance", "partial_credit"} {
		if strings.Contains(body, leak) {
			t.Errorf("answers mode sends %s: %s", leak, body)
		}
	}
	if !strings.Contains(body, "BRAVO-COMMENT") || !strings.Contains(body, `"earned"`) {
		t.Errorf("answers mode: %s", body)
	}

	// (f) The classmate reads their own attempts only, the latest first.
	code, body, v = reviewOf(mate)
	if code != http.StatusOK || len(v.Attempts) != 2 || v.Attempts[0].ID != b2.ID || v.Attempts[1].ID != b1.ID || strings.Contains(body, a1.ID.String()) || strings.Contains(body, "BRAVO-COMMENT") {
		t.Errorf("the classmate: %d %s", code, body)
	}
	// An impersonation of the student reads it; the admin and a professor are refused.
	imp := "imp-review-" + uuid.NewString()
	if _, err := f.owner.Exec(ctx, `INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id, impersonator_id, impersonation_reason)
		VALUES ($1, $2, sha256($3::bytea), now() + interval '1 hour', $4, $5, 'test')`, db.NewID(), w.StudentA.ID, imp, w.A.Org.ID, w.Admin.ID); err != nil {
		t.Fatal(err)
	}
	if code, _, v := reviewOf(&http.Cookie{Name: auth.CookieName, Value: imp}); code != http.StatusOK || len(v.Attempts) != 1 || v.Attempts[0].ID != a1.ID {
		t.Errorf("an impersonation of the student: %d", code)
	}
	for name, c := range map[string]*http.Cookie{"the admin": w.AdminC, "a professor": w.ProfA} {
		if code, _, _ := reviewOf(c); code != http.StatusForbidden {
			t.Errorf("%s: %d", name, code)
		}
	}
	// Another class of the student's: the quiz is not its own.
	other := f.otherClass(t, x.class)
	if rec := f.do("GET", "/app/me/classes/"+other.String()+"/quizzes/"+x.quiz.String()+"/review", "", w.StudentAC); rec.Code != http.StatusNotFound {
		t.Errorf("another class: %d", rec.Code)
	}
	if rec := f.do("GET", "/app/me/classes/"+x.class.String()+"/quizzes/"+uuid.NewString()+"/review", "", w.StudentAC); rec.Code != http.StatusNotFound {
		t.Errorf("another quiz: %d", rec.Code)
	}
	// A student of the org outside the class.
	outsider := f.newStudent(t, w.A.Org.ID, nil, "dehors@etu.test")
	if code, _, _ := reviewOf(outsider); code != http.StatusNotFound {
		t.Errorf("outside the class: %d", code)
	}

	// (b) Withdrawn: closed again; published again: open.
	publish(false)
	closed("withdrawn")
	publish(true)
	if code, _, _ := reviewOf(w.StudentAC); code != http.StatusOK {
		t.Errorf("published again: %d", code)
	}
	// (c) "score": nothing.
	mode("score")
	closed("score")
	mode("answers")
	// A removed member: nothing.
	if _, err := f.owner.Exec(ctx, `UPDATE class_members SET status = 'removed' WHERE id = $1`, mateMember); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := reviewOf(mate); code != http.StatusNotFound {
		t.Errorf("a removed member: %d", code)
	}

	// (h) Closed, the professor still changes it; an archived class is read only.
	if rec := setReview(`{"review_mode":"key","show_rubric":false}`); rec.Code != http.StatusOK {
		t.Errorf("closed: %d %s", rec.Code, rec.Body)
	}
	// key, the draft's, show_rubric, answers, score, answers, key without the rubric.
	if n := f.audits(t, "quiz.review_set"); n != 7 {
		t.Errorf("audits: %d", n)
	}
	var meta string
	if err := f.owner.QueryRow(ctx, `SELECT meta::text FROM audit_log WHERE action = 'quiz.review_set' ORDER BY at DESC, id DESC LIMIT 1`).Scan(&meta); err != nil ||
		!strings.Contains(meta, `"review_mode": "key"`) || !strings.Contains(meta, `"show_rubric": false`) {
		t.Errorf("audit meta: %s %v", meta, err)
	}
	// The caller's clock is capped at the database's plus a minute: an API
	// clock a year ahead never opens a review whose close is still to come
	// (the classmate's 30-minute extension counts after the close).
	opened := func(closes string) bool {
		t.Helper()
		var ok bool
		if _, err := f.owner.Exec(ctx, `UPDATE assessments SET closes_at = `+closes+` WHERE id = $1`, x.quiz); err != nil {
			t.Fatal(err)
		}
		if err := f.owner.QueryRow(ctx, `SELECT app_quiz_review_open(id, org_id, now() + interval '1 year') FROM assessments WHERE id = $1`, x.quiz).Scan(&ok); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if opened("now() + interval '1 day'") {
		t.Error("a clock ahead of the database opened the review")
	}
	if !opened("now() - interval '1 hour'") {
		t.Error("closed by the database's clock: not open")
	}
	if _, err := f.owner.Exec(ctx, `UPDATE classes SET archived_at = now() WHERE id = $1`, x.class); err != nil {
		t.Fatal(err)
	}
	if rec := setReview(`{"review_mode":"answers"}`); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("archived: %d %s", rec.Code, rec.Body)
	}
}

// newStudentMember signs in a new student of org A, an active member of
// class with the given member id.
func (f fixture) newStudentMember(t *testing.T, class, member uuid.UUID, email string) *http.Cookie {
	t.Helper()
	c := f.newStudent(t, f.w.A.Org.ID, nil, email)
	if _, err := f.owner.Exec(context.Background(), `INSERT INTO class_members (id, org_id, class_id, account_id, status)
		SELECT $1, $2, $3, id, 'active' FROM accounts WHERE email = $4`, member, f.w.A.Org.ID, class, email); err != nil {
		t.Fatal(err)
	}
	return c
}

// otherClass is a second class of the same course and semester, with
// student A as an active member.
func (f fixture) otherClass(t *testing.T, class uuid.UUID) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	var c dbq.Class
	if err := f.owner.QueryRow(ctx, `SELECT course_id, semester_id, owner_id FROM classes WHERE id = $1`, class).Scan(&c.CourseID, &c.SemesterID, &c.OwnerID); err != nil {
		t.Fatal(err)
	}
	cl, err := dbq.New(f.owner).CreateClass(ctx, dbq.CreateClassParams{ID: db.NewID(), OrgID: f.w.A.Org.ID, CourseID: c.CourseID, SemesterID: c.SemesterID, OwnerID: c.OwnerID,
		Title: "L3 bis", JoinCode: "ATBCDEFG", DefaultSessionMinutes: 120, DefaultLateAfterMinutes: 10, QrStepSeconds: 20, GradeRelease: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'active')`, db.NewID(), f.w.A.Org.ID, cl.ID, f.w.StudentA.ID); err != nil {
		t.Fatal(err)
	}
	return cl.ID
}
