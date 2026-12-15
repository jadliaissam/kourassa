package classes_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

// TestMemberDeleteCoversEveryReference (M10-T07c1): every foreign key to
// class_members and, transitively, to every table whose rows go with a
// membership, is either ON DELETE CASCADE or handled by
// app_delete_class_member; and every foreign key to files is checked by the
// definer before it deletes a file. A table added later with such a key
// fails here until the delete says what happens to it; a classification
// that no longer matches a key fails too.
func TestMemberDeleteCoversEveryReference(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	const (
		cascade  = "cascade"  // ON DELETE CASCADE from its parent
		deleted  = "deleted"  // deleted by the definer before its parent
		released = "released" // set to NULL by the definer (the row stays)
		setNull  = "set_null" // ON DELETE SET NULL, by the foreign key itself (the row stays, with its parent gone)
	)
	// parent>child.columns (the org and class parts of a composite key aside).
	want := map[string]string{
		"class_members>absence_alerts.member_id":         cascade,
		"class_members>absence_justifications.member_id": deleted,
		"class_members>ai_suggestions.member_id":         cascade,
		"class_members>assessment_extensions.member_id":  cascade,
		"class_members>assignment_extensions.member_id":  cascade,
		"class_members>assignment_feedback.member_id":    deleted,
		"class_members>assignment_submissions.member_id": deleted,
		"class_members>attempts.member_id":               deleted,
		"class_members>attendance_records.member_id":     deleted,
		"class_members>chat_channels.member_id":          cascade,
		"class_members>grade_overrides.member_id":        deleted,
		"class_members>grades.member_id":                 deleted,
		"class_members>item_progress.member_id":          cascade,
		"class_members>lab_extensions.member_id":         cascade,
		"class_members>lab_submissions.member_id":        deleted,
		"class_members>member_groups.member_id":          cascade,
		"class_members>member_notes.member_id":           cascade,
		"class_members>member_badges.member_id":          cascade,
		"class_members>member_flag_snoozes.member_id":    cascade,
		"class_members>student_reminders.member_id":      cascade,
		"class_members>participation_marks.member_id":    deleted,
		"class_members>roster_entries.claimed_by":        released,
		// PR-T01s: a presentation's group, marks and resources (the
		// resources' files by app_delete_class_member).
		"class_members>presentation_assignees.member_id":                      cascade,
		"class_members>presentation_marks.member_id":                          cascade,
		"class_members>presentation_resources.member_id":                      cascade,
		"presentation_assignees>presentation_marks.member_id+presentation_id": cascade,
		// WE-T01: the scans of a written exam copy (their files by
		// app_delete_class_member).
		"class_members>written_exam_copies.member_id": cascade,
		// SV-T01s: a survey's identified responses (their answers with them),
		// respondents and drafts.
		"class_members>survey_responses.member_id":              cascade,
		"class_members>survey_respondents.member_id":            cascade,
		"class_members>survey_drafts.member_id":                 cascade,
		"survey_responses>survey_answers.response_id+survey_id": cascade,
		// Below the membership's records.
		"attendance_records>absence_justifications.member_id+session_id": deleted,
		"attempts>ai_suggestions.attempt_id":                             cascade,
		"attempts>attempt_answers.attempt_id":                            cascade,
		"attempts>attempt_questions.attempt_id":                          cascade,
		"attempt_questions>answer_grades.attempt_id+question_id":         cascade,
		"attempt_questions>attempt_answers.attempt_id+question_id":       cascade,
		"lab_submissions>lab_feedback.submission_id":                     cascade,
		"lab_submissions>lab_revisions.submission_id":                    cascade,
		"lab_revisions>lab_revision_files.revision_id":                   cascade,
		"assignment_submissions>assignment_revisions.submission_id":      cascade,
		"assignment_revisions>assignment_revision_files.revision_id":     cascade,
		"chat_channels>chat_messages.channel_id":                         cascade,
		"chat_channels>chat_reads.channel_id":                            cascade,
		"chat_messages>chat_reports.message_id":                          cascade,
		// Reactions, pins, answers and replies (UX3-T01s): a DM's cascade
		// takes them with its channel and messages; a reply's parent goes in
		// the same cascade (SET NULL, harmless).
		"chat_channels>chat_reactions.channel_id": cascade, "chat_channels>chat_pins.channel_id": cascade,
		"chat_channels>chat_answers.channel_id": cascade, "chat_messages>chat_reactions.message_id": cascade,
		"chat_messages>chat_pins.message_id": cascade, "chat_messages>chat_answers.question_id": cascade,
		"chat_messages>chat_answers.message_id": cascade, "chat_messages>chat_messages.reply_to_id": setNull,

		// PDF annotations (UX9-T04s): with their revision's file.
		"assignment_revision_files>assignment_annotations.file_id+revision_id": cascade, // UX9-T04s

		// Help requests (UX10-T02s): with the membership.
		"class_members>lab_help_requests.member_id": cascade,
	}
	type fk struct{ child, cols, del string }
	refs := func(parent string) []fk {
		rows, err := pool.Query(ctx, `
			SELECT c.conrelid::regclass::text,
			       (SELECT string_agg(a.attname, '+' ORDER BY a.attname) FROM unnest(c.conkey) k
			        JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = k WHERE a.attname NOT IN ('org_id', 'class_id')),
			       c.confdeltype::text
			FROM pg_constraint c WHERE c.contype = 'f' AND c.confrelid = $1::regclass`, parent)
		if err != nil {
			t.Fatal(err)
		}
		out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (fk, error) {
			var x fk
			return x, r.Scan(&x.child, &x.cols, &x.del)
		})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	var src string
	if err := pool.QueryRow(ctx, `SELECT prosrc FROM pg_proc WHERE proname = 'app_delete_class_member'`).Scan(&src); err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	seen := map[string]bool{"class_members": true}
	queue := []string{"class_members"}
	for len(queue) > 0 {
		parent := queue[0]
		queue = queue[1:]
		for _, r := range refs(parent) {
			key := parent + ">" + r.child + "." + r.cols
			found[key] = true
			kind, ok := want[key]
			switch {
			case !ok:
				t.Errorf("%s (ON DELETE %q) references a row that goes with a membership: classify it here and handle it in app_delete_class_member", key, r.del)
				continue
			case kind == cascade && r.del != "c":
				t.Errorf("%s is classified cascade but its ON DELETE is %q", key, r.del)
			case kind == setNull && r.del != "n":
				t.Errorf("%s is classified set_null but its ON DELETE is %q", key, r.del)
			case kind == deleted && !strings.Contains(src, "DELETE FROM "+r.child+" WHERE org_id = p_org AND class_id = p_class AND member_id = p_member"):
				t.Errorf("%s is classified deleted but app_delete_class_member does not delete it", key)
			case kind == released && !strings.Contains(src, "UPDATE "+r.child+" SET "+r.cols+" = NULL"):
				t.Errorf("%s is classified released but app_delete_class_member does not release it", key)
			}
			// Rows that go take their own references with them: follow them
			// (a released row stays, so its references do not matter).
			if kind != released && !seen[r.child] {
				seen[r.child] = true
				queue = append(queue, r.child)
			}
		}
	}
	for key := range want {
		if !found[key] {
			t.Errorf("%s is classified but no longer exists", key)
		}
	}

	// Files: every reference is checked before a file row goes, both when
	// the files are chosen (the preview's count) and when they are deleted.
	var choose string
	if err := pool.QueryRow(ctx, `SELECT prosrc FROM pg_proc WHERE proname = 'app_member_delete_files'`).Scan(&choose); err != nil {
		t.Fatal(err)
	}
	fileRefs := refs("files")
	if len(fileRefs) < 10 {
		t.Fatalf("only %d references to files: the catalog query is broken", len(fileRefs))
	}
	for _, r := range fileRefs {
		if !strings.Contains(src, "FROM "+r.child+" x WHERE x."+r.cols+" = f.id") {
			t.Errorf("files referenced by %s.%s: app_delete_class_member may delete a file it still holds", r.child, r.cols)
		}
		if !strings.Contains(choose, "FROM "+r.child+" x") {
			t.Errorf("files referenced by %s.%s: app_member_delete_files does not look at it", r.child, r.cols)
		}
	}
}

