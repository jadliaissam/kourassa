package classes_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestMemberDeleteKeepsPhdReportFiles (M13-T03a): a file the deleted member
// sent with an assignment that is also attached to a PhD yearly report is
// never chosen for deletion (app_member_delete_files), and the delete-time
// re-check of app_delete_class_member keeps it even when the choice is
// stale (a link added after the choice; simulated by a stub that chooses it).
func TestMemberDeleteKeepsPhdReportFiles(t *testing.T) {
	f := newFixture(t)
	d := newDeleteFixture(t, f)
	w := f.world
	ctx := context.Background()
	org, class := w.A.Org.ID, d.class.ID

	file, phdID, report := uuid.New(), uuid.New(), uuid.New()
	d.exec(t, `INSERT INTO files (id, owner_kind, org_id, owner_id, purpose, object_key, name, mime, size, ref_count, uploaded_at)
		VALUES ($1::uuid, 'org', $2::uuid, $3::uuid, 'assignment_submission', 'orgs/' || $2::text || '/' || $1::text, 'a.pdf', 'application/pdf', 10, 0, now())`,
		file, org, d.account)
	d.exec(t, `WITH c AS (INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, closes_at) VALUES (gen_random_uuid(), $1, $2, 'manual', 'Devoir', 20, now() + interval '1 day') RETURNING id),
		  a AS (INSERT INTO assignments (assessment_id, org_id, class_id, state) SELECT c.id, $1, $2, 'open' FROM c RETURNING assessment_id),
		  s AS (INSERT INTO assignment_submissions (id, org_id, class_id, assessment_id, member_id, rev, text_md) SELECT gen_random_uuid(), $1, $2, a.assessment_id, $3, 1, 'x' FROM a RETURNING id),
		  r AS (INSERT INTO assignment_revisions (id, org_id, class_id, submission_id, rev, text_md) SELECT gen_random_uuid(), $1, $2, s.id, 1, 'x' FROM s RETURNING id)
		INSERT INTO assignment_revision_files (revision_id, file_id, org_id, class_id, position) SELECT r.id, $4, $1, $2, 0 FROM r`,
		org, class, d.member, file)

	chosen := func(q interface {
		QueryRow(context.Context, string, ...any) pgx.Row
	}) []uuid.UUID {
		t.Helper()
		var ids []uuid.UUID
		if err := q.QueryRow(ctx, `SELECT app_member_delete_files($1, $2, $3, $4)`, org, class, d.member, d.account).Scan(&ids); err != nil {
			t.Fatal(err)
		}
		return ids
	}
	// Control: without the PhD link the file is chosen.
	if ids := chosen(f.owner); !slices.Contains(ids, file) {
		t.Fatalf("control: the member's assignment file is not chosen: %v", ids)
	}

	d.exec(t, `INSERT INTO phd_records (id, org_id, supervisor_id, student_id, title, enrollment_year) VALUES ($1, $2, $3, $4, 'Thesis', 2025)`,
		phdID, org, w.A.Professor.ID, d.account)
	d.exec(t, `INSERT INTO phd_yearly_reports (id, org_id, phd_id, year_label, summary_md) VALUES ($1, $2, $3, '2025-2026', 'progress')`, report, org, phdID)
	d.exec(t, `INSERT INTO phd_yearly_report_files (report_id, file_id, org_id, phd_id, position) VALUES ($1, $2, $3, $4, 0)`, report, file, org, phdID)

	// app_member_delete_files skips a file attached to a PhD report.
	if ids := chosen(f.owner); slices.Contains(ids, file) {
		t.Fatalf("a file attached to a PhD yearly report is chosen for deletion: %v", ids)
	}

	// app_delete_class_member re-checks at delete time: with a stale choice
	// that includes the file, the file and its link stay.
	tx, err := f.owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `CREATE OR REPLACE FUNCTION app_member_delete_files(p_org uuid, p_class uuid, p_member uuid, p_account uuid)
		RETURNS uuid[] LANGUAGE sql STABLE AS $$ SELECT ARRAY['`+file.String()+`'::uuid] $$`); err != nil {
		t.Fatal(err)
	}
	var res json.RawMessage
	if err := tx.QueryRow(ctx, `SELECT app_delete_class_member($1, $2, $3, $4)`, org, class, d.member, w.A.Professor.ID).Scan(&res); err != nil {
		t.Fatalf("member delete with an attached file: %v", err)
	}
	var out struct {
		Error      string   `json:"error"`
		ObjectKeys []string `json:"object_keys"`
	}
	if err := json.Unmarshal(res, &out); err != nil || out.Error != "" || len(out.ObjectKeys) != 0 {
		t.Fatalf("member delete result %s (%v)", res, err)
	}
	var files, links int
	if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM files WHERE id = $1), (SELECT count(*) FROM phd_yearly_report_files WHERE file_id = $1)`, file).Scan(&files, &links); err != nil {
		t.Fatal(err)
	}
	if files != 1 || links != 1 {
		t.Fatalf("after member delete: files=%d links=%d, want 1 and 1", files, links)
	}
}
