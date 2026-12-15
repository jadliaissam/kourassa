package files_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/jobs"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

// TestUnreferencedOrgFiles (M3-T19e acceptance): an org file nothing points
// to, a day old, is deleted with its object (a replaced logo, a roster
// never imported, in either org); a file still in use, a recent upload and
// a professor's course file are kept; audited once each, in the file's org.
func TestUnreferencedOrgFiles(t *testing.T) {
	owner, api := testdb.NewAPI(t)
	w := authztest.NewWorld(t, auth.New(config.Default(), api), owner)
	ctx := context.Background()
	store := files.TestStore(t)
	fs := files.New(api, store, defaults)

	// put stores an object and its row, created age ago.
	put := func(org *uuid.UUID, ownerID uuid.UUID, purpose string, age time.Duration) (uuid.UUID, string) {
		t.Helper()
		id := uuid.New()
		key := "cleanup-test/" + id.String()
		body := []byte("cleanup " + purpose)
		if code := send(t, store.PresignPut(key, int64(len(body)), "text/plain", time.Minute), body); code != http.StatusOK {
			t.Fatalf("put: %d", code)
		}
		kind := "org"
		if org == nil {
			kind = "professor"
		}
		if _, err := owner.Exec(ctx, `INSERT INTO files (id, owner_kind, org_id, owner_id, purpose, object_key, name, mime, size, uploaded_at, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, 'f.txt', 'text/plain', $7, now(), now() - $8::interval)`,
			id, kind, org, ownerID, purpose, key, len(body), age.String()); err != nil {
			t.Fatal(err)
		}
		return id, key
	}
	day := 25 * time.Hour
	a, b := w.A.Org.ID, w.B.Org.ID
	oldLogo, oldLogoKey := put(&a, w.A.Professor.ID, files.PurposeOrgLogo, day)
	logo, logoKey := put(&a, w.A.Professor.ID, files.PurposeOrgLogo, day)
	photo, photoKey := put(&a, w.StudentA.ID, files.PurposeProfilePhoto, day)
	roster, rosterKey := put(&b, w.B.Professor.ID, files.PurposeRoster, day)
	recent, recentKey := put(&a, w.A.Professor.ID, files.PurposeFeedbackScreenshot, time.Hour)
	shot, shotKey := put(&a, w.A.Professor.ID, files.PurposeFeedbackScreenshot, day)
	_, courseKey := put(nil, w.A.Professor.ID, files.PurposeCourseFile, day)
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`UPDATE orgs SET logo_file_id = $2 WHERE id = $1`, []any{a, logo}},
		{`UPDATE accounts SET photo_file_id = $2 WHERE id = $1`, []any{w.StudentA.ID, photo}},
		{`INSERT INTO feedback (id, org_id, account_id, page, app_sha, body, file_id) VALUES (gen_random_uuid(), $1, $2, '/x', 'sha', 'texte', $3)`,
			[]any{a, w.A.Professor.ID, shot}},
	} {
		if _, err := owner.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}

	if err := fs.CleanUnreferenced(ctx); err != nil {
		t.Fatal(err)
	}
	row := func(id uuid.UUID) bool {
		var n int
		_ = owner.QueryRow(ctx, `SELECT count(*) FROM files WHERE id = $1`, id).Scan(&n)
		return n == 1
	}
	if row(oldLogo) || row(roster) {
		t.Error("an unreferenced file is still there")
	}
	if !row(logo) || !row(photo) || !row(shot) || !row(recent) {
		t.Error("a file in use was deleted")
	}
	var audited int
	_ = owner.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'file.removed' AND actor_id IS NULL
		AND ((target_id = $1 AND org_id = $3) OR (target_id = $2 AND org_id = $4))`, oldLogo, roster, a, b).Scan(&audited)
	if audited != 2 {
		t.Errorf("audits: %d", audited)
	}
	// The objects leave the bucket through the queued jobs.
	rows, err := owner.Query(ctx, `DELETE FROM jobs WHERE kind = $1 RETURNING id, payload`, files.KindDeleteObject)
	if err != nil {
		t.Fatal(err)
	}
	var js []jobs.Job
	for rows.Next() {
		var j jobs.Job
		_ = rows.Scan(&j.ID, &j.Payload)
		js = append(js, j)
	}
	rows.Close()
	if len(js) != 2 {
		t.Fatalf("delete jobs: %d", len(js))
	}
	h := files.DeleteObjectHandler(store, api)
	for _, j := range js {
		if err := h(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	for _, k := range []string{oldLogoKey, rosterKey} {
		if _, err := store.Stat(ctx, k); !errors.Is(err, files.ErrNotFound) {
			t.Errorf("object %s still in the bucket: %v", k, err)
		}
	}
	for _, k := range []string{logoKey, photoKey, shotKey, recentKey, courseKey} {
		if _, err := store.Stat(ctx, k); err != nil {
			t.Errorf("kept object %s: %v", k, err)
		}
	}
	// Taken between the listing and the delete: the re-check under the
	// lock keeps it (no key, so no job and no audit).
	late, _ := put(&b, w.B.Professor.ID, files.PurposeOrgLogo, day)
	if _, err := owner.Exec(ctx, `UPDATE orgs SET logo_file_id = $2 WHERE id = $1`, b, late); err != nil {
		t.Fatal(err)
	}
	var key *string
	if err := owner.QueryRow(ctx, `SELECT app_delete_unreferenced_file($1, $2, now())`, late, b).Scan(&key); err != nil || key != nil || !row(late) {
		t.Errorf("a file taken meanwhile: key %v, row %v, %v", key, row(late), err)
	}
	// Every reference to a file is one of those the functions check (six,
	// the lab ones of M4-T01b and M4-T02b, the assignments' of M5-T02a, the
	// chat's of M8-T03a): a
	// new one must be added to them (else its files fail the cleanup hourly).
	var refs string
	if err := owner.QueryRow(ctx, `SELECT string_agg(conrelid::regclass::text || '.' || a.attname, ' ' ORDER BY conrelid::regclass::text || '.' || a.attname)
		FROM pg_constraint c JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = c.conkey[1]
		WHERE c.contype = 'f' AND c.confrelid = 'files'::regclass`).Scan(&refs); err != nil {
		t.Fatal(err)
	}
	if want := "absence_justifications.file_id accounts.photo_file_id assignment_revision_files.file_id chat_messages.file_id classes.banner_file_id classes.logo_file_id course_files.file_id courses.banner_file_id courses.logo_file_id feedback.file_id lab_exercises.file_id lab_files.file_id lab_revision_files.file_id orgs.banner_file_id orgs.logo_file_id phd_yearly_report_files.file_id presentation_resources.file_id project_report_files.file_id roster_imports.file_id written_exam_copies.file_id"; refs != want {
		t.Errorf("file references: %q\nthe cleanup checks: %q (add the new one to 00062's functions)", refs, want)
	}
	// Once: a second run finds nothing more.
	if err := fs.CleanUnreferenced(ctx); err != nil {
		t.Fatal(err)
	}
	var n int
	_ = owner.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind = $1`, files.KindDeleteObject).Scan(&n)
	if n != 0 {
		t.Errorf("a second run queued %d jobs", n)
	}
}