// deleteFixture is a class of professor A with two students; the deleted
// one, "Élodie Martin", holds a participation mark.
type deleteFixture struct {
	fixture
	class         classes.View
	member, other uuid.UUID
	account       uuid.UUID
}

func newDeleteFixture(t *testing.T, f fixture) deleteFixture {
	t.Helper()
	w := f.world
	c := f.create(t, w.ProfA, body("L3", f.course(t, w.ProfA, "Algo"), f.semA, ""))
	d := deleteFixture{fixture: f, class: c, account: uuid.New()}
	f.exec(t, `INSERT INTO accounts (id, kind, org_id, email, display_name, status, email_verified_at) VALUES ($1, 'student', $2, $3, 'Élodie Martin', 'active', now())`,
		d.account, w.A.Org.ID, "elodie-"+c.ID.String()+"@test")
	d.member = f.member(t, w.A.Org.ID, c.ID, d.account)
	d.other = f.members(t, w.A.Org.ID, c.ID, 1)[0]
	for _, m := range []uuid.UUID{d.member, d.other} {
		f.exec(t, `INSERT INTO participation_marks (id, org_id, class_id, member_id, value, created_by) VALUES (gen_random_uuid(), $1, $2, $3, 1, $4)`,
			w.A.Org.ID, c.ID, m, w.A.Professor.ID)
	}
	return d
}

