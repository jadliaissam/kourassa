package phd_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	"github.com/jadliaissam/kourassa/backend/internal/notify/notifytest"
	"github.com/jadliaissam/kourassa/backend/internal/phd"
)

func decodeDeliverable(t *testing.T, rec *httptest.ResponseRecorder) phd.Deliverable {
	t.Helper()
	var env struct {
		Deliverable phd.Deliverable `json:"deliverable"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode deliverable: %v (%s)", err, rec.Body.String())
	}
	return env.Deliverable
}

func decodeDeliverables(t *testing.T, rec *httptest.ResponseRecorder) []phd.Deliverable {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("list deliverables: %d %s", rec.Code, rec.Body.String())
	}
	var env struct {
		Deliverables []phd.Deliverable `json:"deliverables"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode deliverables: %v (%s)", err, rec.Body.String())
	}
	return env.Deliverables
}

func TestPhdDeliverablesCRUDValidationAndDeleteRule(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	orgA := f.world.A.Org.ID

	stID, stC := f.student(t, orgA, "Pub Student", "active", "PUB1")
	rec := f.createPhd(t, f.world.ProfA, stID, "Pub Thesis")
	base := "/app/phd/" + rec.ID.String() + "/deliverables"
	meBase := "/app/me/phd/" + rec.ID.String() + "/deliverables"

	if got := decodeDeliverables(t, f.do("GET", base, "", f.world.ProfA)); len(got) != 0 {
		t.Fatalf("expected no deliverables, got %+v", got)
	}

	// Create validation (same rules on both routes).
	for _, tc := range []struct{ name, body, code string }{
		{"missing kind", `{"title":"T"}`, "invalid_kind"},
		{"bad kind", `{"kind":"thesis","title":"T"}`, "invalid_kind"},
		{"missing title", `{"kind":"journal"}`, "invalid_title"},
		{"blank title", `{"kind":"journal","title":"  "}`, "invalid_title"},
		{"long title", fmt.Sprintf(`{"kind":"journal","title":%q}`, strings.Repeat("a", 301)), "invalid_title"},
		{"bidi title", "{\"kind\":\"journal\",\"title\":\"Bad‮T\"}", "invalid_title"},
		{"long venue", fmt.Sprintf(`{"kind":"journal","title":"T","venue":%q}`, strings.Repeat("v", 301)), "invalid_venue"},
		{"control venue", `{"kind":"journal","title":"T","venue":"a\nb"}`, "invalid_venue"},
		{"low year", `{"kind":"journal","title":"T","year":1989}`, "invalid_year"},
		{"high year", `{"kind":"journal","title":"T","year":2101}`, "invalid_year"},
		{"bad status", `{"kind":"journal","title":"T","status":"rejected"}`, "invalid_status"},
		{"null status", `{"kind":"journal","title":"T","status":null}`, "invalid_status"},
		{"javascript url", `{"kind":"journal","title":"T","doi_or_url":"javascript:alert(1)"}`, "invalid_doi_or_url"},
		{"javascript upper", `{"kind":"journal","title":"T","doi_or_url":"JavaScript:alert(1)"}`, "invalid_doi_or_url"},
		{"javascript slashes", `{"kind":"journal","title":"T","doi_or_url":"javascript://%0aalert(1)"}`, "invalid_doi_or_url"},
		{"data url", `{"kind":"journal","title":"T","doi_or_url":"data:text/html,<script>alert(1)</script>"}`, "invalid_doi_or_url"},
		{"vbscript url", `{"kind":"journal","title":"T","doi_or_url":"vbscript:msgbox"}`, "invalid_doi_or_url"},
		{"ftp url", `{"kind":"journal","title":"T","doi_or_url":"ftp://example.org/x"}`, "invalid_doi_or_url"},
		{"relative url", `{"kind":"journal","title":"T","doi_or_url":"/papers/1"}`, "invalid_doi_or_url"},
		{"no host", `{"kind":"journal","title":"T","doi_or_url":"https:///x"}`, "invalid_doi_or_url"},
		{"opaque http", `{"kind":"journal","title":"T","doi_or_url":"http:example.org"}`, "invalid_doi_or_url"},
		{"userinfo", `{"kind":"journal","title":"T","doi_or_url":"https://good.org@evil.example/x"}`, "invalid_doi_or_url"},
		{"space in url", `{"kind":"journal","title":"T","doi_or_url":"https://example.org/a b"}`, "invalid_doi_or_url"},
		{"bad doi", `{"kind":"journal","title":"T","doi_or_url":"10.12/x"}`, "invalid_doi_or_url"},
		{"long url", fmt.Sprintf(`{"kind":"journal","title":"T","doi_or_url":"https://e.org/%s"}`, strings.Repeat("a", 500)), "invalid_doi_or_url"},
		{"long authors", fmt.Sprintf(`{"kind":"journal","title":"T","authors_text":%q}`, strings.Repeat("a", 2001)), "invalid_authors"},
		{"long notes", fmt.Sprintf(`{"kind":"journal","title":"T","notes_md":%q}`, strings.Repeat("n", 10001)), "invalid_notes"},
		{"control notes", `{"kind":"journal","title":"T","notes_md":"bad\u0000"}`, "invalid_notes"},
		{"unknown field", `{"kind":"journal","title":"T","extra":1}`, "bad_request"},
	} {
		assertCode(t, f.do("POST", base, tc.body, f.world.ProfA), http.StatusBadRequest, tc.code)
		assertCode(t, f.do("POST", meBase, tc.body, stC), http.StatusBadRequest, tc.code)
	}

	// Supervisor creates (trimmed, normalized, doi: prefix dropped, default draft).
	r1 := f.do("POST", base, `{"kind":"journal","title":"  Deep Graphs  ","venue":" JMLR ","year":2025,"doi_or_url":"doi:10.1000/xyz.123","authors_text":"A. One, B. Two","notes_md":"  line\r\nnext  "}`, f.world.ProfA)
	assertCode(t, r1, http.StatusCreated, "")
	d1 := decodeDeliverable(t, r1)
	if d1.Title != "Deep Graphs" || d1.Venue != "JMLR" || d1.Year == nil || *d1.Year != 2025 || d1.Status != "draft" ||
		d1.DoiOrURL != "10.1000/xyz.123" || d1.NotesMD != "line\nnext" || d1.CreatedByRole != "supervisor" || d1.Kind != "journal" {
		t.Fatalf("unexpected d1: %+v", d1)
	}
	// Student creates with an https URL and no year.
	r2 := f.do("POST", meBase, `{"kind":"conference","title":"Talk","status":"submitted","doi_or_url":"HTTPS://conf.example.org/p?id=1#x"}`, stC)
	assertCode(t, r2, http.StatusCreated, "")
	d2 := decodeDeliverable(t, r2)
	if d2.CreatedByRole != "student" || d2.Year != nil || d2.Status != "submitted" || d2.DoiOrURL != "HTTPS://conf.example.org/p?id=1#x" {
		t.Fatalf("unexpected d2: %+v", d2)
	}

	// Lists: same content for both parties, unknown year first, then newest year.
	for _, got := range [][]phd.Deliverable{
		decodeDeliverables(t, f.do("GET", base, "", f.world.ProfA)),
		decodeDeliverables(t, f.do("GET", meBase, "", stC)),
	} {
		if len(got) != 2 || got[0].ID != d2.ID || got[1].ID != d1.ID {
			t.Fatalf("unexpected list order: %+v", got)
		}
	}

	// Patch validation.
	for _, tc := range []struct{ body, code string }{
		{`{"kind":null}`, "invalid_kind"},
		{`{"title":null}`, "invalid_title"},
		{`{"status":"retracted"}`, "invalid_status"},
		{`{"year":3000}`, "invalid_year"},
		{`{"doi_or_url":"data:,x"}`, "invalid_doi_or_url"},
	} {
		assertCode(t, f.do("PATCH", base+"/"+d1.ID.String(), tc.body, f.world.ProfA), http.StatusBadRequest, tc.code)
	}

	// Each party may update the other's entries; null clears optional fields.
	rp := f.do("PATCH", meBase+"/"+d1.ID.String(), `{"status":"accepted","venue":null,"year":null,"doi_or_url":""}`, stC)
	assertCode(t, rp, http.StatusOK, "")
	if p := decodeDeliverable(t, rp); p.Status != "accepted" || p.Venue != "" || p.Year != nil || p.DoiOrURL != "" || p.Title != "Deep Graphs" || p.CreatedByRole != "supervisor" {
		t.Fatalf("unexpected patched d1: %+v", p)
	}
	rp2 := f.do("PATCH", base+"/"+d2.ID.String(), `{"title":"Keynote","year":2026}`, f.world.ProfA)
	assertCode(t, rp2, http.StatusOK, "")
	d2b := decodeDeliverable(t, rp2)
	if d2b.Title != "Keynote" || d2b.CreatedByRole != "student" {
		t.Fatalf("unexpected patched d2: %+v", d2b)
	}

	// No-op patch writes nothing.
	audits := len(f.stageAudits(t, orgA, rec.ID, "phd.deliverable_updated"))
	rn := f.do("PATCH", base+"/"+d2.ID.String(), `{"title":"Keynote","year":2026,"kind":"conference"}`, f.world.ProfA)
	assertCode(t, rn, http.StatusOK, "")
	if !decodeDeliverable(t, rn).UpdatedAt.Equal(d2b.UpdatedAt) || len(f.stageAudits(t, orgA, rec.ID, "phd.deliverable_updated")) != audits {
		t.Fatalf("no-op patch wrote")
	}

	// Delete rule: each party deletes only the entries its party added.
	assertCode(t, f.do("DELETE", base+"/"+d2.ID.String(), "", f.world.ProfA), http.StatusForbidden, "not_author")
	assertCode(t, f.do("DELETE", meBase+"/"+d1.ID.String(), "", stC), http.StatusForbidden, "not_author")
	assertCode(t, f.do("DELETE", meBase+"/"+d2.ID.String(), "", stC), http.StatusNoContent, "")
	assertCode(t, f.do("DELETE", meBase+"/"+d2.ID.String(), "", stC), http.StatusNotFound, "not_found")
	assertCode(t, f.do("DELETE", base+"/"+d1.ID.String(), "", f.world.ProfA), http.StatusNoContent, "")
	assertCode(t, f.do("PATCH", base+"/"+d1.ID.String(), `{"title":"Gone"}`, f.world.ProfA), http.StatusNotFound, "not_found")

	// Audit: IDs and codes only.
	for _, action := range []string{"phd.deliverable_created", "phd.deliverable_updated", "phd.deliverable_deleted"} {
		entries := f.stageAudits(t, orgA, rec.ID, action)
		if len(entries) < 2 {
			t.Fatalf("expected 2+ audit entries for %s, got %v", action, entries)
		}
		for _, meta := range entries {
			for _, leak := range []string{"Deep", "Graphs", "JMLR", "Keynote", "Talk", "One", "line", "10.1000", "example"} {
				if strings.Contains(meta, leak) {
					t.Fatalf("%s leaked %q: %s", action, leak, meta)
				}
			}
		}
	}

	// The doi_or_url limit counts characters, as the table CHECK does: 500
	// multibyte characters pass, 501 do not.
	longURL := "https://e.org/" + strings.Repeat("é", 486)
	rl := f.do("POST", base, fmt.Sprintf(`{"kind":"journal","title":"Long","doi_or_url":%q}`, longURL), f.world.ProfA)
	assertCode(t, rl, http.StatusCreated, "")
	if got := decodeDeliverable(t, rl).DoiOrURL; got != longURL {
		t.Fatalf("long url stored as %q", got)
	}
	assertCode(t, f.do("POST", base, fmt.Sprintf(`{"kind":"journal","title":"Long","doi_or_url":%q}`, longURL+"é"), f.world.ProfA), http.StatusBadRequest, "invalid_doi_or_url")
	assertCode(t, f.do("DELETE", base+"/"+decodeDeliverable(t, rl).ID.String(), "", f.world.ProfA), http.StatusNoContent, "")

	// Cap: 100 entries per record.
	if _, err := f.owner.Exec(ctx, `
		INSERT INTO phd_deliverables (id, org_id, phd_id, kind, title, created_by_role)
		SELECT gen_random_uuid(), $1, $2, 'patent', 'P ' || g, 'supervisor' FROM generate_series(1, 99) g`, orgA, rec.ID); err != nil {
		t.Fatal(err)
	}
	r100 := f.do("POST", meBase, `{"kind":"patent","title":"Last"}`, stC)
	assertCode(t, r100, http.StatusCreated, "")
	assertCode(t, f.do("POST", base, `{"kind":"patent","title":"Over"}`, f.world.ProfA), http.StatusConflict, "deliverable_limit")
	assertCode(t, f.do("POST", meBase, `{"kind":"patent","title":"Over"}`, stC), http.StatusConflict, "deliverable_limit")
	if got := decodeDeliverables(t, f.do("GET", base, "", f.world.ProfA)); len(got) != 100 {
		t.Fatalf("list returned %d, want 100", len(got))
	}
	assertCode(t, f.do("DELETE", meBase+"/"+decodeDeliverable(t, r100).ID.String(), "", stC), http.StatusNoContent, "")
	assertCode(t, f.do("POST", base, `{"kind":"patent","title":"Again"}`, f.world.ProfA), http.StatusCreated, "")

	// The DB refuses a dangerous link even past the API.
	if _, err := f.owner.Exec(ctx, `
		INSERT INTO phd_deliverables (id, org_id, phd_id, kind, title, doi_or_url, created_by_role)
		VALUES (gen_random_uuid(), $1, $2, 'journal', 'x', 'javascript:alert(1)', 'student')`, orgA, rec.ID); err == nil {
		t.Fatalf("doi_or_url CHECK accepted a javascript: URL")
	}

	// PhD record delete cascades.
	assertCode(t, f.do("DELETE", "/app/phd/"+rec.ID.String(), "", f.world.ProfA), http.StatusNoContent, "")
	var left int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM phd_deliverables WHERE phd_id = $1`, rec.ID).Scan(&left); err != nil || left != 0 {
		t.Fatalf("deliverables left after record delete: %d (%v)", left, err)
	}
}

func TestPhdDeliverablesAccessNotificationsAndComments(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	orgA := f.world.A.Org.ID

	stID, stC := f.student(t, orgA, "Pub Student", "active", "PA1")
	_, otherStC := f.student(t, orgA, "Other Student", "active", "PA2")
	_, otherOrgStC := f.student(t, f.world.B.Org.ID, "Other Org Student", "active", "PAB")
	co, coC := f.professor(t, orgA, "Co Pub", "active", "active")
	coOff, _ := f.professor(t, orgA, "Co Off", "active", "active")
	_, colleagueC := f.professor(t, orgA, "Colleague", "active", "active")

	rec := f.createPhd(t, f.world.ProfA, stID, "Access Thesis")
	for _, c := range []uuid.UUID{co, coOff} {
		assertCode(t, f.do("POST", "/app/phd/"+rec.ID.String()+"/cosupervisors", fmt.Sprintf(`{"professor_id":%q}`, c), f.world.ProfA), http.StatusCreated, "")
	}
	if _, err := f.owner.Exec(ctx, `UPDATE org_memberships SET status = 'disabled' WHERE org_id = $1 AND professor_id = $2`, orgA, coOff); err != nil {
		t.Fatal(err)
	}
	other := f.createPhd(t, f.world.ProfA, stID, "Other Thesis")
	base := "/app/phd/" + rec.ID.String() + "/deliverables"
	meBase := "/app/me/phd/" + rec.ID.String() + "/deliverables"

	// Student creates: supervisor and active co-supervisor are told, not the student.
	rs := f.do("POST", meBase, `{"kind":"journal","title":"Student Paper"}`, stC)
	assertCode(t, rs, http.StatusCreated, "")
	ds := decodeDeliverable(t, rs)
	for _, acc := range []uuid.UUID{f.world.A.Professor.ID, co} {
		ps := notifytest.Payloads(t, f.owner, acc, notify.PhdDeliverable)
		if len(ps) != 1 || notifytest.Told(t, f.owner, acc, notify.PhdDeliverable) != 1 {
			t.Fatalf("%s: student create notifications %v", acc, ps)
		}
		notifytest.Keys(t, ps[0], "phd", "phd_title", "deliverable", "deliverable_title", "kind", "status", "event")
		if ps[0]["event"] != "created" || ps[0]["deliverable"] != ds.ID.String() || ps[0]["phd"] != rec.ID.String() {
			t.Fatalf("unexpected payload %v", ps[0])
		}
	}
	for _, acc := range []uuid.UUID{stID, coOff} {
		if n := len(notifytest.Payloads(t, f.owner, acc, notify.PhdDeliverable)); n != 0 {
			t.Fatalf("%s told %d times", acc, n)
		}
	}
	// Supervisor creates: student and co-supervisor told.
	rp := f.do("POST", base, `{"kind":"conference","title":"Sup Paper"}`, f.world.ProfA)
	assertCode(t, rp, http.StatusCreated, "")
	dp := decodeDeliverable(t, rp)
	if n := len(notifytest.Payloads(t, f.owner, stID, notify.PhdDeliverable)); n != 1 {
		t.Fatalf("student told %d times, want 1", n)
	}
	if n := notifytest.Count(t, f.owner, notify.PhdDeliverable); n != 4 {
		t.Fatalf("total deliverable notifications %d, want 4", n)
	}
	// Non-status edits and deletes notify nothing; a status change does.
	assertCode(t, f.do("PATCH", base+"/"+ds.ID.String(), `{"title":"Student Paper v2","venue":"ICML"}`, f.world.ProfA), http.StatusOK, "")
	if n := notifytest.Count(t, f.owner, notify.PhdDeliverable); n != 4 {
		t.Fatalf("non-status edit notified: %d", n)
	}
	assertCode(t, f.do("PATCH", meBase+"/"+dp.ID.String(), `{"status":"published"}`, stC), http.StatusOK, "")
	ps := notifytest.Payloads(t, f.owner, f.world.A.Professor.ID, notify.PhdDeliverable)
	if len(ps) != 2 || ps[1]["event"] != "status_changed" || ps[1]["status"] != "published" {
		t.Fatalf("status change payloads %v", ps)
	}
	if n := notifytest.Count(t, f.owner, notify.PhdDeliverable); n != 6 {
		t.Fatalf("total after status change %d, want 6", n)
	}
	var emailJobs int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind = 'send_email'`).Scan(&emailJobs); err != nil || emailJobs != 0 {
		t.Fatalf("email jobs %d (%v)", emailJobs, err)
	}

	// Co-supervisor reads, refused every write before payload validation.
	if got := decodeDeliverables(t, f.do("GET", base, "", coC)); len(got) != 2 {
		t.Fatalf("co-supervisor list %d", len(got))
	}
	assertCode(t, f.do("POST", base, `{"kind":"bad"}`, coC), http.StatusForbidden, "forbidden")
	assertCode(t, f.do("PATCH", base+"/"+ds.ID.String(), `{"status":"bad"}`, coC), http.StatusForbidden, "forbidden")
	assertCode(t, f.do("DELETE", base+"/"+dp.ID.String(), "", coC), http.StatusForbidden, "forbidden")

	// Others: 404 (or 403 for the wrong role).
	assertCode(t, f.do("GET", base, "", colleagueC), http.StatusNotFound, "not_found")
	assertCode(t, f.do("POST", base, `{"kind":"journal","title":"x"}`, colleagueC), http.StatusNotFound, "not_found")
	assertCode(t, f.do("GET", base, "", f.world.ProfB), http.StatusNotFound, "not_found")
	assertCode(t, f.do("GET", meBase, "", otherStC), http.StatusNotFound, "not_found")
	assertCode(t, f.do("POST", meBase, `{"kind":"journal","title":"x"}`, otherStC), http.StatusNotFound, "not_found")
	assertCode(t, f.do("PATCH", meBase+"/"+ds.ID.String(), `{"title":"x"}`, otherStC), http.StatusNotFound, "not_found")
	assertCode(t, f.do("DELETE", meBase+"/"+ds.ID.String(), "", otherStC), http.StatusNotFound, "not_found")
	assertCode(t, f.do("GET", meBase, "", otherOrgStC), http.StatusNotFound, "not_found")
	assertCode(t, f.do("GET", base, "", stC), http.StatusForbidden, "forbidden")
	assertCode(t, f.do("GET", base, "", f.world.AdminC), http.StatusForbidden, "forbidden")
	assertCode(t, f.do("GET", meBase, "", f.world.ProfA), http.StatusForbidden, "forbidden")
	assertCode(t, f.do("POST", meBase, `{"kind":"journal","title":"x"}`, f.world.ProfA), http.StatusForbidden, "forbidden")

	// Cross-record IDOR: an entry is reachable only through its own record.
	otherBase := "/app/phd/" + other.ID.String() + "/deliverables/"
	otherMe := "/app/me/phd/" + other.ID.String() + "/deliverables/"
	assertCode(t, f.do("PATCH", otherBase+ds.ID.String(), `{"title":"Hijack"}`, f.world.ProfA), http.StatusNotFound, "not_found")
	assertCode(t, f.do("DELETE", otherBase+dp.ID.String(), "", f.world.ProfA), http.StatusNotFound, "not_found")
	assertCode(t, f.do("PATCH", otherMe+ds.ID.String(), `{"title":"Hijack"}`, stC), http.StatusNotFound, "not_found")
	assertCode(t, f.do("DELETE", otherMe+ds.ID.String(), "", stC), http.StatusNotFound, "not_found")

	// Publication comments must name a deliverable of the same record.
	cBase := "/app/phd/" + rec.ID.String() + "/comments"
	meC := "/app/me/phd/" + rec.ID.String() + "/comments"
	assertCode(t, f.do("POST", cBase, `{"body_md":"x","target_kind":"publication"}`, coC), http.StatusBadRequest, "invalid_target_id")
	assertCode(t, f.do("POST", cBase, fmt.Sprintf(`{"body_md":"x","target_kind":"publication","target_id":%q}`, uuid.New()), coC), http.StatusBadRequest, "invalid_target_id")
	od := decodeDeliverable(t, f.do("POST", "/app/phd/"+other.ID.String()+"/deliverables", `{"kind":"patent","title":"Other"}`, f.world.ProfA))
	assertCode(t, f.do("POST", meC, fmt.Sprintf(`{"body_md":"x","target_kind":"publication","target_id":%q}`, od.ID), stC), http.StatusBadRequest, "invalid_target_id")
	assertCode(t, f.do("POST", cBase, fmt.Sprintf(`{"body_md":"Nice venue","target_kind":"publication","target_id":%q}`, ds.ID), coC), http.StatusCreated, "")
	assertCode(t, f.do("POST", meC, fmt.Sprintf(`{"body_md":"Thanks","target_kind":"publication","target_id":%q}`, ds.ID), stC), http.StatusCreated, "")

	// Impersonation: reads allowed, writes refused.
	f.world.EnsureImpersonation(t)
	assertCode(t, f.do("GET", base, "", f.world.ImpersonatingA), http.StatusOK, "")
	assertCode(t, f.do("POST", base, `{"kind":"journal","title":"x"}`, f.world.ImpersonatingA), http.StatusForbidden, authz.CodeReadOnlyImpersonation)
	assertCode(t, f.do("PATCH", base+"/"+dp.ID.String(), `{"title":"x"}`, f.world.ImpersonatingA), http.StatusForbidden, authz.CodeReadOnlyImpersonation)
	assertCode(t, f.do("DELETE", base+"/"+dp.ID.String(), "", f.world.ImpersonatingA), http.StatusForbidden, authz.CodeReadOnlyImpersonation)
	impSt := f.impersonateStudent(t, stID, orgA)
	assertCode(t, f.do("GET", meBase, "", impSt), http.StatusOK, "")
	assertCode(t, f.do("POST", meBase, `{"kind":"journal","title":"x"}`, impSt), http.StatusForbidden, authz.CodeReadOnlyImpersonation)
	assertCode(t, f.do("PATCH", meBase+"/"+ds.ID.String(), `{"title":"x"}`, impSt), http.StatusForbidden, authz.CodeReadOnlyImpersonation)
	assertCode(t, f.do("DELETE", meBase+"/"+ds.ID.String(), "", impSt), http.StatusForbidden, authz.CodeReadOnlyImpersonation)

	// Archived record: reads work, writes refused for both parties.
	assertCode(t, f.do("PATCH", "/app/phd/"+rec.ID.String(), `{"state":"archived"}`, f.world.ProfA), http.StatusOK, "")
	assertCode(t, f.do("GET", base, "", f.world.ProfA), http.StatusOK, "")
	assertCode(t, f.do("GET", meBase, "", stC), http.StatusOK, "")
	assertCode(t, f.do("POST", base, `{"kind":"journal","title":"x"}`, f.world.ProfA), http.StatusConflict, "phd_archived")
	assertCode(t, f.do("PATCH", base+"/"+dp.ID.String(), `{"title":"x"}`, f.world.ProfA), http.StatusConflict, "phd_archived")
	assertCode(t, f.do("DELETE", base+"/"+dp.ID.String(), "", f.world.ProfA), http.StatusConflict, "phd_archived")
	assertCode(t, f.do("POST", meBase, `{"kind":"journal","title":"x"}`, stC), http.StatusConflict, "phd_archived")
	assertCode(t, f.do("PATCH", meBase+"/"+ds.ID.String(), `{"title":"x"}`, stC), http.StatusConflict, "phd_archived")
	assertCode(t, f.do("DELETE", meBase+"/"+ds.ID.String(), "", stC), http.StatusConflict, "phd_archived")
	assertCode(t, f.do("PATCH", "/app/phd/"+rec.ID.String(), `{"state":"active"}`, f.world.ProfA), http.StatusOK, "")

	// Archived org.
	if _, err := f.owner.Exec(ctx, `UPDATE orgs SET archived_at = now() WHERE id = $1`, orgA); err != nil {
		t.Fatal(err)
	}
	assertCode(t, f.do("POST", base, `{"kind":"journal","title":"x"}`, f.world.ProfA), http.StatusConflict, "org_archived")
	assertCode(t, f.do("POST", meBase, `{"kind":"journal","title":"x"}`, stC), http.StatusConflict, "org_archived")
	assertCode(t, f.do("PATCH", base+"/"+dp.ID.String(), `{"title":"x"}`, f.world.ProfA), http.StatusConflict, "org_archived")
	assertCode(t, f.do("DELETE", base+"/"+dp.ID.String(), "", f.world.ProfA), http.StatusConflict, "org_archived")
	assertCode(t, f.do("PATCH", meBase+"/"+ds.ID.String(), `{"title":"x"}`, stC), http.StatusConflict, "org_archived")
	assertCode(t, f.do("DELETE", meBase+"/"+ds.ID.String(), "", stC), http.StatusConflict, "org_archived")
	if _, err := f.owner.Exec(ctx, `UPDATE orgs SET archived_at = NULL WHERE id = $1`, orgA); err != nil {
		t.Fatal(err)
	}

	// Inactive supervisor: student writes refused, supervisor gets 404.
	if _, err := f.owner.Exec(ctx, `UPDATE org_memberships SET status = 'disabled' WHERE org_id = $1 AND professor_id = $2`, orgA, f.world.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	assertCode(t, f.do("GET", meBase, "", stC), http.StatusOK, "")
	assertCode(t, f.do("POST", meBase, `{"kind":"journal","title":"x"}`, stC), http.StatusConflict, "supervisor_inactive")
	assertCode(t, f.do("PATCH", meBase+"/"+ds.ID.String(), `{"title":"x"}`, stC), http.StatusConflict, "supervisor_inactive")
	assertCode(t, f.do("DELETE", meBase+"/"+ds.ID.String(), "", stC), http.StatusConflict, "supervisor_inactive")
	assertCode(t, f.do("GET", base, "", f.world.ProfA), http.StatusNotFound, "not_found")
}

