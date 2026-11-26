package phd_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/phd"
)

type timelinePage struct {
	Events []phd.TimelineEvent `json:"events"`
	Next   string              `json:"next"`
}

func decodeTimeline(t *testing.T, rec *httptest.ResponseRecorder) timelinePage {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("timeline: %d %s", rec.Code, rec.Body.String())
	}
	var p timelinePage
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("decode timeline: %v (%s)", err, rec.Body.String())
	}
	return p
}

// walkTimeline reads every page of path at the given limit.
func (f *fixture) walkTimeline(t *testing.T, path string, lim int, c *http.Cookie) []phd.TimelineEvent {
	t.Helper()
	var all []phd.TimelineEvent
	next := ""
	for range 100 {
		url := fmt.Sprintf("%s?limit=%d", path, lim)
		if next != "" {
			url += "&cursor=" + next
		}
		p := decodeTimeline(t, f.do("GET", url, "", c))
		if len(p.Events) > lim {
			t.Fatalf("page of %d events at limit %d", len(p.Events), lim)
		}
		all = append(all, p.Events...)
		if p.Next == "" {
			return all
		}
		next = p.Next
	}
	t.Fatalf("timeline paging did not end")
	return nil
}

func TestPhdTimeline(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	orgA := f.world.A.Org.ID

	stID, stC := f.student(t, orgA, "Timeline Student", "active", "TL1")
	_, otherStC := f.student(t, orgA, "Other Student", "active", "TL2")
	_, otherOrgStC := f.student(t, f.world.B.Org.ID, "Other Org Student", "active", "TLB")
	co, coC := f.professor(t, orgA, "Timeline Cosup", "active", "active")
	_, colleagueC := f.professor(t, orgA, "Timeline Colleague", "active", "active")

	rec := f.createPhd(t, f.world.ProfA, stID, "Timeline Thesis")
	other := f.createPhd(t, f.world.ProfA, stID, "Other Thesis")
	base := "/app/phd/" + rec.ID.String() + "/timeline"
	meBase := "/app/me/phd/" + rec.ID.String() + "/timeline"
	assertCode(t, f.do("POST", "/app/phd/"+rec.ID.String()+"/cosupervisors", fmt.Sprintf(`{"professor_id":%q}`, co), f.world.ProfA), http.StatusCreated, "")

	// A fresh record has one event.
	p := decodeTimeline(t, f.do("GET", base, "", f.world.ProfA))
	if len(p.Events) != 1 || p.Events[0].Type != "record_created" || p.Events[0].SourceID != rec.ID ||
		p.Events[0].Title != "Timeline Thesis" || p.Events[0].ActorRole != "supervisor" || p.Next != "" {
		t.Fatalf("fresh timeline %+v", p)
	}

	// Stages: one completed (an event), one still to do (none).
	s1 := decodeStage(t, f.do("POST", "/app/phd/"+rec.ID.String()+"/stages", `{"title":"Literature review"}`, f.world.ProfA))
	assertCode(t, f.do("POST", "/app/phd/"+rec.ID.String()+"/stages", `{"title":"Experiments"}`, f.world.ProfA), http.StatusCreated, "")
	assertCode(t, f.do("PATCH", "/app/phd/"+rec.ID.String()+"/stages/"+s1.ID.String(), `{"status":"done"}`, f.world.ProfA), http.StatusOK, "")

	// A yearly report (inserted directly: no file store here), reviewed by the supervisor.
	reportID := db.NewID()
	if _, err := f.owner.Exec(ctx, `
		INSERT INTO phd_yearly_reports (id, org_id, phd_id, year_label, summary_md) VALUES ($1, $2, $3, '2025-2026', 'summary')`,
		reportID, orgA, rec.ID); err != nil {
		t.Fatal(err)
	}
	assertCode(t, f.do("PUT", "/app/phd/"+rec.ID.String()+"/reports/"+reportID.String()+"/review", `{"reviewer_note_md":"Private-looking note"}`, f.world.ProfA), http.StatusOK, "")

	// A student-added deliverable and three comments.
	dl := decodeDeliverable(t, f.do("POST", "/app/me/phd/"+rec.ID.String()+"/deliverables", `{"kind":"conference","title":"ICML paper","status":"accepted"}`, stC))
	long := strings.Repeat("é", 300)
	assertCode(t, f.do("POST", "/app/phd/"+rec.ID.String()+"/comments", fmt.Sprintf(`{"body_md":%q}`, long), f.world.ProfA), http.StatusCreated, "")
	assertCode(t, f.do("POST", "/app/me/phd/"+rec.ID.String()+"/comments", `{"body_md":"Student says hi"}`, stC), http.StatusCreated, "")
	assertCode(t, f.do("POST", "/app/phd/"+rec.ID.String()+"/comments", fmt.Sprintf(`{"body_md":"About the report","target_kind":"report","target_id":%q}`, reportID), coC), http.StatusCreated, "")
	// Noise on another record of the same student.
	assertCode(t, f.do("POST", "/app/phd/"+other.ID.String()+"/comments", `{"body_md":"Other record"}`, f.world.ProfA), http.StatusCreated, "")

	// Pin the times; the stage completion and the deliverable share an instant
	// (the rank breaks the tie: stage_completed first).
	t0 := time.Date(2025, 9, 1, 8, 0, 0, 0, time.UTC)
	at := func(h int) time.Time { return t0.Add(time.Duration(h) * time.Hour) }
	for _, sx := range []struct {
		sql  string
		args []any
	}{
		{`UPDATE phd_records SET created_at = $2 WHERE id = $1`, []any{rec.ID, at(0)}},
		{`UPDATE phd_yearly_reports SET created_at = $2, reviewed_at = $3 WHERE id = $1`, []any{reportID, at(1), at(4)}},
		{`UPDATE phd_stages SET completed_at = $2 WHERE id = $1`, []any{s1.ID, at(3)}},
		{`UPDATE phd_deliverables SET created_at = $2 WHERE id = $1`, []any{dl.ID, at(3)}},
		{`UPDATE phd_comments SET created_at = $2 WHERE phd_id = $1 AND author_id = $3`, []any{rec.ID, at(5), f.world.A.Professor.ID}},
		{`UPDATE phd_comments SET created_at = $2 WHERE phd_id = $1 AND author_id = $3`, []any{rec.ID, at(6), stID}},
		{`UPDATE phd_comments SET created_at = $2 WHERE phd_id = $1 AND author_id = $3`, []any{rec.ID, at(7), co}},
	} {
		if _, err := f.owner.Exec(ctx, sx.sql, sx.args...); err != nil {
			t.Fatal(err)
		}
	}
	var supName string
	if err := f.owner.QueryRow(ctx, `SELECT display_name FROM accounts WHERE id = $1`, f.world.A.Professor.ID).Scan(&supName); err != nil {
		t.Fatal(err)
	}

	full := f.do("GET", base, "", f.world.ProfA)
	if strings.Contains(full.Body.String(), "@") || strings.Contains(full.Body.String(), "Private-looking") || strings.Contains(full.Body.String(), "summary") {
		t.Fatalf("timeline leaks emails or report text: %s", full.Body.String())
	}
	got := decodeTimeline(t, full)
	if got.Next != "" {
		t.Fatalf("unexpected next %q", got.Next)
	}
	wantTypes := []string{"comment_posted", "comment_posted", "comment_posted", "report_reviewed", "stage_completed", "deliverable_added", "report_submitted", "record_created"}
	var types []string
	for _, e := range got.Events {
		types = append(types, e.Type)
	}
	if !slices.Equal(types, wantTypes) {
		t.Fatalf("types %v, want %v", types, wantTypes)
	}
	ev := got.Events
	if ev[0].ActorRole != "cosupervisor" || ev[0].ActorName != "Timeline Cosup" || ev[0].Kind != "report" || ev[0].TargetID == nil || *ev[0].TargetID != reportID ||
		ev[0].Excerpt != "About the report" || !ev[0].At.Equal(at(7)) {
		t.Fatalf("co-supervisor comment %+v", ev[0])
	}
	if ev[1].ActorRole != "student" || ev[1].ActorName != "Timeline Student" || ev[1].Kind != "record" || ev[1].TargetID != nil {
		t.Fatalf("student comment %+v", ev[1])
	}
	if ev[2].ActorRole != "supervisor" || ev[2].ActorName != supName || utf8.RuneCountInString(ev[2].Excerpt) != 280 || !strings.HasPrefix(long, ev[2].Excerpt) {
		t.Fatalf("supervisor comment %+v", ev[2])
	}
	if ev[3].SourceID != reportID || ev[3].Title != "2025-2026" || ev[3].ActorName != supName || ev[3].ActorRole != "supervisor" || !ev[3].At.Equal(at(4)) {
		t.Fatalf("report review %+v", ev[3])
	}
	if ev[4].SourceID != s1.ID || ev[4].Title != "Literature review" || !ev[4].At.Equal(at(3)) {
		t.Fatalf("stage completion %+v", ev[4])
	}
	if ev[5].SourceID != dl.ID || ev[5].Title != "ICML paper" || ev[5].Kind != "conference" || ev[5].Status != "accepted" || ev[5].ActorRole != "student" || !ev[5].At.Equal(at(3)) {
		t.Fatalf("deliverable %+v", ev[5])
	}
	if ev[6].SourceID != reportID || ev[6].Title != "2025-2026" || ev[6].ActorRole != "student" || !ev[6].At.Equal(at(1)) {
		t.Fatalf("report submission %+v", ev[6])
	}
	if ev[7].SourceID != rec.ID || !ev[7].At.Equal(at(0)) {
		t.Fatalf("record creation %+v", ev[7])
	}

	// Same events for the co-supervisor and the student, at every page size
	// (the tie at at(3) straddles the page boundary at limit 5).
	for _, who := range []struct {
		path string
		c    *http.Cookie
	}{{base, f.world.ProfA}, {base, coC}, {meBase, stC}, {meBase, f.impersonateStudent(t, stID, orgA)}} {
		for lim := 1; lim <= len(ev)+1; lim++ {
			if all := f.walkTimeline(t, who.path, lim, who.c); !slices.EqualFunc(all, ev, func(a, b phd.TimelineEvent) bool {
				ja, _ := json.Marshal(a)
				jb, _ := json.Marshal(b)
				return string(ja) == string(jb)
			}) {
				t.Fatalf("%s limit %d: %+v", who.path, lim, all)
			}
		}
	}

	// A stage moved back from done leaves the timeline.
	assertCode(t, f.do("PATCH", "/app/phd/"+rec.ID.String()+"/stages/"+s1.ID.String(), `{"status":"in_progress"}`, f.world.ProfA), http.StatusOK, "")
	if n := len(decodeTimeline(t, f.do("GET", base, "", f.world.ProfA)).Events); n != len(ev)-1 {
		t.Fatalf("after reopening the stage: %d events", n)
	}

	// Parameters.
	for _, q := range []string{"?limit=0", "?limit=51", "?limit=x"} {
		assertCode(t, f.do("GET", base+q, "", f.world.ProfA), http.StatusBadRequest, "bad_limit")
		assertCode(t, f.do("GET", meBase+q, "", stC), http.StatusBadRequest, "bad_limit")
	}
	badRank := base64Cursor(at(3).Format(time.RFC3339Nano) + " 9 " + s1.ID.String())
	for _, c := range []string{"nope!", base64Cursor("x"), badRank, base64Cursor(at(3).Format(time.RFC3339Nano) + " 3 not-a-uuid")} {
		assertCode(t, f.do("GET", base+"?cursor="+c, "", f.world.ProfA), http.StatusBadRequest, "bad_cursor")
		assertCode(t, f.do("GET", meBase+"?cursor="+c, "", stC), http.StatusBadRequest, "bad_cursor")
	}

	// Access: 404 for anyone not linked, 403 for the wrong role.
	assertCode(t, f.do("GET", base, "", colleagueC), http.StatusNotFound, "not_found")
	assertCode(t, f.do("GET", base, "", f.world.ProfB), http.StatusNotFound, "not_found")
	assertCode(t, f.do("GET", meBase, "", otherStC), http.StatusNotFound, "not_found")
	assertCode(t, f.do("GET", meBase, "", otherOrgStC), http.StatusNotFound, "not_found")
	assertCode(t, f.do("GET", "/app/phd/"+uuid.NewString()+"/timeline", "", f.world.ProfA), http.StatusNotFound, "not_found")
	assertCode(t, f.do("GET", "/app/me/phd/"+uuid.NewString()+"/timeline", "", stC), http.StatusNotFound, "not_found")
	assertCode(t, f.do("GET", "/app/phd/not-a-uuid/timeline", "", f.world.ProfA), http.StatusNotFound, "not_found")
	assertCode(t, f.do("GET", base, "", stC), http.StatusForbidden, "forbidden")
	assertCode(t, f.do("GET", base, "", f.world.AdminC), http.StatusForbidden, "forbidden")
	assertCode(t, f.do("GET", meBase, "", f.world.ProfA), http.StatusForbidden, "forbidden")
	assertCode(t, f.do("GET", meBase, "", f.world.AdminC), http.StatusForbidden, "forbidden")
	assertCode(t, f.do("GET", base, "", nil), http.StatusUnauthorized, "")

	// The other record's timeline holds only its own events.
	ot := decodeTimeline(t, f.do("GET", "/app/me/phd/"+other.ID.String()+"/timeline", "", stC))
	if len(ot.Events) != 2 || ot.Events[0].Excerpt != "Other record" || ot.Events[1].SourceID != other.ID {
		t.Fatalf("other record timeline %+v", ot.Events)
	}

	// An unlinked co-supervisor loses access.
	assertCode(t, f.do("DELETE", "/app/phd/"+rec.ID.String()+"/cosupervisors/"+co.String(), "", f.world.ProfA), http.StatusNoContent, "")
	assertCode(t, f.do("GET", base, "", coC), http.StatusNotFound, "not_found")
}