func (f fixture) exec(t *testing.T, q string, args ...any) {
	t.Helper()
	if _, err := f.owner.Exec(context.Background(), q, args...); err != nil {
		t.Fatalf("%v\n%s", err, q)
	}
}

func (d deleteFixture) path(member uuid.UUID) string {
	return "/app/classes/" + d.class.ID.String() + "/members/" + member.String()
}

func (d deleteFixture) reauth(t *testing.T) {
	t.Helper()
	d.exec(t, `UPDATE sessions SET reauthenticated_at = now() WHERE account_id = $1 AND impersonator_id IS NULL`, d.world.A.Professor.ID)
}

func (d deleteFixture) reauthenticated(t *testing.T) bool {
	t.Helper()
	var n int
	if err := d.owner.QueryRow(context.Background(), `SELECT count(*) FROM sessions WHERE account_id = $1 AND impersonator_id IS NULL AND reauthenticated_at IS NOT NULL`,
		d.world.A.Professor.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n > 0
}

func confirmBody(name string) string { return fmt.Sprintf(`{"confirm":%q}`, name) }

// dump hashes every table but the sessions (a request touches them) and
// the accounts' last_seen_at: a refusal must leave it unchanged.
func (f fixture) dump(t *testing.T) map[string]string {
	t.Helper()
	ctx := context.Background()
	rows, err := f.owner.Query(ctx, `SELECT table_name FROM information_schema.tables WHERE table_schema = 'public' AND table_type = 'BASE TABLE' AND table_name NOT IN ('sessions', 'accounts')`)
	if err != nil {
		t.Fatal(err)
	}
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, tb := range tables {
		var h string
		q := fmt.Sprintf(`SELECT coalesce(md5(string_agg(x::text, ',' ORDER BY x::text)), '') FROM %s x`, pgx.Identifier{tb}.Sanitize())
		if err := f.owner.QueryRow(ctx, q).Scan(&h); err != nil {
			t.Fatalf("%s: %v", tb, err)
		}
		out[tb] = h
	}
	var h string
	if err := f.owner.QueryRow(ctx, `SELECT md5(string_agg(concat_ws('|', id, kind, org_id, email, display_name, status), ',' ORDER BY id)) FROM accounts`).Scan(&h); err != nil {
		t.Fatal(err)
	}
	out["accounts"] = h
	return out
}

func changed(a, b map[string]string) []string {
	var out []string
	for k, v := range a {
		if b[k] != v {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// TestMemberDeletePreview: the member, the counts, read_only; a read, so an
// impersonation reads it and an archived class answers read_only.
func TestMemberDeletePreview(t *testing.T) {
	f := newFixture(t)
	d := newDeleteFixture(t, f)
	w := f.world
	rec := f.do("GET", d.path(d.member)+"/deletion-preview", "", w.ProfA)
	p := decode[classes.DeletionPreview](t, rec)
	if rec.Code != http.StatusOK || p.Member.ID != d.member || p.Member.AccountID != d.account || p.Member.DisplayName != "Élodie Martin" ||
		p.Member.Status != "active" || !strings.HasPrefix(p.Member.Email, "elodie-") || p.ReadOnly ||
		p.Counts != (classes.DeletionCounts{Participation: 1}) {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("the preview may be cached")
	}
	w.EnsureImpersonation(t)
	if rec := f.do("GET", d.path(d.member)+"/deletion-preview", "", w.ImpersonatingA); rec.Code != http.StatusOK {
		t.Errorf("impersonation preview: %d", rec.Code)
	}
	d.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, d.class.ID)
	if p := decode[classes.DeletionPreview](t, f.do("GET", d.path(d.member)+"/deletion-preview", "", w.ProfA)); !p.ReadOnly {
		t.Error("an archived class's preview is not read_only")
	}
	for name, path := range map[string]string{
		"unknown member": d.path(uuid.New()), "malformed member": "/app/classes/" + d.class.ID.String() + "/members/x",
	} {
		if rec := f.do("GET", path+"/deletion-preview", "", w.ProfA); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
}

// TestMemberDeleteRefusals: each refusal answers its code in the spec's
// order, writes nothing (a dump of every table is unchanged) and does not
// spend the re-authentication; access through RunIDOR; then the delete
// with the name typed otherwise (case, spaces, NFD) passes.
func TestMemberDeleteRefusals(t *testing.T) {
	f := newFixture(t)
	d := newDeleteFixture(t, f)
	w := f.world
	ctx := context.Background()

	// Another class of the same professor, with a member.
	other := f.create(t, w.ProfA, body("M1", f.course(t, w.ProfA, "BD"), f.semA, ""))
	om := f.members(t, w.A.Org.ID, other.ID, 1)[0]
	archived := f.create(t, w.ProfA, body("Archivée", f.course(t, w.ProfA, "Web"), f.semA, ""))
	am := f.member(t, w.A.Org.ID, archived.ID, d.account)
	d.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, archived.ID)
	archivedPath := "/app/classes/" + archived.ID.String() + "/members/" + am.String()

	cases := []struct {
		name, path, body string
		reauth           bool
		status           int
		code             string
	}{
		{"malformed body", d.path(d.member), `{"confirm":`, true, 400, "invalid_body"},
		{"unknown field", d.path(d.member), `{"confirm":"Élodie Martin","x":1}`, true, 400, "invalid_body"},
		{"another class's member", d.path(om), confirmBody("Student 000"), true, 404, "not_found"},
		{"unknown member", d.path(uuid.New()), confirmBody("Élodie Martin"), true, 404, "not_found"},
		{"archived class, wrong name, no re-authentication", archivedPath, confirmBody("x"), false, 409, "class_read_only"},
		{"wrong name, no re-authentication", d.path(d.member), confirmBody("Élodie Marti"), false, 400, "confirm_mismatch"},
		{"empty name", d.path(d.member), `{}`, true, 400, "confirm_mismatch"},
		{"the other student's name", d.path(d.member), confirmBody("Student 000"), true, 400, "confirm_mismatch"},
		{"no re-authentication", d.path(d.member), confirmBody("Élodie Martin"), false, 403, "reauth_required"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.reauth {
				d.reauth(t)
			} else {
				d.exec(t, `UPDATE sessions SET reauthenticated_at = NULL WHERE account_id = $1`, w.A.Professor.ID)
			}
			before := f.dump(t)
			rec := f.do("POST", c.path+"/delete", c.body, w.ProfA)
			if rec.Code != c.status || errCode(rec) != c.code {
				t.Fatalf("%d %s, want %d %s", rec.Code, rec.Body, c.status, c.code)
			}
			if ch := changed(before, f.dump(t)); len(ch) > 0 {
				t.Errorf("a refusal wrote to %v", ch)
			}
			if c.reauth && !d.reauthenticated(t) {
				t.Error("a refusal spent the re-authentication")
			}
		})
	}
	// A stale re-authentication (older than auth.ReauthWindow) is none.
	d.exec(t, `UPDATE sessions SET reauthenticated_at = now() - $2::interval WHERE account_id = $1 AND impersonator_id IS NULL`,
		w.A.Professor.ID, (auth.ReauthWindow + time.Minute).String())
	if rec := f.do("POST", d.path(d.member)+"/delete", confirmBody("Élodie Martin"), w.ProfA); rec.Code != http.StatusForbidden || errCode(rec) != "reauth_required" {
		t.Errorf("stale re-authentication: %d %s", rec.Code, rec.Body)
	}

	// Another professor, a student and the admin; an impersonation is
	// refused the delete (and reads the preview: TestMemberDeletePreview).
	d.reauth(t)
	idor := []authztest.IDORCase{
		{Name: "preview", Method: "GET", Path: d.path(d.member) + "/deletion-preview", Leak: "Élodie"},
		{Name: "delete", Method: "POST", Path: d.path(d.member) + "/delete", Body: confirmBody("Élodie Martin"), Leak: "Élodie"},
	}
	authztest.RunIDOR(t, f.h, w.ProfB, idor)
	authztest.RunIDOR(t, f.h, w.StudentAC, idor)
	authztest.RunIDOR(t, f.h, w.AdminC, idor)
	for who, c := range map[string]*http.Cookie{"student": w.StudentAC, "admin": w.AdminC} {
		if rec := f.do("POST", d.path(d.member)+"/delete", confirmBody("Élodie Martin"), c); rec.Code != http.StatusForbidden {
			t.Errorf("%s: %d", who, rec.Code)
		}
	}
	w.EnsureImpersonation(t)
	if rec := f.do("POST", d.path(d.member)+"/delete", confirmBody("Élodie Martin"), w.ImpersonatingA); rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeReadOnlyImpersonation {
		t.Errorf("impersonation: %d %s", rec.Code, rec.Body)
	}
	var n int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM class_members WHERE id = $1`, d.member).Scan(&n); err != nil || n != 1 || !d.reauthenticated(t) {
		t.Fatalf("deleted or spent by a refused request: %d %v", n, err)
	}
	if len(f.audits(t, "class.member_deleted")) != 0 {
		t.Error("a refusal was audited")
	}

	// The name typed in capitals, with spaces, decomposed (NFD): it matches.
	rec := f.do("POST", d.path(d.member)+"/delete", confirmBody("  ÉLODIE martin "), w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if got := decode[struct{ Counts classes.DeletionCounts }](t, rec).Counts; got != (classes.DeletionCounts{Participation: 1}) {
		t.Errorf("counts: %+v", got)
	}
	if d.reauthenticated(t) {
		t.Error("the delete did not spend the re-authentication")
	}
	// Again: the member is gone.
	d.reauth(t)
	if rec := f.do("POST", d.path(d.member)+"/delete", confirmBody("Élodie Martin"), w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("again: %d", rec.Code)
	}
	// The account and its membership of the archived class stay.
	if err := f.owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM accounts WHERE id = $1) + (SELECT count(*) FROM class_members WHERE id = $2)`, d.account, am).Scan(&n); err != nil || n != 2 {
		t.Errorf("the account or its other class went: %d %v", n, err)
	}
	if a := f.audits(t, "class.member_deleted"); len(a) != 1 || !strings.Contains(a[0], d.member.String()) || !strings.Contains(a[0], d.account.String()) ||
		!strings.Contains(a[0], `"status": "active"`) || strings.Contains(a[0], "Élodie") {
		t.Errorf("audit: %v", a)
	}
}

// TestMemberDeleteArchivedOrg: an archived organisation makes its classes
// read-only too (the org branch of ReadOnlyReason): the delete answers 409
// class_read_only, writes nothing and does not spend the re-authentication.
func TestMemberDeleteArchivedOrg(t *testing.T) {
	f := newFixture(t)
	d := newDeleteFixture(t, f)
	w := f.world
	d.reauth(t)
	d.exec(t, `UPDATE orgs SET archived_at = now() WHERE id = $1`, w.A.Org.ID)
	before := f.dump(t)
	rec := f.do("POST", d.path(d.member)+"/delete", confirmBody("Élodie Martin"), w.ProfA)
	if rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Fatalf("%d %s, want 409 class_read_only", rec.Code, rec.Body)
	}
	if ch := changed(before, f.dump(t)); len(ch) > 0 {
		t.Errorf("a refusal wrote to %v", ch)
	}
	if !d.reauthenticated(t) {
		t.Error("a refusal spent the re-authentication")
	}
}

