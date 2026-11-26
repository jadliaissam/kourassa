package projects_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/projects"
)

type profAttnPage struct {
	Projects []projects.ProfessorListItem `json:"projects"`
	Next     string                       `json:"next"`
}

type studAttnPage struct {
	Projects []projects.StudentListItem `json:"projects"`
	Next     string                     `json:"next"`
}

func (f *fixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.owner.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// milestone seeds a milestone due `due` from now (a Postgres interval, "" for none).
func (f *fixture) milestone(t *testing.T, p projects.View, pos int, status, due string) {
	t.Helper()
	f.exec(t, `
		INSERT INTO project_milestones (id, org_id, project_id, title, position, created_by, status, due_at, completed_at)
		VALUES ($1, $2, $3, 'M', $4, $5, $6, CASE WHEN $7 = '' THEN NULL ELSE now() + $7::interval END,
		        CASE WHEN $6 = 'done' THEN now() END)`,
		db.NewID(), p.OrgID, p.ID, pos, p.SupervisorID, status, due)
}

func (f *fixture) meeting(t *testing.T, p projects.View, state, at string) {
	t.Helper()
	f.exec(t, `
		INSERT INTO project_meetings (id, org_id, project_id, title, scheduled_at, state, created_by)
		VALUES ($1, $2, $3, 'Meet', now() + $4::interval, $5, $6)`,
		db.NewID(), p.OrgID, p.ID, at, state, p.SupervisorID)
}

func (f *fixture) report(t *testing.T, p projects.View, rev int, by uuid.UUID) uuid.UUID {
	t.Helper()
	id := db.NewID()
	f.exec(t, `INSERT INTO project_reports (id, org_id, project_id, rev, note_md, submitted_by) VALUES ($1, $2, $3, $4, '', $5)`,
		id, p.OrgID, p.ID, rev, by)
	return id
}

func (f *fixture) feedback(t *testing.T, p projects.View, report uuid.UUID, status, ago string) {
	t.Helper()
	f.exec(t, `
		INSERT INTO project_report_feedback (id, org_id, project_id, report_id, author_id, status, comment_md, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, 'Note', now() - $7::interval)`,
		db.NewID(), p.OrgID, p.ID, report, p.SupervisorID, status, ago)
}

func (f *fixture) chatMessage(t *testing.T, p projects.View, sender uuid.UUID, deleted bool) {
	t.Helper()
	f.exec(t, `
		INSERT INTO chat_messages (id, org_id, channel_id, sender_id, client_id, body, deleted_at)
		SELECT app_uuid_v7(), ch.org_id, ch.id, $2, gen_random_uuid()::text, CASE WHEN $3 THEN '' ELSE 'Hello' END, CASE WHEN $3 THEN now() END
		FROM chat_channels ch WHERE ch.project_id = $1 AND ch.kind = 'project'`,
		p.ID, sender, deleted)
}

func (f *fixture) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func TestListAttention(t *testing.T) {
	f := newFixture(t)
	w := f.world
	link := fmt.Sprintf(`,"student_ids":[%q]`, w.StudentA.ID)

	// Busy: to-do for both roles, next dates, unread both ways.
	busy := f.create(t, w.ProfA, `{"title":"Busy","kind":"pfe"`+link+`}`)
	f.milestone(t, busy, 0, "todo", "-2 days")
	f.milestone(t, busy, 1, "in_progress", "-1 hour")
	f.milestone(t, busy, 2, "done", "-3 days")
	f.milestone(t, busy, 3, "todo", "5 days")
	f.milestone(t, busy, 4, "todo", "3 days")
	f.milestone(t, busy, 5, "done", "1 day")
	f.milestone(t, busy, 6, "todo", "")
	f.meeting(t, busy, "scheduled", "-1 day")
	f.meeting(t, busy, "held", "-2 days")
	f.meeting(t, busy, "cancelled", "1 day")
	f.meeting(t, busy, "scheduled", "4 days")
	f.meeting(t, busy, "scheduled", "2 days")
	r1 := f.report(t, busy, 1, w.StudentA.ID)
	f.feedback(t, busy, r1, "needs_revision", "1 day")
	f.report(t, busy, 2, w.StudentA.ID) // latest, no feedback yet
	for range 3 {
		f.chatMessage(t, busy, w.StudentA.ID, false)
	}
	f.chatMessage(t, busy, w.StudentA.ID, true) // deleted: not unread
	for range 2 {
		f.chatMessage(t, busy, w.A.Professor.ID, false)
	}

	// Empty: no report yet, and its channel does not exist.
	empty := f.create(t, w.ProfA, `{"title":"Empty","kind":"internship"`+link+`}`)
	f.exec(t, `DELETE FROM chat_channels WHERE project_id = $1`, empty.ID)

	// Revised: completed, revision asked on the latest version; a later comment does not lift it.
	revised := f.create(t, w.ProfA, `{"title":"Revised","kind":"project"`+link+`}`)
	f.milestone(t, revised, 0, "todo", "-1 day")
	rr := f.report(t, revised, 1, w.StudentA.ID)
	f.feedback(t, revised, rr, "approved", "3 days")
	f.feedback(t, revised, rr, "needs_revision", "2 days")
	f.feedback(t, revised, rr, "commented", "1 day")
	if rec := f.do("PATCH", "/app/projects/"+revised.ID.String(), `{"state":"completed"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}

	// Archived: read-only, so no to-do; the next meeting and unread stay.
	archived := f.create(t, w.ProfA, `{"title":"Archived","kind":"pfe"`+link+`}`)
	f.milestone(t, archived, 0, "todo", "-1 day")
	f.meeting(t, archived, "scheduled", "-1 day")
	f.meeting(t, archived, "scheduled", "6 days")
	f.report(t, archived, 1, w.StudentA.ID)
	f.chatMessage(t, archived, w.StudentA.ID, false)
	if rec := f.do("PATCH", "/app/projects/"+archived.ID.String(), `{"state":"archived"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}

	channels := f.count(t, `SELECT count(*) FROM chat_channels`)
	reads := func() string {
		var s string
		if err := f.owner.QueryRow(context.Background(), `SELECT coalesce(string_agg(account_id::text || ':' || coalesce(last_read_id::text, ''), ',' ORDER BY channel_id, account_id), '') FROM chat_reads`).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	readsBefore := reads()

	rec := f.do("GET", "/app/projects", "", w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), `"attention":{"overdue_milestones":`) {
		t.Errorf("list item lacks attention: %s", rec.Body)
	}
	prof := map[uuid.UUID]projects.ProfessorAttention{}
	for _, it := range decode[profAttnPage](t, rec).Projects {
		prof[it.ID] = it.Attention
	}

	b := prof[busy.ID]
	if b.OverdueMilestones != 2 || !b.ReportAwaitingFeedback || b.PastScheduledMeetings != 1 || !b.NeedsAction || b.Unread != 3 {
		t.Errorf("busy (professor): %+v", b)
	}
	if b.NextDueAt == nil || b.NextMeetingAt == nil || b.NextDueAt.Location().String() != "UTC" {
		t.Fatalf("busy next dates: %+v", b)
	}
	var wantDue, wantMeet int
	f.owner.QueryRow(context.Background(), `SELECT floor(extract(epoch FROM min(due_at)))::int FROM project_milestones WHERE project_id = $1 AND status <> 'done' AND due_at > now()`, busy.ID).Scan(&wantDue)
	f.owner.QueryRow(context.Background(), `SELECT floor(extract(epoch FROM min(scheduled_at)))::int FROM project_meetings WHERE project_id = $1 AND state = 'scheduled' AND scheduled_at > now()`, busy.ID).Scan(&wantMeet)
	if int(b.NextDueAt.Unix()) != wantDue || int(b.NextMeetingAt.Unix()) != wantMeet {
		t.Errorf("busy next dates %v %v, want epochs %d %d", b.NextDueAt, b.NextMeetingAt, wantDue, wantMeet)
	}
	if e := prof[empty.ID]; e != (projects.ProfessorAttention{}) {
		t.Errorf("empty (professor): %+v", e)
	}
	if r := prof[revised.ID]; r.OverdueMilestones != 1 || r.ReportAwaitingFeedback || r.PastScheduledMeetings != 0 || !r.NeedsAction {
		t.Errorf("revised (professor): %+v", r)
	}
	if a := prof[archived.ID]; a.OverdueMilestones != 0 || a.ReportAwaitingFeedback || a.PastScheduledMeetings != 0 || a.NeedsAction ||
		a.NextMeetingAt == nil || a.Unread != 1 {
		t.Errorf("archived (professor): %+v", a)
	}

	srec := f.do("GET", "/app/me/projects", "", w.StudentAC)
	if srec.Code != http.StatusOK {
		t.Fatalf("my list: %d %s", srec.Code, srec.Body)
	}
	stud := map[uuid.UUID]projects.StudentAttention{}
	for _, it := range decode[studAttnPage](t, srec).Projects {
		stud[it.ID] = it.Attention
		if len(it.Students) > 0 && it.Students[0].Email != "" {
			t.Errorf("student list leaks a teammate's email: %+v", it.Students)
		}
	}
	if s := stud[busy.ID]; s.OverdueMilestones != 2 || s.RevisionRequested || s.NoReport || !s.NeedsAction || s.Unread != 2 ||
		s.NextDueAt == nil || s.NextMeetingAt == nil {
		t.Errorf("busy (student): %+v", s)
	}
	if s := stud[empty.ID]; !s.NoReport || !s.NeedsAction || s.OverdueMilestones != 0 || s.Unread != 0 || s.NextDueAt != nil || s.NextMeetingAt != nil {
		t.Errorf("empty (student): %+v", s)
	}
	if s := stud[revised.ID]; !s.RevisionRequested || s.NoReport || s.OverdueMilestones != 1 || !s.NeedsAction {
		t.Errorf("revised (student): %+v", s)
	}
	if s := stud[archived.ID]; s.OverdueMilestones != 0 || s.RevisionRequested || s.NoReport || s.NeedsAction || s.NextMeetingAt == nil || s.Unread != 0 {
		t.Errorf("archived (student): %+v", s)
	}

	// Reading the lists creates no channel and moves no read mark.
	if n := f.count(t, `SELECT count(*) FROM chat_channels`); n != channels {
		t.Errorf("chat channels %d -> %d after listing", channels, n)
	}
	if got := reads(); got != readsBefore {
		t.Errorf("read marks moved: %q -> %q", readsBefore, got)
	}

	// A read mark is honoured: everything read leaves nothing unread.
	f.exec(t, `
		INSERT INTO chat_reads (channel_id, org_id, account_id, last_read_id)
		SELECT ch.id, ch.org_id, $2, (SELECT m.id FROM chat_messages m WHERE m.channel_id = ch.id ORDER BY m.id DESC LIMIT 1)
		FROM chat_channels ch WHERE ch.project_id = $1`, busy.ID, w.A.Professor.ID)
	for _, it := range decode[profAttnPage](t, f.do("GET", "/app/projects", "", w.ProfA)).Projects {
		if it.ID == busy.ID && it.Attention.Unread != 0 {
			t.Errorf("busy unread after read mark: %d", it.Attention.Unread)
		}
	}

	// Single reads carry no attention.
	if body := f.do("GET", "/app/projects/"+busy.ID.String(), "", w.ProfA).Body.String(); strings.Contains(body, `"attention"`) {
		t.Errorf("single read carries attention: %s", body)
	}
	if body := f.do("GET", "/app/me/projects/"+busy.ID.String(), "", w.StudentAC).Body.String(); strings.Contains(body, `"attention"`) {
		t.Errorf("student single read carries attention: %s", body)
	}

	// Impersonation reads the list, with the professor's attention.
	w.EnsureImpersonation(t)
	irec := f.do("GET", "/app/projects?q=busy", "", w.ImpersonatingA)
	if irec.Code != http.StatusOK {
		t.Fatalf("impersonation list: %d %s", irec.Code, irec.Body)
	}
	if ip := decode[profAttnPage](t, irec).Projects; len(ip) != 1 || ip[0].ID != busy.ID || ip[0].Attention.OverdueMilestones != 2 {
		t.Errorf("impersonation list: %+v", ip)
	}
}

func TestListSearch(t *testing.T) {
	f := newFixture(t)
	w := f.world
	zineb, _ := f.student(t, w.A.Org.ID, "Zineb Ouali", "active", "")

	alpha := f.create(t, w.ProfA, `{"title":"Alpha Robotics","kind":"pfe"}`)
	beta := f.create(t, w.ProfA, `{"title":"Beta_Lab 100%","kind":"internship"}`)
	linked := f.create(t, w.ProfA, fmt.Sprintf(`{"title":"Gamma","kind":"pfe","student_ids":[%q]}`, zineb))
	arch := f.create(t, w.ProfA, `{"title":"Alpha Archive","kind":"pfe"}`)
	if rec := f.do("PATCH", "/app/projects/"+arch.ID.String(), `{"state":"archived"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	// Another professor's project with the same title is never found.
	f.create(t, w.ProfB, `{"title":"Alpha Robotics","kind":"pfe"}`)
	// Nor are other professors' projects linked to a matching student: a
	// colleague's in the same org (the same student), and one in org B.
	colleague, colProj := db.NewID(), db.NewID()
	f.exec(t, `INSERT INTO accounts (id, kind, email, display_name) VALUES ($1, 'professor', 'col@search.test', 'Colleague')`, colleague)
	f.exec(t, `INSERT INTO org_memberships (org_id, professor_id) VALUES ($1, $2)`, w.A.Org.ID, colleague)
	f.exec(t, `INSERT INTO projects (id, org_id, supervisor_id, title, kind, state) VALUES ($1, $2, $3, 'Colleague Gamma', 'pfe', 'active')`,
		colProj, w.A.Org.ID, colleague)
	f.exec(t, `INSERT INTO project_students (project_id, org_id, account_id) VALUES ($1, $2, $3)`, colProj, w.A.Org.ID, zineb)
	zinebB, _ := f.student(t, w.B.Org.ID, "Zineb Berrada", "active", "")
	f.create(t, w.ProfB, fmt.Sprintf(`{"title":"Delta","kind":"pfe","student_ids":[%q]}`, zinebB))

	ids := func(qs string) []uuid.UUID {
		t.Helper()
		rec := f.do("GET", "/app/projects"+qs, "", w.ProfA)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", qs, rec.Code, rec.Body)
		}
		var out []uuid.UUID
		for _, it := range decode[profAttnPage](t, rec).Projects {
			out = append(out, it.ID)
		}
		return out
	}
	same := func(name string, got []uuid.UUID, want ...uuid.UUID) {
		t.Helper()
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s: got %v, want %v", name, got, want)
		}
	}
	q := func(s string) string { return "?q=" + url.QueryEscape(s) }

	same("title, any case", ids(q("ROBOT")), alpha.ID)
	same("student name", ids(q("zineb")), linked.ID)
	same("literal underscore", ids(q("a_")), beta.ID)
	same("literal percent", ids(q("0%")), beta.ID)
	same("blank is no search", ids(q("   ")), arch.ID, linked.ID, beta.ID, alpha.ID)
	same("with state", ids(q("alpha")+"&state=archived"), arch.ID)
	same("with kind", ids(q("alpha")+"&kind=internship"))
	same("trimmed", ids(q("  gamma  ")), linked.ID)

	page1 := decode[profAttnPage](t, f.do("GET", "/app/projects"+q("alpha")+"&limit=1", "", w.ProfA))
	if len(page1.Projects) != 1 || page1.Projects[0].ID != arch.ID || page1.Next == "" {
		t.Fatalf("search page 1: %+v", page1)
	}
	page2 := decode[profAttnPage](t, f.do("GET", "/app/projects"+q("alpha")+"&limit=1&cursor="+page1.Next, "", w.ProfA))
	if len(page2.Projects) != 1 || page2.Projects[0].ID != alpha.ID || page2.Next != "" {
		t.Errorf("search page 2: %+v", page2)
	}

	for _, bad := range []string{"a", strings.Repeat("x", 101), "ab\x01", "\xff\xfe"} {
		if rec := f.do("GET", "/app/projects"+q(bad), "", w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_query" {
			t.Errorf("q=%q: %d %s", bad, rec.Code, rec.Body)
		}
	}

	// The student list has no search: q is ignored.
	if rec := f.do("GET", "/app/me/projects"+q("x"), "", w.StudentAC); rec.Code != http.StatusOK {
		t.Errorf("student list with q: %d %s", rec.Code, rec.Body)
	}
}