func TestPhdDeliverablesStudentMergeAndPurge(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	orgA := f.world.A.Org.ID
	sKeep, sKeepC := f.student(t, orgA, "Keep", "active", "DK")
	sAbsorb, sAbsorbC := f.student(t, orgA, "Absorb", "active", "DA")
	sPurge, sPurgeC := f.student(t, orgA, "Purge", "active", "DP")

	recM := f.createPhd(t, f.world.ProfA, sAbsorb, "Merge Thesis")
	dm := decodeDeliverable(t, f.do("POST", "/app/me/phd/"+recM.ID.String()+"/deliverables", `{"kind":"journal","title":"Absorbed paper"}`, sAbsorbC))
	recP := f.createPhd(t, f.world.ProfA, sPurge, "Purge Thesis")
	dpg := decodeDeliverable(t, f.do("POST", "/app/me/phd/"+recP.ID.String()+"/deliverables", `{"kind":"journal","title":"Purged paper"}`, sPurgeC))

	var res []byte
	if err := f.owner.QueryRow(ctx, `SELECT app_merge_students($1, $2, $3, $4)`, orgA, sKeep, sAbsorb, f.world.Admin.ID).Scan(&res); err != nil {
		t.Fatal(err)
	}
	// The kept student now owns the absorbed student's entries.
	meM := "/app/me/phd/" + recM.ID.String() + "/deliverables"
	if got := decodeDeliverables(t, f.do("GET", meM, "", sKeepC)); len(got) != 1 || got[0].ID != dm.ID {
		t.Fatalf("kept student list %+v", got)
	}
	assertCode(t, f.do("DELETE", meM+"/"+dm.ID.String(), "", sKeepC), http.StatusNoContent, "")

	if _, err := f.owner.Exec(ctx, `UPDATE accounts SET status = 'pending_deletion', deletion_requested_at = now() - interval '8 days' WHERE id = $1`, sPurge); err != nil {
		t.Fatal(err)
	}
	var tomb uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT app_purge_student($1)`, sPurge).Scan(&tomb); err != nil {
		t.Fatal(err)
	}
	// The entry stays on the record (now the tombstone's) and the supervisor still reads it.
	got := decodeDeliverables(t, f.do("GET", "/app/phd/"+recP.ID.String()+"/deliverables", "", f.world.ProfA))
	if len(got) != 1 || got[0].ID != dpg.ID || got[0].CreatedByRole != "student" {
		t.Fatalf("after purge %+v", got)
	}
}