// TestMemberDeleteAnyStatus (decision 4): a pending, a removed and a
// rejected membership are deleted, and so is the membership of an account
// pending deletion.
func TestMemberDeleteAnyStatus(t *testing.T) {
	f := newFixture(t)
	d := newDeleteFixture(t, f)
	w := f.world
	ids := make([]uuid.UUID, 4)
	for i := range ids {
		acct := uuid.New()
		d.exec(t, `INSERT INTO accounts (id, kind, org_id, email, display_name, status) VALUES ($1, 'student', $2, $3, $4, 'active')`,
			acct, w.A.Org.ID, acct.String()+"@test", fmt.Sprintf("Status %d", i))
		ids[i] = f.member(t, w.A.Org.ID, d.class.ID, acct)
	}
	for i, st := range []string{"pending", "removed", "rejected"} {
		d.exec(t, `UPDATE class_members SET status = $2 WHERE id = $1`, ids[i], st)
	}
	d.exec(t, `UPDATE accounts SET status = 'pending_deletion', deletion_requested_at = now() WHERE id = (SELECT account_id FROM class_members WHERE id = $1)`, ids[3])
	for i, id := range ids {
		d.reauth(t)
		rec := f.do("POST", d.path(id)+"/delete", confirmBody(fmt.Sprintf("Status %d", i)), w.ProfA)
		if rec.Code != http.StatusOK {
			t.Errorf("member %d: %d %s", i, rec.Code, rec.Body)
		}
	}
	statuses := strings.Join(f.audits(t, "class.member_deleted"), ",")
	for _, st := range []string{"pending", "removed", "rejected", "active"} {
		if !strings.Contains(statuses, `"status": "`+st+`"`) {
			t.Errorf("no deletion audited for a %s member: %s", st, statuses)
		}
	}
}

