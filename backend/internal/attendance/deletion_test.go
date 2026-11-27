package attendance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/attendance"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/chat"
	"github.com/jadliaissam/kourassa/backend/internal/datarights"
	"github.com/jadliaissam/kourassa/backend/internal/files"
)

// deletedStore records the purge's deletes (the other methods are unused).
type deletedStore struct {
	mu   sync.Mutex
	keys []string
}

func (s *deletedStore) PresignPut(string, int64, string, time.Duration) files.Presigned {
	return files.Presigned{}
}
func (s *deletedStore) PresignGet(string, time.Duration, string) string { return "" }
func (s *deletedStore) PresignMedia(key string, _ time.Time, _ time.Duration, _ string) string {
	return "mem://" + key
}
func (s *deletedStore) Put(_ context.Context, key string, data []byte, ct string) error {
	return nil
}
func (s *deletedStore) Stat(context.Context, string) (files.Object, error) {
	return files.Object{}, files.ErrNotFound
}
func (s *deletedStore) Open(context.Context, string) (io.ReadCloser, error) {
	return nil, files.ErrNotFound
}
func (s *deletedStore) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys = append(s.keys, key)
	return nil
}

type statsBody struct {
	Students []attendance.StudentStats `json:"students"`
	Groups   []attendance.GroupStats   `json:"groups"`
	Class    struct {
		Rate *float64 `json:"rate"`
	} `json:"class"`
	Trend []attendance.TrendPoint `json:"trend"`
}

