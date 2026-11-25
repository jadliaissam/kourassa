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
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	"github.com/jadliaissam/kourassa/backend/internal/notify/notifytest"
	"github.com/jadliaissam/kourassa/backend/internal/projects"
)

type feedbackResp struct {
	Feedback projects.ReportFeedback `json:"feedback"`
}

func seedReportForFeedback(t *testing.T, f *fixture, orgID, projectID, submittedBy uuid.UUID, rev int32) uuid.UUID {
	t.Helper()
	rid := db.NewID()
	if _, err := f.owner.Exec(context.Background(), `
		INSERT INTO project_reports (id, org_id, project_id, rev, note_md, submitted_by)
		VALUES ($1, $2, $3, $4, 'Draft', $5)`,
		rid, orgID, projectID, rev, submittedBy); err != nil {
		t.Fatal(err)
	}
	return rid
}

func TestReportFeedbackLifecycleNotificationsAuditAndList(t *testing.T) {
	f := newFixture(t)
	w := f.world

	p := f.create(t, w.ProfA, fmt.Sprintf(`{"title":"PFE Feedback","kind":"pfe","student_ids":[%q]}`, w.StudentA.ID))
	rid1 := seedReportForFeedback(t, f, w.A.Org.ID, p.ID, w.StudentA.ID, 1)
	rid2 := seedReportForFeedback(t, f, w.A.Org.ID, p.ID, w.StudentA.ID, 2)

	// 1. Validation failures.
	res := f.do("POST", fmt.Sprintf("/app/projects/%s/reports/%s/feedback", p.ID, rid1), `{"status":"unknown","comment_md":"hi"}`, w.ProfA)
	if res.Code != http.StatusBadRequest || errCode(res) != "invalid_status" {
		t.Fatalf("bad status: %d %s", res.Code, res.Body.String())
	}

	res = f.do("POST", fmt.Sprintf("/app/projects/%s/reports/%s/feedback", p.ID, rid1), `{"status":"commented","comment_md":"   "}`, w.ProfA)
	if res.Code != http.StatusBadRequest || errCode(res) != "invalid_comment" {
		t.Fatalf("empty comment on commented: %d %s", res.Code, res.Body.String())
	}

	longBody, _ := json.Marshal(map[string]any{"status": "approved", "comment_md": strings.Repeat("a", 10001)})
	res = f.do("POST", fmt.Sprintf("/app/projects/%s/reports/%s/feedback", p.ID, rid1), string(longBody), w.ProfA)
	if res.Code != http.StatusBadRequest || errCode(res) != "invalid_comment" {
		t.Fatalf("long comment: %d %s", res.Code, res.Body.String())
	}

	// 2. Post needs_revision, then approved (with slight time spread so order is deterministic).
	res = f.do("POST", fmt.Sprintf("/app/projects/%s/reports/%s/feedback", p.ID, rid1), `{"status":"needs_revision","comment_md":"  Fix section 2\r\nplease  "}`, w.ProfA)
	if res.Code != http.StatusCreated {
		t.Fatalf("post needs_revision: %d %s", res.Code, res.Body.String())
	}
	fb1 := decode[feedbackResp](t, res).Feedback
	if fb1.Status != "needs_revision" || fb1.CommentMD != "Fix section 2\nplease" || fb1.AuthorName == "" {
		t.Fatalf("unexpected feedback: %+v", fb1)
	}

	// Shift created_at back slightly so next entry is strictly newer.
	if _, err := f.owner.Exec(context.Background(), `UPDATE project_report_feedback SET created_at = $1 WHERE id = $2`,
		time.Now().Add(-2*time.Minute), fb1.ID); err != nil {
		t.Fatal(err)
	}

	res = f.do("POST", fmt.Sprintf("/app/projects/%s/reports/%s/feedback", p.ID, rid1), `{"status":"approved"}`, w.ProfA)
	if res.Code != http.StatusCreated {
		t.Fatalf("post approved: %d %s", res.Code, res.Body.String())
	}
	fb2 := decode[feedbackResp](t, res).Feedback
	if fb2.Status != "approved" || fb2.CommentMD != "" {
		t.Fatalf("unexpected approved feedback: %+v", fb2)
	}

	// 3. Both professor and student GET /reports include feedback newest-first, and empty [] on rid2.
	for _, tc := range []struct {
		name, path string
		cookie     *http.Cookie
	}{
		{"professor", "/app/projects/" + p.ID.String() + "/reports", w.ProfA},
		{"student", "/app/me/projects/" + p.ID.String() + "/reports", w.StudentAC},
	} {
		res = f.do("GET", tc.path, "", tc.cookie)
		if res.Code != http.StatusOK {
			t.Fatalf("%s list reports: %d %s", tc.name, res.Code, res.Body.String())
		}
		list := decode[reportsResp](t, res)
		if len(list.Reports) != 2 {
			t.Fatalf("%s reports len = %d", tc.name, len(list.Reports))
		}
		if list.Reports[0].ID != rid2 || len(list.Reports[0].Feedback) != 0 {
			t.Fatalf("%s rev 2 feedback = %+v", tc.name, list.Reports[0].Feedback)
		}
		if list.Reports[1].ID != rid1 || len(list.Reports[1].Feedback) != 2 {
			t.Fatalf("%s rev 1 feedback len = %d", tc.name, len(list.Reports[1].Feedback))
		}
		if list.Reports[1].Feedback[0].ID != fb2.ID || list.Reports[1].Feedback[1].ID != fb1.ID {
			t.Fatalf("%s feedback order wrong: %+v", tc.name, list.Reports[1].Feedback)
		}
	}

	// 4. Bell notifications + realtime push to linked student, and audit log.
	ps := notifytest.Payloads(t, f.owner, w.StudentA.ID, notify.ProjectReportFeedback)
	if len(ps) != 2 || notifytest.Told(t, f.owner, w.StudentA.ID, notify.ProjectReportFeedback) != 2 {
		t.Fatalf("student notifications: payloads=%v told=%d", ps, notifytest.Told(t, f.owner, w.StudentA.ID, notify.ProjectReportFeedback))
	}
	var audits int
	if err := f.owner.QueryRow(context.Background(),
		`SELECT count(*) FROM audit_log WHERE org_id = $1 AND action = 'project.report_feedback' AND target_id = $2`,
		w.A.Org.ID, p.ID).Scan(&audits); err != nil || audits != 2 {
		t.Fatalf("audit count = %d err=%v", audits, err)
	}

	// 5. Deleting the project cascades to project_report_feedback.
	res = f.do("DELETE", "/app/projects/"+p.ID.String(), "", w.ProfA)
	if res.Code != http.StatusNoContent {
		t.Fatalf("delete project: %d %s", res.Code, res.Body.String())
	}
	var rem int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM project_report_feedback WHERE project_id = $1`, p.ID).Scan(&rem); err != nil || rem != 0 {
		t.Fatalf("feedback remaining after cascade = %d err=%v", rem, err)
	}
}

func TestReportFeedbackLimitAndRefusals(t *testing.T) {
	f := newFixture(t)
	w := f.world

	p1 := f.create(t, w.ProfA, fmt.Sprintf(`{"title":"Proj 1","kind":"pfe","student_ids":[%q]}`, w.StudentA.ID))
	p2 := f.create(t, w.ProfA, `{"title":"Proj 2","kind":"project"}`)
	rid1 := seedReportForFeedback(t, f, w.A.Org.ID, p1.ID, w.StudentA.ID, 1)
	rid2 := seedReportForFeedback(t, f, w.A.Org.ID, p2.ID, w.A.Professor.ID, 1)

	// Cross-project rid -> 404.
	if res := f.do("POST", fmt.Sprintf("/app/projects/%s/reports/%s/feedback", p1.ID, rid2), `{"status":"approved"}`, w.ProfA); res.Code != http.StatusNotFound {
		t.Fatalf("cross-project rid: %d %s", res.Code, res.Body.String())
	}

	// Non-existent rid -> 404.
	if res := f.do("POST", fmt.Sprintf("/app/projects/%s/reports/%s/feedback", p1.ID, uuid.New()), `{"status":"approved"}`, w.ProfA); res.Code != http.StatusNotFound {
		t.Fatalf("missing rid: %d %s", res.Code, res.Body.String())
	}

	// Other org, same-org colleague, student -> 404 / 404 / 403.
	if res := f.do("POST", fmt.Sprintf("/app/projects/%s/reports/%s/feedback", p1.ID, rid1), `{"status":"approved"}`, w.ProfB); res.Code != http.StatusNotFound {
		t.Fatalf("otherOrg: %d %s", res.Code, res.Body.String())
	}
	if _, err := f.owner.Exec(context.Background(), `INSERT INTO org_memberships (org_id, professor_id) VALUES ($1, $2)`, w.A.Org.ID, w.B.Professor.ID); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("POST", "/app/me/active-org", fmt.Sprintf(`{"org_id":%q}`, w.A.Org.ID), w.ProfB); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if res := f.do("POST", fmt.Sprintf("/app/projects/%s/reports/%s/feedback", p1.ID, rid1), `{"status":"approved"}`, w.ProfB); res.Code != http.StatusNotFound {
		t.Fatalf("colleague: %d %s", res.Code, res.Body.String())
	}
	if res := f.do("POST", fmt.Sprintf("/app/projects/%s/reports/%s/feedback", p1.ID, rid1), `{"status":"approved"}`, w.StudentAC); res.Code != http.StatusForbidden {
		t.Fatalf("student on prof route: %d %s", res.Code, res.Body.String())
	}

	// Impersonation -> 403 read_only_impersonation.
	w.EnsureImpersonation(t)
	if res := f.do("POST", fmt.Sprintf("/app/projects/%s/reports/%s/feedback", p1.ID, rid1), `{"status":"approved"}`, w.ImpersonatingA); res.Code != http.StatusForbidden || errCode(res) != authz.CodeReadOnlyImpersonation {
		t.Fatalf("impersonation: %d %s", res.Code, res.Body.String())
	}

	// Cap 50 -> 51st returns 409 feedback_limit.
	for i := 0; i < projects.MaxReportFeedback; i++ {
		if _, err := f.owner.Exec(context.Background(), `
			INSERT INTO project_report_feedback (id, org_id, project_id, report_id, author_id, status, comment_md)
			VALUES ($1, $2, $3, $4, $5, 'commented', 'note')`,
			db.NewID(), w.A.Org.ID, p1.ID, rid1, w.A.Professor.ID); err != nil {
			t.Fatal(err)
		}
	}
	if res := f.do("POST", fmt.Sprintf("/app/projects/%s/reports/%s/feedback", p1.ID, rid1), `{"status":"approved"}`, w.ProfA); res.Code != http.StatusConflict || errCode(res) != "feedback_limit" {
		t.Fatalf("feedback_limit: %d %s", res.Code, res.Body.String())
	}

	// Archived project -> 409 project_archived.
	if res := f.do("PATCH", "/app/projects/"+p1.ID.String(), `{"state":"archived"}`, w.ProfA); res.Code != http.StatusOK {
		t.Fatalf("archive project: %d %s", res.Code, res.Body.String())
	}
	if res := f.do("POST", fmt.Sprintf("/app/projects/%s/reports/%s/feedback", p1.ID, rid1), `{"status":"approved"}`, w.ProfA); res.Code != http.StatusConflict || errCode(res) != "project_archived" {
		t.Fatalf("project_archived: %d %s", res.Code, res.Body.String())
	}

	// Archived org -> 409 org_archived.
	if _, err := f.owner.Exec(context.Background(), `UPDATE orgs SET archived_at = now() WHERE id = $1`, w.A.Org.ID); err != nil {
		t.Fatal(err)
	}
	if res := f.do("POST", fmt.Sprintf("/app/projects/%s/reports/%s/feedback", p2.ID, rid2), `{"status":"approved"}`, w.ProfA); res.Code != http.StatusConflict || errCode(res) != "org_archived" {
		t.Fatalf("org_archived: %d %s", res.Code, res.Body.String())
	}
}