// TestMemberDeleteRevokesTopicLive (decision 8): the deleted student's open
// socket gets membership.changed {status: deleted}, then a subscribed
// without the class, and the class's events stop reaching it.
func TestMemberDeleteRevokesTopicLive(t *testing.T) {
	owner, api := testdb.NewAPI(t)
	cfg := config.Default()
	cfg.CookieSecure = false
	authn := auth.New(cfg, api)
	hub := realtime.New(api, authn, classes.Topics(api), realtime.Options{})
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, authn)
	reg.Handle("GET /app/ws", authz.Self, hub.Serve)
	srv := httptest.NewServer(mux)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		hub.Listen(ctx, func(ctx context.Context) (*pgx.Conn, error) {
			return pgx.ConnectConfig(ctx, api.Config().ConnConfig.Copy())
		})
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
		sctx, scancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer scancel()
		hub.Shutdown(sctx)
		srv.Close()
	})

	f := newFixtureWith(t, owner, api, authn)
	w := f.world
	c := f.create(t, w.ProfA, body("L3", f.course(t, w.ProfA, "Algo"), f.semA, ""))
	m := f.member(t, w.A.Org.ID, c.ID, w.StudentA.ID)
	topic := classes.ClassTopic(c.ID)
	var name string
	if err := owner.QueryRow(context.Background(), `SELECT display_name FROM accounts WHERE id = $1`, w.StudentA.ID).Scan(&name); err != nil {
		t.Fatal(err)
	}

	ws := dial(t, srv.URL, w.StudentAC)
	if e := readWS(t, ws); e.Type != "subscribed" || !strings.Contains(string(e.Data), topic) {
		t.Fatalf("first %+v %s", e, e.Data)
	}
	f.exec(t, `UPDATE sessions SET reauthenticated_at = now() WHERE account_id = $1 AND impersonator_id IS NULL`, w.A.Professor.ID)
	if rec := f.do("POST", "/app/classes/"+c.ID.String()+"/members/"+m.String()+"/delete", confirmBody(name), w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	e := readWS(t, ws)
	if e.Type != classes.MembershipChanged || !strings.Contains(string(e.Data), `"status":"deleted"`) || !strings.Contains(string(e.Data), c.ID.String()) {
		t.Fatalf("got %+v %s, want %s deleted", e, e.Data, classes.MembershipChanged)
	}
	if e := readWS(t, ws); e.Type != "subscribed" || strings.Contains(string(e.Data), topic) {
		t.Fatalf("after the delete %+v %s", e, e.Data)
	}
	if n := hub.Publish(topic, "test.ping", nil); n != 0 {
		t.Errorf("the class topic still reaches %d connections", n)
	}
	// Nothing on the class topic (decision 8).
	var n int
	if err := owner.QueryRow(context.Background(), `SELECT count(*) FROM events WHERE topic = $1`, topic).Scan(&n); err != nil || n != 0 {
		t.Errorf("class topic events: %d %v", n, err)
	}
	if got := f.audits(t, "class.member_deleted"); !slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, m.String()) }) {
		t.Errorf("audit: %v", got)
	}
}

