package attendance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/studentmerge"
)

// TestMemberDelete (M10-T07c1, docs/specs/class-members.md "Deleting a
// student from a class permanently"): a class with two students, the
// deleted one holding a record of every kind (attendance and the
// justification through the services, the rest written as the owner, as
// TestStudentMerge does). The preview's counts are what the delete
// returns; afterwards no uuid column names the member (the audit log
// aside), the files only her records held are gone with a
// files.delete_object job each, a file still referenced elsewhere stays;
// the classmate's records, the account, its profile, its other class and
// that class's records are unchanged; the roster entry is unclaimed; her
// class-channel message is a tombstone; membership.changed and
// class.member_deleted are written; and the admin's merge preview no
// longer reports the class as a conflict.
func TestMemberDelete(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := f.owner.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	count := func(q string, args ...any) int {
		t.Helper()
		var n int
		if err := f.owner.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
		return n
	}

	class, td1, _ := f.class(t, 0, 0)
	otherClass, otherTD, _ := f.class(t, 0, 0)
	aminaC, aminaM := f.namedStudent(t, class, td1, "active", "Amina Delete")
	_, badrM := f.namedStudent(t, class, td1, "active", "Badr")
	amina, badr := f.accountOf(t, aminaM), f.accountOf(t, badrM)
	// Her other class, with a record of its own; her profile.
	otherM := uuid.New()
	exec(`INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'active')`, otherM, w.A.Org.ID, otherClass, amina)
	exec(`INSERT INTO member_groups (member_id, group_id, class_id, org_id, kind) VALUES ($1, $2, $3, $4, 'td')`, otherM, otherTD, otherClass, w.A.Org.ID)
	exec(`INSERT INTO participation_marks (id, org_id, class_id, member_id, value, created_by) VALUES (gen_random_uuid(), $1, $2, $3, 1, $4)`, w.A.Org.ID, otherClass, otherM, w.A.Professor.ID)
	exec(`INSERT INTO student_profiles (account_id, org_id, institutional_id) VALUES ($1, $2, 'DEL123')`, amina, w.A.Org.ID)
	// A duplicate account of hers in the same class: the merge's conflict.
	_, dupM := f.namedStudent(t, class, uuid.Nil, "active", "Amina Bis")
	dup := f.accountOf(t, dupM)

	// Attendance: s1 closed, she is absent and sends a justification; s2
	// she checks in. Badr is present at both.
	s1 := f.start(t, class, fmt.Sprintf(`{"group_id":%q}`, td1))
	if rec := f.do("POST", sessionsPath(class)+"/"+s1.ID.String()+"/close", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("close: %d", rec.Code)
	}
	if rec := f.do("POST", "/app/me/classes/"+class.String()+"/justifications", fmt.Sprintf(`{"session_id":%q,"note":"DEL-JUSTIF"}`, s1.ID), aminaC); rec.Code != http.StatusCreated {
		t.Fatalf("justify: %d %s", rec.Code, rec.Body)
	}
	f.clock.set(f.clock.now().Add(time.Hour))
	s2 := f.start(t, class, fmt.Sprintf(`{"group_id":%q}`, td1))
	if rec := f.checkIn(aminaC, s2.ID, "code", f.code(t, class, s2.ID).Code.Code); rec.Code != http.StatusOK {
		t.Fatalf("check-in: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", sessionsPath(class)+"/"+s2.ID.String()+"/close", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("close s2: %d", rec.Code)
	}

	// Files: the justification's (one reference, as the service takes), a
	// lab answer's, an assignment's, her chat attachment in the class
	// channel, the professor's in her DM; and a lab answer's file also
	// among a lab's materials (it stays).
	justFile, labFile, asgFile, chatFile, dmFile, shared := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO files (id, owner_kind, org_id, owner_id, purpose, object_key, name, mime, size, ref_count, uploaded_at)
		SELECT x.id, 'org', $1, x.owner, x.purpose, 'orgs/del/' || x.id::text, x.name, 'application/pdf', 10, x.refs, now()
		FROM (VALUES ($2::uuid, $8::uuid, 'justification', 'certificat.pdf', 1), ($3, $8, 'lab_submission', 'tp.pdf', 0), ($4, $8, 'assignment_submission', 'devoir.pdf', 0),
		             ($5, $8, 'chat_attachment', 'piece.pdf', 1), ($6, $9, 'chat_attachment', 'prof.pdf', 1), ($7, $8, 'lab_submission', 'commun.pdf', 1)) AS x (id, owner, purpose, name, refs)`,
		w.A.Org.ID, justFile, labFile, asgFile, chatFile, dmFile, shared, amina, w.A.Professor.ID)
	exec(`UPDATE absence_justifications SET file_id = $1 WHERE member_id = $2`, justFile, aminaM)

	// Participation (and Badr's), quizzes and grades (both), an essay grade,
	// an extension; a lab answer with two files, feedback and an extension;
	// an assignment submission with feedback and an extension; progress, a
	// note, an absence alert; a roster entry she claimed.
	exec(`INSERT INTO participation_marks (id, org_id, class_id, member_id, value, tag, created_by) VALUES (gen_random_uuid(), $1, $2, $3, 1, 'answer', $5), (gen_random_uuid(), $1, $2, $4, 1, 'answer', $5)`,
		w.A.Org.ID, class, aminaM, badrM, w.A.Professor.ID)
	qd := seedQuizData(t, f, class, aminaM, "DEL-ANSWER", "Rattrapage")
	seedQuizData(t, f, class, badrM, "Fès", "Oral")
	exec(`INSERT INTO answer_grades (attempt_id, question_id, org_id, class_id, points, comment, graded_by)
		SELECT q.attempt_id, q.question_id, q.org_id, $2, 12, 'Bien', $3 FROM attempt_questions q WHERE q.attempt_id = $1`, qd.attempt, class, w.A.Professor.ID)
	exec(`INSERT INTO assessment_extensions (assessment_id, org_id, class_id, member_id, extension_s, updated_by) VALUES ($1, $2, $3, $4, 600, $5)`, qd.quiz, w.A.Org.ID, class, aminaM, w.A.Professor.ID)
	exec(`WITH l AS (INSERT INTO labs (id, org_id, class_id, kind, title, state) VALUES (gen_random_uuid(), $1, $2, 'normal', 'TP', 'open') RETURNING id),
		  lf AS (INSERT INTO lab_files (lab_id, file_id, org_id, class_id) SELECT l.id, $6, $1, $2 FROM l),
		  x AS (INSERT INTO lab_extensions (lab_id, member_id, org_id, class_id, until, granted_by) SELECT l.id, $3, $1, $2, now() + interval '1 day', $5 FROM l),
		  e AS (INSERT INTO lab_exercises (id, org_id, class_id, lab_id, position, title) SELECT gen_random_uuid(), $1, $2, l.id, 0, 'Ex' FROM l RETURNING id, lab_id),
		  s AS (INSERT INTO lab_submissions (id, org_id, class_id, lab_id, exercise_id, member_id, rev, text_md) SELECT gen_random_uuid(), $1, $2, e.lab_id, e.id, $3, 1, 'DEL-LAB' FROM e RETURNING id),
		  fb AS (INSERT INTO lab_feedback (submission_id, org_id, class_id, status, comment, rev, given_by) SELECT s.id, $1, $2, 'ok', 'Bien', 1, $5 FROM s),
		  r AS (INSERT INTO lab_revisions (id, org_id, class_id, submission_id, rev, text_md) SELECT gen_random_uuid(), $1, $2, s.id, 1, 'DEL-LAB' FROM s RETURNING id)
		INSERT INTO lab_revision_files (revision_id, file_id, org_id, class_id, position) SELECT r.id, x.f, $1, $2, x.p FROM r, (VALUES ($4::uuid, 0), ($6::uuid, 1)) AS x (f, p)`,
		w.A.Org.ID, class, aminaM, labFile, w.A.Professor.ID, shared)
	exec(`WITH c AS (INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, closes_at) VALUES (gen_random_uuid(), $1, $2, 'manual', 'Devoir', 20, now() + interval '1 day') RETURNING id),
		  a AS (INSERT INTO assignments (assessment_id, org_id, class_id, state) SELECT c.id, $1, $2, 'open' FROM c RETURNING assessment_id),
		  x AS (INSERT INTO assignment_extensions (assessment_id, member_id, org_id, class_id, until, granted_by) SELECT a.assessment_id, $3, $1, $2, now() + interval '2 days', $5 FROM a),
		  s AS (INSERT INTO assignment_submissions (id, org_id, class_id, assessment_id, member_id, rev, text_md) SELECT gen_random_uuid(), $1, $2, a.assessment_id, $3, 1, 'DEL-DEVOIR' FROM a RETURNING id),
		  r AS (INSERT INTO assignment_revisions (id, org_id, class_id, submission_id, rev, text_md) SELECT gen_random_uuid(), $1, $2, s.id, 1, 'DEL-DEVOIR' FROM s RETURNING id),
		  fb AS (INSERT INTO assignment_feedback (assessment_id, member_id, org_id, class_id, comment, updated_by) SELECT a.assessment_id, $3, $1, $2, 'Bon travail', $5 FROM a)
		INSERT INTO assignment_revision_files (revision_id, file_id, org_id, class_id, position) SELECT r.id, $4, $1, $2, 0 FROM r`, w.A.Org.ID, class, aminaM, asgFile, w.A.Professor.ID)
	exec(`WITH s AS (INSERT INTO course_sections (id, course_id, owner_id, title, position) SELECT gen_random_uuid(), c.course_id, c.owner_id, 'S', 0 FROM classes c WHERE c.id = $2 RETURNING id, course_id, owner_id),
		  i AS (INSERT INTO course_items (id, course_id, owner_id, section_id, kind, title, position) SELECT gen_random_uuid(), s.course_id, s.owner_id, s.id, 'page', 'Page', 0 FROM s RETURNING id)
		INSERT INTO item_progress (member_id, item_id, class_id, org_id) SELECT $3, i.id, $2, $1 FROM i`, w.A.Org.ID, class, aminaM)
	exec(`INSERT INTO member_notes (member_id, org_id, class_id, body, updated_by) VALUES ($1, $2, $3, 'DEL-NOTE', $4)`, aminaM, w.A.Org.ID, class, w.A.Professor.ID)
	exec(`INSERT INTO absence_alerts (member_id, level, org_id, class_id, account_id) VALUES ($1, 'warning', $2, $3, $4)`, aminaM, w.A.Org.ID, class, amina)
	exec(`INSERT INTO roster_entries (id, org_id, class_id, name, email, claimed_by) VALUES (gen_random_uuid(), $1, $2, 'Amina Delete', 'amina@roster.test', $3)`, w.A.Org.ID, class, aminaM)

	// Chat: her message with a file and one already deleted in the class
	// channel, Badr's message (she reports it, both read the channel), her
	// DM with the professor's attachment; her notification of the class
	// and of the other class.
	chatClass, chatDM := uuid.New(), uuid.New()
	exec(`INSERT INTO chat_channels (id, org_id, class_id, kind, member_id) VALUES ($1, $3, $4, 'class', NULL), ($2, $3, $4, 'dm', $5)`, chatClass, chatDM, w.A.Org.ID, class, aminaM)
	exec(`INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body, file_id, deleted_at)
		SELECT app_uuid_v7(), $1, $2, x.ch, x.sender, x.cid, x.body, x.file, x.del FROM (VALUES
		  ($3::uuid, $5::uuid, 'del-1', 'DEL-CHAT', $7::uuid, NULL::timestamptz), ($3, $5, 'del-0', '', NULL, now()), ($3, $9, 'badr-1', 'Bonjour', NULL, NULL),
		  ($4, $5, 'del-dm', 'DEL-DM', NULL, NULL), ($4, $6, 'prof-dm', '', $8, NULL)) AS x (ch, sender, cid, body, file, del)`,
		w.A.Org.ID, class, chatClass, chatDM, amina, w.A.Professor.ID, chatFile, dmFile, badr)
	exec(`INSERT INTO chat_reads (channel_id, account_id, org_id, class_id, last_read_id)
		SELECT $1, x.a, $3, $4, (SELECT id FROM chat_messages WHERE channel_id = $1 ORDER BY id DESC LIMIT 1) FROM (VALUES ($2::uuid), ($5::uuid)) AS x (a)`,
		chatClass, amina, w.A.Org.ID, class, badr)
	exec(`INSERT INTO chat_reports (id, org_id, class_id, message_id, reporter_id, reason) SELECT gen_random_uuid(), $1, $2, m.id, $3, 'Spam' FROM chat_messages m WHERE m.client_id = 'badr-1'`, w.A.Org.ID, class, amina)
	// A report Badr made about her message (UX3-T04s: author_id, a decision).
	exec(`INSERT INTO chat_reports (id, org_id, class_id, message_id, reporter_id, author_id, reason, handled_at, handled_by, decision) SELECT gen_random_uuid(), $1, $2, m.id, $3, $4, 'ABOUT-HER', now(), $5, 'dismiss' FROM chat_messages m WHERE m.client_id = 'del-1' AND m.sender_id = $4`, w.A.Org.ID, class, badr, amina, w.A.Professor.ID)
	exec(`INSERT INTO notifications (id, account_id, org_id, class_id, kind, payload) VALUES (app_uuid_v7(), $1, $2, $3, 'join.approved', '{}'), (app_uuid_v7(), $1, $2, $4, 'join.approved', '{}')`,
		amina, w.A.Org.ID, class, otherClass)
	// Reactions (UX3-T01s): hers on Badr's message and in her DM, Badr's on
	// his own message and on hers.
	exec(`INSERT INTO chat_reactions (message_id, account_id, emoji, org_id, class_id, channel_id)
		SELECT m.id, x.acc, '👍', $1, $2, m.channel_id FROM (VALUES ('badr-1', $3::uuid), ('del-dm', $3), ('badr-1', $4::uuid), ('del-1', $4)) AS x (cid, acc)
		JOIN chat_messages m ON m.client_id = x.cid AND m.class_id = $2`, w.A.Org.ID, class, amina, badr)

	// The merge preview: the class is a conflict while both are members.
	mux := http.NewServeMux()
	studentmerge.New(f.api).Routes(authz.NewRegistry(mux, f.authn))
	mergePreview := func() studentmerge.Preview {
		t.Helper()
		rec := authztest.Request(mux, "POST", "/app/admin/orgs/"+w.A.Org.ID.String()+"/student-merges/preview",
			fmt.Sprintf(`{"keep_id":%q,"absorb_id":%q}`, dup, amina), w.AdminC)
		var p studentmerge.Preview
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &p) != nil {
			t.Fatalf("merge preview: %d %s", rec.Code, rec.Body)
		}
		return p
	}
	if p := mergePreview(); len(p.Conflicts) != 1 || p.Conflicts[0].ClassID != class {
		t.Fatalf("before: conflicts %+v", p.Conflicts)
	}

	// What stays, before.
	type snapshot map[string]int
	snap := func() snapshot {
		t.Helper()
		out := snapshot{}
		for name, x := range map[string]struct {
			q    string
			args []any
		}{
			"badr records": {`SELECT (SELECT count(*) FROM attendance_records WHERE member_id = $1) + (SELECT count(*) FROM participation_marks WHERE member_id = $1)
				+ (SELECT count(*) FROM attempts WHERE member_id = $1) + (SELECT count(*) FROM grades WHERE member_id = $1) + (SELECT count(*) FROM grade_overrides WHERE member_id = $1)`, []any{badrM}},
			"badr chat":     {`SELECT (SELECT count(*) FROM chat_messages WHERE sender_id = $1 AND deleted_at IS NULL) + (SELECT count(*) FROM chat_reads WHERE account_id = $1)`, []any{badr}},
			"other class":   {`SELECT (SELECT count(*) FROM class_members WHERE id = $1) + (SELECT count(*) FROM participation_marks WHERE member_id = $1) + (SELECT count(*) FROM member_groups WHERE member_id = $1)`, []any{otherM}},
			"account":       {`SELECT (SELECT count(*) FROM accounts WHERE id = $1 AND status = 'active') + (SELECT count(*) FROM student_profiles WHERE account_id = $1) + (SELECT count(*) FROM notifications WHERE account_id = $1 AND class_id <> $2)`, []any{amina, class}},
			"shared file":   {`SELECT count(*) FROM files WHERE id = $1`, []any{shared}},
			"assessments":   {`SELECT count(*) FROM assessments WHERE class_id = $1`, []any{class}},
			"class channel": {`SELECT count(*) FROM chat_channels WHERE class_id = $1 AND kind = 'class'`, []any{class}},
		} {
			out[name] = count(x.q, x.args...)
		}
		return out
	}
	before := snap()

	// The preview's counts.
	rec := f.do("GET", "/app/classes/"+class.String()+"/members/"+aminaM.String()+"/deletion-preview", "", w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body)
	}
	p := decode[classes.DeletionPreview](t, rec)
	// attendance 2 (s1 absent, s2 present), grades 4 (2 grades, 2
	// overrides), chat 3 (her live class message, both DM messages), files
	// 5 (all but the shared one).
	want := classes.DeletionCounts{Attendance: 2, Participation: 1, Justifications: 1, Attempts: 1, Grades: 4, Submissions: 1, LabAnswers: 1, ChatMessages: 3, Files: 5}
	if p.Counts != want || p.Member.ID != aminaM || p.Member.AccountID != amina || p.Member.DisplayName != "Amina Delete" {
		t.Fatalf("preview: %+v, want counts %+v", p, want)
	}
	var keys []string
	rows, err := f.owner.Query(ctx, `SELECT object_key FROM files WHERE id = ANY ($1) ORDER BY object_key`, []uuid.UUID{justFile, labFile, asgFile, chatFile, dmFile})
	if err != nil {
		t.Fatal(err)
	}
	if keys, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil || len(keys) != 5 {
		t.Fatalf("keys %v %v", keys, err)
	}

	// The delete.
	exec(`UPDATE sessions SET reauthenticated_at = now() WHERE account_id = $1 AND impersonator_id IS NULL`, w.A.Professor.ID)
	rec = f.do("POST", "/app/classes/"+class.String()+"/members/"+aminaM.String()+"/delete", `{"confirm":"amina delete"}`, w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if got := decode[struct{ Counts classes.DeletionCounts }](t, rec).Counts; got != p.Counts {
		t.Errorf("delete counts %+v, preview %+v", got, p.Counts)
	}

	// No uuid column names the member any more (the audit log keeps ids).
	crows, err := f.owner.Query(ctx, `SELECT table_name, column_name FROM information_schema.columns c JOIN information_schema.tables t USING (table_schema, table_name)
		WHERE c.table_schema = 'public' AND t.table_type = 'BASE TABLE' AND c.data_type = 'uuid' AND table_name <> 'audit_log'`)
	if err != nil {
		t.Fatal(err)
	}
	cols, err := pgx.CollectRows(crows, func(r pgx.CollectableRow) ([2]string, error) {
		var x [2]string
		return x, r.Scan(&x[0], &x[1])
	})
	if err != nil || len(cols) < 100 {
		t.Fatalf("uuid columns: %d %v", len(cols), err)
	}
	for _, x := range cols {
		q := fmt.Sprintf(`SELECT count(*) FROM %s WHERE %s = $1`, pgx.Identifier{x[0]}.Sanitize(), pgx.Identifier{x[1]}.Sanitize())
		if n := count(q, aminaM); n > 0 {
			t.Errorf("the member id is still in %s.%s (%d rows)", x[0], x[1], n)
		}
	}

	// Files: the five rows gone with one job per object; the shared one
	// stays with its other reference.
	if n := count(`SELECT count(*) FROM files WHERE id = ANY ($1)`, []uuid.UUID{justFile, labFile, asgFile, chatFile, dmFile}); n != 0 {
		t.Errorf("%d deleted files' rows remain", n)
	}
	jrows, err := f.owner.Query(ctx, `SELECT payload->>'key' FROM jobs WHERE kind = $1 ORDER BY 1`, files.KindDeleteObject)
	if err != nil {
		t.Fatal(err)
	}
	if jobKeys, err := pgx.CollectRows(jrows, pgx.RowTo[string]); err != nil || !slices.Equal(jobKeys, keys) {
		t.Errorf("delete_object jobs %v, want %v (%v)", jobKeys, keys, err)
	}

	// What stays, after.
	if after := snap(); fmt.Sprint(after) != fmt.Sprint(before) {
		t.Errorf("what stays changed:\n%v\n%v", before, after)
	}
	// Her traces in the class: the roster entry unclaimed, her message a
	// tombstone deleted by the professor (the already deleted one as it
	// was), her read mark, report and notification of the class gone.
	if n := count(`SELECT count(*) FROM roster_entries WHERE class_id = $1 AND claimed_by IS NULL AND name = 'Amina Delete'`, class); n != 1 {
		t.Errorf("roster entry not unclaimed: %d", n)
	}
	var body string
	var file, deletedBy *uuid.UUID
	var deletedAt *time.Time
	if err := f.owner.QueryRow(ctx, `SELECT body, file_id, deleted_at, deleted_by FROM chat_messages WHERE client_id = 'del-1' AND sender_id = $1`, amina).Scan(&body, &file, &deletedAt, &deletedBy); err != nil ||
		body != "" || file != nil || deletedAt == nil || deletedBy == nil || *deletedBy != w.A.Professor.ID {
		t.Errorf("her class message: %q %v %v %v %v", body, file, deletedAt, deletedBy, err)
	}
	if n := count(`SELECT count(*) FROM chat_messages WHERE client_id = 'del-0' AND sender_id = $1 AND deleted_by IS NULL`, amina); n != 1 {
		t.Errorf("the already deleted message changed: %d", n)
	}
	if n := count(`SELECT (SELECT count(*) FROM chat_reads WHERE account_id = $1) + (SELECT count(*) FROM chat_reports WHERE reporter_id = $1 OR author_id = $1 OR reason = 'ABOUT-HER')
		+ (SELECT count(*) FROM notifications WHERE account_id = $1 AND class_id = $2) + (SELECT count(*) FROM chat_channels WHERE id = $3)`, amina, class, chatDM); n != 0 {
		t.Errorf("%d of her traces in the class remain", n)
	}
	// Her reactions are gone, with the ones on her tombstoned message; Badr's
	// on his own message stays.
	if n := count(`SELECT count(*) FROM chat_reactions WHERE account_id = $1`, amina); n != 0 {
		t.Errorf("%d of her reactions remain", n)
	}
	if n := count(`SELECT count(*) FROM chat_reactions WHERE account_id = $1 AND class_id = $2`, badr, class); n != 1 {
		t.Errorf("Badr's reactions in the class: %d, want the one on his own message", n)
	}
	if n := count(`SELECT count(*) FROM member_notes WHERE body = 'DEL-NOTE'`); n != 0 {
		t.Error("the note remains")
	}
	// The shared file lost the reference of her lab answer? It never took
	// one (lab revisions take none); its lab_files reference holds it.
	if n := count(`SELECT ref_count FROM files WHERE id = $1`, shared); n != 1 {
		t.Errorf("shared file ref_count %d", n)
	}

	// Told and audited.
	if n := count(`SELECT count(*) FROM events WHERE topic = $1 AND type = $2 AND payload->>'class' = $3 AND payload->>'status' = 'deleted'`,
		"user:"+amina.String(), classes.MembershipChanged, class.String()); n != 1 {
		t.Errorf("membership.changed: %d", n)
	}
	var meta string
	if err := f.owner.QueryRow(ctx, `SELECT meta::text FROM audit_log WHERE action = 'class.member_deleted' AND org_id = $1 AND actor_id = $2 AND target_type = 'class' AND target_id = $3`,
		w.A.Org.ID, w.A.Professor.ID, class).Scan(&meta); err != nil || !strings.Contains(meta, aminaM.String()) || !strings.Contains(meta, amina.String()) ||
		!strings.Contains(meta, `"lab_answers": 1`) || !strings.Contains(meta, `"files": 5`) || strings.Contains(meta, "Amina") {
		t.Errorf("audit: %s %v", meta, err)
	}

	// The merge can run now: no conflict left.
	if p := mergePreview(); len(p.Conflicts) != 0 {
		t.Errorf("after: conflicts %+v", p.Conflicts)
	}
	// Her session still works; the class is no longer hers.
	if rec := f.do("GET", "/app/me/classes/"+class.String(), "", aminaC); rec.Code != http.StatusNotFound {
		t.Errorf("her class page: %d", rec.Code)
	}
}
