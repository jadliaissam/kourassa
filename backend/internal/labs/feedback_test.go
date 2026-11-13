package labs_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/labs"
)

// TestLabFeedback (M4-T05 acceptance): the class's owner marks an answer
// "ok" or "redo" with a short comment, on the revision they read; nobody
// else does (a colleague, another org, a student, the admin, an
// impersonation); an archived class is read only. The student is told by
// exactly one stored event per change, ids and the status only; the same
// mark again writes, audits and sends nothing. A new revision clears the
// mark in the student's view and the grid; feedback after the close works;
// the grid's channel gets lab.feedback_set.
func TestLabFeedback(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	srv := httptest.NewServer(f.h)
	t.Cleanup(srv.Close)
	class, _, _, _ := f.class(t, "LBFDBKAA")
	base := "/app/classes/" + class.String() + "/labs"
	rec := f.do("POST", base, `{"title":"TP","kind":"normal","session_id":null}`, w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	lid := lab(t, rec).ID
	one := base + "/" + lid.String()
	eid := lab(t, f.do("POST", one+"/exercises", `{"title":"Ex 1","body_md":""}`, w.ProfA)).Items[0].ID
	f.do("POST", one+"/open", "", w.ProfA)
	amal, amalID := f.liveMember(t, class, nil)
	badr, badrID := f.liveMember(t, class, nil)
	account := func(member uuid.UUID) uuid.UUID {
		var id uuid.UUID
		if err := f.owner.QueryRow(ctx, `SELECT account_id FROM class_members WHERE id = $1`, member).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	amalAcc, badrAcc := account(amalID), account(badrID)
	mine := "/app/me/classes/" + class.String() + "/labs/" + lid.String()
	put := func(c *http.Cookie, rev int, text string) {
		t.Helper()
		if rec := f.do("PUT", mine+"/exercises/"+eid.String()+"/submission", fmt.Sprintf(`{"rev":%d,"text_md":%q,"file_ids":[]}`, rev, text), c); rec.Code != http.StatusOK {
			t.Fatalf("save: %d %s", rec.Code, rec.Body)
		}
	}
	put(amal, 0, "réponse")
	put(badr, 0, "moi")
	grid := func() map[uuid.UUID]labs.SubmissionSummary {
		t.Helper()
		var g gridList
		_ = json.Unmarshal(f.do("GET", one+"/submissions", "", w.ProfA).Body.Bytes(), &g)
		out := map[uuid.UUID]labs.SubmissionSummary{}
		for _, s := range g.Submissions {
			out[s.MemberID] = s
		}
		return out
	}
	sid := grid()[amalID].ID
	path := one + "/submissions/" + sid.String() + "/feedback"
	events := func(acc uuid.UUID) []json.RawMessage {
		t.Helper()
		rows, err := f.owner.Query(ctx, `SELECT payload FROM events WHERE topic = $1 AND type = $2 ORDER BY seq`, "user:"+acc.String(), labs.FeedbackEvent)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []json.RawMessage
		for rows.Next() {
			var p json.RawMessage
			_ = rows.Scan(&p)
			out = append(out, p)
		}
		return out
	}
	feedback := func(rec *httptest.ResponseRecorder) *labs.Feedback {
		t.Helper()
		var v struct{ Feedback *labs.Feedback }
		if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		return v.Feedback
	}
	studentView := func() *labs.Feedback {
		t.Helper()
		var v struct{ Lab labs.MyLab }
		_ = json.Unmarshal(f.do("GET", mine, "", amal).Body.Bytes(), &v)
		if len(v.Lab.Exercises) != 1 || v.Lab.Exercises[0].Answer == nil {
			t.Fatalf("student view: %+v", v.Lab)
		}
		return v.Lab.Exercises[0].Answer.Feedback
	}

	// The owner's grid watches its channel.
	prof := f.socket(t, srv, w.ProfA)
	if code := prof.send(labs.GridWatch, map[string]any{"lab_id": lid}); code != "" {
		t.Fatal(code)
	}

	// OK on revision 1.
	rec = f.do("PUT", path, `{"status":"ok","comment":"","rev":1}`, w.ProfA)
	if fb := feedback(rec); rec.Code != http.StatusOK || fb == nil || fb.Status != labs.FeedbackOK || fb.Rev != 1 || fb.Cleared {
		t.Fatalf("ok: %d %s", rec.Code, rec.Body)
	}
	if n := f.audits(t, "lab.feedback"); n != 1 {
		t.Errorf("audits: %d", n)
	}
	ev := events(amalAcc)
	if len(ev) != 1 {
		t.Fatalf("events: %d", len(ev))
	}
	var payload map[string]any
	_ = json.Unmarshal(ev[0], &payload)
	if got := slices.Sorted(maps.Keys(payload)); !slices.Equal(got, []string{"class_id", "exercise_id", "lab_id", "status", "submission_id"}) ||
		payload["status"] != "ok" || payload["submission_id"] != sid.String() || payload["lab_id"] != lid.String() || payload["exercise_id"] != eid.String() || payload["class_id"] != class.String() {
		t.Errorf("event payload: %s", ev[0])
	}
	m := prof.pushed()
	var push labs.FeedbackPush
	_ = json.Unmarshal(m.Data, &push)
	if m.Type != labs.FeedbackSet || m.Topic != labs.Topic(lid) || push.SubmissionID != sid || push.MemberID != amalID || push.Status != labs.FeedbackOK || push.Rev != 1 {
		t.Errorf("grid push: %s %s %s", m.Topic, m.Type, m.Data)
	}
	if got := keys(t, m); !slices.Equal(got, []string{"exercise_id", "lab_id", "member_id", "rev", "status", "submission_id"}) {
		t.Errorf("grid push payload: %v", got)
	}
	// The same again: nothing written, audited or sent.
	if rec := f.do("PUT", path, `{"status":"ok","comment":"  ","rev":1}`, w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("same again: %d %s", rec.Code, rec.Body)
	}
	if n := f.audits(t, "lab.feedback"); n != 1 || len(events(amalAcc)) != 1 {
		t.Errorf("same again: %d audits, %d events", n, len(events(amalAcc)))
	}

	// Redo with a comment of 500 Arabic characters; 501 refused.
	long := strings.Repeat("ع", labs.MaxFeedbackComment)
	if rec := f.do("PUT", path, fmt.Sprintf(`{"status":"redo","comment":%q,"rev":1}`, long+"x"), w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_comment" {
		t.Errorf("too long: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", path, `{"status":"maybe","comment":"","rev":1}`, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_status" {
		t.Errorf("bad status: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", path, `{"status":"redo","comment":"","rev":2}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "submission_changed" {
		t.Errorf("another revision: %d %s", rec.Code, rec.Body)
	}
	rec = f.do("PUT", path, fmt.Sprintf(`{"status":"redo","comment":%q,"rev":1}`, long), w.ProfA)
	if fb := feedback(rec); rec.Code != http.StatusOK || fb == nil || fb.Status != labs.FeedbackRedo || fb.Comment != long {
		t.Fatalf("redo: %d %s", rec.Code, rec.Body)
	}
	if n := f.audits(t, "lab.feedback"); n != 2 || len(events(amalAcc)) != 2 {
		t.Errorf("redo: %d audits, %d events", n, len(events(amalAcc)))
	}
	// The audit holds ids and the status, never the comment.
	var meta string
	_ = f.owner.QueryRow(ctx, `SELECT string_agg(meta::text, ' ') FROM audit_log WHERE action = 'lab.feedback'`).Scan(&meta)
	if strings.Contains(meta, "ع") || !strings.Contains(meta, sid.String()) {
		t.Errorf("audit meta: %s", meta)
	}
	if m := prof.pushed(); m.Type != labs.FeedbackSet {
		t.Errorf("redo pushed: %s", m.Type)
	}

	// Nobody else: a colleague and another org 404, a student and the
	// admin 403, an impersonation of the owner 403.
	body := `{"status":"ok","comment":"","rev":1}`
	for name, c := range map[string]*http.Cookie{"colleague": f.colleague(t), "another org": w.ProfB} {
		for _, method := range []string{"PUT", "DELETE"} {
			if rec := f.do(method, path, body, c); rec.Code != http.StatusNotFound {
				t.Errorf("%s %s: %d", name, method, rec.Code)
			}
		}
	}
	w.EnsureImpersonation(t)
	for name, c := range map[string]*http.Cookie{"student": amal, "admin": w.AdminC, "impersonation": w.ImpersonatingA} {
		for _, method := range []string{"PUT", "DELETE"} {
			if rec := f.do(method, path, body, c); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s: %d", name, method, rec.Code)
			}
		}
	}
	// An unknown submission, another lab's submission under this lab, and
	// another class's lab under this class: 404.
	if rec := f.do("PUT", one+"/submissions/"+uuid.NewString()+"/feedback", body, w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("unknown submission: %d", rec.Code)
	}
	rec = f.do("POST", base, `{"title":"TP B","kind":"normal","session_id":null}`, w.ProfA)
	lidB := lab(t, rec).ID
	oneB := base + "/" + lidB.String()
	eidB := lab(t, f.do("POST", oneB+"/exercises", `{"title":"Ex B","body_md":""}`, w.ProfA)).Items[0].ID
	f.do("POST", oneB+"/open", "", w.ProfA)
	if rec := f.do("PUT", "/app/me/classes/"+class.String()+"/labs/"+lidB.String()+"/exercises/"+eidB.String()+"/submission", `{"rev":0,"text_md":"B","file_ids":[]}`, amal); rec.Code != http.StatusOK {
		t.Fatalf("save B: %d %s", rec.Code, rec.Body)
	}
	var gB gridList
	_ = json.Unmarshal(f.do("GET", oneB+"/submissions", "", w.ProfA).Body.Bytes(), &gB)
	if len(gB.Submissions) != 1 {
		t.Fatalf("lab B: %+v", gB)
	}
	if rec := f.do("PUT", one+"/submissions/"+gB.Submissions[0].ID.String()+"/feedback", body, w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("lab B's submission under lab A: %d", rec.Code)
	}
	other, _, _, _ := f.class(t, "LBFDBKBB")
	rec = f.do("POST", "/app/classes/"+other.String()+"/labs", `{"title":"Ailleurs","kind":"normal","session_id":null}`, w.ProfA)
	otherLab := lab(t, rec).ID
	if rec := f.do("PUT", base+"/"+otherLab.String()+"/submissions/"+sid.String()+"/feedback", body, w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("another class's lab under this class: %d", rec.Code)
	}
	if n := f.audits(t, "lab.feedback"); n != 2 || len(events(badrAcc)) != 0 {
		t.Errorf("refused: %d audits; Badr got %d events", n, len(events(badrAcc)))
	}

	// The student reads the mark and its comment.
	if fb := studentView(); fb == nil || fb.Status != labs.FeedbackRedo || fb.Comment != long || fb.Rev != 1 || fb.Cleared {
		t.Errorf("student view: %+v", fb)
	}
	// Badr sees none of it.
	var bv struct{ Lab labs.MyLab }
	_ = json.Unmarshal(f.do("GET", mine, "", badr).Body.Bytes(), &bv)
	if len(bv.Lab.Exercises) != 1 || bv.Lab.Exercises[0].Answer == nil || bv.Lab.Exercises[0].Answer.Feedback != nil {
		t.Errorf("Badr's view: %+v", bv.Lab)
	}

	// A new revision clears the mark (the student's view and the grid).
	put(amal, 1, "réponse corrigée")
	if fb := studentView(); fb == nil || !fb.Cleared {
		t.Errorf("after a new revision: %+v", fb)
	}
	if g := grid()[amalID]; g.Rev != 2 || g.Feedback == nil || g.Feedback.Rev != 1 || g.Feedback.Status != labs.FeedbackRedo {
		t.Errorf("grid after a new revision: %+v", g)
	}
	if g := grid()[badrID]; g.Feedback != nil {
		t.Errorf("Badr's cell: %+v", g.Feedback)
	}

	// After the close: feedback is normal.
	f.do("POST", one+"/close", "", w.ProfA)
	rec = f.do("PUT", path, `{"status":"ok","comment":"Bien","rev":2}`, w.ProfA)
	if fb := feedback(rec); rec.Code != http.StatusOK || fb == nil || fb.Status != labs.FeedbackOK || fb.Rev != 2 || fb.Cleared {
		t.Fatalf("after the close: %d %s", rec.Code, rec.Body)
	}
	var detail struct{ Submission labs.SubmissionDetail }
	_ = json.Unmarshal(f.do("GET", one+"/submissions/"+sid.String(), "", w.ProfA).Body.Bytes(), &detail)
	if fb := detail.Submission.Feedback; fb == nil || fb.Comment != "Bien" || fb.Rev != 2 {
		t.Errorf("detail: %+v", fb)
	}

	// Removed: told once; removing none changes nothing.
	if fb := feedback(f.do("DELETE", path, "", w.ProfA)); fb != nil {
		t.Errorf("removed: %+v", fb)
	}
	f.do("DELETE", path, "", w.ProfA)
	if n := f.audits(t, "lab.feedback_removed"); n != 1 || len(events(amalAcc)) != 4 {
		t.Errorf("removal: %d audits, %d events", n, len(events(amalAcc)))
	}
	if fb := studentView(); fb != nil {
		t.Errorf("student view after removal: %+v", fb)
	}

	// A comment's tabs and line ends are kept (\r\n and \r become \n);
	// another control character is refused.
	bsid := grid()[badrID].ID
	bpath := one + "/submissions/" + bsid.String() + "/feedback"
	if rec := f.do("PUT", bpath, `{"status":"ok","comment":"a\u0007b","rev":1}`, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_comment_chars" {
		t.Errorf("a control character: %d %s", rec.Code, rec.Body)
	}
	rec = f.do("PUT", bpath, `{"status":"ok","comment":"a\tb\r\nc\rd","rev":1}`, w.ProfA)
	if fb := feedback(rec); rec.Code != http.StatusOK || fb == nil || fb.Comment != "a\tb\nc\nd" {
		t.Errorf("tabs and line ends: %d %s", rec.Code, rec.Body)
	}
	if n := len(events(badrAcc)); n != 1 {
		t.Errorf("Badr told: %d", n)
	}
	// A member no longer active (removed) is not told; the mark is still set.
	f.exec(t, `UPDATE class_members SET status = 'removed' WHERE id = $1`, badrID)
	rec = f.do("PUT", bpath, `{"status":"redo","comment":"","rev":1}`, w.ProfA)
	if fb := feedback(rec); rec.Code != http.StatusOK || fb == nil || fb.Status != labs.FeedbackRedo {
		t.Errorf("a removed member's answer: %d %s", rec.Code, rec.Body)
	}
	if n := len(events(badrAcc)); n != 1 {
		t.Errorf("a removed member told: %d events", n)
	}
	// A deleted student's "former" member (a disabled account): not told.
	f.exec(t, `UPDATE class_members SET status = 'active' WHERE id = $1`, badrID)
	f.exec(t, `UPDATE accounts SET status = 'disabled' WHERE id = $1`, badrAcc)
	f.do("DELETE", bpath, "", w.ProfA)
	if n := len(events(badrAcc)); n != 1 {
		t.Errorf("a disabled account told: %d events", n)
	}

	// An archived class: read only.
	f.exec(t, `UPDATE classes SET archived_at = now(), purge_at = now() + interval '1 year' WHERE id = $1`, class)
	if rec := f.do("PUT", path, `{"status":"ok","comment":"","rev":2}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("archived: %d %s", rec.Code, rec.Body)
	}
	if len(events(amalAcc)) != 4 || len(events(badrAcc)) != 1 {
		t.Errorf("events at the end: %d, Badr %d", len(events(amalAcc)), len(events(badrAcc)))
	}
}