// TestMemberDeleteEitherNameVersion (N-T03s, docs/plans/NAMES.md decision
// 9): the preview carries alt_name, the version not shown, and the
// confirmation accepts either version, in either interface; another
// student's Arabic name is still a mismatch.
func TestMemberDeleteEitherNameVersion(t *testing.T) {
	f := newFixture(t)
	w := f.world
	const ar = "إلودي مارتان"
	for _, tc := range []struct{ lang, shown, alt, confirm string }{
		{"fr", "Élodie Martin", ar, ar},
		{"ar", ar, "Élodie Martin", " élodie MARTIN "},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			d := newDeleteFixture(t, f)
			d.exec(t, `UPDATE accounts SET display_name_ar = $2 WHERE id = $1`, d.account, ar)
			d.exec(t, `UPDATE accounts SET display_name_ar = 'طالب آخر' WHERE id = (SELECT account_id FROM class_members WHERE id = $1)`, d.other)
			q := "?lang=" + tc.lang
			p := decode[classes.DeletionPreview](t, f.do("GET", d.path(d.member)+"/deletion-preview"+q, "", w.ProfA))
			if p.Member.DisplayName != tc.shown || p.Member.AltName == nil || *p.Member.AltName != tc.alt {
				t.Fatalf("preview member: %+v", p.Member)
			}
			d.reauth(t)
			if rec := f.do("POST", d.path(d.member)+"/delete"+q, confirmBody("طالب آخر"), w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "confirm_mismatch" {
				t.Fatalf("another student's Arabic name: %d %s", rec.Code, rec.Body)
			}
			if rec := f.do("POST", d.path(d.member)+"/delete"+q, confirmBody(tc.confirm), w.ProfA); rec.Code != http.StatusOK {
				t.Fatalf("delete with %q: %d %s", tc.confirm, rec.Code, rec.Body)
			}
		})
	}
	// Without an Arabic name the preview's alt_name is null.
	d := newDeleteFixture(t, f)
	if p := decode[classes.DeletionPreview](t, f.do("GET", d.path(d.member)+"/deletion-preview", "", w.ProfA)); p.Member.AltName != nil {
		t.Errorf("alt_name without an Arabic name: %v", *p.Member.AltName)
	}
}
