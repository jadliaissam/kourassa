package projects_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	"github.com/jadliaissam/kourassa/backend/internal/notify/notifytest"
	"github.com/jadliaissam/kourassa/backend/internal/projects"
)

type meetingResp struct {
	Meeting projects.Meeting `json:"meeting"`
}

type meetingsResp struct {
	Meetings []projects.Meeting `json:"meetings"`
}

func TestMeetingCRUDValidationAndLifecycle(t *testing.T) {
	f := newFixture(t)
	w := f.world

	// Set org A timezone to Europe/Paris (UTC+1 in winter) to verify org-timezone parsing.
	if _, err := f.owner.Exec(context.Background(), `UPDATE orgs SET timezone = 'Europe/Paris' WHERE id = $1`, w.A.Org.ID); err != nil {
		t.Fatal(err)
	}
	loc, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}

	p := f.create(t, w.ProfA, fmt.Sprintf(`{"title":"PFE Architecture","kind":"pfe","student_ids":[%q]}`, w.StudentA.ID))
	base := "/app/projects/" + p.ID.String() + "/meetings"

	// Empty list initially.
	list := decode[meetingsResp](t, f.do("GET", base, "", w.ProfA))
	if list.Meetings == nil || len(list.Meetings) != 0 {
		t.Fatalf("initial meetings: %+v", list.Meetings)
	}

	// Validation on create.
	for _, tc := range []struct {
		name, body, code string
	}{
		{"empty title", `{"title":"   ","scheduled_at":"2026-12-10T14:30"}`, "invalid_title"},
		{"long title", fmt.Sprintf(`{"title":%q,"scheduled_at":"2026-12-10T14:30"}`, strings.Repeat("a", 201)), "invalid_title"},
		{"control char in title", `{"title":"Bad\nTitle","scheduled_at":"2026-12-10T14:30"}`, "invalid_title"},
		{"bidi char in title", "{\"title\":\"Bad\u202eTitle\",\"scheduled_at\":\"2026-12-10T14:30\"}", "invalid_title"},
		{"missing scheduled_at", `{"title":"M"}`, "invalid_scheduled_at"},
		{"empty scheduled_at", `{"title":"M","scheduled_at":"   "}`, "invalid_scheduled_at"},
		{"date-only scheduled_at", `{"title":"M","scheduled_at":"2026-12-10"}`, "invalid_scheduled_at"},
		{"naive seconds scheduled_at", `{"title":"M","scheduled_at":"2026-12-10T14:30:00"}`, "invalid_scheduled_at"},
		{"bad scheduled_at text", `{"title":"M","scheduled_at":"tomorrow"}`, "invalid_scheduled_at"},
		{"long location", fmt.Sprintf(`{"title":"M","scheduled_at":"2026-12-10T14:30","location":%q}`, strings.Repeat("r", 201)), "invalid_location"},
		{"control char in location", `{"title":"M","scheduled_at":"2026-12-10T14:30","location":"Room\n1"}`, "invalid_location"},
		{"bidi char in location", "{\"title\":\"M\",\"scheduled_at\":\"2026-12-10T14:30\",\"location\":\"Room\u202e1\"}", "invalid_location"},
		{"long agenda", fmt.Sprintf(`{"title":"M","scheduled_at":"2026-12-10T14:30","agenda_md":%q}`, strings.Repeat("x", 10001)), "invalid_agenda"},
		{"control char in agenda", `{"title":"M","scheduled_at":"2026-12-10T14:30","agenda_md":"bad\u0000md"}`, "invalid_agenda"},
		{"unknown field minutes_md", `{"title":"M","scheduled_at":"2026-12-10T14:30","minutes_md":"hi"}`, "bad_request"},
		{"unknown field extra", `{"title":"M","scheduled_at":"2026-12-10T14:30","extra":1}`, "bad_request"},
	} {
		rec := f.do("POST", base, tc.body, w.ProfA)
		if rec.Code != http.StatusBadRequest || errCode(rec) != tc.code {
			t.Errorf("%s: got %d %s, want 400 %s", tc.name, rec.Code, rec.Body, tc.code)
		}
	}

	// Create meeting 1 with org-local wall-clock scheduled_at, location, and CRLF agenda.
	rec := f.do("POST", base, `{"title":"  Sprint Review  ","scheduled_at":"2026-12-10T14:30","location":"  Room B12  ","agenda_md":"  Item 1\r\nItem 2\t!  "}`, w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create m1: %d %s", rec.Code, rec.Body)
	}
	m1 := decode[meetingResp](t, rec).Meeting
	wantAt1, _ := time.ParseInLocation("2006-01-02T15:04", "2026-12-10T14:30", loc)
	if m1.Title != "Sprint Review" || !m1.ScheduledAt.Equal(wantAt1) || m1.Location != "Room B12" ||
		m1.AgendaMD != "Item 1\nItem 2\t!" || m1.MinutesMD != "" || m1.State != "scheduled" ||
		m1.CreatedBy != w.A.Professor.ID {
		t.Fatalf("unexpected m1: %+v", m1)
	}

	// Create meeting 2 with RFC3339 scheduled_at (explicit offset).
	rec = f.do("POST", base, `{"title":"Architecture Sync","scheduled_at":"2026-12-12T09:15:00+02:00"}`, w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create m2: %d %s", rec.Code, rec.Body)
	}
	m2 := decode[meetingResp](t, rec).Meeting
	wantAt2 := time.Date(2026, 12, 12, 7, 15, 0, 0, time.UTC)
	if !m2.ScheduledAt.Equal(wantAt2) || m2.Location != "" || m2.AgendaMD != "" || m2.State != "scheduled" {
		t.Fatalf("unexpected m2: %+v", m2)
	}

	// Create meeting 3 with identical scheduled_at to verify deterministic tie-breaking (scheduled_at DESC, id DESC).
	m3 := decode[meetingResp](t, f.do("POST", base, `{"title":"Follow-up","scheduled_at":"2026-12-12T07:15:00Z"}`, w.ProfA)).Meeting

	gotList := decode[meetingsResp](t, f.do("GET", base, "", w.ProfA)).Meetings
	if len(gotList) != 3 {
		t.Fatalf("expected 3 meetings, got %d", len(gotList))
	}
	if !gotList[0].ScheduledAt.Equal(wantAt2) || !gotList[1].ScheduledAt.Equal(wantAt2) || gotList[2].ID != m1.ID {
		t.Fatalf("unexpected meeting ordering: %+v", gotList)
	}
	if strings.Compare(gotList[0].ID.String(), gotList[1].ID.String()) <= 0 {
		t.Fatalf("expected id DESC tie-break for equal scheduled_at: %s vs %s", gotList[0].ID, gotList[1].ID)
	}
	_ = m3

	// Partial PATCH: mark m1 held and record CRLF minutes.
	rec = f.do("PATCH", base+"/"+m1.ID.String(), `{"state":"held","minutes_md":"  Decision A\r\nAction B\t!  "}`, w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch held: %d %s", rec.Code, rec.Body)
	}
	m1Held := decode[meetingResp](t, rec).Meeting
	if m1Held.State != "held" || m1Held.MinutesMD != "Decision A\nAction B\t!" || m1Held.Title != "Sprint Review" {
		t.Fatalf("unexpected held m1: %+v", m1Held)
	}

	// Partial PATCH: reschedule, edit location & agenda, then cancel, then reopen.
	rec = f.do("PATCH", base+"/"+m1.ID.String(), `{"title":"Midterm Review","scheduled_at":"2026-12-11T10:00:00Z","location":"https://meet.example/1","agenda_md":"Updated"}`, w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch reschedule: %d %s", rec.Code, rec.Body)
	}
	m1Moved := decode[meetingResp](t, rec).Meeting
	wantMoved := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	if m1Moved.Title != "Midterm Review" || !m1Moved.ScheduledAt.Equal(wantMoved) || m1Moved.Location != "https://meet.example/1" || m1Moved.AgendaMD != "Updated" {
		t.Fatalf("unexpected moved m1: %+v", m1Moved)
	}

	m1Cancelled := decode[meetingResp](t, f.do("PATCH", base+"/"+m1.ID.String(), `{"state":"cancelled"}`, w.ProfA)).Meeting
	if m1Cancelled.State != "cancelled" {
		t.Fatalf("expected cancelled, got %s", m1Cancelled.State)
	}
	m1Reopened := decode[meetingResp](t, f.do("PATCH", base+"/"+m1.ID.String(), `{"state":"scheduled"}`, w.ProfA)).Meeting
	if m1Reopened.State != "scheduled" {
		t.Fatalf("expected scheduled, got %s", m1Reopened.State)
	}

	// No-op PATCH (including same instant expressed in org local time: 10:00Z == 11:00 in Europe/Paris) writes nothing.
	beforeAudits := len(f.audits(t, "project.meeting_updated"))
	rec = f.do("PATCH", base+"/"+m1.ID.String(), fmt.Sprintf(`{"title":"Midterm Review","scheduled_at":%q,"state":"scheduled"}`, wantMoved.In(loc).Format("2006-01-02T15:04")), w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("no-op patch: %d %s", rec.Code, rec.Body)
	}
	m1Noop := decode[meetingResp](t, rec).Meeting
	if !m1Noop.UpdatedAt.Equal(m1Reopened.UpdatedAt) || len(f.audits(t, "project.meeting_updated")) != beforeAudits {
		t.Errorf("no-op patch wrote unexpectedly: updated_at %v vs %v", m1Noop.UpdatedAt, m1Reopened.UpdatedAt)
	}

	// Validation on PATCH.
	for _, tc := range []struct {
		name, body, code string
	}{
		{"null title", `{"title":null}`, "invalid_title"},
		{"empty title", `{"title":" "}`, "invalid_title"},
		{"null scheduled_at", `{"scheduled_at":null}`, "invalid_scheduled_at"},
		{"bad scheduled_at", `{"scheduled_at":"2026-12-11"}`, "invalid_scheduled_at"},
		{"null location", `{"location":null}`, "invalid_location"},
		{"bad location", `{"location":"a\nb"}`, "invalid_location"},
		{"null agenda", `{"agenda_md":null}`, "invalid_agenda"},
		{"long agenda", fmt.Sprintf(`{"agenda_md":%q}`, strings.Repeat("a", 10001)), "invalid_agenda"},
		{"null minutes", `{"minutes_md":null}`, "invalid_minutes"},
		{"long minutes", fmt.Sprintf(`{"minutes_md":%q}`, strings.Repeat("m", 20001)), "invalid_minutes"},
		{"control char in minutes", `{"minutes_md":"bad\u0000min"}`, "invalid_minutes"},
		{"null state", `{"state":null}`, "invalid_state"},
		{"bad state", `{"state":"done"}`, "invalid_state"},
	} {
		rec := f.do("PATCH", base+"/"+m1.ID.String(), tc.body, w.ProfA)
		if rec.Code != http.StatusBadRequest || errCode(rec) != tc.code {
			t.Errorf("patch %s: %d %s, want 400 %s", tc.name, rec.Code, rec.Body, tc.code)
		}
	}

	// Delete held meeting (m2 marked held first) and scheduled meeting (m1).
	if rec := f.do("PATCH", base+"/"+m2.ID.String(), `{"state":"held"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("mark m2 held: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", base+"/"+m2.ID.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("delete held m2: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", base+"/"+m1.ID.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("delete m1: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", base+"/"+m1.ID.String(), "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("delete missing meeting: %d, want 404", rec.Code)
	}

	// Audit checks (IDs/codes/field names only, no title/location/agenda/minutes text).
	for _, action := range []string{"project.meeting_created", "project.meeting_updated", "project.meeting_deleted"} {
		entries := f.audits(t, action)
		if len(entries) == 0 {
			t.Errorf("expected audit entries for %s", action)
		}
		for _, meta := range entries {
			for _, secret := range []string{"Sprint", "Midterm", "Room B12", "Item 1", "Decision A", "Updated"} {
				if strings.Contains(meta, secret) {
					t.Errorf("%s leaked free text %q in audit meta: %s", action, secret, meta)
				}
			}
		}
	}

	// Deleting the project cascades meetings.
	if rec := f.do("DELETE", "/app/projects/"+p.ID.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("delete project: %d %s", rec.Code, rec.Body)
	}
	var remaining int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM project_meetings WHERE project_id = $1`, p.ID).Scan(&remaining); err != nil || remaining != 0 {
		t.Errorf("expected 0 meetings after project delete, got %d (err=%v)", remaining, err)
	}
}

