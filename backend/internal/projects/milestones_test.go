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

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	"github.com/jadliaissam/kourassa/backend/internal/notify/notifytest"
	"github.com/jadliaissam/kourassa/backend/internal/projects"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

type milestoneResp struct {
	Milestone projects.Milestone `json:"milestone"`
}

type milestonesResp struct {
	Milestones []projects.Milestone `json:"milestones"`
}

func TestMilestoneCRUDValidationAndLifecycle(t *testing.T) {
	owner, api := testdb.NewAPI(t)
	svc := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, svc)
	reg.Handle("POST /app/me/active-org", authz.Professor, svc.HandleSwitchOrg)

	now := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
	ps := projects.New(api).WithClock(func() time.Time { return now })
	ps.Routes(reg)
	w := authztest.NewWorld(t, svc, owner)
	f := &fixture{h: mux, owner: owner, api: api, world: w, authn: svc}

	// Set org A timezone to Africa/Casablanca (UTC+1 in winter) to verify org-timezone parsing.
	if _, err := f.owner.Exec(context.Background(), `UPDATE orgs SET timezone = 'Africa/Casablanca' WHERE id = $1`, w.A.Org.ID); err != nil {
		t.Fatal(err)
	}
	loc, err := time.LoadLocation("Africa/Casablanca")
	if err != nil {
		t.Fatal(err)
	}

	p := f.create(t, w.ProfA, fmt.Sprintf(`{"title":"PFE Architecture","kind":"pfe","student_ids":[%q]}`, w.StudentA.ID))
	base := "/app/projects/" + p.ID.String() + "/milestones"

	// Empty list initially.
	list := decode[milestonesResp](t, f.do("GET", base, "", w.ProfA))
	if len(list.Milestones) != 0 {
		t.Fatalf("initial milestones: %+v", list.Milestones)
	}

	// Validation on create.
	for _, tc := range []struct {
		name, body, code string
	}{
		{"empty title", `{"title":"   "}`, "invalid_title"},
		{"long title", fmt.Sprintf(`{"title":%q}`, strings.Repeat("a", 201)), "invalid_title"},
		{"control char in title", `{"title":"Bad\nTitle"}`, "invalid_title"},
		{"bidi char in title", "{\"title\":\"Bad\u202eTitle\"}", "invalid_title"},
		{"long description", fmt.Sprintf(`{"title":"M","description_md":%q}`, strings.Repeat("x", 10001)), "invalid_description"},
		{"control char in description", `{"title":"M","description_md":"bad\u0000md"}`, "invalid_description"},
		{"bad due_at RFC3339", `{"title":"M","due_at":"2026-12-01T18:00:00Z"}`, "invalid_due_at"},
		{"bad due_at text", `{"title":"M","due_at":"tomorrow"}`, "invalid_due_at"},
		{"unknown field", `{"title":"M","extra":1}`, "bad_request"},
	} {
		rec := f.do("POST", base, tc.body, w.ProfA)
		if rec.Code != http.StatusBadRequest || errCode(rec) != tc.code {
			t.Errorf("%s: got %d %s, want 400 %s", tc.name, rec.Code, rec.Body, tc.code)
		}
	}

	// Create milestone 0 with org-local due_at and CRLF description.
	rec := f.do("POST", base, `{"title":"  Design Doc  ","description_md":"  Line 1\r\nLine 2\t!  ","due_at":"2026-12-10T18:30"}`, w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create m0: %d %s", rec.Code, rec.Body)
	}
	m0 := decode[milestoneResp](t, rec).Milestone
	wantDue0, _ := time.ParseInLocation("2006-01-02T15:04", "2026-12-10T18:30", loc)
	if m0.Title != "Design Doc" || m0.DescriptionMD != "Line 1\nLine 2\t!" || m0.Position != 0 ||
		m0.Status != "todo" || m0.CompletedAt != nil || m0.CreatedBy != w.A.Professor.ID ||
		m0.DueAt == nil || !m0.DueAt.Equal(wantDue0) {
		t.Fatalf("unexpected m0: %+v", m0)
	}

	// Create milestone 1 without due_at; blank due_at behaves like null.
	rec = f.do("POST", base, `{"title":"Prototype","due_at":""}`, w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create m1: %d %s", rec.Code, rec.Body)
	}
	m1 := decode[milestoneResp](t, rec).Milestone
	if m1.Position != 1 || m1.DueAt != nil {
		t.Fatalf("unexpected m1: %+v", m1)
	}

	// Create milestone 2.
	m2 := decode[milestoneResp](t, f.do("POST", base, `{"title":"Final Report"}`, w.ProfA)).Milestone
	if m2.Position != 2 {
		t.Fatalf("expected position 2, got %d", m2.Position)
	}

	// Partial PATCH: move m0 to done -> sets completed_at.
	rec = f.do("PATCH", base+"/"+m0.ID.String(), `{"status":"done"}`, w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch done: %d %s", rec.Code, rec.Body)
	}
	m0Done := decode[milestoneResp](t, rec).Milestone
	if m0Done.Status != "done" || m0Done.CompletedAt == nil || !m0Done.CompletedAt.Equal(now) {
		t.Fatalf("expected completed_at=%v, got %+v", now, m0Done)
	}

	// Editing title while already done preserves the original completed_at.
	now = now.Add(2 * time.Hour)
	m0Renamed := decode[milestoneResp](t, f.do("PATCH", base+"/"+m0.ID.String(), `{"title":"Architecture Spec"}`, w.ProfA)).Milestone
	if m0Renamed.Title != "Architecture Spec" || m0Renamed.CompletedAt == nil || !m0Renamed.CompletedAt.Equal(m0Done.CompletedAt.UTC()) {
		t.Fatalf("expected completed_at preserved, got %+v", m0Renamed)
	}

	// Moving out of done clears completed_at; clearing due_at via null sets due_at nil.
	m0Reopened := decode[milestoneResp](t, f.do("PATCH", base+"/"+m0.ID.String(), `{"status":"in_progress","due_at":null}`, w.ProfA)).Milestone
	if m0Reopened.Status != "in_progress" || m0Reopened.CompletedAt != nil || m0Reopened.DueAt != nil {
		t.Fatalf("expected completed_at & due_at cleared, got %+v", m0Reopened)
	}

	// Validation on PATCH.
	for _, tc := range []struct {
		name, body, code string
	}{
		{"null title", `{"title":null}`, "invalid_title"},
		{"null description", `{"description_md":null}`, "invalid_description"},
		{"null status", `{"status":null}`, "invalid_status"},
		{"bad status", `{"status":"archived"}`, "invalid_status"},
		{"bad due_at", `{"due_at":"2026-12-01"}`, "invalid_due_at"},
	} {
		rec := f.do("PATCH", base+"/"+m0.ID.String(), tc.body, w.ProfA)
		if rec.Code != http.StatusBadRequest || errCode(rec) != tc.code {
			t.Errorf("patch %s: %d %s, want 400 %s", tc.name, rec.Code, rec.Body, tc.code)
		}
	}

	// No-op PATCH writes nothing (updated_at unchanged, no audit entry).
	beforeAudits := len(f.audits(t, "project.milestone_updated"))
	rec = f.do("PATCH", base+"/"+m0.ID.String(), `{"title":"Architecture Spec","status":"in_progress","due_at":null}`, w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("no-op patch: %d %s", rec.Code, rec.Body)
	}
	m0Noop := decode[milestoneResp](t, rec).Milestone
	if !m0Noop.UpdatedAt.Equal(m0Reopened.UpdatedAt) || len(f.audits(t, "project.milestone_updated")) != beforeAudits {
		t.Errorf("no-op patch wrote unexpectedly: updated_at %v vs %v", m0Noop.UpdatedAt, m0Reopened.UpdatedAt)
	}

	// Reorder validation errors.
	for _, tc := range []struct {
		name, body string
	}{
		{"empty", `{"ids":[]}`},
		{"subset", fmt.Sprintf(`{"ids":[%q,%q]}`, m0.ID, m1.ID)},
		{"duplicate", fmt.Sprintf(`{"ids":[%q,%q,%q]}`, m0.ID, m0.ID, m1.ID)},
		{"foreign id", fmt.Sprintf(`{"ids":[%q,%q,%q]}`, m0.ID, m1.ID, uuid.New())},
	} {
		rec := f.do("PUT", base+"/reorder", tc.body, w.ProfA)
		if rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_order" {
			t.Errorf("reorder %s: %d %s, want 400 invalid_order", tc.name, rec.Code, rec.Body)
		}
	}

	// Valid reorder: [m2, m0, m1].
	rec = f.do("PUT", base+"/reorder", fmt.Sprintf(`{"ids":[%q,%q,%q]}`, m2.ID, m0.ID, m1.ID), w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("reorder: %d %s", rec.Code, rec.Body)
	}
	gotList := decode[milestonesResp](t, rec).Milestones
	if len(gotList) != 3 || gotList[0].ID != m2.ID || gotList[0].Position != 0 ||
		gotList[1].ID != m0.ID || gotList[1].Position != 1 ||
		gotList[2].ID != m1.ID || gotList[2].Position != 2 {
		t.Fatalf("unexpected order after reorder: %+v", gotList)
	}

	// No-op reorder writes no audit entry.
	reordersBefore := len(f.audits(t, "project.milestone_reordered"))
	if rec := f.do("PUT", base+"/reorder", fmt.Sprintf(`{"ids":[%q,%q,%q]}`, m2.ID, m0.ID, m1.ID), w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("no-op reorder: %d %s", rec.Code, rec.Body)
	}
	if len(f.audits(t, "project.milestone_reordered")) != reordersBefore {
		t.Errorf("no-op reorder wrote audit log")
	}

	// Delete middle milestone (m0 at position 1) compacts positions (m1 becomes position 1).
	if rec := f.do("DELETE", base+"/"+m0.ID.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("delete m0: %d %s", rec.Code, rec.Body)
	}
	afterDel := decode[milestonesResp](t, f.do("GET", base, "", w.ProfA)).Milestones
	if len(afterDel) != 2 || afterDel[0].ID != m2.ID || afterDel[0].Position != 0 || afterDel[1].ID != m1.ID || afterDel[1].Position != 1 {
		t.Fatalf("expected compacted positions after delete: %+v", afterDel)
	}
	if rec := f.do("DELETE", base+"/"+m0.ID.String(), "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("delete missing milestone: %d, want 404", rec.Code)
	}

	// Audit checks (IDs/codes/field names only, no title/description text).
	for _, action := range []string{"project.milestone_created", "project.milestone_updated", "project.milestone_reordered", "project.milestone_deleted"} {
		entries := f.audits(t, action)
		if len(entries) == 0 {
			t.Errorf("expected audit entries for %s", action)
		}
		for _, meta := range entries {
			if strings.Contains(meta, "Architecture") || strings.Contains(meta, "Line 1") {
				t.Errorf("%s leaked free text in audit meta: %s", action, meta)
			}
		}
	}

	// Deleting the project cascades milestones.
	if rec := f.do("DELETE", "/app/projects/"+p.ID.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("delete project: %d %s", rec.Code, rec.Body)
	}
	var remaining int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM project_milestones WHERE project_id = $1`, p.ID).Scan(&remaining); err != nil || remaining != 0 {
		t.Errorf("expected 0 milestones after project delete, got %d (err=%v)", remaining, err)
	}
}

func TestMilestoneLimit(t *testing.T) {
	f := newFixture(t)
	w := f.world
	p := f.create(t, w.ProfA, `{"title":"Cap 100","kind":"project"}`)

	// Seed 99 milestones directly, then add #100 via API, then #101 fails with 409 milestone_limit.
	if _, err := f.owner.Exec(context.Background(), `
		INSERT INTO project_milestones (id, org_id, project_id, title, position, created_by)
		SELECT gen_random_uuid(), $1, $2, 'M ' || g, g - 1, $3
		FROM generate_series(1, 99) g`, w.A.Org.ID, p.ID, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}

	base := "/app/projects/" + p.ID.String() + "/milestones"
	rec := f.do("POST", base, `{"title":"M 100"}`, w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("100th milestone: %d %s", rec.Code, rec.Body)
	}
	m100 := decode[milestoneResp](t, rec).Milestone
	if m100.Position != 99 {
		t.Errorf("100th position = %d, want 99", m100.Position)
	}

	rec = f.do("POST", base, `{"title":"M 101"}`, w.ProfA)
	if rec.Code != http.StatusConflict || errCode(rec) != "milestone_limit" {
		t.Fatalf("101st milestone: %d %s, want 409 milestone_limit", rec.Code, rec.Body)
	}

	// Deleting one frees a slot.
	if rec := f.do("DELETE", base+"/"+m100.ID.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("delete 100th: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", base, `{"title":"Replacement"}`, w.ProfA); rec.Code != http.StatusCreated {
		t.Fatalf("replacement after delete: %d %s", rec.Code, rec.Body)
	}
	list := decode[milestonesResp](t, f.do("GET", base, "", w.ProfA)).Milestones
	if len(list) != projects.MaxMilestones {
		t.Errorf("got %d milestones, want %d", len(list), projects.MaxMilestones)
	}
}

func TestMilestoneNotificationsAndStudentFlow(t *testing.T) {
	f := newFixture(t)
	w := f.world

	disabledID, _ := f.student(t, w.A.Org.ID, "Disabled Student", "disabled", "")
	pendingDelID, _ := f.student(t, w.A.Org.ID, "Pending Del Student", "pending_deletion", "")
	teammateID, teammateC := f.student(t, w.A.Org.ID, "Teammate", "active", "")
	unlinkedID, unlinkedC := f.student(t, w.A.Org.ID, "Unlinked", "active", "")
	_ = unlinkedID

	// Create project with w.StudentA and teammate active, plus manually link disabled & pending_deletion students.
	p := f.create(t, w.ProfA, fmt.Sprintf(`{"title":"IoT PFE","kind":"pfe","student_ids":[%q,%q]}`, w.StudentA.ID, teammateID))
	for _, sid := range []uuid.UUID{disabledID, pendingDelID} {
		if _, err := f.owner.Exec(context.Background(), `INSERT INTO project_students (project_id, org_id, account_id) VALUES ($1, $2, $3)`,
			p.ID, w.A.Org.ID, sid); err != nil {
			t.Fatal(err)
		}
	}

	profBase := "/app/projects/" + p.ID.String() + "/milestones"
	meBase := "/app/me/projects/" + p.ID.String() + "/milestones"

	// 1. Create milestone -> notifies active linked students (StudentA, teammate) + emits realtime notification.created.
	m := decode[milestoneResp](t, f.do("POST", profBase, `{"title":"Kickoff","due_at":"2026-12-01T09:00"}`, w.ProfA)).Milestone

	for _, acc := range []uuid.UUID{w.StudentA.ID, teammateID} {
		ps := notifytest.Payloads(t, f.owner, acc, notify.ProjectMilestoneCreated)
		if len(ps) != 1 || notifytest.Told(t, f.owner, acc, notify.ProjectMilestoneCreated) != 1 {
			t.Fatalf("student %s created notifications: payloads=%v told=%d", acc, ps, notifytest.Told(t, f.owner, acc, notify.ProjectMilestoneCreated))
		}
		notifytest.Keys(t, ps[0], "project", "project_title", "milestone", "milestone_title", "due_at")
		if ps[0]["project"] != p.ID.String() || ps[0]["milestone"] != m.ID.String() {
			t.Errorf("unexpected payload: %+v", ps[0])
		}
	}
	for _, acc := range []uuid.UUID{disabledID, pendingDelID, unlinkedID, w.A.Professor.ID} {
		if n := len(notifytest.Payloads(t, f.owner, acc, notify.ProjectMilestoneCreated)); n != 0 {
			t.Errorf("unexpected created notification for %s: %d", acc, n)
		}
	}

	// 2. Title-only edit or identical due_at sends NO due notification.
	if rec := f.do("PATCH", profBase+"/"+m.ID.String(), `{"title":"Kickoff Meeting","due_at":"2026-12-01T09:00"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("title patch: %d %s", rec.Code, rec.Body)
	}
	if n := notifytest.Count(t, f.owner, notify.ProjectMilestoneDue); n != 0 {
		t.Fatalf("title-only edit notified %d rows, want 0", n)
	}

	// 3. Changing due_at notifies active linked students; clearing due_at also notifies.
	if rec := f.do("PATCH", profBase+"/"+m.ID.String(), `{"due_at":"2026-12-03T14:00"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("due_at change: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PATCH", profBase+"/"+m.ID.String(), `{"due_at":null}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("due_at clear: %d %s", rec.Code, rec.Body)
	}
	for _, acc := range []uuid.UUID{w.StudentA.ID, teammateID} {
		ps := notifytest.Payloads(t, f.owner, acc, notify.ProjectMilestoneDue)
		if len(ps) != 2 || notifytest.Told(t, f.owner, acc, notify.ProjectMilestoneDue) != 2 {
			t.Fatalf("student %s due notifications: payloads=%v told=%d", acc, ps, notifytest.Told(t, f.owner, acc, notify.ProjectMilestoneDue))
		}
		notifytest.Keys(t, ps[0], "project", "project_title", "milestone", "milestone_title", "due_at")
		if ps[0]["due_at"] == nil || ps[1]["due_at"] != nil {
			t.Errorf("unexpected due_at payloads: %+v", ps)
		}
	}

	// Bell-only: zero email jobs queued.
	var emailJobs int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM jobs WHERE kind = 'send_email'`).Scan(&emailJobs); err != nil || emailJobs != 0 {
		t.Errorf("expected 0 email jobs, got %d (err=%v)", emailJobs, err)
	}

	// 4. Student reads and status updates.
	studList := decode[milestonesResp](t, f.do("GET", meBase, "", w.StudentAC)).Milestones
	if len(studList) != 1 || studList[0].ID != m.ID {
		t.Fatalf("student milestone list: %+v", studList)
	}

	// Student cannot send unknown fields (like title) or invalid statuses.
	for _, tc := range []struct {
		name, body, code string
	}{
		{"unknown field", `{"status":"done","title":"Hijack"}`, "bad_request"},
		{"invalid status", `{"status":"archived"}`, "invalid_status"},
		{"empty status", `{"status":""}`, "invalid_status"},
	} {
		rec := f.do("PATCH", meBase+"/"+m.ID.String(), tc.body, w.StudentAC)
		if rec.Code != http.StatusBadRequest || errCode(rec) != tc.code {
			t.Errorf("student %s: %d %s, want 400 %s", tc.name, rec.Code, rec.Body, tc.code)
		}
	}

	// Student updates status -> in_progress -> done -> todo.
	mInProg := decode[milestoneResp](t, f.do("PATCH", meBase+"/"+m.ID.String(), `{"status":"in_progress"}`, w.StudentAC)).Milestone
	if mInProg.Status != "in_progress" || mInProg.CompletedAt != nil {
		t.Fatalf("expected in_progress with nil completed_at: %+v", mInProg)
	}
	mDone := decode[milestoneResp](t, f.do("PATCH", meBase+"/"+m.ID.String(), `{"status":"done"}`, teammateC)).Milestone
	if mDone.Status != "done" || mDone.CompletedAt == nil {
		t.Fatalf("expected done with completed_at: %+v", mDone)
	}
	// No-op status writes nothing.
	statusAudits := len(f.audits(t, "project.milestone_status"))
	if rec := f.do("PATCH", meBase+"/"+m.ID.String(), `{"status":"done"}`, w.StudentAC); rec.Code != http.StatusOK {
		t.Fatalf("student noop: %d %s", rec.Code, rec.Body)
	}
	if len(f.audits(t, "project.milestone_status")) != statusAudits {
		t.Errorf("student no-op wrote audit entry")
	}
	mTodo := decode[milestoneResp](t, f.do("PATCH", meBase+"/"+m.ID.String(), `{"status":"todo"}`, w.StudentAC)).Milestone
	if mTodo.Status != "todo" || mTodo.CompletedAt != nil {
		t.Fatalf("expected todo with cleared completed_at: %+v", mTodo)
	}
	// Verify audit entry meta on project.milestone_status.
	var metaRaw string
	if err := f.owner.QueryRow(context.Background(), `SELECT meta::text FROM audit_log WHERE action = 'project.milestone_status' ORDER BY at DESC, id DESC LIMIT 1`).Scan(&metaRaw); err != nil {
		t.Fatal(err)
	}
	var meta map[string]any
	_ = json.Unmarshal([]byte(metaRaw), &meta)
	if meta["milestone"] != m.ID.String() || meta["from"] != "done" || meta["to"] != "todo" {
		t.Errorf("unexpected status audit meta: %s", metaRaw)
	}
	// Unlinked student gets 404 on both GET and PATCH.
	if rec := f.do("GET", meBase, "", unlinkedC); rec.Code != http.StatusNotFound {
		t.Errorf("unlinked GET: %d", rec.Code)
	}
	if rec := f.do("PATCH", meBase+"/"+m.ID.String(), `{"status":"done"}`, unlinkedC); rec.Code != http.StatusNotFound {
		t.Errorf("unlinked PATCH: %d", rec.Code)
	}
}

func TestMilestoneAccessAndReadOnlyRefusals(t *testing.T) {
	f := newFixture(t)
	w := f.world

	_, otherOrgStudC := f.student(t, w.B.Org.ID, "Other Org Stud", "active", "")
	p := f.create(t, w.ProfA, fmt.Sprintf(`{"title":"Access PFE","kind":"pfe","student_ids":[%q]}`, w.StudentA.ID))
	profBase := "/app/projects/" + p.ID.String() + "/milestones"
	meBase := "/app/me/projects/" + p.ID.String() + "/milestones"
	m := decode[milestoneResp](t, f.do("POST", profBase, `{"title":"M1"}`, w.ProfA)).Milestone

	// Completed project still allows milestone edits by professor and status updates by student.
	if rec := f.do("PATCH", "/app/projects/"+p.ID.String(), `{"state":"completed"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("complete project: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PATCH", meBase+"/"+m.ID.String(), `{"status":"in_progress"}`, w.StudentAC); rec.Code != http.StatusOK {
		t.Fatalf("student update on completed project: %d %s", rec.Code, rec.Body)
	}

	// Archived project refuses all professor and student milestone writes (409 project_archived), reads still work.
	if rec := f.do("PATCH", "/app/projects/"+p.ID.String(), `{"state":"archived"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("archive project: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("GET", profBase, "", w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("prof GET on archived project: %d", rec.Code)
	}
	if rec := f.do("GET", meBase, "", w.StudentAC); rec.Code != http.StatusOK {
		t.Errorf("student GET on archived project: %d", rec.Code)
	}
	for _, tc := range []struct {
		m, p, b string
		c       *http.Cookie
	}{
		{"POST", profBase, `{"title":"M2"}`, w.ProfA},
		{"PATCH", profBase + "/" + m.ID.String(), `{"title":"Edit"}`, w.ProfA},
		{"PUT", profBase + "/reorder", fmt.Sprintf(`{"ids":[%q]}`, m.ID), w.ProfA},
		{"DELETE", profBase + "/" + m.ID.String(), "", w.ProfA},
		{"PATCH", meBase + "/" + m.ID.String(), `{"status":"done"}`, w.StudentAC},
	} {
		rec := f.do(tc.m, tc.p, tc.b, tc.c)
		if rec.Code != http.StatusConflict || errCode(rec) != "project_archived" {
			t.Errorf("archived %s %s: %d %s, want 409 project_archived", tc.m, tc.p, rec.Code, rec.Body)
		}
	}

	// Unarchive, then archive org -> 409 org_archived on both professor and student writes.
	if rec := f.do("PATCH", "/app/projects/"+p.ID.String(), `{"state":"active"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("unarchive: %d %s", rec.Code, rec.Body)
	}
	if _, err := f.owner.Exec(context.Background(), `UPDATE orgs SET archived_at = now() WHERE id = $1`, w.A.Org.ID); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		m, p, b string
		c       *http.Cookie
	}{
		{"POST", profBase, `{"title":"M2"}`, w.ProfA},
		{"PATCH", profBase + "/" + m.ID.String(), `{"title":"Edit"}`, w.ProfA},
		{"PUT", profBase + "/reorder", fmt.Sprintf(`{"ids":[%q]}`, m.ID), w.ProfA},
		{"DELETE", profBase + "/" + m.ID.String(), "", w.ProfA},
		{"PATCH", meBase + "/" + m.ID.String(), `{"status":"done"}`, w.StudentAC},
	} {
		rec := f.do(tc.m, tc.p, tc.b, tc.c)
		if rec.Code != http.StatusConflict || errCode(rec) != "org_archived" {
			t.Errorf("org_archived %s %s: %d %s, want 409 org_archived", tc.m, tc.p, rec.Code, rec.Body)
		}
	}
	if _, err := f.owner.Exec(context.Background(), `UPDATE orgs SET archived_at = NULL WHERE id = $1`, w.A.Org.ID); err != nil {
		t.Fatal(err)
	}

	// Inactive supervisor membership -> student write refused 409 supervisor_inactive.
	if _, err := f.owner.Exec(context.Background(), `UPDATE org_memberships SET status = 'disabled' WHERE org_id = $1 AND professor_id = $2`, w.A.Org.ID, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("PATCH", meBase+"/"+m.ID.String(), `{"status":"done"}`, w.StudentAC); rec.Code != http.StatusConflict || errCode(rec) != "supervisor_inactive" {
		t.Errorf("inactive supervisor student write: %d %s, want 409 supervisor_inactive", rec.Code, rec.Body)
	}
	if _, err := f.owner.Exec(context.Background(), `UPDATE org_memberships SET status = 'active' WHERE org_id = $1 AND professor_id = $2`, w.A.Org.ID, w.A.Professor.ID); err != nil {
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
		{"POST", profBase, `{"title":"x"}`, w.ProfB},
		{"PATCH", profBase + "/" + m.ID.String(), `{"title":"x"}`, w.ProfB},
		{"PUT", profBase + "/reorder", fmt.Sprintf(`{"ids":[%q]}`, m.ID), w.ProfB},
		{"DELETE", profBase + "/" + m.ID.String(), "", w.ProfB},
		{"GET", meBase, "", otherOrgStudC},
		{"PATCH", meBase + "/" + m.ID.String(), `{"status":"done"}`, otherOrgStudC},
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
	if rec := f.do("POST", profBase, `{"title":"x"}`, w.ProfB); rec.Code != http.StatusNotFound {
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
		{"PATCH", meBase + "/" + m.ID.String(), `{"status":"done"}`, w.ProfA},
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
		{"POST", profBase, `{"title":"x"}`},
		{"PATCH", profBase + "/" + m.ID.String(), `{"title":"x"}`},
		{"PUT", profBase + "/reorder", fmt.Sprintf(`{"ids":[%q]}`, m.ID)},
		{"DELETE", profBase + "/" + m.ID.String(), ""},
	} {
		rec := f.do(tc.m, tc.p, tc.b, w.ImpersonatingA)
		if rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeReadOnlyImpersonation {
			t.Errorf("impersonation %s %s: %d %s", tc.m, tc.p, rec.Code, rec.Body)
		}
	}

	// Cross-project milestone IDOR (P1's milestone ID on P2's URLs -> 404).
	p2 := f.create(t, w.ProfA, fmt.Sprintf(`{"title":"Other PFE","kind":"pfe","student_ids":[%q]}`, w.StudentA.ID))
	p2ProfBase := "/app/projects/" + p2.ID.String() + "/milestones"
	p2MeBase := "/app/me/projects/" + p2.ID.String() + "/milestones"
	for _, tc := range []struct {
		m, p, b string
		c       *http.Cookie
	}{
		{"PATCH", p2ProfBase + "/" + m.ID.String(), `{"title":"x"}`, w.ProfA},
		{"DELETE", p2ProfBase + "/" + m.ID.String(), "", w.ProfA},
		{"PATCH", p2MeBase + "/" + m.ID.String(), `{"status":"done"}`, w.StudentAC},
	} {
		if rec := f.do(tc.m, tc.p, tc.b, tc.c); rec.Code != http.StatusNotFound {
			t.Errorf("cross-project IDOR %s %s: %d %s", tc.m, tc.p, rec.Code, rec.Body)
		}
	}
}