func base64Cursor(s string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(s))
}

func TestPhdTimelineTiesAndReadOnlyAccess(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	orgA := f.world.A.Org.ID

	stID, stC := f.student(t, orgA, "Tie Student", "active", "TT1")
	co, coC := f.professor(t, orgA, "Tie Cosup", "active", "active")
	rec := f.createPhd(t, f.world.ProfA, stID, "Tie Thesis")
	base := "/app/phd/" + rec.ID.String() + "/timeline"
	meBase := "/app/me/phd/" + rec.ID.String() + "/timeline"
	assertCode(t, f.do("POST", "/app/phd/"+rec.ID.String()+"/cosupervisors", fmt.Sprintf(`{"professor_id":%q}`, co), f.world.ProfA), http.StatusCreated, "")

	// Same instant within one type (two comments) and across types (a report
	// review and a deliverable), plus a report submitted at the same instant.
	reportID := db.NewID()
	if _, err := f.owner.Exec(ctx, `
		INSERT INTO phd_yearly_reports (id, org_id, phd_id, year_label, summary_md) VALUES ($1, $2, $3, '2025-2026', 'summary')`,
		reportID, orgA, rec.ID); err != nil {
		t.Fatal(err)
	}
	assertCode(t, f.do("PUT", "/app/phd/"+rec.ID.String()+"/reports/"+reportID.String()+"/review", `{}`, f.world.ProfA), http.StatusOK, "")
	assertCode(t, f.do("POST", "/app/phd/"+rec.ID.String()+"/comments", `{"body_md":"First"}`, f.world.ProfA), http.StatusCreated, "")
	assertCode(t, f.do("POST", "/app/me/phd/"+rec.ID.String()+"/comments", `{"body_md":"Second"}`, stC), http.StatusCreated, "")
	dl := decodeDeliverable(t, f.do("POST", "/app/phd/"+rec.ID.String()+"/deliverables", `{"kind":"journal","title":"Paper"}`, f.world.ProfA))
	tie := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	for _, sx := range []string{
		`UPDATE phd_records SET created_at = $2::timestamptz - interval '1 day' WHERE id = $1`,
		`UPDATE phd_comments SET created_at = $2 WHERE phd_id = $1`,
		`UPDATE phd_yearly_reports SET created_at = $2, reviewed_at = $2 WHERE phd_id = $1`,
		`UPDATE phd_deliverables SET created_at = $2 WHERE phd_id = $1`,
	} {
		if _, err := f.owner.Exec(ctx, sx, rec.ID, tie); err != nil {
			t.Fatal(err)
		}
	}
	var commentIDs []uuid.UUID
	rows, err := f.owner.Query(ctx, `SELECT id FROM phd_comments WHERE phd_id = $1 ORDER BY id DESC`, rec.ID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		commentIDs = append(commentIDs, id)
	}
	rows.Close()
	want := []struct {
		typ string
		id  uuid.UUID
	}{
		{"comment_posted", commentIDs[0]}, {"comment_posted", commentIDs[1]},
		{"report_reviewed", reportID}, {"deliverable_added", dl.ID},
		{"report_submitted", reportID}, {"record_created", rec.ID},
	}
	check := func(label string, evs []phd.TimelineEvent) {
		t.Helper()
		if len(evs) != len(want) {
			t.Fatalf("%s: %d events %+v", label, len(evs), evs)
		}
		for i, w := range want {
			if evs[i].Type != w.typ || evs[i].SourceID != w.id {
				t.Fatalf("%s: event %d = %s %s, want %s %s", label, i, evs[i].Type, evs[i].SourceID, w.typ, w.id)
			}
		}
	}
	full := decodeTimeline(t, f.do("GET", base, "", f.world.ProfA)).Events
	check("full", full)
	for _, lim := range []int{1, 2, 3} {
		check(fmt.Sprintf("prof limit %d", lim), f.walkTimeline(t, base, lim, f.world.ProfA))
		check(fmt.Sprintf("student limit %d", lim), f.walkTimeline(t, meBase, lim, stC))
	}

	// Professor impersonation reads.
	f.world.EnsureImpersonation(t)
	check("impersonating professor", f.walkTimeline(t, base, 1, f.world.ImpersonatingA))

	// Archived record: every reader still reads.
	assertCode(t, f.do("PATCH", "/app/phd/"+rec.ID.String(), `{"state":"archived"}`, f.world.ProfA), http.StatusOK, "")
	for _, c := range []*http.Cookie{f.world.ProfA, coC} {
		check("archived record prof", decodeTimeline(t, f.do("GET", base, "", c)).Events)
	}
	check("archived record student", decodeTimeline(t, f.do("GET", meBase, "", stC)).Events)

	// Archived org: same.
	if _, err := f.owner.Exec(ctx, `UPDATE orgs SET archived_at = now() WHERE id = $1`, orgA); err != nil {
		t.Fatal(err)
	}
	for _, c := range []*http.Cookie{f.world.ProfA, coC} {
		check("archived org prof", decodeTimeline(t, f.do("GET", base, "", c)).Events)
	}
	check("archived org student", decodeTimeline(t, f.do("GET", meBase, "", stC)).Events)
	if _, err := f.owner.Exec(ctx, `UPDATE orgs SET archived_at = NULL WHERE id = $1`, orgA); err != nil {
		t.Fatal(err)
	}

	// A linked co-supervisor whose org membership is disabled gets 404.
	check("co-supervisor before disable", decodeTimeline(t, f.do("GET", base, "", coC)).Events)
	if _, err := f.owner.Exec(ctx, `UPDATE org_memberships SET status = 'disabled' WHERE org_id = $1 AND professor_id = $2`, orgA, co); err != nil {
		t.Fatal(err)
	}
	assertCode(t, f.do("GET", base, "", coC), http.StatusNotFound, "not_found")
}
