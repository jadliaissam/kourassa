package attendance_test

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/jobs"
)

// purgeStore is the dev MinIO (S3_TEST_ENDPOINT; `make backend-test` sets
// it), in the files tests' bucket; the test is skipped without it.
func purgeStore(t *testing.T) *files.S3 {
	t.Helper()
	ep := os.Getenv("S3_TEST_ENDPOINT")
	if ep == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("S3_TEST_ENDPOINT must be set in CI")
		}
		t.Skip("S3_TEST_ENDPOINT not set (run `make db-up`; `make backend-test` sets it)")
	}
	s, err := files.NewS3(files.S3Config{Endpoint: ep, Bucket: cmp.Or(os.Getenv("S3_TEST_BUCKET"), "kourassa-test"), Region: "auto",
		AccessKeyID: cmp.Or(os.Getenv("S3_TEST_ACCESS_KEY_ID"), "kourassa-dev"), SecretAccessKey: cmp.Or(os.Getenv("S3_TEST_SECRET_ACCESS_KEY"), "kourassa-dev-secret")})
	if err != nil {
		t.Fatal(err)
	}
	// The bucket may not exist yet on a fresh MinIO (CI): a signed PUT of
	// the bucket itself creates it (409 when it is there already). Not on R2:
	// S3_TEST_BUCKET names an existing bucket there.
	if os.Getenv("S3_TEST_BUCKET") == "" {
		p := s.PresignPut("", 0, "text/plain", time.Minute)
		req, _ := http.NewRequest(http.MethodPut, p.URL, http.NoBody)
		req.Header.Set("Content-Type", "text/plain")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusConflict {
			t.Fatalf("create the test bucket: HTTP %d", resp.StatusCode)
		}
	}
	return s
}

// putObject stores a small object at key through a presigned PUT and
// returns its file row's id (an org file of the given purpose).
func (f fixture) putObject(t *testing.T, store *files.S3, purpose, name string) (uuid.UUID, string) {
	t.Helper()
	id := uuid.New()
	key := "orgs/" + f.world.A.Org.ID.String() + "/purge-test/" + id.String()
	body := []byte("purge test " + name)
	p := store.PresignPut(key, int64(len(body)), "text/plain", time.Minute)
	req, _ := http.NewRequest(p.Method, p.URL, bytes.NewReader(body))
	for k, v := range p.Headers {
		req.Header.Set(k, v)
	}
	req.ContentLength = int64(len(body))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("put %s: HTTP %d", key, resp.StatusCode)
	}
	if _, err := f.owner.Exec(context.Background(), `INSERT INTO files (id, owner_kind, org_id, owner_id, purpose, object_key, name, mime, size, ref_count, uploaded_at)
		VALUES ($1, 'org', $2, $3, $4, $5, $6, 'text/plain', $7, 1, now())`, id, f.world.A.Org.ID, f.world.A.Professor.ID, purpose, key, name, len(body)); err != nil {
		t.Fatal(err)
	}
	return id, key
}

// poolCandidate: the question a class's draw holds (the draw's rows carry no
// class, so a census finds them by it).
var poolCandidate = map[uuid.UUID]uuid.UUID{}

