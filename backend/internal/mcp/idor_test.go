package mcp_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
)

// The tools run as the professor of the grant, in the grant's org: ids of
// another professor of the same org, or of another org, are not found (or
// forbidden) and nothing of theirs shows, whichever tool and argument
// carries them; the lists show only the professor's own.
func TestMCPIDOR(t *testing.T) {
	f := newFixture(t)
	mine := f.seed(f.w.A.Org.ID, f.w.A.Professor.ID, f.w.ProfA, "Mienne")
	colleague, cookie := f.professor(f.w.A.Org.ID, "Collègue")
	same := f.seed(f.w.A.Org.ID, colleague.ID, cookie, "Victime A")
	other := f.seed(f.w.B.Org.ID, f.w.B.Professor.ID, f.w.ProfB, "Victime B")
	c := f.modern(f.token(f.w.A.Professor.ID, f.w.A.Org.ID))

	for _, v := range []world{same, other} {
		victim := calls(v)
		// Every tool with the victim's ids (its own class's, the whole set).
		for name, args := range victim {
			if _, takesID := firstID(args); !takesID {
				continue
			}
			f.resetQuota()
			assertRefused(t, c, name, args, v.title)
		}
		// The victim's nested ids under the professor's own class.
		own := mine.class.String()
		for name, args := range map[string]map[string]any{
			"student_profile_get":    {"class_id": own, "member_id": v.students[0].String()},
			"attendance_session_get": {"class_id": own, "session_id": v.sessions[0].String()},
			"submissions_list":       {"class_id": own, "assignment_id": v.assignment.String()},
			"submission_get":         {"class_id": own, "assignment_id": v.assignment.String(), "submission_id": v.submission.String()},
			"submission_get ":        {"class_id": own, "assignment_id": mine.assignment.String(), "submission_id": v.submission.String()},
			"grading_queue":          {"class_id": own, "assignment_id": v.assignment.String()},
			"quiz_get":               {"class_id": own, "quiz_id": v.quiz.String()},
			"quiz_results":           {"class_id": own, "quiz_id": v.quiz.String()},
			"survey_results":         {"class_id": own, "survey_id": v.survey.String()},
			"students_list":          {"class_id": own, "group_id": v.class.String()},
			"export_attendance":      {"class_id": own, "group_id": v.class.String()},
		} {
			f.resetQuota()
			assertRefused(t, c, strings.TrimSpace(name), args, v.title)
		}
	}
	if n := f.scalar(`SELECT count(*) FROM mcp_files`); n != 0 {
		t.Errorf("%d export files made for others' classes", n)
	}
	// The lists and the search show only the professor's own.
	f.resetQuota()
	for name, args := range map[string]map[string]any{
		"classes_list": {}, "courses_list": {}, "courses_list ": {"shared": true}, "students_find": {"query": "Victime"},
		"calendar_upcoming": {}, "orgs_list": {}, "me_get": {},
	} {
		text := mustJSON(t, c.ok(strings.TrimSpace(name), args))
		if strings.Contains(text, "Victime") || strings.Contains(text, "world-b") {
			t.Errorf("%s shows another's: %s", name, text)
		}
	}
	if l := c.ok("students_find", map[string]any{"query": "Victime"})["students"].([]any); len(l) != 0 {
		t.Errorf("search: %v", l)
	}
	// Professor B's own connection sees B's class, not A's.
	cb := f.modern(f.token(f.w.B.Professor.ID, f.w.B.Org.ID))
	if l := cb.ok("classes_list", nil)["classes"].([]any); len(l) != 1 || l[0].(map[string]any)["title"] != "Victime B" {
		t.Errorf("B's classes: %v", l)
	}
	assertRefused(t, cb, "class_get", map[string]any{"class_id": mine.class.String()}, "Mienne")
}

func firstID(args map[string]any) (string, bool) {
	for k, v := range args {
		if strings.HasSuffix(k, "_id") {
			s, _ := v.(string)
			return s, true
		}
	}
	return "", false
}

