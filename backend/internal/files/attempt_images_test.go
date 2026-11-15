package files_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/attempts"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/courses"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/quizzes"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

// TestAttemptImages (M3-T07): an image only a question's prompt uses
// reaches a student while their attempt holding the question is in
// progress, and not before, after its deadline, nor for a classmate who
// has not started.
func TestAttemptImages(t *testing.T) {
	owner, api := testdb.NewAPI(t)
	svc := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, svc)
	fs := files.New(api, files.TestStore(t), defaults)
	fs.Routes(reg)
	courses.New(api).WithFiles(fs).Routes(reg)
	quizzes.New(api).Routes(reg)
	attempts.New(api).Routes(reg)
	w := authztest.NewWorld(t, svc, owner)
	ctx := context.Background()
	q := dbq.New(owner)
	do := func(method, path, body string, c *http.Cookie) (int, string) {
		rec := authztest.Request(mux, method, path, body, c)
		return rec.Code, rec.Body.String()
	}

	course := decode[struct{ Course courses.View }](t, authztest.Request(mux, "POST", "/app/courses", `{"title":"Algo","language":"fr"}`, w.ProfA)).Course.ID
	base := "/app/courses/" + course.String()
	body := []byte("\x89PNG schéma")
	signed := decode[created](t, authztest.Request(mux, "POST", base+"/files", fmt.Sprintf(`{"name":"tas.png","size":%d,"image":true}`, len(body)), w.ProfA))
	if code := send(t, signed.Upload, body); code != http.StatusOK {
		t.Fatalf("upload: %d", code)
	}
	image := "/app/files/" + signed.File.ID.String()
	if code, b := do("POST", base+"/files/"+signed.File.ID.String()+"/confirm", "", w.ProfA); code != http.StatusOK {
		t.Fatalf("confirm: %d %s", code, b)
	}
	code, b := do("POST", base+"/questions", fmt.Sprintf(`{"kind":"true_false","prompt_md":"Ce tas est complet.\n\n![tas](%s)","value":true}`, image), w.ProfA)
	if code != http.StatusCreated {
		t.Fatalf("question: %d %s", code, b)
	}
	var qv struct{ Question struct{ ID uuid.UUID } }
	_ = json.Unmarshal([]byte(b), &qv)

	org := w.A.Org.ID
	start := time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC)
	y, err := q.CreateAcademicYear(ctx, dbq.CreateAcademicYearParams{ID: db.NewID(), OrgID: org, Label: "Y", StartsOn: start, EndsOn: start.AddDate(2, 0, -1)})
	if err != nil {
		t.Fatal(err)
	}
	sem, err := q.CreateSemester(ctx, dbq.CreateSemesterParams{ID: db.NewID(), OrgID: org, YearID: y.ID, Label: "S1", StartsOn: start, EndsOn: start.AddDate(1, 0, 0)})
	if err != nil {
		t.Fatal(err)
	}
	class, err := q.CreateClass(ctx, dbq.CreateClassParams{ID: db.NewID(), OrgID: org, CourseID: course, SemesterID: sem.ID, OwnerID: w.A.Professor.ID,
		Title: "L3", JoinCode: "QMAGTE23", DefaultSessionMinutes: 120, DefaultLateAfterMinutes: 10, QrStepSeconds: 20, GradeRelease: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateClassMember(ctx, dbq.CreateClassMemberParams{ID: db.NewID(), OrgID: org, ClassID: class.ID, AccountID: w.StudentA.ID, Status: "active"}); err != nil {
		t.Fatal(err)
	}
	classmate := studentCookie(t, svc, q, org, "voisine@etu.test")
	var mate uuid.UUID
	if err := owner.QueryRow(ctx, `SELECT id FROM accounts WHERE email = 'voisine@etu.test'`).Scan(&mate); err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateClassMember(ctx, dbq.CreateClassMemberParams{ID: db.NewID(), OrgID: org, ClassID: class.ID, AccountID: mate, Status: "active"}); err != nil {
		t.Fatal(err)
	}

	// A quiz open now (the definer reads the database's clock), whatever the org's zone.
	root := "/app/classes/" + class.ID.String() + "/quizzes"
	quiz := decode[struct{ Quiz quizzes.Quiz }](t, authztest.Request(mux, "POST", root, `{"title":"Q"}`, w.ProfA)).Quiz.ID
	one := root + "/" + quiz.String()
	if code, b := do("PUT", one+"/items", fmt.Sprintf(`{"items":[{"question_id":%q,"points":1}]}`, qv.Question.ID), w.ProfA); code != http.StatusOK {
		t.Fatalf("items: %d %s", code, b)
	}
	day := func(d int) string { return time.Now().AddDate(0, 0, d).Format("2006-01-02") }
	settings := fmt.Sprintf(`{"title":"Q","category_id":null,"opens_at":"%sT08:00","closes_at":"%sT20:00","time_limit_minutes":null,"max_attempts":1,"scoring_policy":"best","navigation":"free","shuffle_questions":true,"shuffle_choices":true}`, day(-1), day(1))
	if code, b := do("PUT", one, settings, w.ProfA); code != http.StatusOK {
		t.Fatalf("settings: %d %s", code, b)
	}
	if code, b := do("POST", one+"/publish", "", w.ProfA); code != http.StatusOK {
		t.Fatalf("publish: %d %s", code, b)
	}

	// Not released anywhere: before the attempt, nobody in the class reads it.
	if code, _ := do("GET", image, "", w.StudentAC); code != http.StatusNotFound {
		t.Errorf("before the attempt: %d", code)
	}
	code, b = do("POST", "/app/me/classes/"+class.ID.String()+"/quizzes/"+quiz.String()+"/attempts", "", w.StudentAC)
	if code != http.StatusCreated {
		t.Fatalf("start: %d %s", code, b)
	}
	var av struct{ Attempt attempts.Attempt }
	_ = json.Unmarshal([]byte(b), &av)
	if code, _ := do("GET", image, "", w.StudentAC); code != http.StatusFound {
		t.Errorf("during the attempt: %d", code)
	}
	if code, _ := do("GET", image, "", classmate); code != http.StatusNotFound {
		t.Errorf("a classmate who has not started: %d", code)
	}
	// Past the deadline: out of reach again.
	if _, err := owner.Exec(ctx, `UPDATE attempts SET deadline_at = now() - interval '1 second', started_at = now() - interval '1 hour' WHERE id = $1`, av.Attempt.ID); err != nil {
		t.Fatal(err)
	}
	if code, _ := do("GET", image, "", w.StudentAC); code != http.StatusNotFound {
		t.Errorf("past the deadline: %d", code)
	}

	// M5-T06: the quiz's review. Submitted, the quiz closed: still nothing
	// while the mode is "score", unpublished, an extension runs, or an
	// attempt is in progress; then the image, for the student whose
	// submitted attempt holds the question only.
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := owner.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE attempts SET state = 'scored', submitted_at = deadline_at, score = 0 WHERE id = $1`, av.Attempt.ID)
	exec(`UPDATE assessments SET closes_at = now() - interval '1 minute', state = 'closed' WHERE id = $1`, quiz)
	check := func(name string, c *http.Cookie, want int) {
		t.Helper()
		if code, _ := do("GET", image, "", c); code != want {
			t.Errorf("%s: %d, want %d", name, code, want)
		}
	}
	check("closed, mode score", w.StudentAC, http.StatusNotFound)
	exec(`UPDATE assessments SET review_mode = 'answers' WHERE id = $1`, quiz)
	check("not published", w.StudentAC, http.StatusNotFound)
	exec(`UPDATE assessments SET grades_published_at = now() WHERE id = $1`, quiz)
	check("the review open", w.StudentAC, http.StatusFound)
	check("a classmate without an attempt", classmate, http.StatusNotFound)
	var mateMember uuid.UUID
	if err := owner.QueryRow(ctx, `SELECT id FROM class_members WHERE account_id = $1`, mate).Scan(&mateMember); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO assessment_extensions (assessment_id, org_id, class_id, member_id, extension_s, updated_by) VALUES ($1, $2, $3, $4, 600, $5)`,
		quiz, org, class.ID, mateMember, w.A.Professor.ID)
	check("an extension still running", w.StudentAC, http.StatusNotFound)
	exec(`DELETE FROM assessment_extensions WHERE assessment_id = $1`, quiz)
	check("the extension gone", w.StudentAC, http.StatusFound)
	exec(`INSERT INTO attempts (id, org_id, class_id, assessment_id, member_id, attempt_no, started_at, deadline_at)
		VALUES ($1, $2, $3, $4, $5, 1, now() - interval '1 hour', now() + interval '1 hour')`, db.NewID(), org, class.ID, quiz, mateMember)
	check("an attempt in progress", w.StudentAC, http.StatusNotFound)
	exec(`DELETE FROM attempts WHERE member_id = $1`, mateMember)
	exec(`UPDATE assessments SET grades_published_at = NULL WHERE id = $1`, quiz)
	check("withdrawn", w.StudentAC, http.StatusNotFound)
}
