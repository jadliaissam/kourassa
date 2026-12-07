package presentations_test

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
)

// TestPresentationEdges (PR-T01s): the caps, the closed uploads for a
// student's removal and not for the professor, a pending member, the
// impersonation refusal of the resource uploads, a motif-only change, and
// two concurrent attaches of one file.
func TestPresentationEdges(t *testing.T) {
	f := newFixture(t)
	w := f.w
	org := w.A.Org.ID
	class, memberA := f.class(t)
	base := "/app/classes/" + class.String() + "/presentations"
	me := "/app/me/classes/" + class.String() + "/presentations"
	p := one(t, f.do("POST", base, `{"title":"Caps"}`, w.ProfA), http.StatusCreated)
	pp, mp := base+"/"+p.ID.String(), me+"/"+p.ID.String()
	one(t, f.do("PUT", pp+"/assignees", fmt.Sprintf(`{"member_ids":[%q]}`, memberA), w.ProfA), http.StatusOK)

	// 21 assignees, 21 categories.
	ids := make([]string, 21)
	for i := range ids {
		ids[i] = `"` + uuid.NewString() + `"`
	}
	if rec := f.do("PUT", pp+"/assignees", `{"member_ids":[`+strings.Join(ids, ",")+`]}`, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_assignees" {
		t.Errorf("21 assignees: %d %s", rec.Code, rec.Body)
	}
	cats := make([]string, 21)
	for i := range cats {
		cats[i] = fmt.Sprintf(`{"name":"C%d","max_points":1}`, i)
	}
	if rec := f.do("PUT", pp+"/categories", `{"categories":[`+strings.Join(cats, ",")+`]}`, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_categories" {
		t.Errorf("21 categories: %d %s", rec.Code, rec.Body)
	}

	// A pending member reads nothing.
	pendingAcc, pendingM, pendingC := f.student(t, class, "Pending")
	_ = pendingAcc
	one(t, f.do("PUT", pp+"/assignees", fmt.Sprintf(`{"member_ids":[%q,%q]}`, memberA, pendingM), w.ProfA), http.StatusOK)
	f.exec(t, `UPDATE class_members SET status = 'pending' WHERE id = $1`, pendingM)
	if rec := f.do("GET", mp, "", pendingC); rec.Code != http.StatusNotFound {
		t.Errorf("pending member reads: %d", rec.Code)
	}
	if ps := list(t, f.do("GET", me, "", pendingC)); len(ps) != 0 {
		t.Errorf("pending member's list: %+v", ps)
	}

	// Impersonation: the raw upload handlers refuse it.
	w.EnsureImpersonation(t)
	fileP := f.upload(t, w.ProfA, "p.pdf")
	if rec := f.do("POST", pp+"/resources", fmt.Sprintf(`{"file_id":%q}`, fileP), w.ImpersonatingA); rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeReadOnlyImpersonation {
		t.Errorf("impersonated professor upload: %d %s", rec.Code, rec.Body)
	}
	token := "student-impersonation-" + uuid.NewString()
	f.exec(t, `INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id, impersonator_id, impersonation_reason)
		VALUES (gen_random_uuid(), $1, sha256($2::bytea), now() + interval '1 hour', $3, $4, 'test')`, w.StudentA.ID, token, org, w.Admin.ID)
	impS := &http.Cookie{Name: auth.CookieName, Value: token}
	fileA := f.upload(t, w.StudentAC, "a.pdf")
	if rec := f.do("POST", mp+"/resources", fmt.Sprintf(`{"file_id":%q}`, fileA), impS); rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeReadOnlyImpersonation {
		t.Errorf("impersonated student upload: %d %s", rec.Code, rec.Body)
	}

	// Two concurrent attaches of one file: one 201, one 400 invalid_file_id.
	codes := make([]int, 2)
	errs := make([]string, 2)
	var wg sync.WaitGroup
	for i := range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := f.do("POST", mp+"/resources", fmt.Sprintf(`{"file_id":%q}`, fileA), w.StudentAC)
			codes[i], errs[i] = rec.Code, errCode(rec)
		}()
	}
	wg.Wait()
	if !((codes[0] == http.StatusCreated && codes[1] == http.StatusBadRequest && errs[1] == "invalid_file_id") ||
		(codes[1] == http.StatusCreated && codes[0] == http.StatusBadRequest && errs[0] == "invalid_file_id")) {
		t.Errorf("concurrent attaches: %v %v", codes, errs)
	}
	got := one(t, f.do("GET", mp, "", w.StudentAC), http.StatusOK)
	if len(got.Resources) != 1 {
		t.Fatalf("resources: %+v", got.Resources)
	}
	resA := got.Resources[0].ID

	// Closed uploads: the student may not remove; the professor still uploads.
	one(t, f.do("PUT", pp+"/status", `{"status":"done"}`, w.ProfA), http.StatusOK)
	if rec := f.do("DELETE", mp+"/resources/"+resA.String(), "", w.StudentAC); rec.Code != http.StatusConflict || errCode(rec) != "uploads_closed" {
		t.Errorf("student removal when closed: %d %s", rec.Code, rec.Body)
	}
	if got := one(t, f.do("POST", pp+"/resources", fmt.Sprintf(`{"file_id":%q}`, fileP), w.ProfA), http.StatusCreated); len(got.Resources) != 2 {
		t.Errorf("professor's upload when closed: %+v", got.Resources)
	}

	// A motif-only change keeps the reopening and status_changed_at.
	one(t, f.do("PUT", mp+"/status", `{"status":"excused","motif":"Premier"}`, w.StudentAC), http.StatusOK)
	before := one(t, f.do("PUT", pp+"/uploads", `{"reopened":true}`, w.ProfA), http.StatusOK)
	after := one(t, f.do("PUT", mp+"/status", `{"status":"excused","motif":"Second"}`, w.StudentAC), http.StatusOK)
	if !after.UploadsReopened || !after.UploadsOpen || !after.StatusChangedAt.Equal(before.StatusChangedAt) || after.Motif == nil || *after.Motif != "Second" {
		t.Errorf("motif-only change: before %+v after %+v", before, after)
	}
	if after = one(t, f.do("PUT", pp+"/status", `{"status":"cancelled","motif":"Second"}`, w.ProfA), http.StatusOK); after.UploadsReopened || !after.StatusChangedAt.After(before.StatusChangedAt) {
		t.Errorf("status change: %+v", after)
	}

	// too_many_resources: 20 attached (the two above plus 18 inserted).
	f.exec(t, `WITH fs AS (
			INSERT INTO files (id, owner_kind, org_id, owner_id, purpose, object_key, name, mime, size, ref_count, uploaded_at)
			SELECT x, 'org', $1::uuid, $2::uuid, 'presentation_resource', 'orgs/' || $1::text || '/' || x::text, 'f.pdf', 'application/pdf', 10, 0, now()
			FROM (SELECT gen_random_uuid() AS x FROM generate_series(1, 18)) g RETURNING id)
		INSERT INTO presentation_resources (id, presentation_id, org_id, class_id, file_id) SELECT gen_random_uuid(), $3, $1, $4, fs.id FROM fs`,
		org, w.A.Professor.ID, p.ID, class)
	fileP2 := f.upload(t, w.ProfA, "p2.pdf")
	if rec := f.do("POST", pp+"/resources", fmt.Sprintf(`{"file_id":%q}`, fileP2), w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "too_many_resources" {
		t.Errorf("21st resource: %d %s", rec.Code, rec.Body)
	}

	// too_many_presentations: 200 in the class.
	f.exec(t, `INSERT INTO presentations (id, org_id, class_id, title) SELECT gen_random_uuid(), $1, $2, 'P' || g FROM generate_series(1, 199) g`, org, class)
	if rec := f.do("POST", base, `{"title":"201st"}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "too_many_presentations" {
		t.Errorf("201st presentation: %d %s", rec.Code, rec.Body)
	}
}