func assertRefused(t *testing.T, c *client, tool string, args map[string]any, title string) {
	t.Helper()
	res := c.call(tool, args)
	text := textOf(res)
	if res["isError"] != true {
		t.Errorf("%s(%v) answered: %.300s", tool, args, text)
		return
	}
	code, _ := c.fail(tool, args)
	// A group of another class is refused as an invalid argument (the
	// route's invalid_group), which names nothing of it.
	_, group := args["group_id"]
	if code != "not_found" && code != "forbidden" && (code != "invalid_argument" || !group) {
		t.Errorf("%s(%v): %s", tool, args, text)
	}
	if strings.Contains(text, title) {
		t.Errorf("%s leaks %q: %s", tool, title, text)
	}
}

// A professor of two institutions: a grant for org A never reaches the
// professor's own data of org B (class, quiz, channel, attendance session,
// survey, exports), though the web app would show it after switching orgs.
// Courses are the owner's across orgs (as in the web app) and are left out.
func TestMCPIDORTwoOrgs(t *testing.T) {
	f := newFixture(t)
	orgA, orgB := f.w.A.Org.ID, f.w.B.Org.ID
	prof, cookieA := f.professor(orgA, "Deux Orgs")
	if _, err := dbq.New(f.owner).AddOrgMembership(context.Background(), dbq.AddOrgMembershipParams{OrgID: orgB, ProfessorID: prof.ID}); err != nil {
		t.Fatal(err)
	}
	sess, _, err := f.as.StartSessionInOrg(context.Background(), prof, auth.Client{}, orgB)
	if err != nil {
		t.Fatal(err)
	}
	mine := f.seed(orgA, prof.ID, cookieA, "Classe A")
	inB := f.seed(orgB, prof.ID, &http.Cookie{Name: auth.CookieName, Value: sess.Token}, "Classe de B")
	c := f.modern(f.token(prof.ID, orgA))
	for name, args := range calls(inB) {
		if _, takesID := firstID(args); !takesID || name == "course_get" {
			continue
		}
		f.resetQuota()
		assertRefused(t, c, name, args, inB.title)
	}
	own := mine.class.String()
	for name, args := range map[string]map[string]any{
		"chat_thread_get":         {"channel_id": inB.channel.String()},
		"quiz_get":                {"class_id": own, "quiz_id": inB.quiz.String()},
		"attendance_session_get":  {"class_id": own, "session_id": inB.sessions[0].String()},
		"survey_results":          {"class_id": own, "survey_id": inB.survey.String()},
		"student_profile_get":     {"class_id": own, "member_id": inB.students[0].String()},
		"submissions_list":        {"class_id": own, "assignment_id": inB.assignment.String()},
		"export_attendance":       {"class_id": inB.class.String()},
		"export_gradebook":        {"class_id": inB.class.String()},
		"attendance_session_get ": {"class_id": inB.class.String(), "session_id": inB.sessions[0].String()},
	} {
		f.resetQuota()
		assertRefused(t, c, strings.TrimSpace(name), args, inB.title)
	}
	for _, uri := range []string{"kourassa://classes/" + inB.class.String(), "kourassa://classes/" + inB.class.String() + "/gradebook",
		"kourassa://classes/" + inB.class.String() + "/students"} {
		if _, body := c.rpc("resources/read", map[string]any{"uri": uri}); body["error"] == nil || strings.Contains(mustJSON(t, body), inB.title) {
			t.Errorf("%s: %v", uri, body)
		}
	}
	text := mustJSON(t, c.ok("classes_list", nil))
	if strings.Contains(text, inB.title) || !strings.Contains(text, mine.title) {
		t.Errorf("classes_list: %s", text)
	}
	if n := f.scalar(`SELECT count(*) FROM mcp_files`); n != 0 {
		t.Errorf("%d export files", n)
	}
}