// TestStudentDeletion (M1-T23b acceptance): a student asks (re-auth and
// their email typed), is frozen (sessions end), and logging in cancels; asked
// again and 7 days later, the purge leaves no PII in any table (a scan of
// every text column), the files leave the storage, and the class's stats
// are unchanged ("Ancien étudiant #1" in place of the name).
func TestStudentDeletion(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	class, td1, _ := f.class(t, 0, 0)
	amina, aminaID := f.namedStudent(t, class, td1, "active", "Amina-PII")
	badr, badrID := f.namedStudent(t, class, td1, "active", "Badr")
	var acct uuid.UUID
	var email string
	if err := f.owner.QueryRow(ctx, `SELECT a.id, a.email FROM class_members m JOIN accounts a ON a.id = m.account_id WHERE m.id = $1`, aminaID).Scan(&acct, &email); err != nil {
		t.Fatal(err)
	}
	hash, err := f.authn.HashPassword(ctx, "motdepasse-amina")
	if err != nil {
		t.Fatal(err)
	}
	fileID := uuid.New()
	for _, q := range []string{
		`UPDATE accounts SET password_hash = $2, phone = '+212600000777' WHERE id = $1`,
		`INSERT INTO student_profiles (account_id, org_id, institutional_id, institutional_email, institutional_email_verified_at) SELECT $1, org_id, 'PIIX12345', 'amina.pii@uni.test', now() FROM accounts WHERE id = $1`,
	} {
		args := []any{acct}
		if strings.Contains(q, "$2") {
			args = append(args, hash)
		}
		if _, err := f.owner.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.owner.Exec(ctx, `INSERT INTO files (id, owner_kind, org_id, owner_id, purpose, object_key, name, mime, size)
		VALUES ($1::uuid, 'org', $2, $3, 'profile_photo', 'orgs/x/' || $1::uuid::text, 'pii-photo.webp', 'image/webp', 10)`, fileID, w.A.Org.ID, acct); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE accounts SET photo_file_id = $2 WHERE id = $1`, acct, fileID); err != nil {
		t.Fatal(err)
	}
	// Her notification (M7-T01a): the deletion takes it (ON DELETE CASCADE).
	if _, err := f.owner.Exec(ctx, `INSERT INTO notification_prefs (account_id, category, email) VALUES ($1, 'activity', true)`, acct); err != nil {
		t.Fatal(err)
	}
	// Her iCal feed (M7-T05b): the deletion takes it (ON DELETE CASCADE).
	if _, err := f.owner.Exec(ctx, `INSERT INTO calendar_feeds (account_id, token_hash) VALUES ($1, sha256('her-feed'::bytea))`, acct); err != nil {
		t.Fatal(err)
	}
	// Chat (M8-T01a, decision 11): her messages (one live, one she deleted)
	// stay as tombstones without a sender ("compte supprimé"), the text
	// gone; a classmate's and the professor's in the class channel stay; her
	// DM channel (M8-T02) goes with its messages. A row her account deleted
	// keeps its tombstone without her (deleted_by SET NULL).
	chatClass, chatDM := uuid.New(), uuid.New()
	if _, err := f.owner.Exec(ctx, `INSERT INTO chat_channels (id, org_id, class_id, kind, member_id) VALUES ($1, $3, $4, 'class', NULL), ($2, $3, $4, 'dm', $5)`,
		chatClass, chatDM, w.A.Org.ID, class, aminaID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body, deleted_at, deleted_by)
		SELECT app_uuid_v7(), $1, $2, x.ch, x.sender, x.cid, x.body, x.del, x.by FROM (VALUES
		  ($3::uuid, $4::uuid, 'her-1', 'PII-CHAT', NULL::timestamptz, NULL::uuid),
		  ($3, $4, 'her-2', '', now(), $4),
		  ($3, (SELECT account_id FROM class_members WHERE id = $5), 'badr-1', '', now(), $4),
		  ($3, $6, 'prof-1', 'Bonjour', NULL, NULL),
		  ($7, $6, 'prof-2', 'Privé', NULL, NULL)) AS x (ch, sender, cid, body, del, by)`,
		w.A.Org.ID, class, chatClass, acct, badrID, w.A.Professor.ID, chatDM); err != nil {
		t.Fatal(err)
	}
	// Attachments (M8-T03a, M8-T06a): her file on a message of hers in the
	// class channel (the tombstone drops it, the trigger releases it, her
	// files go with their objects); the professor's file in her DM (released
	// by the DM's cascade, kept for the sweep: his file).
	chatFile, profChatFile := uuid.New(), uuid.New()
	if _, err := f.owner.Exec(ctx, `INSERT INTO files (id, owner_kind, org_id, owner_id, purpose, object_key, name, mime, size, ref_count, uploaded_at)
		SELECT x.id, 'org', $1, x.owner, 'chat_attachment', 'orgs/x/' || x.id::text, x.name, 'image/png', 10, 1, now()
		FROM (VALUES ($2::uuid, $3::uuid, 'pii-chat.png'), ($4, $5, 'prof-dm.png')) AS x (id, owner, name)`,
		w.A.Org.ID, chatFile, acct, profChatFile, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body, file_id)
		VALUES (app_uuid_v7(), $1, $2, $3, $4, 'her-3', 'PII-CHAT-FILE', $5), (app_uuid_v7(), $1, $2, $6, $7, 'prof-3', '', $8)`,
		w.A.Org.ID, class, chatClass, acct, chatFile, chatDM, w.A.Professor.ID, profChatFile); err != nil {
		t.Fatal(err)
	}
	// The owner's moderation delete of a message of hers, over HTTP (M8-T04a):
	// its audit row names her by class member id, never her account id
	// (M8-T06a: the audit log outlives her; the scan below checks it).
	var moderated uuid.UUID
	if err := f.owner.QueryRow(ctx, `INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body)
		VALUES (app_uuid_v7(), $1, $2, $3, $4, 'her-6', 'PII-MODERATED') RETURNING id`, w.A.Org.ID, class, chatClass, acct).Scan(&moderated); err != nil {
		t.Fatal(err)
	}
	chatMux := http.NewServeMux()
	chat.New(f.api, chat.Config{}).Routes(authz.NewRegistry(chatMux, f.authn))
	if rec := authztest.Request(chatMux, "DELETE", "/app/chat/messages/"+moderated.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("the owner's moderation delete: %d %s", rec.Code, rec.Body)
	}
	var modMeta string
	if err := f.owner.QueryRow(ctx, `SELECT meta::text FROM audit_log WHERE action = 'chat.message_deleted' AND target_id = $1`, moderated).Scan(&modMeta); err != nil ||
		!strings.Contains(modMeta, aminaID.String()) || strings.Contains(modMeta, acct.String()) {
		t.Fatalf("chat.message_deleted meta: %s %v", modMeta, err)
	}
	// Reports (M8-T04a): hers on the professor's message goes with her
	// account; Badr's on her message stays, on the tombstone.
	if _, err := f.owner.Exec(ctx, `INSERT INTO chat_reports (id, org_id, class_id, message_id, reporter_id, reason, author_id)
		SELECT gen_random_uuid(), $1, $2, m.id, x.reporter, x.reason, x.author FROM (VALUES ('prof-1', $3::uuid, 'PII-REPORT', NULL::uuid), ('her-1', (SELECT account_id FROM class_members WHERE id = $4), 'Hors sujet', $3::uuid)) AS x (cid, reporter, reason, author)
		JOIN chat_messages m ON m.client_id = x.cid AND m.channel_id = $5`,
		w.A.Org.ID, class, acct, badrID, chatClass); err != nil {
		t.Fatal(err)
	}
	// Reactions, a pin and an answer (UX3-T01s): her reaction on the
	// professor's message goes with her account, Badr's on it stays; Badr's
	// and the professor's reactions on her message, the pins and the answer
	// link on it go with its tombstone; the pin on the professor's message
	// stays. The professor's message replies to hers and is marked as its
	// answer.
	for _, x := range []struct {
		q    string
		args []any
	}{
		{`INSERT INTO chat_reactions (message_id, account_id, emoji, org_id, class_id, channel_id)
		  SELECT m.id, x.acc, '👍', $1, $2, $3 FROM (VALUES ('prof-1', $4::uuid), ('prof-1', (SELECT account_id FROM class_members WHERE id = $5)),
		    ('her-1', (SELECT account_id FROM class_members WHERE id = $5)), ('her-1', $6::uuid)) AS x (cid, acc) JOIN chat_messages m ON m.client_id = x.cid AND m.channel_id = $3`,
			[]any{w.A.Org.ID, class, chatClass, acct, badrID, w.A.Professor.ID}},
		{`INSERT INTO chat_pins (message_id, org_id, class_id, channel_id, pinned_by)
		  SELECT m.id, $1, $2, $3, $4 FROM chat_messages m WHERE m.channel_id = $3 AND m.client_id IN ('her-1', 'prof-1')`,
			[]any{w.A.Org.ID, class, chatClass, w.A.Professor.ID}},
		{`UPDATE chat_messages SET reply_to_id = (SELECT id FROM chat_messages WHERE channel_id = $1 AND client_id = 'her-1') WHERE channel_id = $1 AND client_id = 'prof-1'`,
			[]any{chatClass}},
		{`INSERT INTO chat_answers (question_id, message_id, org_id, class_id, channel_id, marked_by)
		  SELECT q.id, a.id, $1, $2, $3, $4 FROM chat_messages q, chat_messages a WHERE q.channel_id = $3 AND q.client_id = 'her-1' AND a.channel_id = $3 AND a.client_id = 'prof-1'`,
			[]any{w.A.Org.ID, class, chatClass, w.A.Professor.ID}},
	} {
		if _, err := f.owner.Exec(ctx, x.q, x.args...); err != nil {
			t.Fatalf("%v\n%s", err, x.q)
		}
	}
	// Read marks (M8-T05a): hers (class channel and DM) go with her
	// account, the professor's in her DM with the channel; his in the class
	// channel stays.
	if _, err := f.owner.Exec(ctx, `INSERT INTO chat_reads (channel_id, account_id, org_id, class_id, last_read_id)
		SELECT x.ch, x.acc, $1, $2, (SELECT id FROM chat_messages WHERE channel_id = x.ch ORDER BY id DESC LIMIT 1)
		FROM (VALUES ($3::uuid, $4::uuid), ($5, $4), ($5, $6), ($3, $6)) AS x (ch, acc)`,
		w.A.Org.ID, class, chatClass, acct, chatDM, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `INSERT INTO notifications (id, account_id, org_id, class_id, kind, payload) VALUES (app_uuid_v7(), $1, $2, $3, 'join.approved', '{}')`, acct, w.A.Org.ID, class); err != nil {
		t.Fatal(err)
	}
	// One without a class: the account's cascade takes it too.
	if _, err := f.owner.Exec(ctx, `INSERT INTO notifications (id, account_id, org_id, kind, payload) VALUES (app_uuid_v7(), $1, $2, 'join.rejected', '{}')`, acct, w.A.Org.ID); err != nil {
		t.Fatal(err)
	}
	var classless int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE account_id = $1 AND class_id IS NULL`, acct).Scan(&classless); err != nil || classless != 1 {
		t.Fatalf("her notification without a class before: %d %v", classless, err)
	}

	// s1: both absent (Amina justifies, the professor corrects with a
	// reason); s2: Amina checks in (IP, browser); marks and notes.
	s1 := f.start(t, class, fmt.Sprintf(`{"group_id":%q}`, td1))
	if rec := f.do("POST", sessionsPath(class)+"/"+s1.ID.String()+"/close", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("close: %d", rec.Code)
	}
	if rec := f.do("POST", "/app/me/classes/"+class.String()+"/justifications", fmt.Sprintf(`{"session_id":%q,"note":"PII-JUSTIF"}`, s1.ID), amina); rec.Code != http.StatusCreated {
		t.Fatalf("justify: %d %s", rec.Code, rec.Body)
	}
	if rec := f.correct(class, s1.ID, aminaID, `{"status":"late","reason":"PII-CORR"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("correct: %d %s", rec.Code, rec.Body)
	}
	f.clock.set(f.clock.now().Add(time.Hour))
	s2 := f.start(t, class, fmt.Sprintf(`{"group_id":%q}`, td1))
	if rec := f.checkIn(amina, s2.ID, "code", f.code(t, class, s2.ID).Code.Code, "User-Agent", "PII-UA/1.0"); rec.Code != http.StatusOK {
		t.Fatalf("check-in: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", sessionsPath(class)+"/"+s2.ID.String()+"/close", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("close s2: %d", rec.Code)
	}
	// s3 with an absence limit of 1 (M7-T07a, the real producer): both
	// absent. Her alert row and absence.limit notification, which the
	// deletion takes (the alert by the account's cascade, after the
	// membership moves to the "former" account); the professor's
	// absence.limit_reached about her, which stays (the professor's bell)
	// and names her by member id only.
	if _, err := f.owner.Exec(ctx, `UPDATE classes SET absence_limit = 1 WHERE id = $1`, class); err != nil {
		t.Fatal(err)
	}
	f.clock.set(f.clock.now().Add(time.Hour))
	s3 := f.start(t, class, fmt.Sprintf(`{"group_id":%q}`, td1))
	if rec := f.do("POST", sessionsPath(class)+"/"+s3.ID.String()+"/close", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("close s3: %d", rec.Code)
	}
	var herAlerts, herBells int
	if err := f.owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM absence_alerts WHERE account_id = $1 AND member_id = $2 AND level = 'limit'),
		  (SELECT count(*) FROM notifications WHERE account_id = $1 AND kind = 'absence.limit')`, acct, aminaID).Scan(&herAlerts, &herBells); err != nil || herAlerts != 1 || herBells != 1 {
		t.Fatalf("her alert and notification before: %d %d %v", herAlerts, herBells, err)
	}
	reachedAbout := func() []string {
		t.Helper()
		rows, err := f.owner.Query(ctx, `SELECT payload::text FROM notifications WHERE account_id = $1 AND kind = 'absence.limit_reached' AND payload->>'member' = $2`,
			w.A.Professor.ID, aminaID.String())
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var p string
			_ = rows.Scan(&p)
			out = append(out, p)
		}
		return out
	}
	if r := reachedAbout(); len(r) != 1 {
		t.Fatalf("the professor's absence.limit_reached about her: %v", r)
	}
	for _, q := range []string{
		`INSERT INTO participation_marks (id, org_id, class_id, member_id, value, tag, note, created_by) VALUES (gen_random_uuid(), $1, $2, $3, 1, 'answer', 'PII-MARK', $4)`,
		`INSERT INTO member_notes (member_id, org_id, class_id, body, updated_by) VALUES ($3, $1, $2, 'PII-NOTE', $4)`,
		`UPDATE class_members SET professor_note = 'PII-LEGACY' WHERE id = $3 AND org_id = $1 AND class_id = $2 AND $4::uuid IS NOT NULL`,
	} {
		if _, err := f.owner.Exec(ctx, q, w.A.Org.ID, class, aminaID, w.A.Professor.ID); err != nil {
			t.Fatal(err)
		}
	}
	// A pending request in another class (it goes, not to a "former"
	// student), a device fingerprint, and a code email queued to the
	// institutional address.
	class2, _, _ := f.class(t, 0, 0)
	var pending uuid.UUID
	if err := f.owner.QueryRow(ctx, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES (gen_random_uuid(), $1, $2, $3, 'pending') RETURNING id`,
		w.A.Org.ID, class2, acct).Scan(&pending); err != nil {
		t.Fatal(err)
	}
	// A pending request of a third class holding feedback (M5-T04a): a
	// record, so it is kept with the "former" student, not deleted; its
	// comment-only feedback goes (nothing left in it).
	class3, _, _ := f.class(t, 0, 0)
	var pendingFed uuid.UUID
	if err := f.owner.QueryRow(ctx, `WITH m AS (INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES (gen_random_uuid(), $1, $2, $3, 'pending') RETURNING id),
		  c AS (INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, closes_at) VALUES (gen_random_uuid(), $1, $2, 'manual', 'Devoir 3', 20, now() + interval '1 day') RETURNING id),
		  a AS (INSERT INTO assignments (assessment_id, org_id, class_id, state) SELECT c.id, $1, $2, 'open' FROM c RETURNING assessment_id),
		  fb AS (INSERT INTO assignment_feedback (assessment_id, member_id, org_id, class_id, comment, updated_by) SELECT a.assessment_id, m.id, $1, $2, 'PII-PENDING-FB', gen_random_uuid() FROM a, m)
		SELECT id FROM m`, w.A.Org.ID, class3, acct).Scan(&pendingFed); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE attendance_records SET check_in_device = 'PII-DEV'::bytea WHERE session_id = $1 AND member_id = $2`, s2.ID, aminaID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `INSERT INTO jobs (id, kind, payload, run_at) VALUES (gen_random_uuid(), 'send_email', jsonb_build_object('template', 'institutional_email', 'to', 'Amina.PII@uni.test'), now() + interval '1 day')`); err != nil {
		t.Fatal(err)
	}

	// Quizzes and grades (M3-T19a): an attempt read from two devices, an
	// answer, a grade and overrides with a reason.
	qd := seedQuizData(t, f, class, aminaID, "Rabat", "PII-OVERRIDE")
	// A grade of an answer of hers (M5-T01c): its comment is about her.
	// Its rubric scores (M5-T04a): a criterion's comment is about her too.
	if _, err := f.owner.Exec(ctx, `INSERT INTO answer_grades (attempt_id, question_id, org_id, class_id, points, comment, rubric_scores, graded_by)
		SELECT q.attempt_id, q.question_id, q.org_id, $2, 12, 'PII-GRADE',
		  jsonb_build_object('source_id', gen_random_uuid(), 'criteria', jsonb_build_array(
		    jsonb_build_object('criterion_id', 'c1', 'level_id', 'l1', 'points', 2.5, 'comment', 'PII-RUBRIC-ANSWER'),
		    jsonb_build_object('criterion_id', 'c2', 'level_id', 'l2', 'points', null, 'comment', ''))),
		  gen_random_uuid() FROM attempt_questions q WHERE q.attempt_id = $1`, qd.attempt, class); err != nil {
		t.Fatal(err)
	}
	qb := seedQuizData(t, f, class, badrID, "Fès", "Rattrapage oral")
	// A lab answer (M4-T02b): its text stays with the "former" member, the
	// file Amina sent goes.
	labFile := uuid.New()
	for _, q := range []string{
		`INSERT INTO files (id, owner_kind, org_id, owner_id, purpose, object_key, name, mime, size, uploaded_at) VALUES ($4::uuid, 'org', $1, $3, 'lab_submission', 'orgs/x/' || $4::uuid::text, 'pii-lab.png', 'image/png', 10, now()) RETURNING $5::uuid IS NOT NULL AND $2::uuid IS NOT NULL`,
		`WITH l AS (INSERT INTO labs (id, org_id, class_id, kind, title, state) VALUES (gen_random_uuid(), $1, $2, 'normal', 'TP', 'open') RETURNING id),
		      e AS (INSERT INTO lab_exercises (id, org_id, class_id, lab_id, position, title) SELECT gen_random_uuid(), $1, $2, l.id, 0, 'Ex' FROM l RETURNING id, lab_id),
		      s AS (INSERT INTO lab_submissions (id, org_id, class_id, lab_id, exercise_id, member_id, rev, text_md) SELECT gen_random_uuid(), $1, $2, e.lab_id, e.id, $5, 1, 'LAB-ANSWER' FROM e RETURNING id),
		      r AS (INSERT INTO lab_revisions (id, org_id, class_id, submission_id, rev, text_md) SELECT gen_random_uuid(), $1, $2, s.id, 1, 'LAB-ANSWER' FROM s RETURNING id),
		      fb AS (INSERT INTO lab_feedback (submission_id, org_id, class_id, status, comment, rev, given_by) SELECT s.id, $1, $2, 'redo', 'PII-FEEDBACK', 1, gen_random_uuid() FROM s)
		  INSERT INTO lab_revision_files (revision_id, file_id, org_id, class_id, position) SELECT r.id, $4::uuid, $1, $2, 0 FROM r RETURNING $3::uuid IS NOT NULL`,
	} {
		if _, err := f.owner.Exec(ctx, q, w.A.Org.ID, class, acct, labFile, aminaID); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	// An assignment submission (M5-T02a): its text stays with the "former"
	// member, the file Amina sent goes.
	asgFile := uuid.New()
	for _, q := range []string{
		`INSERT INTO files (id, owner_kind, org_id, owner_id, purpose, object_key, name, mime, size, uploaded_at) VALUES ($4::uuid, 'org', $1, $3, 'assignment_submission', 'orgs/x/' || $4::uuid::text, 'pii-devoir.pdf', 'application/pdf', 10, now()) RETURNING $5::uuid IS NOT NULL AND $2::uuid IS NOT NULL`,
		`WITH c AS (INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, closes_at) VALUES (gen_random_uuid(), $1, $2, 'manual', 'Devoir', 20, now() + interval '1 day') RETURNING id),
		      a AS (INSERT INTO assignments (assessment_id, org_id, class_id, state) SELECT c.id, $1, $2, 'open' FROM c RETURNING assessment_id),
		      s AS (INSERT INTO assignment_submissions (id, org_id, class_id, assessment_id, member_id, rev, text_md) SELECT gen_random_uuid(), $1, $2, a.assessment_id, $5, 1, 'DEVOIR-TEXT' FROM a RETURNING id),
		      r AS (INSERT INTO assignment_revisions (id, org_id, class_id, submission_id, rev, text_md) SELECT gen_random_uuid(), $1, $2, s.id, 1, 'DEVOIR-TEXT' FROM s RETURNING id),
		      -- The assignment's feedback (M5-T04a): an overall comment and a criterion's, about her.
		      fb AS (INSERT INTO assignment_feedback (assessment_id, member_id, org_id, class_id, comment, rubric_scores, updated_by)
		        SELECT a.assessment_id, $5, $1, $2, 'PII-ASG-COMMENT', jsonb_build_object('criteria', jsonb_build_array(
		          jsonb_build_object('criterion_id', 'c1', 'level_id', 'l9', 'points', 3, 'comment', 'PII-RUBRIC-ASG'))), gen_random_uuid() FROM a),
		      -- Her extension (M5-T02c): kept with the "former" member, like a lab's reopen.
		      x AS (INSERT INTO assignment_extensions (assessment_id, member_id, org_id, class_id, until, granted_by)
		        SELECT a.assessment_id, $5, $1, $2, now() + interval '2 days', gen_random_uuid() FROM a)
		  INSERT INTO assignment_revision_files (revision_id, file_id, org_id, class_id, position) SELECT r.id, $4::uuid, $1, $2, 0 FROM r RETURNING $3::uuid IS NOT NULL`,
	} {
		if _, err := f.owner.Exec(ctx, q, w.A.Org.ID, class, acct, asgFile, aminaID); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	// AI grading suggestions (M9-T08a, decision 12): on her assignment and on
	// her quiz answer (their comments, one per criterion too, are about her
	// work): the deletion takes them though her membership stays; Badr's stay.
	// The scan below covers their text.
	herReqs := []uuid.UUID{
		f.assignmentSuggestion(t, class, aminaID, "PII-AI-COMMENT-ASG"),
		f.answerSuggestion(t, class, aminaID, qd.attempt, "PII-AI-COMMENT-ANS"),
	}
	badrReq := f.answerSuggestion(t, class, badrID, qb.attempt, "BADR-AI-COMMENT")
	// Labs reopened (M4-T06) for Amina (kept with the "former" member, like
	// her attendance) and for her pending request in another class (it goes
	// with the request, by the cascade).
	for _, q := range []string{
		`INSERT INTO lab_extensions (lab_id, member_id, org_id, class_id, until, granted_by) SELECT l.id, $3, $1, $2, now() + interval '1 day', gen_random_uuid() FROM labs l WHERE l.class_id = $2 AND l.org_id = $1 AND $4::uuid IS NOT NULL AND $5::uuid IS NOT NULL`,
		`WITH l AS (INSERT INTO labs (id, org_id, class_id, kind, title, state, closed_at) VALUES (gen_random_uuid(), $1, $4, 'normal', 'TP 2', 'closed', now()) RETURNING id)
		  INSERT INTO lab_extensions (lab_id, member_id, org_id, class_id, until, granted_by) SELECT l.id, $5, $1, $4, now() + interval '1 day', gen_random_uuid() FROM l RETURNING $2::uuid IS NOT NULL AND $3::uuid IS NOT NULL`,
	} {
		if _, err := f.owner.Exec(ctx, q, w.A.Org.ID, class, aminaID, class2, pending); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}

	// The PII scan: every text, json, network and uuid column of every
	// table (the audit log's actor and target ids aside: IDs and numbers
	// only by design). It returns how many columns hold m.
	markers := []string{email, "Amina-PII", "+212600000777", "PIIX12345", "amina.pii@uni.test", "pii-photo.webp",
		"PII-JUSTIF", "PII-CORR", "PII-MARK", "PII-NOTE", "PII-LEGACY", "PII-UA", "DEVICE-ONE-PII-OVERRIDE", "PII-OVERRIDE", "pii-lab.png", "PII-FEEDBACK", "PII-GRADE", "PII-RUBRIC-ANSWER", "PII-ASG-COMMENT", "PII-RUBRIC-ASG", "PII-PENDING-FB", "pii-devoir.pdf", "PII-CHAT", "pii-chat.png", "PII-REPORT", "PII-AI-COMMENT", acct.String()}
	rows, err := f.owner.Query(ctx, `SELECT table_name, column_name FROM information_schema.columns c
		JOIN information_schema.tables t USING (table_schema, table_name)
		WHERE c.table_schema = 'public' AND t.table_type = 'BASE TABLE'
		  AND c.data_type IN ('text', 'character varying', 'jsonb', 'json', 'inet', 'uuid', 'ARRAY')`)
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
	if len(cols) < 50 {
		t.Fatalf("only %d columns scanned", len(cols))
	}
	scan := func(m string) int {
		t.Helper()
		found := 0
		for _, c := range cols {
			if c[0] == "audit_log" && (c[1] == "actor_id" || c[1] == "target_id") {
				continue
			}
			var n int
			q := fmt.Sprintf(`SELECT count(*) FROM %s WHERE %s::text ILIKE '%%' || $1 || '%%'`, pgx.Identifier{c[0]}.Sanitize(), pgx.Identifier{c[1]}.Sanitize())
			if err := f.owner.QueryRow(ctx, q, m).Scan(&n); err != nil {
				t.Fatalf("%s.%s: %v", c[0], c[1], err)
			}
			if n > 0 {
				found++
				if testing.Verbose() {
					t.Logf("%q in %s.%s", m, c[0], c[1])
				}
			}
		}
		return found
	}
	// The scan sees the data before the purge.
	for _, m := range markers {
		if scan(m) == 0 {
			t.Errorf("before the purge, %q is nowhere: the scan proves nothing", m)
		}
	}

	stats := func() statsBody {
		t.Helper()
		b := decode[statsBody](t, f.do("GET", "/app/classes/"+class.String()+"/attendance/stats", "", w.ProfA))
		for i := range b.Students {
			b.Students[i].Name = ""
		}
		return b
	}
	before := stats()
	// What the gradebook is computed from (this fixture serves no grading
	// route): the members' status, the attempts' states and scores, the
	// grades and the overrides' values, of the whole class.
	book := func() string {
		t.Helper()
		var out string
		if err := f.owner.QueryRow(ctx, `SELECT concat_ws(' | ',
			(SELECT string_agg(m.id::text || ':' || m.status, ',' ORDER BY m.id) FROM class_members m WHERE m.class_id = $1),
			(SELECT string_agg(concat_ws(':', t.id, t.member_id, t.assessment_id, t.attempt_no, t.state, t.score, t.submitted_at), ',' ORDER BY t.id) FROM attempts t WHERE t.class_id = $1),
			(SELECT string_agg(concat_ws(':', w.attempt_id, w.question_id, w.answer), ',' ORDER BY w.attempt_id, w.question_id) FROM attempt_answers w JOIN attempts t ON t.id = w.attempt_id WHERE t.class_id = $1),
			(SELECT string_agg(concat_ws(':', g.assessment_id, g.member_id, g.value), ',' ORDER BY g.assessment_id, g.member_id) FROM grades g WHERE g.class_id = $1),
			(SELECT string_agg(concat_ws(':', o.assessment_id, o.member_id, o.value, o.excused), ',' ORDER BY o.assessment_id, o.member_id) FROM grade_overrides o WHERE o.class_id = $1))`,
			class).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	bookBefore := book()

	// Asking: the email typed, after a re-authentication on this session.
	ask := func(c *http.Cookie, confirm string) (int, string) {
		rec := f.do("POST", "/app/me/deletion", fmt.Sprintf(`{"confirm":%q}`, confirm), c)
		return rec.Code, errCode(rec)
	}
	reauth := func() {
		if _, err := f.owner.Exec(ctx, `UPDATE sessions SET reauthenticated_at = now() WHERE account_id = $1`, acct); err != nil {
			t.Fatal(err)
		}
	}
	if code, e := ask(amina, email); code != http.StatusForbidden || e != "reauth_required" {
		t.Errorf("without a re-authentication: %d %s", code, e)
	}
	reauth()
	if code, e := ask(amina, "someone@else.test"); code != http.StatusBadRequest || e != "confirm_mismatch" {
		t.Errorf("another email: %d %s", code, e)
	}
	if code, e := ask(w.ProfA, email); code != http.StatusForbidden {
		t.Errorf("a professor: %d %s", code, e)
	}
	rec := f.do("POST", "/app/me/deletion", fmt.Sprintf(`{"confirm":%q}`, strings.ToUpper(" "+email+" ")), amina)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("ask: %d %s", rec.Code, rec.Body)
	}
	cleared := false
	for _, c := range rec.Result().Cookies() {
		if c.MaxAge >= 0 {
			t.Errorf("a cookie set, not cleared: %v", c)
		}
		cleared = cleared || c.Name == auth.CookieName
	}
	if !cleared {
		t.Errorf("session cookie not cleared: %v", rec.Result().Cookies())
	}
	if rec := f.do("GET", "/app/me/classes", "", amina); rec.Code != http.StatusUnauthorized {
		t.Errorf("frozen: the session still works (%d)", rec.Code)
	}
	var mails int
	_ = f.owner.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE payload->>'template' = 'account_deletion_requested' AND payload->>'to' = $1`, email).Scan(&mails)
	if mails != 1 || f.audits(t, "student.deletion_requested") != 1 {
		t.Errorf("email %d, audit %d", mails, f.audits(t, "student.deletion_requested"))
	}

	// Logging in cancels.
	if _, _, err := f.authn.Login(ctx, email, "motdepasse-amina", uuid.Nil, auth.Client{}); err != nil {
		t.Fatalf("login during the grace: %v", err)
	}
	var status string
	if err := f.owner.QueryRow(ctx, `SELECT status FROM accounts WHERE id = $1`, acct).Scan(&status); err != nil || status != "active" || f.audits(t, "student.deletion_cancelled") != 1 || f.auditsIn(t, "student.deletion_cancelled", w.A.Org.ID) != 1 {
		t.Fatalf("cancelled: %s %v", status, err)
	}

	// Asked again; not purged before the 7 days, purged after.
	sess, _, err := f.authn.Login(ctx, email, "motdepasse-amina", uuid.Nil, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	amina = &http.Cookie{Name: auth.CookieName, Value: sess.Token}
	reauth()
	if code, e := ask(amina, email); code != http.StatusAccepted {
		t.Fatalf("ask again: %d %s", code, e)
	}
	store := &deletedStore{}
	dr := datarights.New(f.api, datarights.Config{Store: store})
	if err := dr.PurgeDue(ctx); err != nil {
		t.Fatal(err)
	}
	if err := f.owner.QueryRow(ctx, `SELECT status FROM accounts WHERE id = $1`, acct).Scan(&status); err != nil || status != "pending_deletion" {
		t.Fatalf("purged before the 7 days: %s %v", status, err)
	}
	// Past the 7 days, a login no longer cancels (the purge may have
	// started deleting the files).
	if _, err := f.owner.Exec(ctx, `UPDATE accounts SET deletion_requested_at = now() - interval '7 days 30 seconds' WHERE id = $1`, acct); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.authn.Login(ctx, email, "motdepasse-amina", uuid.Nil, auth.Client{}); err == nil {
		t.Error("a login after the 7 days cancelled")
	}
	if err := f.owner.QueryRow(ctx, `SELECT status FROM accounts WHERE id = $1`, acct).Scan(&status); err != nil || status != "pending_deletion" {
		t.Fatalf("after a late login: %s %v", status, err)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE accounts SET deletion_requested_at = now() - interval '7 days 2 minutes' WHERE id = $1`, acct); err != nil {
		t.Fatal(err)
	}
	if err := dr.PurgeDue(ctx); err != nil {
		t.Fatal(err)
	}
	if err := f.owner.QueryRow(ctx, `SELECT status FROM accounts WHERE id = $1`, acct).Scan(&status); err != pgx.ErrNoRows {
		t.Fatalf("the account is still there: %s %v", status, err)
	}
	var bells int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE account_id = $1`, acct).Scan(&bells); err != nil || bells != 0 {
		t.Errorf("her notifications are still there: %d %v", bells, err)
	}
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE account_id = $1 AND class_id IS NULL`, acct).Scan(&classless); err != nil || classless != 0 {
		t.Errorf("her notification without a class is still there: %d %v", classless, err)
	}
	var alerts int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM absence_alerts WHERE account_id = $1 OR member_id = $2`, acct, aminaID).Scan(&alerts); err != nil || alerts != 0 {
		t.Errorf("her absence alerts are still there: %d %v", alerts, err)
	}
	var herChat, keptChat, orphanTomb, noSender, live, dms int
	if err := f.owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM chat_messages WHERE sender_id = $1 OR deleted_by = $1 OR body LIKE '%PII%'),
		  (SELECT count(*) FROM chat_messages WHERE class_id = $2),
		  (SELECT count(*) FROM chat_messages WHERE class_id = $2 AND deleted_at IS NOT NULL AND deleted_by IS NULL AND body = ''),
		  (SELECT count(*) FROM chat_messages WHERE class_id = $2 AND sender_id IS NULL AND client_id IN ('her-1', 'her-2', 'her-3', 'her-6') AND deleted_at IS NOT NULL),
		  (SELECT count(*) FROM chat_messages WHERE class_id = $2 AND deleted_at IS NULL AND client_id = 'prof-1'),
		  (SELECT count(*) FROM chat_channels WHERE id = $3)`, acct, class, chatDM).Scan(&herChat, &keptChat, &orphanTomb, &noSender, &live, &dms); err != nil ||
		herChat != 0 || keptChat != 6 || orphanTomb != 5 || noSender != 4 || live != 1 || dms != 0 {
		t.Errorf("chat after the deletion: hers %d, in the class %d, tombstones without a deleter %d, without a sender %d, the professor's %d, her DM channel %d, %v",
			herChat, keptChat, orphanTomb, noSender, live, dms, err)
	}
	var herReads, dmReads, profReads int
	if err := f.owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM chat_reads WHERE account_id = $1), (SELECT count(*) FROM chat_reads WHERE channel_id = $2),
		  (SELECT count(*) FROM chat_reads WHERE channel_id = $3 AND account_id = $4)`, acct, chatDM, chatClass, w.A.Professor.ID).Scan(&herReads, &dmReads, &profReads); err != nil ||
		herReads != 0 || dmReads != 0 || profReads != 1 {
		t.Errorf("chat reads after the deletion: hers %d, her DM's %d, the professor's in the class channel %d, %v", herReads, dmReads, profReads, err)
	}
	var herReactions, keptReactions, keptPins, keptAnswers int
	if err := f.owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM chat_reactions WHERE account_id = $1),
		  (SELECT count(*) FROM chat_reactions WHERE class_id = $2),
		  (SELECT count(*) FROM chat_pins WHERE class_id = $2),
		  (SELECT count(*) FROM chat_answers WHERE class_id = $2)`, acct, class).Scan(&herReactions, &keptReactions, &keptPins, &keptAnswers); err != nil ||
		herReactions != 0 || keptReactions != 1 || keptPins != 1 || keptAnswers != 0 {
		t.Errorf("reactions after the deletion: hers %d, in the class %d (want Badr's on the professor's message), pins %d (want the professor's message's), answers %d, %v",
			herReactions, keptReactions, keptPins, keptAnswers, err)
	}
	// Her tombstones hold no file; her file is gone (row and object), the
	// professor's in her DM released (ref_count 0, listed for the sweep).
	var withFile, herFiles, profRefs, profUnref int
	if err := f.owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM chat_messages WHERE class_id = $1 AND file_id IS NOT NULL),
		  (SELECT count(*) FROM files WHERE id = $2 OR owner_id = $3),
		  (SELECT ref_count FROM files WHERE id = $4),
		  (SELECT count(*) FROM app_unreferenced_org_files(now() + interval '1 day', 1000) WHERE id = $4)`, class, chatFile, acct, profChatFile).Scan(&withFile, &herFiles, &profRefs, &profUnref); err != nil ||
		withFile != 0 || herFiles != 0 || profRefs != 0 || profUnref != 1 {
		t.Errorf("chat files after the deletion: messages with a file %d, her files %d, the professor's ref_count %d, unreferenced %d, %v", withFile, herFiles, profRefs, profUnref, err)
	}
	// Her report goes; Badr's on her message stays, on a sender-less
	// tombstone without body, its details (what Badr wrote about her)
	// cleared and its author unlinked (UX3-T04s).
	var herReports, badrReports int
	if err := f.owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM chat_reports WHERE reporter_id = $1 OR reason = 'PII-REPORT'),
		  (SELECT count(*) FROM chat_reports r JOIN chat_messages m ON m.id = r.message_id
		   WHERE m.client_id = 'her-1' AND m.sender_id IS NULL AND m.body = '' AND m.file_id IS NULL AND m.deleted_at IS NOT NULL AND r.reason IS NULL AND r.author_id IS NULL)`, acct).Scan(&herReports, &badrReports); err != nil ||
		herReports != 0 || badrReports != 1 {
		t.Errorf("chat reports after the deletion: hers %d, Badr's on her tombstone %d, %v", herReports, badrReports, err)
	}
	// Her suggestions are gone with their text; the requests stay (ids,
	// tokens), as does Badr's suggestion.
	var herSugs, badrSugs, reqs int
	if err := f.owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM ai_suggestions WHERE member_id = $1 OR request_id = ANY ($2)),
		  (SELECT count(*) FROM ai_suggestions WHERE member_id = $3 AND request_id = $4 AND comment = 'BADR-AI-COMMENT'),
		  (SELECT count(*) FROM ai_requests WHERE id = ANY ($5))`, aminaID, herReqs, badrID, badrReq, append(append([]uuid.UUID{}, herReqs...), badrReq)).Scan(&herSugs, &badrSugs, &reqs); err != nil ||
		herSugs != 0 || badrSugs != 1 || reqs != 3 {
		t.Errorf("AI suggestions after the deletion: hers %d, Badr's %d, requests %d, %v", herSugs, badrSugs, reqs, err)
	}
	var prefs int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM notification_prefs WHERE account_id = $1`, acct).Scan(&prefs); err != nil || prefs != 0 {
		t.Errorf("her email preferences are still there: %d %v", prefs, err)
	}
	var feeds int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM calendar_feeds WHERE account_id = $1 OR token_hash = sha256('her-feed'::bytea)`, acct).Scan(&feeds); err != nil || feeds != 0 {
		t.Errorf("her calendar feed is still there: %d %v", feeds, err)
	}
	// The professor's absence.limit_reached about her stays (the
	// professor's bell), with exactly its ids, numbers and the class's title:
	// its member id now the "former" student's (the web names it "Ancien
	// étudiant #1"); the scan below finds none of her data in it.
	if r := reachedAbout(); len(r) != 1 {
		t.Errorf("the professor's absence.limit_reached after: %v", r)
	} else {
		var p map[string]any
		_ = json.Unmarshal([]byte(r[0]), &p)
		keys := make([]string, 0, len(p))
		for k := range p {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var owner, formerName string
		if err := f.owner.QueryRow(ctx, `SELECT m.account_id::text, a.display_name FROM class_members m JOIN accounts a ON a.id = m.account_id WHERE m.id = $1`, aminaID).Scan(&owner, &formerName); err != nil ||
			strings.Join(keys, ",") != "class,class_title,count,limit,member" || owner == acct.String() || formerName != "Ancien étudiant #1" {
			t.Errorf("the professor's notification about her: %s (member's account %s %q) %v", r[0], owner, formerName, err)
		}
	}
	// The photo, the lab answer's file (M4-T02b), the assignment's (M5-T02a)
	// and her chat attachment (M8-T03a), whichever first; never the
	// professor's.
	if keys := strings.Join(store.keys, " "); len(store.keys) != 4 || !strings.Contains(keys, fileID.String()) || !strings.Contains(keys, labFile.String()) ||
		!strings.Contains(keys, asgFile.String()) || !strings.Contains(keys, chatFile.String()) {
		t.Errorf("storage deletes: %v", store.keys)
	}

	for _, m := range markers {
		if n := scan(m); n > 0 {
			t.Errorf("%q is still in %d column(s)", m, n)
		}
	}
	var ip, ua *string
	var device []byte
	if err := f.owner.QueryRow(ctx, `SELECT host(check_in_ip), check_in_user_agent, check_in_device FROM attendance_records WHERE session_id = $1 AND member_id = $2`, s2.ID, aminaID).Scan(&ip, &ua, &device); err != nil || ip != nil || ua != nil || device != nil {
		t.Errorf("check-in traces: %v %v %v %v", ip, ua, device, err)
	}
	var n int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM class_members WHERE id = $1`, pending).Scan(&n); err != nil || n != 0 {
		t.Errorf("the pending request is still there: %d %v", n, err)
	}
	var fedAccount uuid.UUID
	var fed int
	if err := f.owner.QueryRow(ctx, `SELECT m.account_id, (SELECT count(*) FROM assignment_feedback x WHERE x.member_id = m.id) FROM class_members m WHERE m.id = $1`, pendingFed).Scan(&fedAccount, &fed); err != nil ||
		fedAccount == acct || fed != 0 {
		t.Errorf("the pending request with feedback: %v, %d feedback rows, %v", fedAccount, fed, err)
	}

	// The lab answer: kept (its text), its file gone.
	var answers, labFiles int
	_ = f.owner.QueryRow(ctx, `SELECT count(*) FROM lab_revisions r JOIN lab_submissions s ON s.id = r.submission_id WHERE s.member_id = $1 AND r.text_md = 'LAB-ANSWER'`, aminaID).Scan(&answers)
	_ = f.owner.QueryRow(ctx, `SELECT count(*) FROM lab_revision_files WHERE file_id = $1`, labFile).Scan(&labFiles)
	if answers != 1 || labFiles != 0 {
		t.Errorf("the lab answer: %d revisions kept, %d file links left", answers, labFiles)
	}
	// The assignment submission: kept (its text), its file gone.
	var asgRevs, asgFiles int
	_ = f.owner.QueryRow(ctx, `SELECT count(*) FROM assignment_revisions r JOIN assignment_submissions s ON s.id = r.submission_id WHERE s.member_id = $1 AND r.text_md = 'DEVOIR-TEXT'`, aminaID).Scan(&asgRevs)
	_ = f.owner.QueryRow(ctx, `SELECT count(*) FROM assignment_revision_files WHERE file_id = $1`, asgFile).Scan(&asgFiles)
	if asgRevs != 1 || asgFiles != 0 {
		t.Errorf("the assignment submission: %d revisions kept, %d file links left", asgRevs, asgFiles)
	}
	// Her assignment extension (M5-T02c): kept with the "former" member.
	var asgExt int
	_ = f.owner.QueryRow(ctx, `SELECT count(*) FROM assignment_extensions WHERE member_id = $1`, aminaID).Scan(&asgExt)
	if asgExt != 1 {
		t.Errorf("the assignment extension: %d kept", asgExt)
	}
	// The reopens (M4-T06): Amina's kept with the "former" member, the
	// pending request's gone with it.
	var kept, gone int
	_ = f.owner.QueryRow(ctx, `SELECT count(*) FROM lab_extensions WHERE member_id = $1`, aminaID).Scan(&kept)
	_ = f.owner.QueryRow(ctx, `SELECT count(*) FROM lab_extensions WHERE member_id = $1`, pending).Scan(&gone)
	if kept != 1 || gone != 0 {
		t.Errorf("the reopens: %d kept, %d of the pending request left", kept, gone)
	}
	// Its feedback (M4-T05): the mark kept, the comment gone (the scan above).
	var marks int
	_ = f.owner.QueryRow(ctx, `SELECT count(*) FROM lab_feedback fb JOIN lab_submissions s ON s.id = fb.submission_id WHERE s.member_id = $1 AND fb.status = 'redo' AND fb.comment = ''`, aminaID).Scan(&marks)
	if marks != 1 {
		t.Errorf("the lab feedback: %d marks kept without comment", marks)
	}
	// Quizzes and grades: the records stay with the member (the attempt, its
	// score and answer, the grades, the overrides' values), without the
	// devices or the reasons.
	var devices, answer string
	var score, grade, override float64
	var reasons []string
	if err := f.owner.QueryRow(ctx, `SELECT t.device_log::text, t.score::float8, (SELECT w.answer #>> '{}' FROM attempt_answers w WHERE w.attempt_id = t.id),
			(SELECT g.value::float8 FROM grades g WHERE g.assessment_id = $2 AND g.member_id = t.member_id),
			(SELECT o.value::float8 FROM grade_overrides o WHERE o.assessment_id = $3 AND o.member_id = t.member_id),
			(SELECT array_agg(DISTINCT o.reason) FROM grade_overrides o WHERE o.member_id = t.member_id)
		FROM attempts t WHERE t.id = $1 AND t.member_id = $4`, qd.attempt, qd.exam, qd.quiz, aminaID).Scan(&devices, &score, &answer, &grade, &override, &reasons); err != nil ||
		devices != "[]" || score != 12.5 || answer != "Rabat" || grade != 15 || override != 14 || len(reasons) != 1 || reasons[0] != "-" {
		t.Errorf("quiz and grade records: devices %s, score %v, answer %q, grade %v, override %v, reasons %v, %v", devices, score, answer, grade, override, reasons, err)
	}

	// The answer's grade stays (its points), its comment goes (M5-T01c).
	var gradePoints float64
	var gradeComment string
	if err := f.owner.QueryRow(ctx, `SELECT points::float8, comment FROM answer_grades WHERE attempt_id = $1`, qd.attempt).Scan(&gradePoints, &gradeComment); err != nil || gradePoints != 12 || gradeComment != "" {
		t.Errorf("answer grade: %v %q %v", gradePoints, gradeComment, err)
	}
	// The rubric scores (M5-T04a): the levels and points stay, the comments go;
	// the assignment's feedback the same, its overall comment emptied.
	var answerScores, asgScores, asgComment string
	if err := f.owner.QueryRow(ctx, `SELECT rubric_scores::text FROM answer_grades WHERE attempt_id = $1`, qd.attempt).Scan(&answerScores); err != nil ||
		!strings.Contains(answerScores, `"level_id": "l1"`) || !strings.Contains(answerScores, `"points": 2.5`) || strings.Count(answerScores, `"comment": ""`) != 2 {
		t.Errorf("answer rubric scores: %s %v", answerScores, err)
	}
	if err := f.owner.QueryRow(ctx, `SELECT comment, rubric_scores::text FROM assignment_feedback WHERE member_id = $1`, aminaID).Scan(&asgComment, &asgScores); err != nil ||
		asgComment != "" || !strings.Contains(asgScores, `"level_id": "l9"`) || !strings.Contains(asgScores, `"points": 3`) || !strings.Contains(asgScores, `"comment": ""`) {
		t.Errorf("assignment feedback: %q %s %v", asgComment, asgScores, err)
	}

	// The gradebook's inputs are the same, Badr's included.
	if got := book(); got != bookBefore || strings.Count(got, ":scored:") != 2 {
		t.Errorf("the gradebook's records changed:\n%s\n%s", bookBefore, got)
	}
	// The class: stats unchanged, the member now "Ancien étudiant #1".
	if after := stats(); !reflect.DeepEqual(before, after) {
		t.Errorf("stats changed:\n%+v\n%+v", before, after)
	}
	var name string
	if err := f.owner.QueryRow(ctx, `SELECT a.display_name FROM class_members m JOIN accounts a ON a.id = m.account_id WHERE m.id = $1`, aminaID).Scan(&name); err != nil || name != "Ancien étudiant #1" {
		t.Errorf("the member: %q %v", name, err)
	}
	if f.audits(t, "student.deleted") != 1 {
		t.Error("purge not audited")
	}
	// Badr is untouched.
	if rec := f.do("GET", "/app/me/classes", "", badr); rec.Code != http.StatusOK {
		t.Errorf("Badr: %d", rec.Code)
	}
	// A later evaluation (another session closed) finds the "former"
	// member over the limit with no alert row: it records the row for the
	// disabled "former" account, and tells no one (no bell, no email).
	f.clock.set(f.clock.now().Add(time.Hour))
	s4 := f.start(t, class, fmt.Sprintf(`{"group_id":%q}`, td1))
	if rec := f.do("POST", sessionsPath(class)+"/"+s4.ID.String()+"/close", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("close s4: %d", rec.Code)
	}
	if r := reachedAbout(); len(r) != 1 {
		t.Errorf("the professor told again about the former student: %v", r)
	}
	var formerAlerts, formerBells int
	if err := f.owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM absence_alerts x JOIN class_members m ON m.id = x.member_id AND m.account_id = x.account_id WHERE x.member_id = $1),
		  (SELECT count(*) FROM notifications n JOIN class_members m ON m.account_id = n.account_id WHERE m.id = $1)`, aminaID).Scan(&formerAlerts, &formerBells); err != nil ||
		formerAlerts != 1 || formerBells != 0 {
		t.Errorf("the former member's alert row and bell: %d %d %v", formerAlerts, formerBells, err)
	}
}