// classData gives a class every kind of record: two students (one with a
// note, a mark and a justification with its file), a closed session with
// its records, a roster import with its file, quizzes and grades.
func (f fixture) classData(t *testing.T, store *files.S3, tag string) (class uuid.UUID, keys []string) {
	t.Helper()
	ctx := context.Background()
	w := f.world
	class, td1, _ := f.class(t, 0, 0)
	amina, aminaID := f.namedStudent(t, class, td1, "active", "Amina "+tag)
	_, badrID := f.namedStudent(t, class, td1, "active", "Badr "+tag)
	s1 := f.start(t, class, fmt.Sprintf(`{"group_id":%q}`, td1))
	if rec := f.do("POST", sessionsPath(class)+"/"+s1.ID.String()+"/close", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("close: %d", rec.Code)
	}
	if rec := f.do("POST", "/app/me/classes/"+class.String()+"/justifications", fmt.Sprintf(`{"session_id":%q,"note":"Malade %s"}`, s1.ID, tag), amina); rec.Code != http.StatusCreated {
		t.Fatalf("justify: %d %s", rec.Code, rec.Body)
	}
	jf, jk := f.putObject(t, store, files.PurposeJustification, "certificat-"+tag+".pdf")
	rf, rk := f.putObject(t, store, files.PurposeRoster, "liste-"+tag+".csv")
	for _, x := range []struct {
		q    string
		args []any
	}{
		{`UPDATE absence_justifications SET file_id = $1 WHERE class_id = $2`, []any{jf, class}},
		{`WITH i AS (INSERT INTO roster_imports (id, org_id, class_id, file_id, created_by, headers, rows) VALUES (gen_random_uuid(), $1, $2, $3, $4, '["nom"]', '[["Amina"]]') RETURNING id)
		  INSERT INTO roster_entries (id, org_id, class_id, import_id, name, email, claimed_by) SELECT gen_random_uuid(), $1, $2, i.id, 'Amina', 'amina@roster.test', $5 FROM i`,
			[]any{w.A.Org.ID, class, rf, w.A.Professor.ID, aminaID}},
		{`INSERT INTO participation_marks (id, org_id, class_id, member_id, value, tag, note, created_by) VALUES (gen_random_uuid(), $1, $2, $3, 1, 'answer', 'bien', $4)`,
			[]any{w.A.Org.ID, class, aminaID, w.A.Professor.ID}},
		{`INSERT INTO member_notes (member_id, org_id, class_id, body, updated_by) VALUES ($3, $1, $2, 'note', $4)`,
			[]any{w.A.Org.ID, class, aminaID, w.A.Professor.ID}},
		// A live lab on the session, with an exercise (M4-T01a): the purge
		// deletes it before the sessions.
		{`WITH l AS (INSERT INTO labs (id, org_id, class_id, kind, title, session_id) VALUES (gen_random_uuid(), $1, $2, 'live', 'TP', $3) RETURNING id)
		  INSERT INTO lab_exercises (id, org_id, class_id, lab_id, position, title) SELECT gen_random_uuid(), $1, $2, l.id, 0, 'Ex 1' FROM l`,
			[]any{w.A.Org.ID, class, s1.ID}},
	} {
		if _, err := f.owner.Exec(ctx, x.q, x.args...); err != nil {
			t.Fatalf("%v\n%s", err, x.q)
		}
	}
	qd := seedQuizData(t, f, class, aminaID, "Rabat", "raison "+tag)
	seedQuizData(t, f, class, badrID, "Fès", "raison B "+tag)
	// A draw in the quiz with a candidate of the class's course (M10-T01a):
	// the purge removes the draw and keeps the question (the course's).
	var cand uuid.UUID
	if err := f.owner.QueryRow(ctx, `
		WITH q AS (INSERT INTO questions (id, course_id, owner_id, kind, prompt_md, answer_key)
		  SELECT gen_random_uuid(), c.course_id, c.owner_id, 'true_false', 'Tirée ' || $4::text, '{"value":true}' FROM classes c WHERE c.id = $2 RETURNING id),
		p AS (INSERT INTO assessment_pools (id, assessment_id, org_id, class_id, title, pick_count, points, position)
		  VALUES (gen_random_uuid(), $3, $1, $2, 'Tirage', 1, 2, 0) RETURNING id)
		INSERT INTO assessment_pool_questions (pool_id, org_id, question_id, position) SELECT p.id, $1, q.id, 0 FROM p, q RETURNING question_id`,
		w.A.Org.ID, class, qd.quiz, tag).Scan(&cand); err != nil {
		t.Fatalf("pool: %v", err)
	}
	poolCandidate[class] = cand
	// M10-T08a: Amina's attempt drew that candidate (pool_id set); she
	// marked a page of the course done, the prerequisite of a section the
	// class releases after it (M10-T06); the course is shared with a
	// professor of another org (M10-T04a). The purge takes the drawn
	// question with the attempt, the progress with the member, the release
	// with the class; the course, its page and the share stay.
	for _, x := range []struct {
		q    string
		args []any
	}{
		{`INSERT INTO attempt_questions (attempt_id, org_id, position, question_id, points, snapshot, pool_id)
		  SELECT $1, $2, 1, $3, 2, '{"kind":"true_false","prompt_md":"Tirée"}', p.id FROM assessment_pools p WHERE p.assessment_id = $4`,
			[]any{qd.attempt, w.A.Org.ID, cand, qd.quiz}},
		{`WITH s AS (INSERT INTO course_sections (id, course_id, owner_id, title, position)
		    SELECT gen_random_uuid(), c.course_id, c.owner_id, 'Prérequis ' || $3::text, 0 FROM classes c WHERE c.id = $2 RETURNING id, course_id, owner_id),
		  s2 AS (INSERT INTO course_sections (id, course_id, owner_id, title, position)
		    SELECT gen_random_uuid(), s.course_id, s.owner_id, 'Après ' || $3::text, 1 FROM s RETURNING id),
		  i AS (INSERT INTO course_items (id, course_id, owner_id, section_id, kind, title, position)
		    SELECT gen_random_uuid(), s.course_id, s.owner_id, s.id, 'page', 'Page ' || $3::text, 0 FROM s RETURNING id),
		  r AS (INSERT INTO class_section_release (class_id, org_id, section_id, mode, prerequisite_item_id, updated_by)
		    SELECT $2, $1, s2.id, 'after_item', i.id, $5 FROM s2, i)
		  INSERT INTO item_progress (member_id, item_id, class_id, org_id) SELECT $4, i.id, $2, $1 FROM i`,
			[]any{w.A.Org.ID, class, tag, aminaID, w.A.Professor.ID}},
		{`INSERT INTO course_collaborators (course_id, owner_id, professor_id, role, created_by)
		  SELECT c.course_id, c.owner_id, $2, 'copy', c.owner_id FROM classes c WHERE c.id = $1 ON CONFLICT DO NOTHING`,
			[]any{class, w.B.Professor.ID}},
	} {
		if _, err := f.owner.Exec(ctx, x.q, x.args...); err != nil {
			t.Fatalf("%v\n%s", err, x.q)
		}
	}
	// The gradebook's other links: a category holding the exam, a
	// rattrapage of it (the self-reference), a publication, an extension.
	for _, x := range []struct {
		q    string
		args []any
	}{
		{`WITH c AS (INSERT INTO grade_categories (id, org_id, class_id, name, weight, position) VALUES (gen_random_uuid(), $1, $2, 'Examens', 1, 0) RETURNING id)
		  UPDATE assessments SET category_id = (SELECT id FROM c) WHERE id = $3`, []any{w.A.Org.ID, class, qd.exam}},
		{`INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, replaces_assessment_id) VALUES (gen_random_uuid(), $1, $2, 'manual', 'Rattrapage', 20, $3)`,
			[]any{w.A.Org.ID, class, qd.exam}},
		{`INSERT INTO grade_publications (id, org_id, class_id, assessment_ids, published_by, students, emails) VALUES (gen_random_uuid(), $1, $2, ARRAY[$3::uuid], $4, 2, 0)`,
			[]any{w.A.Org.ID, class, qd.exam, w.A.Professor.ID}},
		{`INSERT INTO assessment_extensions (assessment_id, org_id, class_id, member_id, extension_s, updated_by) VALUES ($3, $1, $2, $4, 600, $5)`,
			[]any{w.A.Org.ID, class, qd.quiz, badrID, w.A.Professor.ID}},
		// Absence alerts (M7-T07a): the purge's cascade takes them.
		{`INSERT INTO absence_alerts (member_id, level, org_id, class_id, account_id) SELECT m.id, 'warning', $1, $2, m.account_id FROM class_members m WHERE m.id = $3`,
			[]any{w.A.Org.ID, class, aminaID}},
		// A notification about the class (M7-T01a): the purge's cascade takes it.
		{`INSERT INTO notifications (id, account_id, org_id, class_id, kind, payload) SELECT app_uuid_v7(), m.account_id, $1, $2, 'grades.published', '{}' FROM class_members m WHERE m.id = $3`,
			[]any{w.A.Org.ID, class, aminaID}},
		// The owner's notification about the class (M7-T08a: every
		// recipient's go, the professor's too).
		{`INSERT INTO notifications (id, account_id, org_id, class_id, kind, payload) VALUES (app_uuid_v7(), $1, $2, $3, 'absence.limit_reached', jsonb_build_object('member', $4::uuid))`,
			[]any{w.A.Professor.ID, w.A.Org.ID, class, aminaID}},
		// Announcements (M7-T02a): one to the whole class, one to a group
		// (the purge deletes the groups first: their cascade, then the class's).
		{`INSERT INTO announcements (id, org_id, class_id, author_id, title, body_md, publish_at, published_at) VALUES (gen_random_uuid(), $1, $2, $3, 'Annonce', 'Texte', now(), now())`,
			[]any{w.A.Org.ID, class, w.A.Professor.ID}},
		{`INSERT INTO announcements (id, org_id, class_id, group_id, author_id, title, publish_at) SELECT gen_random_uuid(), $1, $2, g.id, $3, 'Annonce TD', now() + interval '1 day' FROM class_groups g WHERE g.class_id = $2 AND g.org_id = $1 LIMIT 1`,
			[]any{w.A.Org.ID, class, w.A.Professor.ID}},
		// Chat (M8-T01a): the class channel with a student's message and a
		// DM channel (the member's: the purge deletes the members first)
		// with the professor's; the cascades take them.
		{`WITH ch AS (INSERT INTO chat_channels (id, org_id, class_id, kind) VALUES (gen_random_uuid(), $1, $2, 'class') RETURNING id)
		  INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body) SELECT app_uuid_v7(), $1, $2, ch.id, m.account_id, 'purge-' || ch.id, 'Bonjour' FROM ch, class_members m WHERE m.id = $3`,
			[]any{w.A.Org.ID, class, aminaID}},
		{`WITH ch AS (INSERT INTO chat_channels (id, org_id, class_id, kind, member_id) VALUES (gen_random_uuid(), $1, $2, 'dm', $3) RETURNING id)
		  INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body) SELECT app_uuid_v7(), $1, $2, ch.id, $4, 'purge-' || ch.id, 'Privé' FROM ch`,
			[]any{w.A.Org.ID, class, aminaID, w.A.Professor.ID}},
		// A report on the class channel's message (M8-T04a): the class's
		// and the message's cascades take it.
		{`INSERT INTO chat_reports (id, org_id, class_id, message_id, reporter_id) SELECT gen_random_uuid(), $1, $2, msg.id, $3
		  FROM chat_messages msg JOIN chat_channels ch ON ch.id = msg.channel_id AND ch.kind = 'class' WHERE msg.class_id = $2`,
			[]any{w.A.Org.ID, class, w.A.Professor.ID}},
		// Read marks (M8-T05a): the student's in the class channel, the
		// professor's in the DM; the channels' cascades take them.
		{`INSERT INTO chat_reads (channel_id, account_id, org_id, class_id, last_read_id)
		  SELECT msg.channel_id, CASE WHEN ch.kind = 'class' THEN m.account_id ELSE $3::uuid END, $1, $2, msg.id
		  FROM chat_messages msg JOIN chat_channels ch ON ch.id = msg.channel_id, class_members m WHERE msg.class_id = $2 AND m.id = $4`,
			[]any{w.A.Org.ID, class, w.A.Professor.ID, aminaID}},
		// Reactions, a pin and an answer (UX3-T01s): the professor's
		// reaction and pin on the class channel's message, a reply to it
		// marked as its answer; the messages' and the channels' cascades
		// take them.
		{`INSERT INTO chat_reactions (message_id, account_id, emoji, org_id, class_id, channel_id)
		  SELECT msg.id, $3, '👍', $1, $2, msg.channel_id FROM chat_messages msg JOIN chat_channels ch ON ch.id = msg.channel_id AND ch.kind = 'class' WHERE msg.class_id = $2`,
			[]any{w.A.Org.ID, class, w.A.Professor.ID}},
		{`INSERT INTO chat_pins (message_id, org_id, class_id, channel_id, pinned_by)
		  SELECT msg.id, $1, $2, msg.channel_id, $3 FROM chat_messages msg JOIN chat_channels ch ON ch.id = msg.channel_id AND ch.kind = 'class' WHERE msg.class_id = $2`,
			[]any{w.A.Org.ID, class, w.A.Professor.ID}},
		{`INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body, reply_to_id)
		  SELECT app_uuid_v7(), $1, $2, msg.channel_id, $3, 'purge-answer-' || msg.channel_id, 'Reponse', msg.id FROM chat_messages msg JOIN chat_channels ch ON ch.id = msg.channel_id AND ch.kind = 'class' WHERE msg.class_id = $2 ORDER BY msg.id LIMIT 1`,
			[]any{w.A.Org.ID, class, w.A.Professor.ID}},
		{`INSERT INTO chat_answers (question_id, message_id, org_id, class_id, channel_id, marked_by)
		  SELECT q.id, a.id, $1, $2, a.channel_id, $3 FROM chat_messages a JOIN chat_messages q ON q.id = a.reply_to_id WHERE a.class_id = $2 AND a.client_id LIKE 'purge-answer-%'`,
			[]any{w.A.Org.ID, class, w.A.Professor.ID}},
	} {
		if _, err := f.owner.Exec(ctx, x.q, x.args...); err != nil {
			t.Fatalf("%v\n%s", err, x.q)
		}
	}
	// The timetable (M7-T06a): a TD1 slot and a whole-class slot, their
	// generated planned sessions, one deleted (a skip). The purge deletes the
	// sessions, the groups (the TD1 slot's cascade), then the class.
	f.createSlot(t, class, fmt.Sprintf(`{"group_id":%q,"weekday":1,"starts_local":"08:30","room":"B12"}`, td1))
	whole := f.createSlot(t, class, `{"weekday":3,"starts_local":"14:00"}`)
	var gen uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT id FROM attendance_sessions WHERE slot_id = $1 ORDER BY planned_for LIMIT 1`, whole.Slot.ID).Scan(&gen); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("DELETE", sessionsPath(class)+"/"+gen.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("delete a generated session: %d %s", rec.Code, rec.Body)
	}
	// The lab's files (M4-T01b): a material and an exercise's file.
	lf, lk := f.putObject(t, store, files.PurposeLabFile, "sujet-"+tag+".pdf")
	ef, ek := f.putObject(t, store, files.PurposeLabFile, "enonce-"+tag+".pdf")
	for _, q := range []string{
		`INSERT INTO lab_files (lab_id, file_id, org_id, class_id) SELECT id, $3, org_id, class_id FROM labs WHERE class_id = $1 AND org_id = $2 AND $4::uuid IS NOT NULL`,
		`UPDATE lab_exercises SET file_id = $4 WHERE class_id = $1 AND org_id = $2 AND $3::uuid IS NOT NULL`,
	} {
		if _, err := f.owner.Exec(ctx, q, class, w.A.Org.ID, lf, ef); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	// A student's lab answer with a file (M4-T02b).
	af, ak := f.putObject(t, store, files.PurposeLabSubmission, "reponse-"+tag+".png")
	if _, err := f.owner.Exec(ctx, `WITH s AS (INSERT INTO lab_submissions (id, org_id, class_id, lab_id, exercise_id, member_id, rev, text_md)
		  SELECT gen_random_uuid(), e.org_id, e.class_id, e.lab_id, e.id, $3, 1, 'réponse' FROM lab_exercises e WHERE e.class_id = $1 AND e.org_id = $2 LIMIT 1 RETURNING id, class_id, org_id),
		r AS (INSERT INTO lab_revisions (id, org_id, class_id, submission_id, rev, text_md) SELECT gen_random_uuid(), s.org_id, s.class_id, s.id, 1, 'réponse' FROM s RETURNING id, class_id, org_id),
		fb AS (INSERT INTO lab_feedback (submission_id, org_id, class_id, status, comment, rev, given_by) SELECT s.id, s.org_id, s.class_id, 'ok', 'Bien', 1, gen_random_uuid() FROM s)
		INSERT INTO lab_revision_files (revision_id, file_id, org_id, class_id, position) SELECT r.id, $4, r.org_id, r.class_id, 0 FROM r`, class, w.A.Org.ID, aminaID, af); err != nil {
		t.Fatal(err)
	}
	// An assignment with Amina's submission and its file (M5-T02a).
	sf, sk := f.putObject(t, store, files.PurposeAssignmentSubmission, "devoir-"+tag+".pdf")
	if _, err := f.owner.Exec(ctx, `WITH c AS (INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, closes_at) VALUES (gen_random_uuid(), $2, $1, 'manual', 'Devoir', 20, now() + interval '1 day') RETURNING id),
		a AS (INSERT INTO assignments (assessment_id, org_id, class_id, state) SELECT c.id, $2, $1, 'open' FROM c RETURNING assessment_id),
		-- Its feedback (M5-T04a): a comment and rubric scores.
		fb AS (INSERT INTO assignment_feedback (assessment_id, member_id, org_id, class_id, comment, rubric_scores, updated_by)
		  SELECT a.assessment_id, $3, $2, $1, 'Bien', '{"criteria": [{"comment": "Clair"}]}', gen_random_uuid() FROM a),
		-- Amina's extension (M5-T02c).
		x AS (INSERT INTO assignment_extensions (assessment_id, member_id, org_id, class_id, until, granted_by)
		  SELECT a.assessment_id, $3, $2, $1, now() + interval '2 days', gen_random_uuid() FROM a),
		s AS (INSERT INTO assignment_submissions (id, org_id, class_id, assessment_id, member_id, rev, text_md) SELECT gen_random_uuid(), $2, $1, a.assessment_id, $3, 1, 'devoir' FROM a RETURNING id),
		r AS (INSERT INTO assignment_revisions (id, org_id, class_id, submission_id, rev, text_md) SELECT gen_random_uuid(), $2, $1, s.id, 1, 'devoir' FROM s RETURNING id)
		INSERT INTO assignment_revision_files (revision_id, file_id, org_id, class_id, position) SELECT r.id, $4, $2, $1, 0 FROM r`, class, w.A.Org.ID, aminaID, sf); err != nil {
		t.Fatal(err)
	}
	// A grade of her answer (M5-T01c) with rubric scores (M5-T04a).
	if _, err := f.owner.Exec(ctx, `INSERT INTO answer_grades (attempt_id, question_id, org_id, class_id, points, comment, rubric_scores, graded_by)
		SELECT q.attempt_id, q.question_id, q.org_id, $2, 12, 'Bien', '{"criteria": [{"comment": "Clair"}]}', gen_random_uuid() FROM attempt_questions q WHERE q.attempt_id = $1`,
		qd.attempt, class); err != nil {
		t.Fatal(err)
	}
	// AI grading suggestions (M9-T08a): on her assignment and on her quiz
	// answer, with their requests (an org key: the request names the class).
	// The purge's cascades take the suggestions; the requests stay, their
	// class_id cleared (TestClassPurge).
	f.assignmentSuggestion(t, class, aminaID, "Bon travail "+tag)
	f.answerSuggestion(t, class, aminaID, qd.attempt, "À revoir "+tag)
	// A lab reopened for Amina (M4-T06).
	if _, err := f.owner.Exec(ctx, `INSERT INTO lab_extensions (lab_id, member_id, org_id, class_id, until, granted_by)
		SELECT l.id, $3, l.org_id, l.class_id, now() + interval '1 day', gen_random_uuid() FROM labs l WHERE l.class_id = $1 AND l.org_id = $2 LIMIT 1`, class, w.A.Org.ID, aminaID); err != nil {
		t.Fatal(err)
	}
	// The lab graded (M4-T07): its gradebook column, with Amina's grade.
	if _, err := f.owner.Exec(ctx, `WITH a AS (INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, lab_id)
		  SELECT gen_random_uuid(), l.org_id, l.class_id, 'manual', l.title, 20, l.id FROM labs l WHERE l.class_id = $1 AND l.org_id = $2 LIMIT 1 RETURNING id, org_id, class_id)
		INSERT INTO grades (assessment_id, member_id, org_id, class_id, value, updated_by) SELECT a.id, $3, a.org_id, a.class_id, 12, $4 FROM a`,
		class, w.A.Org.ID, aminaID, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	// The class's engagement settings (M11-T01a): the purge's cascade takes them.
	if _, err := f.owner.Exec(ctx, `INSERT INTO class_engagement (class_id, org_id, enabled, rules, updated_by) VALUES ($1, $2, true, '{}', $3)`,
		class, w.A.Org.ID, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	// Amina's badge (M11-T02a): the cascade from her membership takes it.
	if _, err := f.owner.Exec(ctx, `INSERT INTO member_badges (member_id, class_id, org_id, badge) VALUES ($1, $2, $3, 'first_checkin')`,
		aminaID, class, w.A.Org.ID); err != nil {
		t.Fatal(err)
	}
	// The class's risk settings and Amina's snooze (M11-T03a): the cascades take them.
	if _, err := f.owner.Exec(ctx, `INSERT INTO class_risk (class_id, org_id, enabled, rules, updated_by) VALUES ($1, $2, true, '{}', $3)`,
		class, w.A.Org.ID, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `INSERT INTO member_flag_snoozes (member_id, class_id, org_id, rule, until, note, snoozed_by) VALUES ($1, $2, $3, 'absences', now() + interval '14 days', 'vu', $4)`,
		aminaID, class, w.A.Org.ID, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	return class, []string{jk, rk, lk, ek, ak, sk}
}

// TestClassPurge (M3-T19c acceptance): an archived class is purged at
// purge_at, only 30 days or more after its owner was prompted (emailed);
// every row of it in every table goes, its files leave the bucket, and
// nothing of another class, the course or the students' accounts goes.
// Unarchiving cancels.
func TestClassPurge(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	store := purgeStore(t)
	svc := classes.New(f.api).WithBaseURL("https://kourassa.test")

	class, keys := f.classData(t, store, "purged")
	other, otherKeys := f.classData(t, store, "kept")
	// Chat attachments (M8-T03a, M8-T06a): a student's file on her message
	// in each class's channel. The purge's cascade deletes the message and
	// the trigger releases the file (app_purge_class does not list it); the
	// unreferenced-file sweep then removes the row and the object.
	chatFile := map[uuid.UUID]uuid.UUID{}
	chatKey := map[uuid.UUID]string{}
	for _, c := range []uuid.UUID{class, other} {
		id, key := f.putObject(t, store, files.PurposeChatAttachment, "piece-jointe.txt")
		chatFile[c], chatKey[c] = id, key
		if _, err := f.owner.Exec(ctx, `WITH m AS (SELECT m.account_id FROM class_members m WHERE m.class_id = $2 AND m.org_id = $1 AND m.status = 'active' ORDER BY m.id LIMIT 1),
			  u AS (UPDATE files SET owner_id = (SELECT account_id FROM m) WHERE id = $3)
			INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body, file_id)
			SELECT app_uuid_v7(), $1, $2, ch.id, m.account_id, 'file-' || $3::text, '', $3 FROM chat_channels ch, m WHERE ch.class_id = $2 AND ch.kind = 'class'`,
			w.A.Org.ID, c, id); err != nil {
			t.Fatal(err)
		}
	}
	var tables []string
	rows, err := f.owner.Query(ctx, `SELECT table_name FROM information_schema.columns c JOIN information_schema.tables t USING (table_schema, table_name)
		WHERE c.table_schema = 'public' AND c.column_name = 'class_id' AND t.table_type = 'BASE TABLE' ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var tb string
		_ = rows.Scan(&tb)
		tables = append(tables, tb)
	}
	rows.Close()
	if len(tables) < 20 {
		t.Fatalf("only %d tables with a class_id", len(tables))
	}
	// Every row of a class, per table, the class row and its events.
	census := func(c uuid.UUID) map[string]int {
		t.Helper()
		out := map[string]int{}
		for _, tb := range append(tables, "classes", "events", "attempt_questions", "attempt_answers", "assessment_pool_questions") {
			var n int
			q := fmt.Sprintf(`SELECT count(*) FROM %s WHERE class_id = $1`, pgx.Identifier{tb}.Sanitize())
			switch tb {
			case "classes":
				q = `SELECT count(*) FROM classes WHERE id = $1`
			case "assessment_pool_questions":
				q = `SELECT count(*) FROM assessment_pool_questions WHERE question_id = $1`
			case "events":
				q = `SELECT count(*) FROM events WHERE topic = 'class:' || $1::text`
			case "attempt_questions", "attempt_answers":
				q = fmt.Sprintf(`SELECT count(*) FROM %s x JOIN attempts a ON a.id = x.attempt_id WHERE a.class_id = $1`, pgx.Identifier{tb}.Sanitize())
			}
			args := []any{c}
			if tb == "assessment_pool_questions" {
				args = []any{poolCandidate[c]}
			}
			if err := f.owner.QueryRow(ctx, q, args...).Scan(&n); err != nil {
				t.Fatalf("%s: %v", tb, err)
			}
			out[tb] = n
		}
		return out
	}
	before := census(class)
	// Its AI requests: ids and tokens only; they outlive the class, unlinked.
	var aiReqs []uuid.UUID
	rows, err = f.owner.Query(ctx, `SELECT id FROM ai_requests WHERE class_id = $1 ORDER BY id`, class)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id uuid.UUID
		_ = rows.Scan(&id)
		aiReqs = append(aiReqs, id)
	}
	rows.Close()
	if len(aiReqs) != 2 || before["ai_suggestions"] != 2 {
		t.Fatalf("AI before the purge: %d requests, %d suggestions", len(aiReqs), before["ai_suggestions"])
	}
	for _, tb := range []string{"classes", "class_members", "attendance_sessions", "attendance_records", "absence_justifications", "participation_marks",
		"member_notes", "roster_imports", "roster_entries", "assessments", "assessment_pools", "assessment_pool_questions", "attempts", "attempt_questions", "attempt_answers", "item_progress", "class_section_release", "grades", "grade_overrides", "grade_categories",
		"grade_publications", "assessment_extensions", "member_groups", "class_groups", "labs", "lab_exercises", "lab_submissions", "lab_revisions", "lab_feedback", "lab_extensions", "assignments", "assignment_submissions", "assignment_revisions", "assignment_revision_files", "assignment_feedback", "assignment_extensions", "answer_grades", "notifications", "announcements", "timetable_slots", "timetable_skips", "absence_alerts", "chat_channels", "chat_messages", "chat_reports", "chat_reads", "chat_reactions", "chat_pins", "chat_answers", "ai_suggestions", "ai_requests", "class_engagement", "member_badges", "class_risk", "member_flag_snoozes", "events"} {
		if before[tb] == 0 {
			t.Errorf("the class holds no %s: the test proves nothing there", tb)
		}
	}
	if before["timetable_slots"] != 2 || before["timetable_skips"] != 1 {
		t.Errorf("timetable before the purge: %d slots, %d skips", before["timetable_slots"], before["timetable_skips"])
	}
	var recipients int
	if err := f.owner.QueryRow(ctx, `SELECT count(DISTINCT account_id) FROM notifications WHERE class_id = $1`, class).Scan(&recipients); err != nil || recipients < 2 {
		t.Errorf("notifications before the purge: %d recipients %v, want a student's and the owner's", recipients, err)
	}
	if before["announcements"] != 2 {
		t.Errorf("announcements before the purge: %d, want the class's and the group's", before["announcements"])
	}
	otherBefore := census(other)
	stat := func(key string) error { _, err := store.Stat(ctx, key); return err }
	for _, k := range append(keys, otherKeys...) {
		if err := stat(k); err != nil {
			t.Fatalf("object %s before: %v", k, err)
		}
	}
	purgeJobs := func() []jobs.Job {
		t.Helper()
		rows, err := f.owner.Query(ctx, `SELECT id, kind, payload FROM jobs WHERE kind = $1 ORDER BY payload->>'key'`, files.KindDeleteObject)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []jobs.Job
		for rows.Next() {
			var j jobs.Job
			_ = rows.Scan(&j.ID, &j.Kind, &j.Payload)
			out = append(out, j)
		}
		return out
	}
	run := func() {
		t.Helper()
		if err := svc.PurgeDue(ctx); err != nil {
			t.Fatal(err)
		}
	}
	notices := func() (mails int) {
		t.Helper()
		_ = f.owner.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE payload->>'template' = 'class_purge_notice' AND payload->>'to' = $1`, w.A.Professor.Email).Scan(&mails)
		return mails
	}

	// No preference row: the notice always sends (owner, 2026-11-15).
	// Archived: a year away, nothing happens.
	for _, c := range []uuid.UUID{class, other} {
		if rec := f.do("POST", "/app/classes/"+c.String()+"/archive", "", w.ProfA); rec.Code != http.StatusOK {
			t.Fatalf("archive: %d %s", rec.Code, rec.Body)
		}
	}
	run()
	if notices() != 0 || census(class)["classes"] != 1 {
		t.Fatal("a year away: prompted or purged")
	}
	// purge_at passed (the feature arrives late, or the clock moved): the
	// owner is prompted first; nothing is purged before 30 days after it.
	if _, err := f.owner.Exec(ctx, `UPDATE classes SET purge_at = now() - interval '1 minute' WHERE id = ANY ($1)`, []uuid.UUID{class, other}); err != nil {
		t.Fatal(err)
	}
	run()
	if notices() != 2 || census(class)["classes"] != 1 || f.audits(t, "class.purge_notice") != 2 {
		t.Fatalf("prompt: %d emails, %d audits", notices(), f.audits(t, "class.purge_notice"))
	}
	var url, date string
	_ = f.owner.QueryRow(ctx, `SELECT payload->'data'->>'url', payload->'data'->>'date' FROM jobs WHERE payload->>'template' = 'class_purge_notice' AND payload->'data'->>'url' LIKE '%' || $1::text`, class).Scan(&url, &date)
	// The link opens the class (the workspace takes the org's id); the date is
	// when it will really go: 30 days from now, purge_at being past.
	loc, _ := time.LoadLocation("Africa/Casablanca")
	if want := "https://kourassa.test/workspace/" + w.A.Org.ID.String() + "/classes/" + class.String(); url != want {
		t.Errorf("the email's link: %q, want %q", url, want)
	}
	if want := time.Now().Add(classes.PurgeNotice).In(loc).Format("02/01/2006"); date != want {
		t.Errorf("the email's date: %q, want %q", date, want)
	}
	run()
	if notices() != 2 || census(class)["classes"] != 1 {
		t.Fatal("prompted twice, or purged within the 30 days")
	}
	// The other class is unarchived: both dates cleared, never purged.
	if rec := f.do("POST", "/app/classes/"+other.String()+"/unarchive", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("unarchive: %d %s", rec.Code, rec.Body)
	}
	var notice *time.Time
	if err := f.owner.QueryRow(ctx, `SELECT purge_notice_at FROM classes WHERE id = $1`, other).Scan(&notice); err != nil || notice != nil {
		t.Errorf("unarchived: notice %v %v", notice, err)
	}
	// Not due: the function deletes nothing and says so.
	var n int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM app_purge_class($1, $2)`, other, w.A.Org.ID).Scan(&n); err != nil || n != 0 {
		t.Errorf("an unarchived class: %d rows %v", n, err)
	}
	// Archived again with a notice of an earlier archiving left over (an
	// unarchive that did not clear it): that notice does not count; the
	// owner is prompted again, nothing is purged.
	if _, err := f.owner.Exec(ctx, `UPDATE classes SET archived_at = now() - interval '1 day', purge_at = now() - interval '1 minute',
		purge_notice_at = now() - interval '60 days' WHERE id = $1`, other); err != nil {
		t.Fatal(err)
	}
	run()
	if notices() != 3 || census(other)["classes"] != 1 {
		t.Fatalf("a stale notice: %d emails, class rows %d", notices(), census(other)["classes"])
	}
	if _, err := f.owner.Exec(ctx, `UPDATE classes SET archived_at = NULL, purge_at = NULL, purge_notice_at = NULL WHERE id = $1`, other); err != nil {
		t.Fatal(err)
	}

	// M10-T08a: another professor's files row naming the lab material's
	// object (one row per owner, one object shared: M10-T04b). The purge's
	// object deletes go through files.delete_object, which keeps an object
	// while any row names it: this one stays until that row goes.
	sharedKey := keys[2]
	copierRow := uuid.New()
	if _, err := f.owner.Exec(ctx, `INSERT INTO files (id, owner_kind, owner_id, purpose, object_key, name, mime, size, uploaded_at)
		VALUES ($1, 'professor', $2, 'course_file', $3, 'sujet.pdf', 'application/pdf', 10, now())`, copierRow, w.B.Professor.ID, sharedKey); err != nil {
		t.Fatal(err)
	}

	// 30 days after the prompt: purged.
	if _, err := f.owner.Exec(ctx, `UPDATE classes SET archived_at = now() - interval '31 days', purge_notice_at = now() - interval '30 days 1 minute' WHERE id = $1`, class); err != nil {
		t.Fatal(err)
	}
	run()
	for tb, n := range census(class) {
		if n != 0 {
			t.Errorf("after the purge, %d row(s) of the class in %s", n, tb)
		}
	}
	// The suggestions went with the class; their requests stay with their ids
	// and tokens and no class (SET NULL).
	var aiKept, aiUnlinked int
	if err := f.owner.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE class_id IS NULL AND tokens_in = 700 AND tokens_out = 90 AND status = 'done')
		FROM ai_requests WHERE id = ANY ($1)`, aiReqs).Scan(&aiKept, &aiUnlinked); err != nil || aiKept != 2 || aiUnlinked != 2 {
		t.Errorf("AI requests after the purge: %d kept, %d unlinked, %v", aiKept, aiUnlinked, err)
	}
	var fileRows int
	_ = f.owner.QueryRow(ctx, `SELECT count(*) FROM files WHERE object_key = ANY ($1) AND id <> $2`, keys, copierRow).Scan(&fileRows)
	if fileRows != 0 {
		t.Errorf("%d file rows left", fileRows)
	}
	var meta string
	_ = f.owner.QueryRow(ctx, `SELECT meta::text FROM audit_log WHERE action = 'class.purged' AND target_id = $1 AND org_id = $2 AND actor_id IS NULL`, class, w.A.Org.ID).Scan(&meta)
	if meta != `{"files": 6}` { // a justification, a roster, a lab material, an exercise file, a lab answer's file, an assignment's file
		t.Errorf("audit: %q", meta)
	}
	// The objects leave the bucket through the queued jobs.
	js := purgeJobs()
	if len(js) != 6 {
		t.Fatalf("delete jobs: %d", len(js))
	}
	h := files.DeleteObjectHandler(store, f.api)
	for _, j := range js {
		if err := h(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	for _, k := range keys {
		if k == sharedKey {
			continue
		}
		if err := stat(k); !errors.Is(err, files.ErrNotFound) {
			t.Errorf("object %s still in the bucket: %v", k, err)
		}
	}
	// The shared object stays while the other professor's row names it,
	// and goes with that last row.
	if err := stat(sharedKey); err != nil {
		t.Errorf("the object another professor's row names: %v", err)
	}
	if _, err := f.owner.Exec(ctx, `DELETE FROM files WHERE id = $1`, copierRow); err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(files.DeleteObjectPayload{Key: sharedKey})
	if err := h(ctx, jobs.Job{Kind: files.KindDeleteObject, Payload: payload}); err != nil {
		t.Fatal(err)
	}
	if err := stat(sharedKey); !errors.Is(err, files.ErrNotFound) {
		t.Errorf("the shared object after its last row: %v", err)
	}
	// The draw's candidate is the course's question: it stays.
	var kept int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM questions WHERE id = $1`, poolCandidate[class]).Scan(&kept); err != nil || kept != 1 {
		t.Errorf("the purged class's draw candidate: %d rows, %v", kept, err)
	}
	// M10-T08a: the course is the professor's: its prerequisite page and its
	// share with the other org's professor stay (a class purge never reaches
	// courses nor course_collaborators).
	var pages, shares int
	if err := f.owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM course_items WHERE title = 'Page purged'),
		  (SELECT count(*) FROM course_collaborators WHERE professor_id = $1 AND role = 'copy'
		    AND course_id = (SELECT course_id FROM course_items WHERE title = 'Page purged'))`, w.B.Professor.ID).Scan(&pages, &shares); err != nil || pages != 1 || shares != 1 {
		t.Errorf("the course after the purge: prerequisite page %d, shares %d, %v", pages, shares, err)
	}
	// Nothing else went: the other class, its objects, the students, the course.
	if got := census(other); fmt.Sprint(got) != fmt.Sprint(otherBefore) {
		t.Errorf("the other class changed:\n%v\n%v", otherBefore, got)
	}
	for _, k := range otherKeys {
		if err := stat(k); err != nil {
			t.Errorf("the other class's object %s: %v", k, err)
		}
	}
	var students, courses int
	_ = f.owner.QueryRow(ctx, `SELECT count(*) FROM accounts WHERE display_name IN ('Amina purged', 'Badr purged')`).Scan(&students)
	_ = f.owner.QueryRow(ctx, `SELECT count(*) FROM courses WHERE owner_id = $1`, w.A.Professor.ID).Scan(&courses)
	if students != 2 || courses == 0 {
		t.Errorf("students %d, courses %d", students, courses)
	}
	// The chat attachments: the purged class's released (ref_count 0,
	// unreferenced), the other class's still held. A day later the sweep
	// removes the released one (row and object) and keeps the other.
	refs := func(c uuid.UUID) (n int, unref int) {
		t.Helper()
		if err := f.owner.QueryRow(ctx, `SELECT ref_count, (SELECT count(*) FROM app_unreferenced_org_files(now() + interval '1 day', 1000) WHERE id = $1) FROM files WHERE id = $1`,
			chatFile[c]).Scan(&n, &unref); err != nil {
			t.Fatal(err)
		}
		return n, unref
	}
	if n, u := refs(class); n != 0 || u != 1 {
		t.Errorf("the purged class's chat file: ref_count %d, unreferenced %d", n, u)
	}
	if n, u := refs(other); n != 1 || u != 0 {
		t.Errorf("the other class's chat file: ref_count %d, unreferenced %d", n, u)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE files SET created_at = now() - interval '25 hours' WHERE id = ANY ($1)`, []uuid.UUID{chatFile[class], chatFile[other]}); err != nil {
		t.Fatal(err)
	}
	if err := files.New(f.api, store, files.Limits{MaxBytes: 1 << 20}).CleanUnreferenced(ctx); err != nil {
		t.Fatal(err)
	}
	var chatRows int
	_ = f.owner.QueryRow(ctx, `SELECT count(*) FROM files WHERE id = $1`, chatFile[class]).Scan(&chatRows)
	if chatRows != 0 {
		t.Errorf("the purged class's chat file row is still there")
	}
	if n, _ := refs(other); n != 1 {
		t.Errorf("the other class's chat file after the sweep: ref_count %d", n)
	}
	var swept int
	for _, j := range purgeJobs() {
		var p files.DeleteObjectPayload
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			t.Fatal(err)
		}
		if p.Key != chatKey[class] {
			continue
		}
		swept++
		if err := h(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	if swept != 1 {
		t.Errorf("delete jobs for the chat file: %d", swept)
	}
	if err := stat(chatKey[class]); !errors.Is(err, files.ErrNotFound) {
		t.Errorf("the purged class's chat object is still in the bucket: %v", err)
	}
	if err := stat(chatKey[other]); err != nil {
		t.Errorf("the other class's chat object: %v", err)
	}
	// Again: nothing (gone), no second audit.
	run()
	if f.audits(t, "class.purged") != 1 {
		t.Error("purged twice")
	}
}
