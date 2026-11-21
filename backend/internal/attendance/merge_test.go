package attendance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
	"github.com/jadliaissam/kourassa/backend/internal/studentmerge"
)

// scrub drops every name and email of a decoded JSON value (and the
// server's time): the members' names change with the merge, their records
// must not.
func scrub(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			if strings.Contains(k, "name") || strings.Contains(k, "email") || k == "server_time" {
				delete(x, k)
				continue
			}
			x[k] = scrub(e)
		}
	case []any:
		for i := range x {
			x[i] = scrub(x[i])
		}
	}
	return v
}

// TestStudentMerge (M10-T07a): two accounts of one student, the absorbed
// one holding a record of every kind the preview counts in its class (and a
// request in another); the preview's counts are what the merge moves; then
// the kept account owns every row (a scan of every uuid column finds the
// absorbed id in the audit log only), the files are still there, the
// gradebook and the attendance stats read the same, the kept account's
// export holds the moved records, the absorbed account and what goes with
// it are gone, the merge is audited and the kept account told per class.
func TestStudentMerge(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, f.authn)
	grading.New(f.api).Routes(reg)
	studentmerge.New(f.api).Routes(reg)
	adm := func(method, path, body string) *http.Response {
		return authztest.Request(mux, method, path, body, w.AdminC).Result()
	}

	class, td1, _ := f.class(t, 0, 0)
	keepClass, keepTD, _ := f.class(t, 0, 0)
	pendingClass, _, _ := f.class(t, 0, 0)
	if _, err := f.owner.Exec(ctx, `UPDATE classes SET title = 'Classe absorbée' WHERE id = $1`, class); err != nil {
		t.Fatal(err)
	}
	keepC, keepM := f.namedStudent(t, keepClass, keepTD, "active", "Amina")
	dupC, dupM := f.namedStudent(t, class, td1, "active", "Amina bis")
	_, badrM := f.namedStudent(t, class, td1, "active", "Badr")
	keep, dup := f.accountOf(t, keepM), f.accountOf(t, dupM)
	var keepEmail, dupEmail string
	if err := f.owner.QueryRow(ctx, `SELECT (SELECT email FROM accounts WHERE id = $1), (SELECT email FROM accounts WHERE id = $2)`, keep, dup).Scan(&keepEmail, &dupEmail); err != nil {
		t.Fatal(err)
	}
	pendingM := uuid.New()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := f.owner.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	exec(`INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'pending')`, pendingM, w.A.Org.ID, pendingClass, dup)
	// The kept account's own record, untouched.
	exec(`INSERT INTO participation_marks (id, org_id, class_id, member_id, value, created_by) VALUES (gen_random_uuid(), $1, $2, $3, 1, $4)`, w.A.Org.ID, keepClass, keepM, w.A.Professor.ID)

	// Attendance: s1 absent with a justification carrying a file; s2 checked in.
	s1 := f.start(t, class, fmt.Sprintf(`{"group_id":%q}`, td1))
	if rec := f.do("POST", sessionsPath(class)+"/"+s1.ID.String()+"/close", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("close: %d", rec.Code)
	}
	if rec := f.do("POST", "/app/me/classes/"+class.String()+"/justifications", fmt.Sprintf(`{"session_id":%q,"note":"MERGE-JUSTIF"}`, s1.ID), dupC); rec.Code != http.StatusCreated {
		t.Fatalf("justify: %d %s", rec.Code, rec.Body)
	}
	f.clock.set(f.clock.now().Add(time.Hour))
	s2 := f.start(t, class, fmt.Sprintf(`{"group_id":%q}`, td1))
	if rec := f.checkIn(dupC, s2.ID, "code", f.code(t, class, s2.ID).Code.Code); rec.Code != http.StatusOK {
		t.Fatalf("check-in: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", sessionsPath(class)+"/"+s2.ID.String()+"/close", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("close s2: %d", rec.Code)
	}

	// Files of the absorbed account: the justification's, a lab answer's,
	// an assignment's, a chat attachment, and its photo.
	justFile, labFile, asgFile, chatFile, photo := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO files (id, owner_kind, org_id, owner_id, purpose, object_key, name, mime, size, ref_count, uploaded_at)
		SELECT x.id, 'org', $1, $2, x.purpose, 'orgs/x/' || x.id::text, x.name, 'application/pdf', 10, x.refs, now()
		FROM (VALUES ($3::uuid, 'justification', 'certificat.pdf', 0), ($4, 'lab_submission', 'tp.pdf', 0), ($5, 'assignment_submission', 'devoir.pdf', 0),
		             ($6, 'chat_attachment', 'piece.pdf', 1), ($7, 'profile_photo', 'photo.webp', 1)) AS x (id, purpose, name, refs)`,
		w.A.Org.ID, dup, justFile, labFile, asgFile, chatFile, photo)
	exec(`UPDATE absence_justifications SET file_id = $1 WHERE member_id = $2`, justFile, dupM)
	exec(`UPDATE accounts SET photo_file_id = $1 WHERE id = $2`, photo, dup)

	// Participation, quiz and grades, an essay grade, a lab answer, an
	// assignment submission with feedback, item progress.
	exec(`INSERT INTO participation_marks (id, org_id, class_id, member_id, value, tag, created_by) VALUES (gen_random_uuid(), $1, $2, $3, 1, 'answer', $4)`, w.A.Org.ID, class, dupM, w.A.Professor.ID)
	qd := seedQuizData(t, f, class, dupM, "MERGE-ANSWER", "Rattrapage")
	seedQuizData(t, f, class, badrM, "Fès", "Oral")
	exec(`INSERT INTO answer_grades (attempt_id, question_id, org_id, class_id, points, comment, graded_by)
		SELECT q.attempt_id, q.question_id, q.org_id, $2, 12, 'Bien', $3 FROM attempt_questions q WHERE q.attempt_id = $1`, qd.attempt, class, w.A.Professor.ID)
	exec(`WITH l AS (INSERT INTO labs (id, org_id, class_id, kind, title, state) VALUES (gen_random_uuid(), $1, $2, 'normal', 'TP', 'open') RETURNING id),
		  e AS (INSERT INTO lab_exercises (id, org_id, class_id, lab_id, position, title) SELECT gen_random_uuid(), $1, $2, l.id, 0, 'Ex' FROM l RETURNING id, lab_id),
		  s AS (INSERT INTO lab_submissions (id, org_id, class_id, lab_id, exercise_id, member_id, rev, text_md) SELECT gen_random_uuid(), $1, $2, e.lab_id, e.id, $3, 1, 'MERGE-LAB' FROM e RETURNING id),
		  r AS (INSERT INTO lab_revisions (id, org_id, class_id, submission_id, rev, text_md) SELECT gen_random_uuid(), $1, $2, s.id, 1, 'MERGE-LAB' FROM s RETURNING id)
		INSERT INTO lab_revision_files (revision_id, file_id, org_id, class_id, position) SELECT r.id, $4, $1, $2, 0 FROM r`, w.A.Org.ID, class, dupM, labFile)
	exec(`WITH c AS (INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, closes_at) VALUES (gen_random_uuid(), $1, $2, 'manual', 'Devoir', 20, now() + interval '1 day') RETURNING id),
		  a AS (INSERT INTO assignments (assessment_id, org_id, class_id, state) SELECT c.id, $1, $2, 'open' FROM c RETURNING assessment_id),
		  s AS (INSERT INTO assignment_submissions (id, org_id, class_id, assessment_id, member_id, rev, text_md) SELECT gen_random_uuid(), $1, $2, a.assessment_id, $3, 1, 'MERGE-DEVOIR' FROM a RETURNING id),
		  r AS (INSERT INTO assignment_revisions (id, org_id, class_id, submission_id, rev, text_md) SELECT gen_random_uuid(), $1, $2, s.id, 1, 'MERGE-DEVOIR' FROM s RETURNING id),
		  fb AS (INSERT INTO assignment_feedback (assessment_id, member_id, org_id, class_id, comment, updated_by) SELECT a.assessment_id, $3, $1, $2, 'Bon travail', $5 FROM a)
		INSERT INTO assignment_revision_files (revision_id, file_id, org_id, class_id, position) SELECT r.id, $4, $1, $2, 0 FROM r`, w.A.Org.ID, class, dupM, asgFile, w.A.Professor.ID)
	exec(`WITH s AS (INSERT INTO course_sections (id, course_id, owner_id, title, position) SELECT gen_random_uuid(), c.course_id, c.owner_id, 'S', 0 FROM classes c WHERE c.id = $2 RETURNING id, course_id, owner_id),
		  i AS (INSERT INTO course_items (id, course_id, owner_id, section_id, kind, title, position) SELECT gen_random_uuid(), s.course_id, s.owner_id, s.id, 'page', 'Page', 0 FROM s RETURNING id)
		INSERT INTO item_progress (member_id, item_id, class_id, org_id) SELECT $3, i.id, $2, $1 FROM i`, w.A.Org.ID, class, dupM)

	// Chat: a message with a file in the class channel, her DM, a read mark
	// and a report; a notification and an absence alert.
	chatClass, chatDM := uuid.New(), uuid.New()
	exec(`INSERT INTO chat_channels (id, org_id, class_id, kind, member_id) VALUES ($1, $3, $4, 'class', NULL), ($2, $3, $4, 'dm', $5)`, chatClass, chatDM, w.A.Org.ID, class, dupM)
	exec(`INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body, file_id)
		SELECT app_uuid_v7(), $1, $2, x.ch, x.sender, x.cid, x.body, x.file FROM (VALUES
		  ($3::uuid, $5::uuid, 'dup-1', 'MERGE-CHAT', $7::uuid), ($3, $6, 'prof-1', 'Bonjour', NULL), ($4, $5, 'dup-dm', 'MERGE-DM', NULL)) AS x (ch, sender, cid, body, file)`,
		w.A.Org.ID, class, chatClass, chatDM, dup, w.A.Professor.ID, chatFile)
	exec(`INSERT INTO chat_reads (channel_id, account_id, org_id, class_id, last_read_id) SELECT $1, $2, $3, $4, (SELECT id FROM chat_messages WHERE channel_id = $1 ORDER BY id DESC LIMIT 1)`, chatClass, dup, w.A.Org.ID, class)
	exec(`INSERT INTO chat_reports (id, org_id, class_id, message_id, reporter_id, reason) SELECT gen_random_uuid(), $1, $2, m.id, $3, 'Spam' FROM chat_messages m WHERE m.client_id = 'prof-1'`, w.A.Org.ID, class, dup)
	// A report about the absorbed account's message (UX3-T04s: author_id).
	exec(`INSERT INTO chat_reports (id, org_id, class_id, message_id, reporter_id, author_id, reason) SELECT gen_random_uuid(), $1, $2, m.id, $3, $4, 'ABOUT-DUP' FROM chat_messages m WHERE m.client_id = 'dup-1'`, w.A.Org.ID, class, w.A.Professor.ID, dup)
	// Reactions (UX3-T01s): the absorbed account's on the professor's message
	// (the kept account has the same one) and on its own message.
	exec(`INSERT INTO chat_reactions (message_id, account_id, emoji, org_id, class_id, channel_id)
		SELECT m.id, x.acc, '👍', $1, $2, m.channel_id FROM (VALUES ('prof-1', $3::uuid), ('prof-1', $4::uuid), ('dup-1', $3)) AS x (cid, acc)
		JOIN chat_messages m ON m.client_id = x.cid AND m.class_id = $2 AND m.channel_id = $5`, w.A.Org.ID, class, dup, keep, chatClass)
	exec(`INSERT INTO notifications (id, account_id, org_id, class_id, kind, payload) VALUES (app_uuid_v7(), $1, $2, $3, 'join.approved', jsonb_build_object('class', $3::uuid))`, dup, w.A.Org.ID, class)
	exec(`INSERT INTO absence_alerts (member_id, level, org_id, class_id, account_id) VALUES ($1, 'warning', $2, $3, $4)`, dupM, w.A.Org.ID, class, dup)

	// What goes with the absorbed account: its profile, feed, preferences,
	// a queued email; the kept account's queued email stays.
	exec(`INSERT INTO student_profiles (account_id, org_id, institutional_id, institutional_email, institutional_email_verified_at) VALUES ($1, $2, 'MERGE123', 'dup@uni.test', now())`, dup, w.A.Org.ID)
	exec(`INSERT INTO student_profiles (account_id, org_id, institutional_id) VALUES ($1, $2, 'MERGE123')`, keep, w.A.Org.ID)
	exec(`INSERT INTO calendar_feeds (account_id, token_hash) VALUES ($1, sha256('dup-feed'::bytea))`, dup)
	exec(`INSERT INTO notification_prefs (account_id, category, email) VALUES ($1, 'activity', true)`, dup)
	exec(`INSERT INTO jobs (id, kind, payload, run_at) VALUES (gen_random_uuid(), 'send_email', jsonb_build_object('template', 'x', 'to', $1::text), now() + interval '1 day'),
		(gen_random_uuid(), 'send_email', jsonb_build_object('template', 'x', 'to', $2::text), now() + interval '1 day')`, strings.ToUpper(dupEmail), keepEmail)

	// Before: the preview, the gradebook, the stats.
	readJSON := func(path string) any {
		t.Helper()
		rec := authztest.Request(mux, "GET", path, "", w.ProfA)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
		var v any
		_ = json.Unmarshal(rec.Body.Bytes(), &v)
		return scrub(v)
	}
	stats := func() any {
		t.Helper()
		rec := f.do("GET", "/app/classes/"+class.String()+"/attendance/stats", "", w.ProfA)
		var v any
		_ = json.Unmarshal(rec.Body.Bytes(), &v)
		return scrub(v)
	}
	bookBefore, statsBefore := readJSON("/app/classes/"+class.String()+"/gradebook"), stats()
	path := "/app/admin/orgs/" + w.A.Org.ID.String() + "/student-merges"
	body := fmt.Sprintf(`{"keep_id":%q,"absorb_id":%q}`, keep, dup)
	res := adm("POST", path+"/preview", body)
	var p studentmerge.Preview
	_ = json.NewDecoder(res.Body).Decode(&p)
	if res.StatusCode != http.StatusOK || len(p.Conflicts) != 0 || len(p.DroppedRequests) != 0 || len(p.Classes) != 2 {
		t.Fatalf("preview: %d %+v", res.StatusCode, p)
	}
	if p.Keep.InstitutionalID == nil || p.Absorb.InstitutionalEmail == nil || *p.Absorb.InstitutionalEmail != "dup@uni.test" || p.Absorb.Email != dupEmail {
		t.Errorf("the preview's identities: %+v %+v", p.Keep, p.Absorb)
	}
	c := p.Counts
	if c.Memberships != 2 || c.Attendance != 2 || c.Participation != 1 || c.Justifications != 1 || c.Attempts != 1 || c.Grades != 4 ||
		c.Submissions != 1 || c.LabAnswers != 1 || c.ChatMessages != 2 || c.Notifications != 1 || c.Files != 4 {
		t.Errorf("preview counts: %+v", c)
	}

	if _, err := f.owner.Exec(ctx, `UPDATE sessions SET reauthenticated_at = now() WHERE account_id = $1 AND impersonator_id IS NULL`, w.Admin.ID); err != nil {
		t.Fatal(err)
	}
	res = adm("POST", path, body)
	var out studentmerge.Result
	_ = json.NewDecoder(res.Body).Decode(&out)
	if res.StatusCode != http.StatusOK || out.KeptID != keep || out.Counts != p.Counts {
		t.Fatalf("merge: %d %+v, preview %+v", res.StatusCode, out, p.Counts)
	}

	// The absorbed id is nowhere but in the audit log.
	rows, err := f.owner.Query(ctx, `SELECT table_name, column_name FROM information_schema.columns c JOIN information_schema.tables t USING (table_schema, table_name)
		WHERE c.table_schema = 'public' AND t.table_type = 'BASE TABLE' AND c.data_type = 'uuid'`)
	if err != nil {
		t.Fatal(err)
	}
	var cols [][2]string
	for rows.Next() {
		var tb, col string
		_ = rows.Scan(&tb, &col)
		cols = append(cols, [2]string{tb, col})
	}
	rows.Close()
	var holding []string
	for _, x := range cols {
		var n int
		q := fmt.Sprintf(`SELECT count(*) FROM %s WHERE %s = $1`, pgx.Identifier{x[0]}.Sanitize(), pgx.Identifier{x[1]}.Sanitize())
		if err := f.owner.QueryRow(ctx, q, dup).Scan(&n); err != nil {
			t.Fatalf("%s.%s: %v", x[0], x[1], err)
		}
		if n > 0 {
			holding = append(holding, x[0]+"."+x[1])
		}
	}
	for _, h := range holding {
		if !strings.HasPrefix(h, "audit_log.") {
			t.Errorf("the absorbed id is still in %s", h)
		}
	}
	if !slices.Contains(holding, "audit_log.actor_id") {
		t.Errorf("the scan sees nothing (the absorbed account's own audit rows): %v", holding)
	}

	// The kept account owns the memberships, the messages, the files; the
	// photo is released for the sweep; no file object is deleted.
	var members, msgs, files, refs, unref, deletes int
	if err := f.owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM class_members WHERE id = ANY ($2) AND account_id = $1),
		  (SELECT count(*) FROM chat_messages WHERE sender_id = $1),
		  (SELECT count(*) FROM files WHERE owner_id = $1 AND id = ANY ($3)),
		  (SELECT ref_count FROM files WHERE id = $4),
		  (SELECT count(*) FROM app_unreferenced_org_files(now() + interval '1 day', 1000) WHERE id = $4),
		  (SELECT count(*) FROM jobs WHERE kind = 'files.delete_object')`,
		keep, []uuid.UUID{dupM, pendingM, keepM}, []uuid.UUID{justFile, labFile, asgFile, chatFile, photo}, photo).Scan(&members, &msgs, &files, &refs, &unref, &deletes); err != nil {
		t.Fatal(err)
	}
	if members != 3 || msgs != 2 || files != 5 || refs != 0 || unref != 1 || deletes != 0 {
		t.Errorf("after: members %d, messages %d, files %d, photo refs %d unreferenced %d, object deletes %d", members, msgs, files, refs, unref, deletes)
	}
	// The absorbed account's reactions moved; the duplicate was dropped.
	var reactionsKept, reactionsGone int
	if err := f.owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM chat_reactions WHERE account_id = $1), (SELECT count(*) FROM chat_reactions WHERE account_id = $2)`, keep, dup).Scan(&reactionsKept, &reactionsGone); err != nil ||
		reactionsKept != 2 || reactionsGone != 0 {
		t.Errorf("reactions after: kept %d (want 2), absorbed %d, %v", reactionsKept, reactionsGone, err)
	}
	var group, progress, alerts, reads, reports, bells int
	if err := f.owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM member_groups WHERE member_id = $2),
		  (SELECT count(*) FROM item_progress WHERE member_id = $2),
		  (SELECT count(*) FROM absence_alerts WHERE member_id = $2 AND account_id = $1),
		  (SELECT count(*) FROM chat_reads WHERE account_id = $1),
		  (SELECT count(*) FROM chat_reports WHERE reporter_id = $1),
		  (SELECT count(*) FROM notifications WHERE account_id = $1 AND kind = 'join.approved')`, keep, dupM).Scan(&group, &progress, &alerts, &reads, &reports, &bells); err != nil {
		t.Fatal(err)
	}
	var aboutKept, aboutAbsorbed int
	if err := f.owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM chat_reports WHERE author_id = $1 AND reason = 'ABOUT-DUP'), (SELECT count(*) FROM chat_reports WHERE author_id = $2)`, keep, dup).Scan(&aboutKept, &aboutAbsorbed); err != nil ||
		aboutKept != 1 || aboutAbsorbed != 0 {
		t.Errorf("reports about the absorbed account's message: kept %d (want 1), absorbed %d, %v", aboutKept, aboutAbsorbed, err)
	}
	if group != 1 || progress != 1 || alerts != 1 || reads != 1 || reports != 1 || bells != 1 {
		t.Errorf("after: group %d, progress %d, alert %d, read %d, report %d, notification %d", group, progress, alerts, reads, reports, bells)
	}

	// The class reads the same.
	if after := readJSON("/app/classes/" + class.String() + "/gradebook"); !reflect.DeepEqual(bookBefore, after) {
		t.Errorf("the gradebook changed:\n%v\n%v", bookBefore, after)
	}
	if after := stats(); !reflect.DeepEqual(statsBefore, after) {
		t.Errorf("the stats changed:\n%v\n%v", statsBefore, after)
	}

	// The kept account's export holds the moved records.
	_, e := exportFiles(t, f, keepC)
	var titles []string
	for _, x := range e.Classes {
		titles = append(titles, x.Title)
	}
	raw, _ := json.Marshal(e)
	for _, m := range []string{"MERGE-JUSTIF", "MERGE-ANSWER", "MERGE-LAB", "MERGE-DEVOIR", "MERGE-CHAT", "certificat.pdf"} {
		if !strings.Contains(string(raw), m) {
			t.Errorf("the kept account's export lacks %q", m)
		}
	}
	if !slices.Contains(titles, "Classe absorbée") || len(e.Attendance) != 2 || len(e.Notifications) == 0 || len(e.AbsenceAlerts) != 1 || len(e.ChatMessages) != 2 {
		t.Errorf("the export: classes %v, attendance %d, notifications %d, alerts %d, chat %d", titles, len(e.Attendance), len(e.Notifications), len(e.AbsenceAlerts), len(e.ChatMessages))
	}

	// The absorbed account and what goes with it are gone; its session ends.
	if rec := f.do("GET", "/app/me/classes", "", dupC); rec.Code != http.StatusUnauthorized {
		t.Errorf("the absorbed account's session: %d", rec.Code)
	}
	var gone, kept int
	if err := f.owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM accounts WHERE id = $1) + (SELECT count(*) FROM sessions WHERE account_id = $1)
		  + (SELECT count(*) FROM student_profiles WHERE account_id = $1) + (SELECT count(*) FROM calendar_feeds WHERE account_id = $1)
		  + (SELECT count(*) FROM notification_prefs WHERE account_id = $1) + (SELECT count(*) FROM jobs WHERE lower(payload->>'to') = lower($2)),
		  (SELECT count(*) FROM jobs WHERE payload->>'to' = $3) + (SELECT count(*) FROM student_profiles WHERE account_id = $4)`, dup, dupEmail, keepEmail, keep).Scan(&gone, &kept); err != nil || gone != 0 || kept != 2 {
		t.Errorf("gone with the absorbed account: %d left; the kept account's: %d, %v", gone, kept, err)
	}

	// Audited with the counts; one membership.changed per moved class.
	var meta string
	if err := f.owner.QueryRow(ctx, `SELECT meta::text FROM audit_log WHERE action = 'student.merged' AND org_id = $1 AND actor_id = $2 AND target_id = $3`, w.A.Org.ID, w.Admin.ID, keep).Scan(&meta); err != nil ||
		!strings.Contains(meta, dup.String()) || !strings.Contains(meta, `"memberships": 2`) || strings.Contains(meta, "Amina") {
		t.Errorf("audit: %s %v", meta, err)
	}
	erows, err := f.owner.Query(ctx, `SELECT payload->>'class', payload->>'status' FROM events WHERE topic = $1 AND type = 'membership.changed'`, "user:"+keep.String())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for erows.Next() {
		var cl, st string
		_ = erows.Scan(&cl, &st)
		got[cl] = st
	}
	if want := map[string]string{class.String(): "active", pendingClass.String(): "pending"}; !reflect.DeepEqual(got, want) {
		t.Errorf("membership.changed: %v, want %v", got, want)
	}
}
