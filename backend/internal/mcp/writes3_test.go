package mcp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/mcp"
)

// grade1 is one grade of a student in a column.
func grade1(class string, col uuid.UUID, member uuid.UUID, value any) map[string]any {
	return map[string]any{"class_id": class, "column_id": col.String(), "grades": []any{map[string]any{"member_id": member.String(), "value": value}}}
}

// gradeOf is a student's grade in a column (-1: none).
func (f *fixture) gradeOf(col, member uuid.UUID) int {
	return f.scalar(`SELECT coalesce((SELECT value::int FROM grades WHERE assessment_id = $1 AND member_id = $2), -1)`, col, member)
}

// grade_set is confirmed, whatever its rows, on a released column and in a
// class that releases its grades by itself, on both protocols; a draft
// column of a class in manual mode is not.
func TestGradeSetReleaseConfirmed(t *testing.T) {
	f := newFixture(t)
	org, prof := f.w.A.Org.ID, f.w.A.Professor.ID
	w := f.seed(org, prof, f.w.ProfA, "L3 Rel")
	tok := f.rw(prof, org)
	c, legacy := f.elicit(tok), f.legacy(tok)
	class := w.class.String()
	col := f.manualColumn(w, "Oral", f.w.ProfA)

	// Draft column, manual mode: written at once.
	if g := c.ok("grade_set", grade1(class, col, w.students[0], 10)); g["updated"] != float64(1) || f.gradeOf(col, w.students[0]) != 10 {
		t.Fatalf("grade_set on a draft column: %v", g)
	}
	// Released: one grade is confirmed first, on both protocols.
	if rec := f.do("POST", "/app/classes/"+class+"/gradebook/publish", `{"assessment_ids":["`+col.String()+`"],"confirm_ungraded":true}`, f.w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	args := grade1(class, col, w.students[0], 12)
	res, _ := ask(t, c, "grade_set", args)
	if s := mustJSON(t, res); !strings.Contains(s, "les étudiants verront ces changements immédiatement") || f.gradeOf(col, w.students[0]) != 10 {
		t.Errorf("grade_set preview on a released column: %s", s)
	}
	if g := confirmed(t, c, "grade_set", args); g["updated"] != float64(1) || f.gradeOf(col, w.students[0]) != 12 {
		t.Errorf("grade_set confirmed: %v", g)
	}
	args = grade1(class, col, w.students[0], 13)
	token, pv := legacyToken(t, legacy, "grade_set", args)
	if !strings.Contains(pv, "publiées") || f.gradeOf(col, w.students[0]) != 12 {
		t.Errorf("legacy preview: %s", pv)
	}
	if g := legacy.ok("grade_set", with(args, mcp.ArgConfirmationToken, token)); g["updated"] != float64(1) || f.gradeOf(col, w.students[0]) != 13 {
		t.Errorf("legacy confirmed: %v", g)
	}

	// Auto release: a draft column's grade may release it, so it is
	// confirmed too (an assignment's column as well).
	f.exec(`UPDATE classes SET grade_release = 'auto' WHERE id = $1`, w.class)
	draft := f.manualColumn(w, "TP noté", f.w.ProfA)
	for _, cl := range []*client{c, legacy} {
		for _, target := range []uuid.UUID{draft, w.assignment} {
			args := grade1(class, target, w.students[1], 9)
			var msg string
			if cl == c {
				res, _ := ask(t, c, "grade_set", args)
				msg = mustJSON(t, res)
			} else {
				_, msg = legacyToken(t, legacy, "grade_set", args)
			}
			if !strings.Contains(msg, "La classe publie les notes automatiquement") || f.gradeOf(target, w.students[1]) != -1 {
				t.Errorf("auto release preview: %s", msg)
			}
		}
	}
	if g := confirmed(t, c, "grade_set", grade1(class, draft, w.students[1], 9)); g["updated"] != float64(1) || f.gradeOf(draft, w.students[1]) != 9 {
		t.Errorf("auto release confirmed: %v", g)
	}
}

// A grade made with a rubric keeps its scores: points equal to their total
// are written with the scores unchanged (and the comment kept); other points
// and an emptied cell are refused (rubric_graded), the row untouched.
func TestGradeSetKeepsRubric(t *testing.T) {
	f := newFixture(t)
	org, prof := f.w.A.Org.ID, f.w.A.Professor.ID
	w := f.seed(org, prof, f.w.ProfA, "L3 Grille")
	c := f.elicit(f.rw(prof, org))
	class := w.class.String()
	base := "/app/classes/" + class + "/assignments/" + w.assignment.String()

	rec := f.do("POST", "/app/rubrics", `{"title":"Grille","description":"","criteria":[
		{"title":"Fond","description":"","levels":[{"title":"Faible","description":"","points":0},{"title":"Bien","description":"","points":4}]},
		{"title":"Forme","description":"","levels":[{"title":"Faible","description":"","points":0},{"title":"Bien","description":"","points":12}]}]}`, f.w.ProfA)
	rid := idOf(t, rec, "rubric")
	rec = f.do("PUT", base+"/rubric", `{"rubric_id":"`+rid.String()+`"}`, f.w.ProfA)
	var att struct {
		Rubric struct {
			SourceID   string `json:"source_id"`
			AttachedAt string `json:"attached_at"`
			Criteria   []struct {
				ID     string `json:"id"`
				Levels []struct {
					ID string `json:"id"`
				} `json:"levels"`
			} `json:"criteria"`
		} `json:"rubric"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &att) != nil {
		t.Fatalf("attach: %d %s", rec.Code, rec.Body)
	}
	snap := att.Rubric
	var parts []string
	for _, cr := range snap.Criteria {
		parts = append(parts, fmt.Sprintf(`{"criterion_id":%q,"level_id":%q,"points":null,"comment":"Bien."}`, cr.ID, cr.Levels[1].ID))
	}
	scores := fmt.Sprintf(`{"source_id":%q,"attached_at":%q,"criteria":[%s]}`, snap.SourceID, snap.AttachedAt, strings.Join(parts, ","))
	if rec := f.do("PUT", base+"/grades/"+w.students[0].String(), `{"comment":"Grille appliquée.","rubric_scores":`+scores+`}`, f.w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("rubric grade: %d %s", rec.Code, rec.Body)
	}
	kept := func() int {
		return f.scalar(`SELECT count(*) FROM assignment_feedback WHERE assessment_id = $1 AND member_id = $2 AND rubric_scores IS NOT NULL
			AND comment = 'Grille appliquée.'`, w.assignment, w.students[0])
	}
	if kept() != 1 || f.gradeOf(w.assignment, w.students[0]) != 16 {
		t.Fatalf("seed rubric grade")
	}
	// Other points, or an emptied cell: refused, nothing changed.
	for _, v := range []any{15, nil} {
		g := c.ok("grade_set", grade1(class, w.assignment, w.students[0], v))
		errs := g["errors"].([]any)
		if g["updated"] != float64(0) || len(errs) != 1 {
			t.Fatalf("grade_set %v on a rubric grade: %v", v, g)
		}
		if e := errs[0].(map[string]any); e["code"] != "conflict" || e["api_code"] != "rubric_graded" || e["rubric_total"] != float64(16) {
			t.Errorf("rubric refusal: %v", e)
		}
		if kept() != 1 || f.gradeOf(w.assignment, w.students[0]) != 16 {
			t.Errorf("grade_set %v changed a rubric grade", v)
		}
	}
	// The rubric's total: written again, the scores and the comment kept.
	if g := c.ok("grade_set", grade1(class, w.assignment, w.students[0], 16)); g["updated"] != float64(1) || kept() != 1 {
		t.Errorf("grade_set at the rubric's total: %v", g)
	}
	// A student without a rubric grade keeps the plain rule.
	if g := c.ok("grade_set", grade1(class, w.assignment, w.students[1], 11)); g["updated"] != float64(1) || f.gradeOf(w.assignment, w.students[1]) != 11 {
		t.Errorf("grade_set without a rubric: %v", g)
	}
	// A quiz column is refused with its own wording.
	qid := c.ok("quiz_create", map[string]any{"class_id": class, "title": "Quiz noté"})["quiz"].(map[string]any)["id"].(string)
	c.ok("questions_add", map[string]any{"class_id": class, "quiz_id": qid, "questions": []any{map[string]any{"kind": "true_false", "prompt_md": "Vrai ?", "value": true}}})
	confirmed(t, c, "quiz_publish", map[string]any{"class_id": class, "quiz_id": qid, "opens_at": "2031-01-01T08:00", "closes_at": "2031-01-02T08:00"})
	if e := errorOf(c.call("grade_set", grade1(class, uuid.MustParse(qid), w.students[0], 1))); e["code"] != "invalid_argument" || !strings.Contains(fmt.Sprint(e["message"]), "a quiz's grades") {
		t.Errorf("grade_set on a quiz: %v", e)
	}
}

// A quoted parent's author is untrusted_author when a student wrote it (or
// the author is not known): in chat_reply's result and in chat_thread_get;
// a professor's stays author in the thread.
func TestChatReplyAuthor(t *testing.T) {
	f := newFixture(t)
	org, prof := f.w.A.Org.ID, f.w.A.Professor.ID
	w := f.seed(org, prof, f.w.ProfA, "L3 Chat")
	c := f.elicit(f.rw(prof, org))
	f.exec(`UPDATE classes SET chat_class_enabled = true WHERE id = $1`, w.class)
	student := f.uid(`SELECT id FROM chat_messages WHERE channel_id = $1 AND client_id LIKE 'seed-%'`, w.channel)
	args := map[string]any{"class_id": w.class.String(), "channel_id": w.channel.String(), "body": "Réponse.", "reply_to": student.String()}
	r := confirmed(t, c, "chat_reply", args)["message"].(map[string]any)
	rt, _ := r["reply_to"].(map[string]any)
	if rt == nil || rt["author"] != nil || rt["untrusted_author"] != "Amina L3 Chat" {
		t.Errorf("chat_reply reply_to: %v", r["reply_to"])
	}
	// A reply to the professor's own message.
	confirmed(t, c, "chat_reply", map[string]any{"class_id": w.class.String(), "channel_id": w.channel.String(), "body": "Encore.", "reply_to": r["id"]})
	msgs := c.ok("chat_thread_get", map[string]any{"channel_id": w.channel.String()})["messages"].([]any)
	seen := 0
	for _, x := range msgs {
		m := x.(map[string]any)
		rt, ok := m["reply_to"].(map[string]any)
		if !ok {
			continue
		}
		seen++
		switch rt["id"] {
		case student.String():
			if rt["author"] != nil || rt["untrusted_author"] != "Amina L3 Chat" {
				t.Errorf("thread: a student's parent: %v", rt)
			}
		case r["id"]:
			if rt["author"] == nil || rt["untrusted_author"] != nil {
				t.Errorf("thread: the professor's parent: %v", rt)
			}
		}
	}
	if seen != 2 {
		t.Errorf("thread: %d replies", seen)
	}
}

// tools/list answers every tool the token may call on one page, with the
// read and the write scope.
func TestToolsListOnePage(t *testing.T) {
	f := newFixture(t)
	org, prof := f.w.A.Org.ID, f.w.A.Professor.ID
	for _, c := range []*client{f.elicit(f.rw(prof, org)), f.legacy(f.rw(prof, org))} {
		l := c.result("tools/list", nil)
		if tools := l["tools"].([]any); len(tools) != len(f.m.Tools()) || l["nextCursor"] != nil {
			t.Errorf("tools/list: %d of %d tools, next %v", len(tools), len(f.m.Tools()), l["nextCursor"])
		}
	}
}

// quiz_publish refuses at its preview what the publish route would refuse,
// before any setting is saved.
func TestQuizPublishRefusedEarly(t *testing.T) {
	f := newFixture(t)
	org, prof := f.w.A.Org.ID, f.w.A.Professor.ID
	w := f.seed(org, prof, f.w.ProfA, "L3 Quiz")
	tok := f.rw(prof, org)
	c, legacy := f.elicit(tok), f.legacy(tok)
	class := w.class.String()
	unsaved := func(qid any) bool {
		return f.scalar(`SELECT count(*) FROM assessments WHERE id = $1 AND opens_at IS NULL AND closes_at IS NULL AND state = 'draft'`, qid) == 1
	}
	window := map[string]any{"opens_at": "2031-01-01T08:00", "closes_at": "2031-01-02T08:00"}
	empty := with(with(map[string]any{"class_id": class, "quiz_id": w.quiz.String()}, "opens_at", window["opens_at"]), "closes_at", window["closes_at"])
	for _, cl := range []*client{c, legacy} {
		if e := errorOf(cl.call("quiz_publish", empty)); e["code"] != "conflict" || e["api_code"] != "no_questions" || !unsaved(w.quiz) {
			t.Errorf("quiz_publish without questions: %v", e)
		}
	}
	qid := c.ok("quiz_create", map[string]any{"class_id": class, "title": "Quiz 3"})["quiz"].(map[string]any)["id"].(string)
	c.ok("questions_add", map[string]any{"class_id": class, "quiz_id": qid, "questions": []any{map[string]any{"kind": "true_false", "prompt_md": "Vrai ?", "value": true}}})
	for name, args := range map[string]map[string]any{
		"no dates":     {"class_id": class, "quiz_id": qid},
		"no closing":   {"class_id": class, "quiz_id": qid, "opens_at": "2031-01-01T08:00"},
		"in the past":  {"class_id": class, "quiz_id": qid, "opens_at": "2020-01-01T08:00", "closes_at": "2020-01-02T08:00"},
		"out of order": {"class_id": class, "quiz_id": qid, "opens_at": "2031-01-03T08:00", "closes_at": "2031-01-02T08:00"},
	} {
		if e := errorOf(c.call("quiz_publish", args)); e["code"] != "invalid_argument" || e["api_code"] != "invalid_window" || !unsaved(qid) {
			t.Errorf("quiz_publish %s: %v", name, e)
		}
	}
	if f.scalar(`SELECT count(*) FROM mcp_confirmations WHERE tool = 'quiz_publish'`) != 0 {
		t.Errorf("a refused publish issued a confirmation")
	}
	confirmed(t, c, "quiz_publish", with(with(map[string]any{"class_id": class, "quiz_id": qid}, "opens_at", window["opens_at"]), "closes_at", window["closes_at"]))
	if f.scalar(`SELECT count(*) FROM assessments WHERE id = $1 AND state = 'scheduled'`, qid) != 1 {
		t.Errorf("quiz_publish with a valid window")
	}
}

// The nits: assignment_update keeps a due date to its second or refuses;
// material_update's audit row names its course; questions_add does not
// overwrite a quiz edited meanwhile.
func TestTeachingWritesNits(t *testing.T) {
	f := newFixture(t)
	org, prof := f.w.A.Org.ID, f.w.A.Professor.ID
	w := f.seed(org, prof, f.w.ProfA, "L3 Nits")
	tok := f.rw(prof, org)
	c := f.elicit(tok)
	class := w.class.String()

	// A due date with seconds (a manual close sets one): left as it is, the
	// update is refused rather than move it; given, it is written.
	f.exec(`UPDATE assessments SET closes_at = date_trunc('minute', closes_at) + interval '42 seconds' WHERE id = $1`, w.assignment)
	due := func() string {
		var s string
		_ = f.owner.QueryRow(context.Background(), `SELECT closes_at::text FROM assessments WHERE id = $1`, w.assignment).Scan(&s)
		return s
	}
	before := due()
	if e := errorOf(c.call("assignment_update", map[string]any{"class_id": class, "assignment_id": w.assignment.String(), "title": "Devoir renommé"})); e["code"] != "conflict" ||
		e["api_code"] != "date_not_whole_minute" || due() != before || f.scalar(`SELECT count(*) FROM assessments WHERE id = $1 AND title = 'Devoir renommé'`, w.assignment) != 0 {
		t.Errorf("assignment_update with a due date in seconds: %v (%s, %s)", e, before, due())
	}
	c.ok("assignment_update", map[string]any{"class_id": class, "assignment_id": w.assignment.String(), "title": "Devoir renommé", "closes_at": "2030-04-11T18:00"})
	if f.scalar(`SELECT count(*) FROM assessments WHERE id = $1 AND title = 'Devoir renommé' AND extract(second FROM closes_at) = 0`, w.assignment) != 1 {
		t.Errorf("assignment_update with closes_at")
	}

	// material_update: the audit row names the course.
	c.ok("material_update", map[string]any{"course_id": w.course.String(), "item_id": w.item.String(), "title": "Lien 2"})
	if f.scalar(`SELECT count(*) FROM audit_log WHERE action = 'mcp.tool_called' AND meta->>'tool' = 'material_update' AND meta->>'course_id' = $1`, w.course.String()) != 1 {
		t.Errorf("material_update audit without course_id")
	}

	// questions_add: a quiz edited between the read and the layout's write
	// is refused; the new questions stay in the bank, listed.
	add := map[string]any{"class_id": class, "quiz_id": w.quiz.String(), "questions": []any{map[string]any{"kind": "true_false", "prompt_md": "Vrai ?", "value": true}}}
	mcp.SetBeforeLayoutWrite(func() {
		f.exec(`UPDATE assessments SET updated_at = now() + interval '1 minute' WHERE id = $1`, w.quiz)
	})
	e := errorOf(c.call("questions_add", add))
	mcp.SetBeforeLayoutWrite(nil)
	if ids, _ := e["question_ids"].([]any); e["code"] != "conflict" || e["api_code"] != "quiz_changed" || len(ids) != 1 ||
		f.scalar(`SELECT count(*) FROM assessment_items WHERE assessment_id = $1`, w.quiz) != 0 {
		t.Errorf("questions_add on a quiz edited meanwhile: %v", e)
	}
	if g := c.ok("questions_add", add); len(g["question_ids"].([]any)) != 1 || f.scalar(`SELECT count(*) FROM assessment_items WHERE assessment_id = $1`, w.quiz) != 1 {
		t.Errorf("questions_add after: %v", g)
	}
}