// The write tools with another professor's ids (same org, other org): each
// is refused before anything is written or confirmed, whether the id is the
// class or nested under the professor's own class, and the victim's rows
// are unchanged.
func TestMCPIDORWrites(t *testing.T) {
	f := newFixture(t)
	orgA, profA := f.w.A.Org.ID, f.w.A.Professor.ID
	mine := f.seed(orgA, profA, f.w.ProfA, "Mienne")
	f.extras(orgA, profA, mine, "Note")
	colleague, cookie := f.professor(orgA, "Collègue")
	same := f.seed(orgA, colleague.ID, cookie, "Victime A")
	sameX := f.extras(orgA, colleague.ID, same, "Note A")
	other := f.seed(f.w.B.Org.ID, f.w.B.Professor.ID, f.w.ProfB, "Victime B")
	otherX := f.extras(f.w.B.Org.ID, f.w.B.Professor.ID, other, "Note B")
	tok := f.rw(profA, orgA)
	clients := []*client{f.elicit(tok), f.legacy(tok)}
	own := mine.class.String()
	for i, v := range []world{same, other} {
		x := []extra{sameX, otherX}[i]
		class := v.class.String()
		rec := func(member uuid.UUID) []any {
			return []any{map[string]any{"member_id": member.String(), "status": "absent"}}
		}
		cases := map[string]map[string]any{
			"class_update":              {"class_id": class, "title": "Piratée"},
			"class_settings_update":     {"class_id": class, "absence_limit": 1},
			"class_join_code_rotate":    {"class_id": class},
			"class_archive":             {"class_id": class},
			"students_add":              {"class_id": class, "member_ids": []any{x.pending.String()}},
			"member_remove":             {"class_id": class, "member_id": v.students[0].String()},
			"attendance_session_create": {"class_id": class, "minutes": 60},
			"attendance_mark":           {"class_id": class, "session_id": v.sessions[0].String(), "records": rec(v.students[0])},
			"justification_decide":      {"class_id": class, "justification_id": x.justification.String(), "decision": "approve"},
			"attendance_session_delete": {"class_id": class, "session_id": x.planned.String()},
			// Nested under the professor's own class.
			"students_add ":              {"class_id": own, "member_ids": []any{x.pending.String()}},
			"member_remove ":             {"class_id": own, "member_id": v.students[0].String()},
			"attendance_mark ":           {"class_id": own, "session_id": v.sessions[0].String(), "records": rec(mine.students[0])},
			"attendance_mark  ":          {"class_id": own, "session_id": mine.sessions[0].String(), "records": rec(v.students[0])},
			"justification_decide ":      {"class_id": own, "justification_id": x.justification.String(), "decision": "reject"},
			"attendance_session_delete ": {"class_id": own, "session_id": x.planned.String()},
			"class_create":               {"title": "Piratée", "course_id": v.course.String(), "semester_id": f.semester(orgA).String()},
		}
		if i == 1 {
			cases["class_create "] = map[string]any{"title": "Piratée", "course_id": mine.course.String(), "semester_id": f.semester(f.w.B.Org.ID).String()}
		}
		before, mineBefore := f.snapshot(v.class), f.snapshot(mine.class)
		for name, args := range cases {
			for _, c := range clients {
				f.resetQuota()
				tool := strings.TrimSpace(name)
				res := c.call(tool, args)
				code := codeOf(res)
				// A course or semester that is not the professor's is an
				// invalid argument of class_create, and a student of another
				// class a refused record of attendance_mark (the route's
				// invalid_member, listed per record), naming nothing of it.
				if name == "attendance_mark  " && res["isError"] == false {
					sc := res["structuredContent"].(map[string]any)
					if errs, _ := sc["errors"].([]any); sc["updated"] != float64(0) || len(errs) != 1 || errs[0].(map[string]any)["code"] != "invalid_argument" {
						t.Errorf("%s(%v): %.300s", tool, args, textOf(res))
					}
					code = "invalid_argument"
				}
				nested := tool == "class_create" || name == "attendance_mark  "
				if code != "not_found" && code != "forbidden" && (code != "invalid_argument" || !nested) {
					t.Errorf("%s(%v): %.300s", tool, args, textOf(res))
				}
				if strings.Contains(textOf(res), v.title) {
					t.Errorf("%s leaks %q: %s", tool, v.title, textOf(res))
				}
			}
		}
		if f.snapshot(v.class) != before || f.snapshot(mine.class) != mineBefore {
			t.Errorf("%s: rows changed", v.title)
		}
	}
	if n := f.scalar(`SELECT count(*) FROM mcp_confirmations`); n != 0 {
		t.Errorf("%d confirmations issued for others' rows", n)
	}
	if n := f.scalar(`SELECT count(*) FROM classes WHERE title = 'Piratée'`); n != 0 {
		t.Errorf("class created with another's course or semester")
	}
	if n := f.scalar(`SELECT count(*) FROM audit_log WHERE meta->>'via' = 'mcp' AND action NOT LIKE 'mcp.%'`); n != 0 {
		t.Errorf("%d domain actions through MCP", n)
	}
}