func TestMeetingLimit(t *testing.T) {
	f := newFixture(t)
	w := f.world
	p := f.create(t, w.ProfA, `{"title":"Cap 200","kind":"project"}`)

	if _, err := f.owner.Exec(context.Background(), `
		INSERT INTO project_meetings (id, org_id, project_id, title, scheduled_at, created_by)
		SELECT gen_random_uuid(), $1, $2, 'Meeting ' || g, now() - make_interval(hours => g), $3
		FROM generate_series(1, 199) g`, w.A.Org.ID, p.ID, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}

	base := "/app/projects/" + p.ID.String() + "/meetings"
	rec := f.do("POST", base, `{"title":"Meeting 200","scheduled_at":"2026-12-15T10:00"}`, w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("200th meeting: %d %s", rec.Code, rec.Body)
	}
	m200 := decode[meetingResp](t, rec).Meeting

	rec = f.do("POST", base, `{"title":"Meeting 201","scheduled_at":"2026-12-16T10:00"}`, w.ProfA)
	if rec.Code != http.StatusConflict || errCode(rec) != "meeting_limit" {
		t.Fatalf("201st meeting: %d %s, want 409 meeting_limit", rec.Code, rec.Body)
	}

	// Deleting one frees a slot.
	if rec := f.do("DELETE", base+"/"+m200.ID.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("delete 200th: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", base, `{"title":"Replacement","scheduled_at":"2026-12-16T10:00"}`, w.ProfA); rec.Code != http.StatusCreated {
		t.Fatalf("replacement after delete: %d %s", rec.Code, rec.Body)
	}
	list := decode[meetingsResp](t, f.do("GET", base, "", w.ProfA)).Meetings
	if len(list) != projects.MaxMeetings {
		t.Errorf("got %d meetings, want %d", len(list), projects.MaxMeetings)
	}
}

func TestMeetingNotificationsAndStudentFlow(t *testing.T) {
	f := newFixture(t)
	w := f.world

	disabledID, _ := f.student(t, w.A.Org.ID, "Disabled Student", "disabled", "")
	pendingDelID, _ := f.student(t, w.A.Org.ID, "Pending Del Student", "pending_deletion", "")
	teammateID, _ := f.student(t, w.A.Org.ID, "Teammate", "active", "")
	unlinkedID, unlinkedC := f.student(t, w.A.Org.ID, "Unlinked", "active", "")

	p := f.create(t, w.ProfA, fmt.Sprintf(`{"title":"IoT PFE","kind":"pfe","student_ids":[%q,%q]}`, w.StudentA.ID, teammateID))
	for _, sid := range []uuid.UUID{disabledID, pendingDelID} {
		if _, err := f.owner.Exec(context.Background(), `INSERT INTO project_students (project_id, org_id, account_id) VALUES ($1, $2, $3)`,
			p.ID, w.A.Org.ID, sid); err != nil {
			t.Fatal(err)
		}
	}

	profBase := "/app/projects/" + p.ID.String() + "/meetings"
	meBase := "/app/me/projects/" + p.ID.String() + "/meetings"

	// 1. Schedule meeting -> notifies active linked students + emits realtime notification.created.
	m := decode[meetingResp](t, f.do("POST", profBase, `{"title":"Kickoff","scheduled_at":"2026-12-01T09:00","location":"Room 1","agenda_md":"Goals"}`, w.ProfA)).Meeting

	for _, acc := range []uuid.UUID{w.StudentA.ID, teammateID} {
		ps := notifytest.Payloads(t, f.owner, acc, notify.ProjectMeetingScheduled)
		if len(ps) != 1 || notifytest.Told(t, f.owner, acc, notify.ProjectMeetingScheduled) != 1 {
			t.Fatalf("student %s scheduled notifications: payloads=%v told=%d", acc, ps, notifytest.Told(t, f.owner, acc, notify.ProjectMeetingScheduled))
		}
		notifytest.Keys(t, ps[0], "project", "project_title", "meeting", "meeting_title", "scheduled_at")
		if ps[0]["project"] != p.ID.String() || ps[0]["meeting"] != m.ID.String() {
			t.Errorf("unexpected payload: %+v", ps[0])
		}
	}
	for _, acc := range []uuid.UUID{disabledID, pendingDelID, unlinkedID, w.A.Professor.ID} {
		if n := len(notifytest.Payloads(t, f.owner, acc, notify.ProjectMeetingScheduled)); n != 0 {
			t.Errorf("unexpected scheduled notification for %s: %d", acc, n)
		}
	}

	// 2. Editing title/location/agenda/minutes, marking held, or passing same scheduled_at sends NO update notification.
	if rec := f.do("PATCH", profBase+"/"+m.ID.String(), `{"title":"Kickoff v2","location":"Room 2","agenda_md":"Revised","minutes_md":"Notes","state":"held","scheduled_at":"2026-12-01T09:00"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("non-notifying patch: %d %s", rec.Code, rec.Body)
	}
	if n := notifytest.Count(t, f.owner, notify.ProjectMeetingUpdated); n != 0 {
		t.Fatalf("non-schedule/cancel edit notified %d rows, want 0", n)
	}

	// 3. Rescheduling, cancelling, and reopening each notify active linked students.
	if rec := f.do("PATCH", profBase+"/"+m.ID.String(), `{"scheduled_at":"2026-12-03T14:00"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("reschedule: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PATCH", profBase+"/"+m.ID.String(), `{"state":"cancelled"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("cancel: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PATCH", profBase+"/"+m.ID.String(), `{"state":"scheduled"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("reopen: %d %s", rec.Code, rec.Body)
	}
	for _, acc := range []uuid.UUID{w.StudentA.ID, teammateID} {
		ps := notifytest.Payloads(t, f.owner, acc, notify.ProjectMeetingUpdated)
		if len(ps) != 3 || notifytest.Told(t, f.owner, acc, notify.ProjectMeetingUpdated) != 3 {
			t.Fatalf("student %s updated notifications: payloads=%v told=%d", acc, ps, notifytest.Told(t, f.owner, acc, notify.ProjectMeetingUpdated))
		}
		for _, pld := range ps {
			notifytest.Keys(t, pld, "project", "project_title", "meeting", "meeting_title", "scheduled_at", "state")
		}
		if ps[1]["state"] != "cancelled" || ps[2]["state"] != "scheduled" {
			t.Errorf("unexpected updated states: %+v", ps)
		}
	}
	for _, acc := range []uuid.UUID{disabledID, pendingDelID, unlinkedID, w.A.Professor.ID} {
		if n := len(notifytest.Payloads(t, f.owner, acc, notify.ProjectMeetingUpdated)); n != 0 {
			t.Errorf("unexpected updated notification for %s: %d", acc, n)
		}
	}

	// Deleting does not notify.
	m2 := decode[meetingResp](t, f.do("POST", profBase, `{"title":"Extra","scheduled_at":"2026-12-05T10:00"}`, w.ProfA)).Meeting
	beforeDelCount := notifytest.Count(t, f.owner, notify.ProjectMeetingUpdated)
	if rec := f.do("DELETE", profBase+"/"+m2.ID.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("delete extra: %d %s", rec.Code, rec.Body)
	}
	if notifytest.Count(t, f.owner, notify.ProjectMeetingUpdated) != beforeDelCount {
		t.Errorf("delete sent unexpected updated notification")
	}

	// Bell-only: zero email jobs queued.
	var emailJobs int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM jobs WHERE kind = 'send_email'`).Scan(&emailJobs); err != nil || emailJobs != 0 {
		t.Errorf("expected 0 email jobs, got %d (err=%v)", emailJobs, err)
	}

	// 4. Student reads agenda and minutes; unlinked student gets 404.
	studList := decode[meetingsResp](t, f.do("GET", meBase, "", w.StudentAC)).Meetings
	if len(studList) != 1 || studList[0].ID != m.ID || studList[0].AgendaMD != "Revised" || studList[0].MinutesMD != "Notes" || studList[0].Location != "Room 2" {
		t.Fatalf("student meeting list: %+v", studList)
	}
	if rec := f.do("GET", meBase, "", unlinkedC); rec.Code != http.StatusNotFound {
		t.Errorf("unlinked GET: %d", rec.Code)
	}
	// Verify audit action meta exists cleanly.
	var metaRaw string
	if err := f.owner.QueryRow(context.Background(), `SELECT meta::text FROM audit_log WHERE action = 'project.meeting_updated' ORDER BY at DESC, id DESC LIMIT 1`).Scan(&metaRaw); err != nil {
		t.Fatal(err)
	}
	var meta map[string]any
	_ = json.Unmarshal([]byte(metaRaw), &meta)
	if meta["meeting"] != m.ID.String() || meta["state"] != "scheduled" {
		t.Errorf("unexpected updated audit meta: %s", metaRaw)
	}
}

func TestMeetingAccessAndReadOnlyRefusals(t *testing.T) {
	f := newFixture(t)
	w := f.world

	_, otherOrgStudC := f.student(t, w.B.Org.ID, "Other Org Stud", "active", "")
	p := f.create(t, w.ProfA, fmt.Sprintf(`{"title":"Access PFE","kind":"pfe","student_ids":[%q]}`, w.StudentA.ID))
	profBase := "/app/projects/" + p.ID.String() + "/meetings"
	meBase := "/app/me/projects/" + p.ID.String() + "/meetings"
	m := decode[meetingResp](t, f.do("POST", profBase, `{"title":"M1","scheduled_at":"2026-12-01T10:00"}`, w.ProfA)).Meeting

	// Completed project still allows professor meeting edits.
	if rec := f.do("PATCH", "/app/projects/"+p.ID.String(), `{"state":"completed"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("complete project: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PATCH", profBase+"/"+m.ID.String(), `{"minutes_md":"Final wrap-up"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("professor edit on completed project: %d %s", rec.Code, rec.Body)
	}

	// Archived project refuses all professor meeting writes (409 project_archived); reads still work.
	if rec := f.do("PATCH", "/app/projects/"+p.ID.String(), `{"state":"archived"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("archive project: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("GET", profBase, "", w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("prof GET on archived project: %d", rec.Code)
	}
	if rec := f.do("GET", meBase, "", w.StudentAC); rec.Code != http.StatusOK {
		t.Errorf("student GET on archived project: %d", rec.Code)
	}
	for _, tc := range []struct{ m, p, b string }{
		{"POST", profBase, `{"title":"M2","scheduled_at":"2026-12-02T10:00"}`},
		{"PATCH", profBase + "/" + m.ID.String(), `{"title":"Edit"}`},
		{"DELETE", profBase + "/" + m.ID.String(), ""},
	} {
		rec := f.do(tc.m, tc.p, tc.b, w.ProfA)
		if rec.Code != http.StatusConflict || errCode(rec) != "project_archived" {
			t.Errorf("archived %s %s: %d %s, want 409 project_archived", tc.m, tc.p, rec.Code, rec.Body)
		}
	}

	// Unarchive, then archive org -> 409 org_archived on professor writes.
	if rec := f.do("PATCH", "/app/projects/"+p.ID.String(), `{"state":"active"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("unarchive: %d %s", rec.Code, rec.Body)
	}
	if _, err := f.owner.Exec(context.Background(), `UPDATE orgs SET archived_at = now() WHERE id = $1`, w.A.Org.ID); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ m, p, b string }{
		{"POST", profBase, `{"title":"M2","scheduled_at":"2026-12-02T10:00"}`},
		{"PATCH", profBase + "/" + m.ID.String(), `{"title":"Edit"}`},
		{"DELETE", profBase + "/" + m.ID.String(), ""},
	} {
		rec := f.do(tc.m, tc.p, tc.b, w.ProfA)
		if rec.Code != http.StatusConflict || errCode(rec) != "org_archived" {
			t.Errorf("org_archived %s %s: %d %s, want 409 org_archived", tc.m, tc.p, rec.Code, rec.Body)
		}
	}
	if _, err := f.owner.Exec(context.Background(), `UPDATE orgs SET archived_at = NULL WHERE id = $1`, w.A.Org.ID); err != nil {
		t.Fatal(err)
	}

	// Cross-org professor, colleague professor, and other-org student get 404.
	if _, err := f.owner.Exec(context.Background(), `INSERT INTO org_memberships (org_id, professor_id) VALUES ($1, $2)`, w.A.Org.ID, w.B.Professor.ID); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		m, p, b string
		c       *http.Cookie
	}{
		{"GET", profBase, "", w.ProfB},
		{"POST", profBase, `{"title":"x","scheduled_at":"2026-12-02T10:00"}`, w.ProfB},
		{"PATCH", profBase + "/" + m.ID.String(), `{"title":"x"}`, w.ProfB},
		{"DELETE", profBase + "/" + m.ID.String(), "", w.ProfB},
		{"GET", meBase, "", otherOrgStudC},
	} {
		if rec := f.do(tc.m, tc.p, tc.b, tc.c); rec.Code != http.StatusNotFound {
			t.Errorf("unauthorized %s %s: %d, want 404", tc.m, tc.p, rec.Code)
		}
	}
	// Same-org colleague after switching active org to A still gets 404.
	if rec := f.do("POST", "/app/me/active-org", fmt.Sprintf(`{"org_id":%q}`, w.A.Org.ID), w.ProfB); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if rec := f.do("GET", profBase, "", w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("colleague GET: %d", rec.Code)
	}
	if rec := f.do("POST", profBase, `{"title":"x","scheduled_at":"2026-12-02T10:00"}`, w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("colleague POST: %d", rec.Code)
	}

	// Role mismatches -> 403.
	for _, tc := range []struct {
		m, p, b string
		c       *http.Cookie
	}{
		{"GET", profBase, "", w.AdminC},
		{"GET", profBase, "", w.StudentAC},
		{"GET", meBase, "", w.AdminC},
		{"GET", meBase, "", w.ProfA},
	} {
		if rec := f.do(tc.m, tc.p, tc.b, tc.c); rec.Code != http.StatusForbidden {
			t.Errorf("role mismatch %s %s: %d, want 403", tc.m, tc.p, rec.Code)
		}
	}

	// Impersonation: GET allowed, all writes 403 read_only_impersonation.
	w.EnsureImpersonation(t)
	if rec := f.do("GET", profBase, "", w.ImpersonatingA); rec.Code != http.StatusOK {
		t.Errorf("impersonation GET: %d %s", rec.Code, rec.Body)
	}
	for _, tc := range []struct{ m, p, b string }{
		{"POST", profBase, `{"title":"x","scheduled_at":"2026-12-02T10:00"}`},
		{"PATCH", profBase + "/" + m.ID.String(), `{"title":"x"}`},
		{"DELETE", profBase + "/" + m.ID.String(), ""},
	} {
		rec := f.do(tc.m, tc.p, tc.b, w.ImpersonatingA)
		if rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeReadOnlyImpersonation {
			t.Errorf("impersonation %s %s: %d %s", tc.m, tc.p, rec.Code, rec.Body)
		}
	}

	// Cross-project meeting IDOR (P1's meeting ID on P2's URLs -> 404).
	p2 := f.create(t, w.ProfA, fmt.Sprintf(`{"title":"Other PFE","kind":"pfe","student_ids":[%q]}`, w.StudentA.ID))
	p2ProfBase := "/app/projects/" + p2.ID.String() + "/meetings"
	for _, tc := range []struct{ m, p, b string }{
		{"PATCH", p2ProfBase + "/" + m.ID.String(), `{"title":"x"}`},
		{"DELETE", p2ProfBase + "/" + m.ID.String(), ""},
	} {
		if rec := f.do(tc.m, tc.p, tc.b, w.ProfA); rec.Code != http.StatusNotFound {
			t.Errorf("cross-project IDOR %s %s: %d %s", tc.m, tc.p, rec.Code, rec.Body)
		}
	}
}
